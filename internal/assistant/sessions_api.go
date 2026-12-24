/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:30:00
 * @FilePath: \go-stress\assistant\sessions_api.go
 * @Description: 会话接口：左侧会话列表的增删改查
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/assistant/skill"
)

const maxSessionBody = 8 << 10

// maxSteerChars 单条中途插话的长度上限：太长会挤爆上下文
const maxSteerChars = 2000

// sessionWatchHold 空闲会话的挂起时长；多端等新一轮时最多 hold 这么久
//
// 用变量而非常量：测试里可以调小，避免单测真的等 25 秒
var sessionWatchHold = 25 * time.Second

// sessionCreateInput 新建/重命名入参
type sessionCreateInput struct {
	Title string `json:"title"`
}

// sessionUpdateInput 单会话 PATCH 入参：支持只改标题、只改归档标记或同时修改
type sessionUpdateInput struct {
	Title    *string `json:"title"`
	Archived *bool   `json:"archived"`
}

// HandleSessions GET 列表、POST 新建
func (s *Service) HandleSessions(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		metas, err := s.sessions.List()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"sessions": metas})
	case http.MethodPost:
		var input sessionCreateInput
		if !decodeSessionBody(w, r, &input) {
			return
		}
		session, err := s.sessions.Create(input.Title)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, session)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST"})
	}
}

// HandleSession GET 详情、PATCH 重命名、DELETE 删除；路径形如 /sessions/{id}
//
// 同一前缀下还有两个动作：/sessions/{id}/stream（重连恢复）、/sessions/{id}/stop（停止本轮）
func (s *Service) HandleSession(w http.ResponseWriter, r *http.Request) {
	id, action := sessionPathParts(r.URL.Path)
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少会话 ID"})
		return
	}

	switch action {
	case "stream":
		s.handleSessionStream(w, r, id)
		return
	case "fork":
		s.handleSessionFork(w, r, id)
		return
	case "stop":
		s.handleSessionStop(w, r, id)
		return
	case "steer":
		s.handleSessionSteer(w, r, id)
		return
	case "replay":
		s.handleSessionReplay(w, r, id)
		return
	case "export":
		s.handleSessionExport(w, r, id)
		return
	case "sql-memory":
		// 一键清除 SQL 工作台写进这个会话的记忆
		if r.Method != http.MethodDelete {
			w.Header().Set("Allow", http.MethodDelete)
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 DELETE"})
			return
		}
		removed, err := s.ClearSQLMemory(id)
		if !writeSessionError(w, err) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
		return
	case "":
		// 走下面的单会话逻辑
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "接口不存在"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		session, err := s.sessions.Get(id)
		if !writeSessionError(w, err) {
			return
		}
		writeJSON(w, http.StatusOK, session)

	case http.MethodPatch, http.MethodPut:
		var input sessionUpdateInput
		if !decodeSessionBody(w, r, &input) {
			return
		}
		var (
			session *session.Session
			err     error
		)
		if input.Archived != nil {
			session, err = s.sessions.SetArchived(id, *input.Archived)
			if err == nil && input.Title != nil {
				session, err = s.sessions.Rename(id, *input.Title)
			}
		} else {
			title := ""
			if input.Title != nil {
				title = *input.Title
			}
			session, err = s.sessions.Rename(id, title)
		}
		if !writeSessionError(w, err) {
			return
		}
		writeJSON(w, http.StatusOK, session)

	case http.MethodDelete:
		if !writeSessionError(w, s.sessions.Delete(id)) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	default:
		w.Header().Set("Allow", "GET, PATCH, DELETE")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / PATCH / DELETE"})
	}
}

