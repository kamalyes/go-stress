/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\assistant\run.go
 * @Description: 会话运行：与连接解耦，刷新/断线后仍在后台跑，重连从缓冲继续
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/session"
)

const (
	// maxRunEvents 每轮缓冲的事件上限；文本增量已合并，正常远达不到
	maxRunEvents = 4000
	// runSubBuffer 单个订阅者的待发缓冲；跟不上（刷新/慢网）就断开，由前端重连重放
	runSubBuffer = 1024
)

// runEvent 运行期事件：实时下发与重连重放共用同一份
type runEvent struct {
	Type    string
	Payload Event
}

// sessionRun 一轮会话的运行态：生命周期跟请求无关，只受停止与超时影响
type sessionRun struct {
	// key 运行注册表的键：正常是会话 ID；存储不可用时是临时键，重连无法恢复
	key       string
	sessionID string
	// question/images 本轮提问：重连时前端据此重建用户消息
	question string
	images   []string

	cancel context.CancelFunc

	// steerMu/steers 中途插话队列：用户在这一轮跑着时补的要求，下一步并进上下文
	steerMu sync.Mutex
	steers  []string

	// startedAt 本轮开始时间：Agent Hub 用它算已运行时长
	startedAt time.Time
	// title/activity 会话名与最近一个动作：Hub 卡片据此显示「谁在跑、卡在哪一步」
	title    string
	activity string

	mu     sync.Mutex
	events []runEvent
	done   bool
	subs   map[int64]chan runEvent
	subSeq int64

	// goal 本轮工具返回的目标闸门：结束时写入会话并下发 goal 事件
	// | [EN] goal verdict reported by tools during this run
	goalMu sync.Mutex
	goal   *session.Goal
}

// setGoal 记录本轮最新的目标闸门结论
//
// [EN] Records the latest goal verdict observed in this run.
func (r *sessionRun) setGoal(goal *session.Goal) {
	if goal == nil {
		return
	}
	r.goalMu.Lock()
	r.goal = goal
	r.goalMu.Unlock()
}

// getGoal 取本轮目标闸门结论；没有返回 nil
//
// [EN] Returns the goal verdict of this run, or nil.
func (r *sessionRun) getGoal() *session.Goal {
	r.goalMu.Lock()
	defer r.goalMu.Unlock()
	return r.goal
}

// pushSteer 记下一条中途插话，等模型下一步之前并入上下文
func (r *sessionRun) pushSteer(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	r.steerMu.Lock()
	r.steers = append(r.steers, text)
	r.steerMu.Unlock()
}

// drainSteers 取走当前排队的插话；没有返回 nil
func (r *sessionRun) drainSteers() []string {
	r.steerMu.Lock()
	defer r.steerMu.Unlock()
	if len(r.steers) == 0 {
		return nil
	}
	pending := r.steers
	r.steers = nil
	return pending
}

// steerSourceKey 把「取插话」的函数塞进 context，让模型循环能自己取
type steerSourceKey struct{}

// withSteerSource 绑定中途插话来源
func withSteerSource(ctx context.Context, source func() []string) context.Context {
	if source == nil {
		return ctx
	}
	return context.WithValue(ctx, steerSourceKey{}, source)
}

// steerFromContext 取当前排队的插话
func steerFromContext(ctx context.Context) []string {
	source, ok := ctx.Value(steerSourceKey{}).(func() []string)
	if !ok {
		return nil
	}
	return source()
}

// sessionIDContextKey 把会话 ID 塞进 context：工具挂起等授权时，Hub 要知道是谁在等
type sessionIDContextKey struct{}

// withSessionID 绑定当前会话 ID
func withSessionID(ctx context.Context, id string) context.Context {
	if strings.TrimSpace(id) == "" {
		return ctx
	}
	return context.WithValue(ctx, sessionIDContextKey{}, id)
}

// sessionIDFromContext 取当前会话 ID；非会话场景返回空
func sessionIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(sessionIDContextKey{}).(string)
	return id
}

