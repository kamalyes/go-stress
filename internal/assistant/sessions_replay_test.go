/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\sessions_replay_test.go
 * @Description: 会话回放与导出测试：时间线收集、回放视图与 Markdown 导出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCollectTimelineRecordsToolAndApproval(t *testing.T) {
	var events []session.TimelineEvent
	pending := map[string]string{}
	approvalIndex := map[string]int{}
	started := time.Now()

	collectTimeline(&events, pending, approvalIndex, Event{
		Type: "tool_start", ID: "c1", Name: "stress_run", Arguments: `{"concurrency":10}`,
	}, started)
	ok := true
	collectTimeline(&events, pending, approvalIndex, Event{
		Type: "tool_end", ID: "c1", Name: "stress_run", OK: &ok, ElapsedMS: 120,
	}, started)
	collectTimeline(&events, pending, approvalIndex, Event{
		Type:     "approval",
		Approval: &ApprovalPrompt{ID: "a1", Tool: "shell_run", Command: "ls"},
	}, started)
	collectTimeline(&events, pending, approvalIndex, Event{
		Type:     "approval_result",
		Approval: &ApprovalPrompt{ID: "a1", Tool: "shell_run", Command: "ls"},
		OK:       &ok,
		Scope:    "always",
	}, started)
	collectTimeline(&events, pending, approvalIndex, Event{
		Type:  "done",
		Model: "test-model",
		Usage: &Usage{TotalTokens: 321},
		Steps: 2,
	}, started)

	require.Len(t, events, 3)
	assert.Equal(t, "tool", events[0].Type)
	assert.Equal(t, "stress_run", events[0].Name)
	assert.Equal(t, int64(120), events[0].ElapsedMS)
	assert.Equal(t, "approval", events[1].Type)
	assert.Equal(t, "allow", events[1].Decision)
	assert.Equal(t, "always", events[1].Scope)
	assert.Equal(t, "done", events[2].Type)
	assert.Equal(t, 321, events[2].Tokens)
	for index, item := range events {
		assert.Equal(t, index+1, item.Seq)
	}
}

func TestCollectTimelineApprovalTimeout(t *testing.T) {
	var events []session.TimelineEvent
	pending := map[string]string{}
	approvalIndex := map[string]int{}
	collectTimeline(&events, pending, approvalIndex, Event{
		Type:     "approval",
		Approval: &ApprovalPrompt{ID: "a1", Tool: "shell_run"},
	}, time.Now())
	denied := false
	collectTimeline(&events, pending, approvalIndex, Event{
		Type:     "approval_result",
		Approval: &ApprovalPrompt{ID: "a1", Tool: "shell_run"},
		OK:       &denied,
		Message:  "等待超时，已拒绝",
	}, time.Now())
	require.Len(t, events, 1)
	assert.Equal(t, "timeout", events[0].Decision)
}

func TestSessionReplayAndExport(t *testing.T) {
	service := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	store := session.NewStore(t.TempDir())
	service.sessions = store
	created, err := store.Create("回放测试")
	require.NoError(t, err)
	ok := true
	_, err = store.Append(created.ID,
		session.Turn{Role: "user", Content: "压一下"},
		session.Turn{
			Role:      "assistant",
			Content:   "完成",
			Model:     "test-model",
			Steps:     1,
			ElapsedMS: 200,
			Usage:     &session.Usage{TotalTokens: 99},
			Tools:     []session.ToolRecord{{Name: "stress_run", OK: true}},
			Timeline: []session.TimelineEvent{{
				Seq: 1, Type: "tool", Name: "stress_run", OK: &ok, ElapsedMS: 50,
			}},
		},
	)
	require.NoError(t, err)

	replayRecorder := httptest.NewRecorder()
	service.HandleSession(replayRecorder, httptest.NewRequest(
		http.MethodGet, "/api/v1/assistant/sessions/"+created.ID+"/replay", nil))
	require.Equal(t, http.StatusOK, replayRecorder.Code)
	var view ReplayView
	require.NoError(t, json.Unmarshal(replayRecorder.Body.Bytes(), &view))
	assert.Equal(t, created.ID, view.SessionID)
	require.Len(t, view.Turns, 2)
	assert.Equal(t, 99, view.Turns[1].Tokens)
	assert.Equal(t, 1, view.Events)

	mdRecorder := httptest.NewRecorder()
	service.HandleSession(mdRecorder, httptest.NewRequest(
		http.MethodGet, "/api/v1/assistant/sessions/"+created.ID+"/export?format=markdown", nil))
	require.Equal(t, http.StatusOK, mdRecorder.Code)
	assert.Contains(t, mdRecorder.Header().Get("Content-Disposition"), "session-"+created.ID+".md")
	body := mdRecorder.Body.String()
	assert.Contains(t, body, "# 会话回放")
	assert.Contains(t, body, "stress_run")
	assert.Contains(t, body, "token：99")

	jsonRecorder := httptest.NewRecorder()
	service.HandleSession(jsonRecorder, httptest.NewRequest(
		http.MethodGet, "/api/v1/assistant/sessions/"+created.ID+"/export?format=json", nil))
	require.Equal(t, http.StatusOK, jsonRecorder.Code)
	assert.Contains(t, jsonRecorder.Header().Get("Content-Disposition"), ".json")

	// 不存在的会话返回 404
	notFound := httptest.NewRecorder()
	service.HandleSession(notFound, httptest.NewRequest(
		http.MethodGet, "/api/v1/assistant/sessions/aaaaaaaaaaaaaaaa/replay", nil))
	assert.Equal(t, http.StatusNotFound, notFound.Code)
}

func TestRenderReplayMarkdownOmitsEmptySections(t *testing.T) {
	view := buildReplay(&session.Session{
		ID:    "abcdef",
		Title: "空会话",
		Turns: []session.Turn{{Role: "user", Content: "你好"}},
	})
	markdown := renderReplayMarkdown(view)
	assert.True(t, strings.Contains(markdown, "你好"))
	assert.NotContains(t, markdown, "### 时间线")
}
