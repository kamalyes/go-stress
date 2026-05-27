/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\sessions_replay.go
 * @Description: 会话回放与导出：按时间线还原模型决策、工具调用、授权结论、耗时与 token
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/session"
)

const (
	// maxTimelineEvents 单轮最多落盘的时间线事件数：够完整回放，又不至于把会话文件撑爆
	maxTimelineEvents = 200
	// maxTimelineDetailRunes 时间线单条说明的字符上限
	maxTimelineDetailRunes = 300
)

// collectTimeline 把流式事件收进可落盘的时间线
//
// 与 collectToolRecord 共用同一份事件流：工具入参先记 pending，结束时合并成一条；
// 授权先记 pending，结论事件回来时补上 Decision 与 Scope
func collectTimeline(
	events *[]session.TimelineEvent,
	pendingArgs map[string]string,
	approvalIndex map[string]int,
	event Event,
	started time.Time,
) {
	if len(*events) >= maxTimelineEvents {
		return
	}
	atMS := time.Since(started).Milliseconds()
	appendEvent := func(item session.TimelineEvent) {
		if len(*events) >= maxTimelineEvents {
			return
		}
		item.Seq = len(*events) + 1
		item.AtMS = atMS
		*events = append(*events, item)
	}
	switch event.Type {
	case "tool_start":
		key := timelineKey(event.ID, event.Name)
		pendingArgs[key] = event.Arguments
	case "tool_end":
		key := timelineKey(event.ID, event.Name)
		ok := event.OK != nil && *event.OK
		detail, _ := truncateRunes(pendingArgs[key], maxTimelineDetailRunes)
		appendEvent(session.TimelineEvent{
			Type:      "tool",
			Name:      event.Name,
			Detail:    detail,
			OK:        &ok,
			ElapsedMS: event.ElapsedMS,
		})
		delete(pendingArgs, key)
	case "approval":
		if event.Approval == nil {
			return
		}
		index := len(*events)
		appendEvent(session.TimelineEvent{
			Type:   "approval",
			Name:   firstNonEmpty(event.Approval.Tool, event.Approval.Host, event.Approval.Kind),
			Detail: firstNonEmpty(event.Approval.Command, event.Approval.Path, event.Approval.Reason),
		})
		approvalIndex[event.Approval.ID] = index
	case "approval_result":
		if event.Approval == nil {
			return
		}
		decision := "deny"
		if event.OK != nil && *event.OK {
			decision = "allow"
		}
		if strings.Contains(event.Message, "超时") {
			decision = "timeout"
		}
		if index, ok := approvalIndex[event.Approval.ID]; ok && index < len(*events) {
			(*events)[index].Decision = decision
			(*events)[index].Scope = event.Scope
			if event.Message != "" {
				(*events)[index].Detail = clipTimelineDetail(firstNonEmpty((*events)[index].Detail, event.Message))
			}
			return
		}
		appendEvent(session.TimelineEvent{
			Type:     "approval",
			Name:     firstNonEmpty(event.Approval.Tool, event.Approval.Host, event.Approval.Kind),
			Detail:   clipTimelineDetail(firstNonEmpty(event.Approval.Command, event.Approval.Path, event.Message)),
			Decision: decision,
			Scope:    event.Scope,
		})
	case "agent_start":
		appendEvent(session.TimelineEvent{Type: "agent", Name: event.Role, Detail: clipTimelineDetail(event.Detail)})
	case "agent_end":
		ok := event.OK != nil && *event.OK
		appendEvent(session.TimelineEvent{
			Type:      "agent",
			Name:      event.Role,
			Detail:    clipTimelineDetail(event.Answer),
			OK:        &ok,
			ElapsedMS: event.ElapsedMS,
			Tokens:    0,
		})
	case "goal":
		if event.Goal != nil {
			appendEvent(session.TimelineEvent{Type: "goal", Detail: clipTimelineDetail(event.Goal.Summary)})
		}
	case "error":
		appendEvent(session.TimelineEvent{Type: "error", Detail: clipTimelineDetail(event.Message)})
	case "done":
		tokens := 0
		if event.Usage != nil {
			tokens = event.Usage.TotalTokens
		}
		appendEvent(session.TimelineEvent{
			Type:      "done",
			Name:      event.Model,
			ElapsedMS: event.ElapsedMS,
			Tokens:    tokens,
			Detail:    clipTimelineDetail(firstLine(event.Answer)),
		})
		if len(event.Tools) == 0 && event.Steps > 0 {
			// 模型决策步数补齐到 done 事件上，回放时能看到共走了几步
			(*events)[len(*events)-1].Detail = clipTimelineDetail(fmt.Sprintf("steps=%d tools=%d", event.Steps, event.ToolCalls))
		}
	}
}

// timelineKey 生成时间线 pending 键
func timelineKey(id, name string) string {
	if strings.TrimSpace(id) != "" {
		return id
	}
	return name
}

// clipTimelineDetail 截断时间线说明
func clipTimelineDetail(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	clipped, _ := truncateRunes(text, maxTimelineDetailRunes)
	return strings.TrimSuffix(clipped, "\n…")
}