// beginRun 启动一轮后台会话；同一会话已有运行时返回 nil，避免两轮互相覆盖
func (s *Service) beginRun(parent context.Context, sess *session.Session, req chatRequest, turns []Turn, created bool) *sessionRun {
	if sess == nil || len(turns) == 0 {
		return nil
	}
	key := sess.ID
	if key == "" {
		// 存储不可用时退化成一次性会话：用临时键占位，别把其它会话也挡在外面
		key = "anon-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	s.runMu.Lock()
	if s.runs == nil {
		s.runs = make(map[string]*sessionRun)
	}
	if _, exists := s.runs[key]; exists {
		s.runMu.Unlock()
		return nil
	}
	// 去掉请求的取消信号：刷新页面断开连接，这一轮也要继续跑
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	run := &sessionRun{
		key:       key,
		sessionID: sess.ID,
		question:  lastUserContent(turns),
		images:    lastUserImages(turns),
		cancel:    cancel,
		startedAt: time.Now(),
		title:     sess.Title,
		activity:  "准备中",
		subs:      make(map[int64]chan runEvent),
	}
	s.runs[key] = run
	s.runMu.Unlock()

	// 通知所有打开同一会话的端：新一轮开始了，挂在 /sessions/{id}/stream 上的连接
	// 据此立刻切到这条运行上，实现多标签/多设备同时看同一轮输出
	running := true
	s.notifyRunStart(run.sessionID, Event{
		Type:      "run_state",
		SessionID: run.sessionID,
		Question:  run.question,
		Images:    run.images,
		Running:   &running,
	})

	go s.executeRun(ctx, run, sess, req, turns, created)
	return run
}

// watchSession 订阅某个会话的「新一轮开始」通知；返回的 detach 必须调用
func (s *Service) watchSession(sessionID string) (chan Event, func()) {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()

	if s.watchers == nil {
		s.watchers = make(map[string]map[int64]chan Event)
	}
	id := s.watchSeq
	s.watchSeq++
	ch := make(chan Event, 4)
	if s.watchers[sessionID] == nil {
		s.watchers[sessionID] = make(map[int64]chan Event)
	}
	s.watchers[sessionID][id] = ch

	return ch, func() {
		s.watchMu.Lock()
		defer s.watchMu.Unlock()
		if group, ok := s.watchers[sessionID]; ok {
			delete(group, id)
			if len(group) == 0 {
				delete(s.watchers, sessionID)
			}
		}
	}
}

// notifyRunStart 广播新一轮开始；观察者跟不上就丢弃，它会在下一轮重连时补上
func (s *Service) notifyRunStart(sessionID string, event Event) {
	if sessionID == "" {
		return
	}
	s.watchMu.Lock()
	defer s.watchMu.Unlock()

	for _, ch := range s.watchers[sessionID] {
		select {
		case ch <- event:
		default:
		}
	}
}

// executeRun 真正跑一轮：事件先写缓冲再广播，结束时落盘，全程不依赖连接是否还在
func (s *Service) executeRun(ctx context.Context, run *sessionRun, sess *session.Session, req chatRequest, turns []Turn, created bool) {
	defer func() {
		if rec := recover(); rec != nil {
			s.log.WarnKV("会话运行异常", "panic", rec)
			run.publish("error", Event{Type: "error", Message: "会话内部错误"})
		}
		run.cancel()
		run.finish()
		s.runMu.Lock()
		delete(s.runs, run.key)
		s.runMu.Unlock()
	}()

	settings, _ := s.snapshot()
	// 宠物台词库：情绪指令里的台词也由此挑选，Web 与 CLI 共用一份
	petLines := DefaultPetLines()
	// 先把会话下发给前端：新建会话时侧边栏立刻能出现选中项
	run.publish("session", Event{Type: "session", SessionID: sess.ID, SessionTitle: sess.Title})
	// 本轮难度随 meta 一起下发：hard 时宠物红眼并放全屏爆炸
	difficulty := assessDifficulty(turns[len(turns)-1].Content)
	meta := Event{
		Type:              "meta",
		Model:             settings.Model,
		Tools:             s.toolNames(),
		Tips:              settings.Tips,
		Skill:             strings.TrimPrefix(strings.TrimSpace(req.Skill), "/"),
		Difficulty:        difficulty.Level,
		DifficultyScore:   difficulty.Score,
		DifficultyReasons: difficulty.Reasons,
	}
	run.publish("meta", meta)
	// 开局就给个情绪：难度决定是「琢磨一下」还是「红眼开干」
	run.publishPet(petCueFor(meta, difficulty.Level, petSeed(), petLines))

	started := time.Now()
	answer := ""
	var done Event
	// 流式正文先攒着：中断时 done 不会到达，但已经看到的内容不能一起丢
	partial := strings.Builder{}
	// 工具过程：只落盘名字与截断后的入参/结果，刷新后仍能展开回看每一步
	toolRecords := make([]session.ToolRecord, 0, 8)
	pendingArgs := make(map[string]string, 8)
	// 时间线：模型决策、工具调用、授权结论、耗时与 token，回放与导出都靠它
	timeline := make([]session.TimelineEvent, 0, 16)
	approvalIndex := make(map[string]int, 2)
	// 中途插话：用户在这一轮跑着时补的要求，一起落盘，刷新后还能看到
	steerTurns := make([]session.Turn, 0, 2)
	// emit 会被并行工具调用与子 agent 过程回调并发触发，串行化后再改本轮缓冲与时间线
	// | [EN] emit may be called concurrently by parallel tools and sub-agent trace callbacks
	var emitMu sync.Mutex
	emit := func(event Event) {
		emitMu.Lock()
		defer emitMu.Unlock()
		if event.Type == "text" {
			partial.WriteString(event.Delta)
		}
		if event.Type == "steer" && strings.TrimSpace(event.Message) != "" {
			steerTurns = append(steerTurns, session.Turn{Role: "user", Content: event.Message})
		}
		collectToolRecord(&toolRecords, pendingArgs, event)
		collectTimeline(&timeline, pendingArgs, approvalIndex, event, started)
		// 压测工具返回目标闸门：记在运行态，结束时落进会话文件
		if event.Type == "tool_end" && event.OK != nil && *event.OK && goalToolNames[event.Name] {
			if goal := goalFromToolContent(event.Content); goal != nil {
				run.setGoal(goal)
				run.publish("goal", Event{Type: "goal", Goal: goal})
			}
		}
		// 试跑失败：登记自愈记录并下发诊断与补丁，等用户确认后应用复跑
		if event.Type == "tool_end" && event.Name == "stress_run" {
			if heal := s.storeHeal(run.sessionID, event.Content); heal != nil {
				run.publish("heal", Event{Type: "heal", Heal: heal})
			}
		}
		if event.Type == "done" {
			done = event
			if event.Answer != "" {
				answer = event.Answer
			}
		}
		run.publish(event.Type, event)
		// 宠物演出跟着任务走：每次工具启动/失败、等授权、收工都由这里给情绪
		run.publishPet(petCueFor(event, difficulty.Level, petSeed(), petLines))
	}
	// 模型循环在每个 step 之前取一次插话队列，实现「跑着也能补要求」
	ctx = withSteerSource(ctx, run.drainSteers)
	// 工具挂起等授权时，Hub 要知道这条授权属于哪个会话
	ctx = withSessionID(ctx, run.sessionID)
	// 显式点名角色：跳过主线模型，直接派发该角色，过程同样下发
	var err error
	if role := strings.TrimPrefix(strings.TrimSpace(req.Role), "/"); role != "" {
		err = s.runExplicitAgent(ctx, role, turns, emit)
	} else {
		err = s.RunSessionWithSkill(ctx, turns, req.Skill, emit)
	}
	stopped := ctx.Err() != nil

	if err != nil {
		message := err.Error()
		if stopped {
			message = "会话已中断"
		}
		s.log.WarnKV("助手会话失败", "error", message)
		run.publish("error", Event{Type: "error", Message: message})
	}

	// 中断或失败时 done 不会到达，用已流出的正文兜底；
	// 这样「点了停止」不会连提问和已经看到的内容一起丢掉
	if answer == "" {
		answer = strings.TrimSpace(partial.String())
	}
	// 落盘只存提问、中途插话与最终答案；工具过程属于临时展示态，重放时由模型重新决策
	if answer == "" || sess.ID == "" {
		// 自动新建且毫无产出：清掉空会话，避免刷新后被它顶掉真正的历史
		if created {
			s.discardEmptySession(sess)
		}
		if stopped {
			run.publish("stopped", Event{Type: "stopped"})
		}
		return
	}
	// 正文、运行统计与工具过程一起落盘：刷新后能还原底部统计，也能展开每一步
	// 入参与结果都已截断，避免会话文件被大输出撑爆
	var turnUsage *session.Usage
	if done.Usage != nil {
		turnUsage = &session.Usage{
			PromptTokens:     done.Usage.PromptTokens,
			CompletionTokens: done.Usage.CompletionTokens,
			TotalTokens:      done.Usage.TotalTokens,
		}
	}
	history := make([]session.Turn, 0, len(steerTurns)+2)
	history = append(history, session.Turn{Role: "user", Content: lastUserContent(turns), Images: lastUserImages(turns)})
	history = append(history, steerTurns...)
	history = append(history, session.Turn{
		Role:      "assistant",
		Content:   answer,
		Model:     done.Model,
		Steps:     done.Steps,
		ToolCalls: done.ToolCalls,
		ElapsedMS: time.Since(started).Milliseconds(),
		Usage:     turnUsage,
		Direct:    done.Direct,
		Tools:     toolRecords,
		Timeline:  timeline,
	})
	if goal := run.getGoal(); goal != nil {
		if _, err := s.sessions.SetGoal(sess.ID, goal); err != nil {
			s.log.WarnKV("写入会话目标失败", "session_id", sess.ID, "error", err)
		}
	}
	saved, appendErr := s.sessions.Append(sess.ID, history...)
	if appendErr != nil {
		s.log.WarnKV("保存会话失败", "error", appendErr, "session", sess.ID)
		if stopped {
			run.publish("stopped", Event{Type: "stopped"})
		}
		return
	}
	// 首轮提问后标题才定下来，补发一次让侧边栏跟着改名
	if saved.Title != sess.Title {
		run.publish("session", Event{Type: "session", SessionID: saved.ID, SessionTitle: saved.Title})
	}
	// 前端据此把「停止中」收尾成正常结束，而不是报错
	if stopped {
		run.publish("stopped", Event{Type: "stopped"})
	}

	// 留存本轮结论供后续召回：放协程里，向量化失败也不影响已返回的答案；
	// 带上工具成败与目标判定，让自动提炼能产出经验（experience）与反思（reflection）
	question := lastUserContent(turns)
	if s.memory != nil {
		digest := AutoMemoryDigest{
			Question:  question,
			Answer:    answer,
			Steps:     done.Steps,
			ToolCalls: done.ToolCalls,
			ElapsedMS: time.Since(started).Milliseconds(),
		}
		for _, record := range toolRecords {
			if record.OK {
				digest.ToolNames = appendUniqueString(digest.ToolNames, record.Name)
			} else {
				digest.FailedTools = appendUniqueString(digest.FailedTools, record.Name)
			}
		}
		if goal := run.getGoal(); goal != nil {
			digest.GoalStatus = goal.Status
			digest.GoalSummary = goal.Summary
		}
		go s.autoRememberDigest(context.Background(), digest)
	}
}

// publish 记录事件并广播给当前连接；文本增量合并，避免缓冲被逐字事件撑爆
func (r *sessionRun) publish(eventType string, payload Event) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// 顺手记下最近一个动作：Hub 列表据此显示「正在做什么」，不必重放整段事件
	switch {
	case eventType == "tool_start" && payload.Name != "":
		r.activity = "执行 " + payload.Name
	case eventType == "approval":
		r.activity = "等待授权"
	case eventType == "agent_start" && payload.Role != "":
		r.activity = "子 agent · " + payload.Role
	case eventType == "text":
		r.activity = "整理回复"
	}
	// 首轮或重命名后补发的会话事件：Hub 上要跟着改名
	if eventType == "session" && payload.SessionTitle != "" {
		r.title = payload.SessionTitle
	}

	if n := len(r.events); n > 0 &&
		(eventType == "text" || eventType == "reasoning") && r.events[n-1].Type == eventType {
		r.events[n-1].Payload.Delta += payload.Delta
	} else {
		r.events = append(r.events, runEvent{Type: eventType, Payload: payload})
		if len(r.events) > maxRunEvents {
			r.events = append([]runEvent(nil), r.events[len(r.events)-maxRunEvents:]...)
		}
	}

	for id, sub := range r.subs {
		select {
		case sub <- runEvent{Type: eventType, Payload: payload}:
		default:
			// 订阅者跟不上：断开它，前端重连后从缓冲重放，不会丢内容
			close(sub)
			delete(r.subs, id)
		}
	}
}

