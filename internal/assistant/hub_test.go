/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:20:00
 * @FilePath: \go-stress\assistant\hub_test.go
 * @Description: Agent Hub 测试：运行中 / 待审批 / 今日 token 的快照口径
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hubService 构造一个会话目录独立的助手服务，避免读到本机真实会话
func hubService(t *testing.T) *Service {
	t.Helper()
	t.Setenv("GO_STRESS_ASSISTANT_SESSIONS", t.TempDir())
	return approvalService(t)
}

func TestHubSnapshotEmpty(t *testing.T) {
	service := hubService(t)
	snapshot := service.HubSnapshot()

	assert.Empty(t, snapshot.Runs)
	assert.Empty(t, snapshot.Approvals)
	assert.Empty(t, snapshot.Sessions)
	assert.Equal(t, 0, snapshot.Running)
	assert.Equal(t, 0, snapshot.Pending)
	assert.Equal(t, 0, snapshot.TodayTokens)
	assert.Equal(t, ApprovalModeManual, snapshot.ApprovalMode)
}

func TestHubSnapshotReportsRunAndApproval(t *testing.T) {
	service := hubService(t)
	sess, err := service.sessions.Create("")
	require.NoError(t, err)

	// 插一条在跑的轮次：标题留空，Hub 应该用提问首行兜底
	run := &sessionRun{
		key:       sess.ID,
		sessionID: sess.ID,
		question:  "帮我压一下登录接口\n顺便看下 p95",
		startedAt: time.Now().Add(-90 * time.Second),
		activity:  "执行 shell_run",
		subs:      make(map[int64]chan runEvent),
	}
	run.pushSteer("改成 50 并发")
	service.runMu.Lock()
	service.runs = map[string]*sessionRun{sess.ID: run}
	service.runMu.Unlock()

	// 插一条挂了 10 秒的授权：Hub 要能看出是谁在等、等了多久
	service.approvals = map[string]*approvalWaiter{
		"ap-1": {
			ch:        make(chan mcp.ApprovalDecision, 1),
			prompt:    &ApprovalPrompt{ID: "ap-1", Kind: "tool", Tool: "shell_run", Command: "rm -rf /tmp/x", TimeoutSeconds: 120},
			sessionID: sess.ID,
			createdAt: time.Now().Add(-10 * time.Second),
		},
	}

	snapshot := service.HubSnapshot()
	assert.Equal(t, 1, snapshot.Running)
	require.Len(t, snapshot.Runs, 1)
	assert.Equal(t, "帮我压一下登录接口", snapshot.Runs[0].Title)
	assert.Equal(t, "帮我压一下登录接口", snapshot.Runs[0].Question)
	assert.Equal(t, "执行 shell_run", snapshot.Runs[0].Activity)
	assert.Equal(t, 1, snapshot.Runs[0].PendingSteers)
	assert.GreaterOrEqual(t, snapshot.Runs[0].ElapsedSeconds, 89)

	require.Len(t, snapshot.Approvals, 1)
	assert.Equal(t, sess.ID, snapshot.Approvals[0].SessionID)
	assert.Equal(t, "rm -rf /tmp/x", snapshot.Approvals[0].Command)
	assert.GreaterOrEqual(t, snapshot.Approvals[0].WaitingSeconds, 9)

	// 判掉之后 Hub 上立刻消失，不留一条点不动的卡片
	assert.True(t, service.ResolveApproval("ap-1", true, "", "", ""))
	assert.Empty(t, service.HubSnapshot().Approvals)
}

func TestHandleHub(t *testing.T) {
	service := hubService(t)

	recorder := httptest.NewRecorder()
	service.HandleHub(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/hub", nil))
	require.Equal(t, http.StatusOK, recorder.Code)

	var snapshot HubSnapshot
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &snapshot))
	assert.Equal(t, 0, snapshot.Running)

	recorder = httptest.NewRecorder()
	service.HandleHub(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/hub", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, recorder.Code)
}

func TestHubTodayTokens(t *testing.T) {
	service := hubService(t)
	sess, err := service.sessions.Create("")
	require.NoError(t, err)

	_, err = service.sessions.Append(sess.ID,
		session.Turn{Role: "user", Content: "第一轮"},
		session.Turn{Role: "assistant", Content: "好", Usage: &session.Usage{TotalTokens: 120}},
		session.Turn{Role: "user", Content: "第二轮"},
		session.Turn{Role: "assistant", Content: "好", Usage: &session.Usage{TotalTokens: 80}},
	)
	require.NoError(t, err)

	assert.Equal(t, 200, service.HubSnapshot().TodayTokens)
}