// handleSessionStream 重连恢复：重放正在执行轮次已产生的事件，再接着实时推
//
// 当前没有运行中的轮次时不再直接 204，而是挂起等待：多端打开同一会话时，
// 任一端发起新一轮都会唤醒这里，实现多标签/多设备同时看同一轮输出
// 挂起超过 watchHold 仍无动静就关闭连接，前端会重新挂起，避免空转
func (s *Service) handleSessionStream(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}

	stream, ok := newSSEWriter(w)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "当前连接不支持流式输出"})
		return
	}
	stopPing := startSSEPing(stream)
	defer stopPing()

	run := s.activeRun(id)
	if run == nil {
		// 没有在跑的轮次：挂起等新一轮开始
		ch, detach := s.watchSession(id)
		defer detach()

		timer := time.NewTimer(sessionWatchHold)
		defer timer.Stop()

		select {
		case event := <-ch:
			// 新一轮已注册，立刻拿到运行态并接上实时事件
			run = s.activeRun(id)
			if run == nil {
				return
			}
			stream.sendEvent("run_state", event)
		case <-timer.C:
			return
		case <-r.Context().Done():
			return
		}
	} else {
		running := true
		// 先告诉前端「有一轮在跑、提问是什么」：刷新后据此重建用户消息
		stream.sendEvent("run_state", Event{
			Type:      "run_state",
			SessionID: id,
			Question:  run.question,
			Images:    run.images,
			Running:   &running,
		})
	}

	s.pipeRun(r.Context(), run, stream.sendEvent)
}

// handleSessionSteer POST /sessions/{id}/steer：往正在跑的这一轮里插一句话
//
// 不打断当前轮：模型在下一个 step 之前把插话并进上下文，适合「别压了，改成 50 并发」这种纠正
func (s *Service) handleSessionSteer(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}
	var input struct {
		Text string `json:"text"`
	}
	if !decodeSessionBody(w, r, &input) {
		return
	}
	text := strings.TrimSpace(input.Text)
	if text == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "插话内容不能为空"})
		return
	}
	if len(text) > maxSteerChars {
		text = text[:maxSteerChars]
	}
	run := s.activeRun(id)
	if run == nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "这个会话当前没有在跑的轮次"})
		return
	}
	run.pushSteer(text)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleSessionStop 停止会话正在执行的轮次：长任务不必等它自己跑完
func (s *Service) handleSessionStop(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "stopped": s.stopRun(id)})
}

// HandleSkills GET 技能清单、POST 新建技能：前端斜杠面板与「工具与技能」页共用
func (s *Service) HandleSkills(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		skills, loadErrors := s.skills.List()
		items := make([]map[string]any, 0, len(skills))
		for _, item := range skills {
			source := "custom"
			if _, builtin := skill.FindBuiltin(item.Name); builtin {
				source = "builtin"
			}
			items = append(items, map[string]any{
				"name":        item.Name,
				"title":       item.Title,
				"description": item.Description,
				"tools":       item.Tools,
				"triggers":    item.Triggers,
				"kind":        item.Kind,
				"mode":        item.Mode,
				"source":      source,
				"sandbox":     item.Sandbox,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"skills":      items,
			"dir":         s.skills.Dir(),
			"load_errors": loadErrors,
		})
	case http.MethodPost:
		// 与助手手动沉淀走同一条校验与落盘逻辑
		args, ok := readSkillBody(w, r)
		if !ok {
			return
		}
		s.callSkillTool(w, r, "skill_create", args)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST"})
	}
}

// sessionPathParts 解析 /api/v1/assistant/sessions/{id}[/{action}]
func sessionPathParts(path string) (id string, action string) {
	const marker = "/sessions/"
	idx := strings.LastIndex(path, marker)
	if idx < 0 {
		return "", ""
	}
	rest := strings.Trim(strings.TrimSpace(path[idx+len(marker):]), "/")
	if rest == "" {
		return "", ""
	}
	if slash := strings.Index(rest, "/"); slash >= 0 {
		return rest[:slash], strings.Trim(rest[slash+1:], "/")
	}
	return rest, ""
}

// decodeSessionBody 读取并解析请求体
func decodeSessionBody(w http.ResponseWriter, r *http.Request, target any) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSessionBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
		return false
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return true
	}
	if err := json.Unmarshal(body, target); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
		return false
	}
	return true
}

// writeSessionError 统一会话错误码；返回 true 表示无错误
func writeSessionError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return true
	}
	status := http.StatusInternalServerError
	if errors.Is(err, session.ErrNotFound) {
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]any{"error": err.Error()})
	return false
}