// attach 取缓冲快照并注册实时订阅；两者在同一把锁里完成，避免重复或漏事件
func (r *sessionRun) attach() (events []runEvent, sub chan runEvent, done bool, detach func()) {
	r.mu.Lock()
	defer r.mu.Unlock()

	events = append([]runEvent(nil), r.events...)
	if r.done {
		return events, nil, true, func() {}
	}
	id := r.subSeq
	r.subSeq++
	sub = make(chan runEvent, runSubBuffer)
	r.subs[id] = sub
	return events, sub, false, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if current, ok := r.subs[id]; ok {
			delete(r.subs, id)
			close(current)
		}
	}
}

// publishPet 下发一条宠物情绪：表情与台词都由服务端定，前端只负责演出
func (r *sessionRun) publishPet(cue *PetCue) {
	if cue == nil {
		return
	}
	r.publish("pet", Event{Type: "pet", Pet: cue})
}

// petSeed 给「开局 / 收工」这类需要换着说法的场景一个变化的种子
func petSeed() string {
	return strconv.FormatInt(time.Now().UnixNano(), 10)
}

// finish 标记结束并关闭所有订阅；前端读到关闭后会重连，此时要么已落盘，要么已无运行
func (r *sessionRun) finish() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.done = true
	for id, sub := range r.subs {
		close(sub)
		delete(r.subs, id)
	}
}

