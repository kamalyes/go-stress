/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:00:00
 * @FilePath: \go-stress\internal\assistant\http.go
 * @Description: 对话接口的请求解析、SSE 输出与工具记录
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/assistant/skill"
)

// chatRequest 会话请求：前端每次带上完整历史
type chatRequest struct {
	Message  string `json:"message"`
	Messages []Turn `json:"messages"`
	// SessionID 会话 ID；为空时后端新建一个，便于前端首次提问就落盘
	SessionID string `json:"session_id"`
	// Skill 内置技能名（斜杠命令），选中后其规则追加进系统提示词
	Skill string `json:"skill"`
	// Role 显式点名的子 agent 角色：设置后本轮跳过主线模型，直接由该角色执行
	Role string `json:"role"`
	// Mode 会话操作：retry 重试上一条提问 / edit 编辑后重发（先回退旧问答）
	Mode string `json:"mode"`
}

type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// Images 图片附件：data URL（data:image/png;base64,...）或公网 URL，最多 4 张
	Images []string `json:"images,omitempty"`
}

const (
	// maxImagesPerTurn 单轮最多带几张图，避免一次请求过大
	maxImagesPerTurn = 4
	// maxImageURLLength 单张图片编码后的上限（约 8MB）
	maxImageURLLength = 8 << 20
)

// buildUserMessage 把提问正文与图片组装成多模态消息
func buildUserMessage(content string, images []string) llmx.Message {
	keptImages := sanitizeTurnImages(images)
	parts := make([]llmx.Part, 0, len(keptImages)+1)
	if strings.TrimSpace(content) != "" {
		parts = append(parts, llmx.TextPart{Text: content})
	}
	for _, image := range keptImages {
		parts = append(parts, llmx.ImagePart{URL: image})
	}
	if len(parts) == 0 {
		parts = append(parts, llmx.TextPart{Text: content})
	}
	return llmx.Message{Role: llmx.RoleUser, Content: parts}
}