// handleSessionFork 从已有会话复制分支，用于改写历史或并行探索
//
// 请求体 keep 省略或为负数时完整克隆；title 省略时自动追加「分支」后缀
//
// [EN] Forks a session; omitted/negative keep clones everything and omitted title gets a suffix.
func (s *Service) handleSessionFork(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}
	var input struct {
		Keep  *int   `json:"keep"`
		Title string `json:"title"`
	}
	if !decodeSessionBody(w, r, &input) {
		return
	}
	keep := -1
	if input.Keep != nil {
		keep = *input.Keep
	}
	forked, err := s.sessions.Fork(id, keep, input.Title)
	if !writeSessionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, forked)
}

// prepareSession 取或新建会话，并把服务端历史并入本轮上下文
//
// 历史以服务端为准：前端只送最后一条提问，避免信任客户端拼出来的上下文
// 存储不可用时退化为一次性会话，不能因为落盘失败挡住对话本身
// 第三个返回值表示本轮是否新建了会话：失败且没有产出时要把它清掉，
// 否则空会话会排到侧边栏最上面，刷新后看起来像「会话丢了」
func (s *Service) prepareSession(id string, turns []Turn, mode string) (*session.Session, []Turn, bool) {
	id = strings.TrimSpace(id)
	if id != "" {
		if sess, err := s.sessions.Get(id); err == nil {
			// 重试 / 编辑重发：先把落盘的旧问答回退，再拼本轮提问
			if keep, changed := rewindKeep(sess.Turns, mode); changed {
				if rewound, rewindErr := s.sessions.Rewind(id, keep); rewindErr == nil {
					sess = rewound
				} else {
					s.log.WarnKV("回退会话失败，按原历史继续", "error", rewindErr, "session", id)
				}
			}
			return sess, mergeHistory(sess, turns), false
		}
	}

	sess, err := s.sessions.Create("")
	if err != nil {
		s.log.WarnKV("创建会话失败，本轮不落盘", "error", err)
		return &session.Session{}, turns, false
	}
	return sess, turns, true
}

// rewindKeep 按会话操作算出要保留的轮数
//
// retry 只丢最后一条助手回复（提问保留重跑）；edit 把最后一组问答一起丢掉；
// 结尾不是预期角色时不动，避免把用户刚打的提问误删掉
func rewindKeep(turns []session.Turn, mode string) (int, bool) {
	if len(turns) == 0 {
		return 0, false
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "retry":
		if turns[len(turns)-1].Role != "assistant" {
			return 0, false
		}
		return len(turns) - 1, true
	case "edit":
		keep := len(turns)
		if keep > 0 && turns[keep-1].Role == "assistant" {
			keep--
		}
		if keep > 0 && turns[keep-1].Role == "user" {
			keep--
			return keep, true
		}
		return 0, false
	}
	return 0, false
}

// discardEmptySession 清理本轮自动新建但没有任何产出的空会话
func (s *Service) discardEmptySession(sess *session.Session) {
	if sess == nil || sess.ID == "" {
		return
	}
	if err := s.sessions.Delete(sess.ID); err != nil {
		s.log.WarnKV("清理空会话失败", "error", err, "session", sess.ID)
	}
}

// mergeHistory 服务端历史 + 本轮最后一次提问
func mergeHistory(sess *session.Session, turns []Turn) []Turn {
	if len(sess.Turns) == 0 {
		return turns
	}
	merged := make([]Turn, 0, len(sess.Turns)+1)
	for _, turn := range sess.Turns {
		merged = append(merged, Turn{Role: turn.Role, Content: turn.Content, Images: turn.Images})
	}
	return append(merged, lastUserTurn(turns))
}

// lastUserTurn 取本轮最后一条用户提问
func lastUserTurn(turns []Turn) Turn {
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Role == "user" {
			return turns[i]
		}
	}
	if len(turns) == 0 {
		return Turn{Role: "user"}
	}
	return turns[len(turns)-1]
}

// lastUserContent 本轮提问正文，用于落盘
func lastUserContent(turns []Turn) string {
	return lastUserTurn(turns).Content
}

// lastUserImages 本轮提问的图片附件，用于落盘与历史回显
func lastUserImages(turns []Turn) []string {
	return lastUserTurn(turns).Images
}