// firstNonEmpty 取第一个非空字符串
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// ReplayTurn 回放视图里的一轮：包含用户提问、助手结论与时间线
type ReplayTurn struct {
	Role      string                  `json:"role"`
	Content   string                  `json:"content"`
	At        time.Time               `json:"at"`
	Model     string                  `json:"model,omitempty"`
	Steps     int                     `json:"steps,omitempty"`
	ToolCalls int                     `json:"tool_calls,omitempty"`
	ElapsedMS int64                   `json:"elapsed_ms,omitempty"`
	Tokens    int                     `json:"tokens,omitempty"`
	Tools     []session.ToolRecord    `json:"tools,omitempty"`
	Timeline  []session.TimelineEvent `json:"timeline,omitempty"`
}

// ReplayView 会话回放数据
type ReplayView struct {
	SessionID string       `json:"session_id"`
	Title     string       `json:"title"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
	Turns     []ReplayTurn `json:"turns"`
	Events    int          `json:"events"`
}

// buildReplay 把落盘会话转成回放视图
func buildReplay(sess *session.Session) ReplayView {
	view := ReplayView{
		SessionID: sess.ID,
		Title:     sess.Title,
		CreatedAt: sess.CreatedAt,
		UpdatedAt: sess.UpdatedAt,
		Turns:     make([]ReplayTurn, 0, len(sess.Turns)),
	}
	for _, turn := range sess.Turns {
		item := ReplayTurn{
			Role:      turn.Role,
			Content:   turn.Content,
			At:        turn.At,
			Model:     turn.Model,
			Steps:     turn.Steps,
			ToolCalls: turn.ToolCalls,
			ElapsedMS: turn.ElapsedMS,
			Tools:     turn.Tools,
			Timeline:  turn.Timeline,
		}
		if turn.Usage != nil {
			item.Tokens = turn.Usage.TotalTokens
		}
		view.Events += len(turn.Timeline)
		view.Turns = append(view.Turns, item)
	}
	return view
}

// renderReplayMarkdown 把回放视图渲染成可交付的 Markdown
func renderReplayMarkdown(view ReplayView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 会话回放：%s\n\n", view.Title)
	fmt.Fprintf(&b, "- 会话 ID：%s\n", view.SessionID)
	fmt.Fprintf(&b, "- 创建时间：%s\n", view.CreatedAt.Format(time.RFC3339))
	fmt.Fprintf(&b, "- 更新时间：%s\n", view.UpdatedAt.Format(time.RFC3339))
	fmt.Fprintf(&b, "- 时间线事件：%d\n\n", view.Events)
	for index, turn := range view.Turns {
		role := "用户"
		if turn.Role == "assistant" {
			role = "助手"
		}
		fmt.Fprintf(&b, "## %d. %s\n\n", index+1, role)
		if turn.Model != "" || turn.Tokens > 0 || turn.ElapsedMS > 0 {
			fmt.Fprintf(&b, "> 模型：%s · 步数：%d · 工具调用：%d · 耗时：%dms · token：%d\n\n",
				firstNonEmpty(turn.Model, "—"), turn.Steps, turn.ToolCalls, turn.ElapsedMS, turn.Tokens)
		}
		if strings.TrimSpace(turn.Content) != "" {
			b.WriteString(turn.Content)
			b.WriteString("\n\n")
		}
		if len(turn.Timeline) > 0 {
			b.WriteString("### 时间线\n\n")
			for _, item := range turn.Timeline {
				line := fmt.Sprintf("- `+%dms` **%s**", item.AtMS, item.Type)
				if item.Name != "" {
					line += " `" + item.Name + "`"
				}
				if item.Decision != "" {
					line += " → " + item.Decision
				}
				if item.OK != nil {
					if *item.OK {
						line += " ✅"
					} else {
						line += " ❌"
					}
				}
				if item.ElapsedMS > 0 {
					line += fmt.Sprintf(" (%dms)", item.ElapsedMS)
				}
				if item.Tokens > 0 {
					line += fmt.Sprintf(" · %d tokens", item.Tokens)
				}
				if item.Detail != "" {
					line += "：" + strings.ReplaceAll(item.Detail, "\n", " ")
				}
				b.WriteString(line)
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// handleSessionReplay GET /sessions/{id}/replay：返回时间线回放数据
func (s *Service) handleSessionReplay(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	sess, err := s.sessions.Get(id)
	if !writeSessionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, buildReplay(sess))
}

// handleSessionExport GET /sessions/{id}/export?format=markdown|json：导出会话
func (s *Service) handleSessionExport(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	sess, err := s.sessions.Get(id)
	if !writeSessionError(w, err) {
		return
	}
	view := buildReplay(sess)
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="session-%s.json"`, sess.ID))
		_ = json.NewEncoder(w).Encode(view)
		return
	}
	markdown := renderReplayMarkdown(view)
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="session-%s.md"`, sess.ID))
	_, _ = w.Write([]byte(markdown))
}