// pipeRun 把缓冲与后续增量写给一条连接；ctx 取消（刷新/断线）只是停止转发
func (s *Service) pipeRun(ctx context.Context, run *sessionRun, send func(string, Event)) {
	events, sub, done, detach := run.attach()
	defer detach()
	for _, event := range events {
		send(event.Type, event.Payload)
	}
	if done || sub == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-sub:
			if !ok {
				return
			}
			send(event.Type, event.Payload)
		}
	}
}

// activeRun 取会话当前正在执行的轮次；没有返回 nil
func (s *Service) activeRun(sessionID string) *sessionRun {
	if sessionID == "" {
		return nil
	}
	s.runMu.Lock()
	defer s.runMu.Unlock()
	return s.runs[sessionID]
}

// stopRun 取消会话正在执行的轮次；返回是否真的停了一个
func (s *Service) stopRun(sessionID string) bool {
	run := s.activeRun(sessionID)
	if run == nil {
		return false
	}
	run.cancel()
	return true
}

// hubInfo 把运行态压成 Hub 的一行：谁在跑、跑了多久、卡在哪一步
func (r *sessionRun) hubInfo(now time.Time) HubRun {
	r.mu.Lock()
	startedAt, title, question, activity := r.startedAt, r.title, r.question, r.activity
	r.mu.Unlock()

	r.steerMu.Lock()
	pendingSteers := len(r.steers)
	r.steerMu.Unlock()

	// 还没定名的会话用提问开头占位，卡片上总得有个能认的名字
	if strings.TrimSpace(title) == "" {
		title = firstLine(question)
	}
	if startedAt.IsZero() {
		startedAt = now
	}
	return HubRun{
		SessionID:      r.sessionID,
		Title:          title,
		Question:       clipLine(question, hubQuestionChars),
		Activity:       activity,
		StartedAt:      startedAt,
		ElapsedSeconds: int(now.Sub(startedAt).Seconds()),
		PendingSteers:  pendingSteers,
	}
}