// sanitizeTurnImages 过滤附件：只保留 http(s) 与 data:image/，限制数量与单张体积
//
// 模型侧不需要知道用户传了个不认识的东西，但请求体不能因此被撑爆
func sanitizeTurnImages(images []string) []string {
	out := make([]string, 0, len(images))
	for _, image := range images {
		if len(out) >= maxImagesPerTurn {
			break
		}
		trimmed := strings.TrimSpace(image)
		if trimmed == "" || len(trimmed) > maxImageURLLength {
			continue
		}
		if !strings.HasPrefix(trimmed, "http://") &&
			!strings.HasPrefix(trimmed, "https://") &&
			!strings.HasPrefix(trimmed, "data:image/") {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

// Event SSE 事件
type Event struct {
	Type      string   `json:"type"`
	Delta     string   `json:"delta,omitempty"`
	ID        string   `json:"id,omitempty"`
	Name      string   `json:"name,omitempty"`
	Arguments string   `json:"arguments,omitempty"`
	OK        *bool    `json:"ok,omitempty"`
	Content   string   `json:"content,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
	ElapsedMS int64    `json:"elapsed_ms,omitempty"`
	Answer    string   `json:"answer,omitempty"`
	Message   string   `json:"message,omitempty"`
	Model     string   `json:"model,omitempty"`
	Steps     int      `json:"steps,omitempty"`
	ToolCalls int      `json:"tool_calls,omitempty"`
	Usage     *Usage   `json:"usage,omitempty"`
	Tools     []string `json:"tools,omitempty"`
	// Tips 底部推荐词：随 meta 事件下发，改了服务端配置下一轮会话就更新
	Tips []string `json:"tips,omitempty"`
	// Difficulty 本轮任务难度：easy / normal / hard，前端据此决定要不要放全屏特效
	Difficulty string `json:"difficulty,omitempty"`
	// DifficultyScore 难度分数，方便排查阈值
	DifficultyScore int `json:"difficulty_score,omitempty"`
	// DifficultyReasons 命中的困难信号
	DifficultyReasons []string `json:"difficulty_reasons,omitempty"`
	// Direct 工具结果已作为答案直出，终端不必再显示「输出 N 行」的摘要
	Direct bool `json:"direct,omitempty"`
	// SessionID / SessionTitle 当前会话；新建或首轮自动定名时下发给前端刷侧边栏
	SessionID    string `json:"session_id,omitempty"`
	SessionTitle string `json:"session_title,omitempty"`
	// Skill 本轮启用的内置技能名，前端据此在顶部显示当前技能
	Skill string `json:"skill,omitempty"`
	// SkillAuto 技能是按提问自动命中的（不是用户手动选的），前端只提示、不常驻
	SkillAuto bool `json:"skill_auto,omitempty"`
	// Approval 授权卡片（type=approval / approval_result）
	Approval *ApprovalPrompt `json:"approval,omitempty"`
	// Scope 授权范围：session / always（仅 approval_result 携带）
	Scope string `json:"scope,omitempty"`
	// AgentID 子 agent 事件归属：前端据此把步骤挂到对应 task 卡片
	AgentID string `json:"agent_id,omitempty"`
	// Role 子 agent 角色名（type=agent_*）
	Role string `json:"role,omitempty"`
	// Kind 子 agent 步骤类型：model / tool
	Kind string `json:"kind,omitempty"`
	// Status 子 agent 步骤状态：start / end
	Status string `json:"status,omitempty"`
	// Step 子 agent 当前第几步模型决策
	Step int `json:"step,omitempty"`
	// Seq 子 agent 步骤序号，前端拿它当列表 key
	Seq int `json:"seq,omitempty"`
	// Detail 子 agent 步骤说明：任务描述、参数摘要或结论
	Detail string `json:"detail,omitempty"`
	// Question 本轮提问：重连恢复时前端据此重建用户消息
	Question string `json:"question,omitempty"`
	// Images 本轮提问带的图片附件，重连恢复时一并还原
	Images []string `json:"images,omitempty"`
	// Running 会话是否有正在执行的轮次（type=run_state / idle）
	Running *bool `json:"running,omitempty"`
	// Pet 宠物情绪指令（type=pet）：服务端按任务进度算好表情与台词，前端只负责演出
	Pet *PetCue `json:"pet,omitempty"`
	// Goal 目标闸门状态（type=goal）：压测工具返回后下发，前端展示达成情况
	// | [EN] goal gate verdict pushed after stress tools return
	Goal *session.Goal `json:"goal,omitempty"`
	// Context 上下文分层信息（type=context）：历史被压缩时下发，前端展示压缩状态
	// | [EN] context layering info pushed when older turns are compacted
	Context *ContextInfo `json:"context,omitempty"`
	// Heal 试跑失败自愈诊断与补丁（type=heal）：前端展示 diff 并等待用户确认
	// | [EN] self-healing diagnosis and patch pushed after a failed dry run
	Heal *HealView `json:"heal,omitempty"`
	// Sandbox 技能沙箱状态与越界提示（type=sandbox）：前端展示当前沙箱限制
	// | [EN] active skill sandbox status or violation pushed to the console
	Sandbox *skill.Sandbox `json:"sandbox,omitempty"`
}

// ContextInfo 上下文分层状态：索引、摘要与原文的划分
//
// [EN] Context layering state: index, summary and raw turns.
type ContextInfo struct {
	TotalTurns     int      `json:"total_turns"`
	RawTurns       int      `json:"raw_turns"`
	CompactedTurns int      `json:"compacted_turns"`
	Summarized     bool     `json:"summarized"`
	Index          []string `json:"index,omitempty"`
	Summary        string   `json:"summary,omitempty"`
}

// Usage token 用量
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// HandleChat POST /api/v1/assistant/chat：SSE 流式会话
func (s *Service) HandleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}
	if !s.Configured() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "AI 助手未配置模型",
			"hint":  s.Status()["hint"],
		})
		return
	}
	// token 预算闸门：超限直接拒绝，避免长会话把额度打穿
	if err := s.checkBudget(); err != nil {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": err.Error()})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
		return
	}
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
		return
	}
	turns := normalizeTurns(req)
	if len(turns) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "消息为空"})
		return
	}

	// 历史以服务端为准：前端只送最后一条提问，避免信任客户端拼出来的上下文
	sess, turns, created := s.prepareSession(req.SessionID, turns, req.Mode)

	// 运行与连接解耦：刷新页面、断线都不再中断这一轮，重连后从缓冲继续
	run := s.beginRun(r.Context(), sess, req, turns, created)
	if run == nil {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "这个会话上一轮还在执行，等它结束或先点停止",
		})
		return
	}

	stream, ok := newSSEWriter(w)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "当前连接不支持流式输出"})
		return
	}
	stopPing := startSSEPing(stream)
	defer stopPing()
	// 只把已缓冲事件与后续增量转发给这条连接；连接断开不影响后台运行
	s.pipeRun(r.Context(), run, stream.sendEvent)
}

// startSSEPing 启动心跳；返回的函数用于收尾，避免压测期间连接被中间层掐断
func startSSEPing(stream *sseWriter) func() {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				stream.ping()
			}
		}
	}()
	return func() {
		close(stop)
		wg.Wait()
	}
}

// normalizeTurns 过滤历史消息并做长度裁剪
func normalizeTurns(req chatRequest) []Turn {
	turns := req.Messages
	if len(turns) == 0 && strings.TrimSpace(req.Message) != "" {
		turns = []Turn{{Role: "user", Content: req.Message}}
	}

	out := make([]Turn, 0, len(turns))
	for _, turn := range turns {
		content := strings.TrimSpace(turn.Content)
		images := sanitizeTurnImages(turn.Images)
		if content == "" && len(images) == 0 {
			continue
		}
		role := "user"
		if turn.Role == "assistant" {
			role = "assistant"
		}
		content, _ = truncateRunes(content, maxTurnRunes)
		if role == "assistant" {
			// 助手回复不带附件，避免前端回传脏数据
			images = nil
		}
		out = append(out, Turn{Role: role, Content: content, Images: images})
	}

	// 最后一条必须是用户输入，否则模型没有可回答的问题
	for len(out) > 0 && out[len(out)-1].Role != "user" {
		out = out[:len(out)-1]
	}
	if len(out) > maxHistoryTurns {
		out = out[len(out)-maxHistoryTurns:]
	}
	return out
}

func truncateRunes(text string, max int) (string, bool) {
	runes := []rune(text)
	if len(runes) <= max {
		return text, false
	}
	return string(runes[:max]) + "\n…", true
}

const (
	// maxSavedTools 单轮最多落盘多少条工具记录；够回看一整轮，又不至于失控
	maxSavedTools = 30
	// maxSavedArgsRunes 工具入参落盘上限
	maxSavedArgsRunes = 600
	// maxSavedPlanArgsRunes task_plan 入参必须完整落盘：会话回看要解析背景/前置/步骤，截断会破坏 JSON
	maxSavedPlanArgsRunes = 16000
	// maxSavedToolRunes 工具结果落盘上限
	maxSavedToolRunes = 1200
)

// collectToolRecord 把工具事件收进可落盘的记录
//
// 只在 tool_end 落一条：tool_start 先把入参记在 pending 里，
// 这样即使中途没有结束事件，也不会出现只有名字没有结果的半条记录
func collectToolRecord(records *[]session.ToolRecord, pending map[string]string, event Event) {
	switch event.Type {
	case "tool_start":
		key := event.ID
		if key == "" {
			key = event.Name
		}
		pending[key] = event.Arguments
	case "tool_end":
		if len(*records) >= maxSavedTools {
			return
		}
		key := event.ID
		if key == "" {
			key = event.Name
		}
		argsLimit := maxSavedArgsRunes
		if event.Name == "task_plan" {
			argsLimit = maxSavedPlanArgsRunes
		}
		args, _ := truncateRunes(pending[key], argsLimit)
		content, cut := truncateRunes(event.Content, maxSavedToolRunes)
		// 没带 ok 视为失败：宁可让人点开确认，也不要假装成功
		ok := event.OK != nil && *event.OK
		*records = append(*records, session.ToolRecord{
			ID:        event.ID,
			Name:      event.Name,
			Arguments: args,
			OK:        ok,
			Content:   content,
			Truncated: event.Truncated || cut,
			ElapsedMS: event.ElapsedMS,
		})
		delete(pending, key)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// sseWriter 串行化 SSE 写出的封装（业务协程与心跳协程都会写）
type sseWriter struct {
	w  http.ResponseWriter
	f  http.Flusher
	mu sync.Mutex
}

func newSSEWriter(w http.ResponseWriter) (*sseWriter, bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// 关闭 Nginx/网关的响应缓冲，否则流会攒到最后一次性下发
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	return &sseWriter{w: w, f: flusher}, true
}

func (s *sseWriter) sendEvent(event string, payload Event) {
	s.send(event, payload)
}

func (s *sseWriter) send(event string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, data)
	s.f.Flush()
}

func (s *sseWriter) ping() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = io.WriteString(s.w, ": ping\n\n")
	s.f.Flush()
}
