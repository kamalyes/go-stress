/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\app\server\observability_api_test.go
 * @Description: 可观测运行时指标接口测试：JSON 快照内容、路由注册与非法方法
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/infra/metrics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHandleObservabilityRuntimeReturnsSnapshot 校验快照字段与注册表写入一一对应
func TestHandleObservabilityRuntimeReturnsSnapshot(t *testing.T) {
	registry := metrics.DefaultRegistry()
	registry.Reset()
	t.Cleanup(registry.Reset)
	registry.SetMCPHealth(true, true, 12, "")
	registry.RecordMCPCall("stress_run", 120*time.Millisecond, nil)
	registry.RecordModelCall("api.example.com", "gpt-x", "main", 2*time.Second, nil, 100, 50)
	registry.RecordToolCall("stress_run", 80*time.Millisecond, nil)
	registry.RecordApproval("allow")
	registry.RecordKnowledge("search", 30*time.Millisecond, nil, 2)
	registry.RecordHTTPRequest("GET", "/api/v1/plans", 200, 40*time.Millisecond)

	hs := &consoleServer{}
	recorder := httptest.NewRecorder()
	hs.handleObservabilityRuntime(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/observability/runtime", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "application/json", recorder.Header().Get("Content-Type"))

	var body metrics.RuntimeStats
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.True(t, body.MCP.Enabled)
	assert.True(t, body.MCP.Healthy)
	assert.Equal(t, 12, body.MCP.Tools)
	require.Len(t, body.MCPTools, 1)
	assert.Equal(t, "stress_run", body.MCPTools[0].Tool)
	assert.EqualValues(t, 1, body.MCPTools[0].Calls)
	// 120ms 落在 0.25 秒桶：分位数由后端算好，前端只展示
	assert.Greater(t, body.MCPTools[0].Latency.P95, 0.0)
	assert.LessOrEqual(t, body.MCPTools[0].Latency.P95, 0.25)
	require.Len(t, body.Models, 1)
	assert.Equal(t, "gpt-x", body.Models[0].Model)
	assert.EqualValues(t, 150, body.Models[0].PromptTokens+body.Models[0].CompletionTokens)
	require.Len(t, body.Tools, 1)
	assert.Equal(t, "stress_run", body.Tools[0].Tool)
	require.Len(t, body.Approvals, 1)
	assert.Equal(t, "allow", body.Approvals[0].Decision)
	require.Len(t, body.Knowledge, 1)
	assert.EqualValues(t, 2, body.Knowledge[0].Hits)
	require.Len(t, body.HTTP, 1)
	assert.Equal(t, "/api/v1/plans", body.HTTP[0].Route)
	assert.Equal(t, "200", body.HTTP[0].Status)
}

// TestObservabilityRuntimeRouteRegistered 校验页面 mux 上确实挂了这个只读端点
func TestObservabilityRuntimeRouteRegistered(t *testing.T) {
	hs := &consoleServer{}
	mux := http.NewServeMux()
	hs.registerPageRoutes(mux)

	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/observability/runtime", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "application/json", recorder.Header().Get("Content-Type"))
}

// TestHandleObservabilityRuntimeRejectsPost 非 GET 返回 405 并声明 Allow
func TestHandleObservabilityRuntimeRejectsPost(t *testing.T) {
	hs := &consoleServer{}
	recorder := httptest.NewRecorder()
	hs.handleObservabilityRuntime(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/observability/runtime", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, recorder.Code)
	assert.Equal(t, http.MethodGet, recorder.Header().Get("Allow"))
}

// TestHandleObservabilityRuntimeWindowParam 校验窗口参数生效与非法值被拒绝
func TestHandleObservabilityRuntimeWindowParam(t *testing.T) {
	hs := &consoleServer{}
	recorder := httptest.NewRecorder()
	hs.handleObservabilityRuntime(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/observability/runtime?window=5m", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	var body metrics.RuntimeStats
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.Equal(t, 300, body.TrendWindowSeconds)
	assert.Equal(t, int(metrics.TrendInterval/time.Second), body.TrendIntervalSeconds)

	for _, raw := range []string{"abc", "0s", "-5m", "2h"} {
		badRecorder := httptest.NewRecorder()
		hs.handleObservabilityRuntime(badRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/observability/runtime?window="+raw, nil))
		assert.Equal(t, http.StatusBadRequest, badRecorder.Code, raw)
	}
}
