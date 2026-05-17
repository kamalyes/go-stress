/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 21:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 21:20:00
 * @FilePath: \go-stress\assistant\approval_test.go
 * @Description: 人工授权测试：卡片下发、HTTP 裁决回传、超时与未知 ID 处理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// approvalService 构造一个只用于授权测试的服务
func approvalService(t *testing.T) *Service {
	t.Helper()
	return New(Settings{Model: "test-model"}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
}

func TestHandleApprovalUnknownID(t *testing.T) {
	service := approvalService(t)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/assistant/approvals/ap-404", strings.NewReader(`{"decision":"allow"}`))

	service.HandleApproval(recorder, request)
	assert.Equal(t, http.StatusNotFound, recorder.Code)
}

func TestHandleApprovalRejectsLongBody(t *testing.T) {
	service := approvalService(t)
	recorder := httptest.NewRecorder()
	body := `{"decision":"allow","padding":"` + strings.Repeat("x", maxApprovalBody) + `"}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/assistant/approvals/ap-1", strings.NewReader(body))

	service.HandleApproval(recorder, request)
	// 超长体被截断成非法 JSON，按 400 处理即可（关键是别 panic、别死等）
	assert.NotEqual(t, http.StatusOK, recorder.Code)
}

func TestApproveToolResolvesFromHTTP(t *testing.T) {
	service := approvalService(t)
	events := make(chan Event, 8)
	decisions := make(chan mcp.ApprovalDecision, 1)

	go func() {
		ctx := withEmit(context.Background(), func(event Event) { events <- event })
		decisions <- service.approveTool(ctx, mcp.ApprovalRequest{
			Kind: mcp.ApprovalKindBrowserHost,
			Host: "example.com",
			Tool: "browser_open",
		})
	}()

	prompt := waitApprovalPrompt(t, events)
	require.NotNil(t, prompt)
	assert.Equal(t, "example.com", prompt.Host)
	assert.Equal(t, int(approvalTimeout/time.Second), prompt.TimeoutSeconds)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/assistant/approvals/"+prompt.ID,
		strings.NewReader(`{"decision":"allow","scope":"always"}`))
	service.HandleApproval(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code)

	select {
	case decision := <-decisions:
		assert.True(t, decision.Allowed)
		assert.Equal(t, mcp.ApprovalScopeAlways, decision.Scope)
	case <-time.After(3 * time.Second):
		t.Fatal("授权结果没有回传给工具")
	}

	// 前端还应收到一条 approval_result，用于把卡片置为已处理
	deadline := time.After(3 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Type == "approval_result" {
				require.NotNil(t, event.OK)
				assert.True(t, *event.OK)
				return
			}
		case <-deadline:
			t.Fatal("没有收到授权结果事件")
		}
	}
}

func TestApproveToolDenied(t *testing.T) {
	service := approvalService(t)
	events := make(chan Event, 8)
	decisions := make(chan mcp.ApprovalDecision, 1)

	go func() {
		ctx := withEmit(context.Background(), func(event Event) { events <- event })
		decisions <- service.approveTool(ctx, mcp.ApprovalRequest{
			Kind: mcp.ApprovalKindBrowserHost,
			Host: "evil.com",
			Tool: "browser_open",
		})
	}()

	prompt := waitApprovalPrompt(t, events)
	require.NotNil(t, prompt)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/assistant/approvals/"+prompt.ID,
		strings.NewReader(`{"decision":"deny"}`))
	service.HandleApproval(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code)

	select {
	case decision := <-decisions:
		assert.False(t, decision.Allowed)
		assert.Empty(t, decision.Scope)
	case <-time.After(3 * time.Second):
		t.Fatal("拒绝结果没有回传给工具")
	}
}

func TestApproveToolWithoutEmitDenies(t *testing.T) {
	service := approvalService(t)
	decision := service.approveTool(context.Background(), mcp.ApprovalRequest{
		Kind: mcp.ApprovalKindBrowserHost,
		Host: "example.com",
	})
	assert.False(t, decision.Allowed, "没有前端可交互时必须直接拒绝，不能挂住")
}

// waitApprovalPrompt 等第一条 approval 事件
func waitApprovalPrompt(t *testing.T, events <-chan Event) *ApprovalPrompt {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Type == "approval" {
				return event.Approval
			}
		case <-deadline:
			t.Fatal("没有收到授权卡片事件")
			return nil
		}
	}
}

// TestApproveToolToolKindWithoutEmitAllows 终端 / 无前端场景：高风险工具直接放行
func TestApproveToolToolKindWithoutEmitAllows(t *testing.T) {
	service := approvalService(t)
	decision := service.approveTool(context.Background(), mcp.ApprovalRequest{
		Kind: mcp.ApprovalKindTool,
		Tool: "shell_run",
	})
	assert.True(t, decision.Allowed, "终端里没有授权入口，不能把 shell/文件工具全部拦死")
	assert.Equal(t, mcp.ApprovalScopeSession, decision.Scope)
}

// TestApproveToolManualToolCard 手动审批：工具卡片内容与裁决回传
func TestApproveToolManualToolCard(t *testing.T) {
	service := approvalService(t)
	events := make(chan Event, 8)
	decisions := make(chan mcp.ApprovalDecision, 1)

	go func() {
		ctx := withEmit(context.Background(), func(event Event) { events <- event })
		decisions <- service.approveTool(ctx, mcp.ApprovalRequest{
			Kind:   mcp.ApprovalKindTool,
			Tool:   "shell_run",
			Reason: "高风险操作，需要你确认后才会执行",
		})
	}()

	prompt := waitApprovalPrompt(t, events)
	require.NotNil(t, prompt)
	assert.Equal(t, mcp.ApprovalKindTool, prompt.Kind)
	assert.Equal(t, "shell_run", prompt.Tool)
	assert.NotEmpty(t, prompt.Reason)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/assistant/approvals/"+prompt.ID,
		strings.NewReader(`{"decision":"allow","scope":"session"}`))
	service.HandleApproval(recorder, request)
	require.Equal(t, http.StatusOK, recorder.Code)

	select {
	case decision := <-decisions:
		assert.True(t, decision.Allowed)
		assert.Equal(t, mcp.ApprovalScopeSession, decision.Scope)
	case <-time.After(3 * time.Second):
		t.Fatal("工具授权结果没有回传")
	}
}

// TestApproveToolModes 自动 / 完全访问直接放行且不弹卡片
func TestApproveToolModes(t *testing.T) {
	for _, mode := range []string{ApprovalModeAuto, ApprovalModeFull} {
		service := New(Settings{Model: "test-model", ApprovalMode: mode},
			mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
		events := make(chan Event, 1)
		decision := service.approveTool(
			withEmit(context.Background(), func(event Event) { events <- event }),
			mcp.ApprovalRequest{Kind: mcp.ApprovalKindTool, Tool: "stress_run"},
		)
		assert.True(t, decision.Allowed, "%s 模式应自动放行", mode)
		assert.Empty(t, events, "%s 模式不应弹授权卡片", mode)
	}
}

// TestApproveToolCustomModeDenies 自定义模式：只认配置白名单，敏感工具直接拒绝
func TestApproveToolCustomModeDenies(t *testing.T) {
	service := New(Settings{Model: "test-model", ApprovalMode: ApprovalModeCustom},
		mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	decision := service.approveTool(
		withEmit(context.Background(), func(Event) {}),
		mcp.ApprovalRequest{Kind: mcp.ApprovalKindTool, Tool: "workspace_write"},
	)
	assert.False(t, decision.Allowed)
}
