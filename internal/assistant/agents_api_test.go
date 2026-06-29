/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\assistant\agents_api_test.go
 * @Description: 子 agent 接口测试：角色清单、过程事件映射与并发判定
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

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant/agent"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newAgentsService 造一个只带工具与角色的服务（不需要模型）
func newAgentsService() *Service {
	return New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), nil)
}

func TestHandleAgentsListsRoles(t *testing.T) {
	service := newAgentsService()
	recorder := httptest.NewRecorder()
	service.HandleAgents(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/agents", nil))

	require.Equal(t, http.StatusOK, recorder.Code)
	var body struct {
		Agents []map[string]any `json:"agents"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	require.Len(t, body.Agents, 4)
	assert.Equal(t, "explore", body.Agents[0]["name"])
	assert.NotEmpty(t, body.Agents[0]["title"])
	assert.NotEmpty(t, body.Agents[0]["description"])
}

func TestHandleAgentsRejectsPut(t *testing.T) {
	recorder := httptest.NewRecorder()
	newAgentsService().HandleAgents(recorder, httptest.NewRequest(http.MethodPut, "/api/v1/assistant/agents", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, recorder.Code)
}

func TestHandleAgentsUpsertCopyAndDelete(t *testing.T) {
	service := newAgentsService()

	body := strings.NewReader(`{"name":"custom-role","title":"自定义","system_prompt":"你是自定义角色","tools":["workspace_read"],"max_steps":6,"token_budget":2000}`)
	recorder := httptest.NewRecorder()
	service.HandleAgents(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/agents", body))
	require.Equal(t, http.StatusOK, recorder.Code)

	copyBody := strings.NewReader(`{"name":"copied-role","copy_from":"explore"}`)
	copyRecorder := httptest.NewRecorder()
	service.HandleAgents(copyRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/agents", copyBody))
	require.Equal(t, http.StatusOK, copyRecorder.Code)

	listRecorder := httptest.NewRecorder()
	service.HandleAgents(listRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/agents", nil))
	require.Equal(t, http.StatusOK, listRecorder.Code)
	var listed struct {
		Agents []map[string]any `json:"agents"`
	}
	require.NoError(t, json.Unmarshal(listRecorder.Body.Bytes(), &listed))
	require.Len(t, listed.Agents, 6)

	// 内置角色不可删
	builtinRecorder := httptest.NewRecorder()
	service.HandleAgents(builtinRecorder, httptest.NewRequest(http.MethodDelete, "/api/v1/assistant/agents?name=explore", nil))
	assert.Equal(t, http.StatusBadRequest, builtinRecorder.Code)

	deleteRecorder := httptest.NewRecorder()
	service.HandleAgents(deleteRecorder, httptest.NewRequest(http.MethodDelete, "/api/v1/assistant/agents?name=custom-role", nil))
	require.Equal(t, http.StatusOK, deleteRecorder.Code)
	_, ok := service.agents.Get("custom-role")
	assert.False(t, ok)
}

func TestEffectiveRoleAppendsSkillPrompt(t *testing.T) {
	service := newAgentsService()
	role := service.effectiveRole(agent.Role{Name: "r", SystemPrompt: "基础", Skills: []string{"report", "not-exist"}})
	assert.Contains(t, role.SystemPrompt, "基础")
	assert.Contains(t, role.SystemPrompt, "当前技能")
}

func TestAgentTracerMapsEvents(t *testing.T) {
	var events []Event
	emit := func(event Event) { events = append(events, event) }
	trace := agentTracer(emit, "call-1", "explore")
	require.NotNil(t, trace)

	trace(agent.TraceEvent{Seq: 1, Kind: "start", Detail: "看看 a.go"})
	trace(agent.TraceEvent{Seq: 2, Kind: "tool", Status: "start", Step: 1, Tool: "workspace_read", Detail: `{"path":"a.go"}`})
	trace(agent.TraceEvent{Seq: 3, Kind: "tool", Status: "end", Step: 1, Tool: "workspace_read", OK: true, ElapsedMS: 12})
	trace(agent.TraceEvent{Kind: "end", OK: true, Detail: "读完了", Steps: 2, ToolCalls: 1, ElapsedMS: 99})

	require.Len(t, events, 4)
	assert.Equal(t, "agent_start", events[0].Type)
	assert.Equal(t, "call-1", events[0].AgentID)
	assert.Equal(t, "explore", events[0].Role)

	assert.Equal(t, "agent_step", events[1].Type)
	assert.Equal(t, "tool", events[1].Kind)
	assert.Equal(t, "start", events[1].Status)
	assert.Nil(t, events[1].OK, "开始事件不该带结论")
	assert.Equal(t, "workspace_read", events[1].Name)

	assert.Equal(t, "agent_step", events[2].Type)
	require.NotNil(t, events[2].OK)
	assert.True(t, *events[2].OK)
	assert.Equal(t, int64(12), events[2].ElapsedMS)

	assert.Equal(t, "agent_end", events[3].Type)
	assert.Equal(t, "读完了", events[3].Answer)
	assert.Equal(t, 2, events[3].Steps)
	assert.Equal(t, 1, events[3].ToolCalls)
	require.NotNil(t, events[3].OK)
	assert.True(t, *events[3].OK)
}

func TestAgentTracerDisabledWithoutEmit(t *testing.T) {
	assert.Nil(t, agentTracer(nil, "call-1", "explore"))
}

func TestParallelTasksOnlyForMultipleTasks(t *testing.T) {
	assert.False(t, parallelTasks(nil))
	assert.False(t, parallelTasks([]pendingCall{{name: taskToolName}}))
	assert.False(t, parallelTasks([]pendingCall{{name: taskToolName}, {name: "shell_run"}}))
	assert.True(t, parallelTasks([]pendingCall{{name: taskToolName}, {name: taskToolName}}))
}
