/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\resources_remote_test.go
 * @Description: MCP resources / prompts 与远程工具同步测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/mcp/remote"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rpcCallMethod(t *testing.T, server *Server, method string, params any) map[string]any {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(body))))
	require.Equal(t, http.StatusOK, recorder.Code)
	var resp struct {
		Result map[string]any `json:"result"`
		Error  map[string]any `json:"error"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &resp))
	require.Nil(t, resp.Error)
	return resp.Result
}

func TestMCPResourcesAndPrompts(t *testing.T) {
	server := NewServer(logger.NewEmptyLogger(), "test")

	initResult := rpcCallMethod(t, server, "initialize", map[string]any{"protocolVersion": "2025-03-26"})
	caps, _ := initResult["capabilities"].(map[string]any)
	assert.Contains(t, caps, "resources")
	assert.Contains(t, caps, "prompts")

	list := rpcCallMethod(t, server, "resources/list", map[string]any{})
	resources, _ := list["resources"].([]any)
	require.NotEmpty(t, resources)
	first, _ := resources[0].(map[string]any)
	uri, _ := first["uri"].(string)
	require.True(t, strings.HasPrefix(uri, "go-stress://resources/"))

	read := rpcCallMethod(t, server, "resources/read", map[string]any{"uri": uri})
	contents, _ := read["contents"].([]any)
	require.Len(t, contents, 1)
	item := contents[0].(map[string]any)
	assert.NotEmpty(t, item["text"])
	assert.NotEmpty(t, item["mimeType"])

	prompts := rpcCallMethod(t, server, "prompts/list", map[string]any{})
	promptList, _ := prompts["prompts"].([]any)
	require.GreaterOrEqual(t, len(promptList), 3)

	got := rpcCallMethod(t, server, "prompts/get", map[string]any{
		"name":      "stress-case-design",
		"arguments": map[string]string{"target": "GET /api/orders", "goal": "p95<200ms"},
	})
	messages, _ := got["messages"].([]any)
	require.Len(t, messages, 1)
	text := messages[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	assert.Contains(t, text, "GET /api/orders")
	assert.Contains(t, text, "p95<200ms")
}

func TestReloadRemoteToolsRegistersAndCalls(t *testing.T) {
	remoteServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26"}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{
				"name": "lookup", "description": "查询", "annotations": map[string]any{"readOnlyHint": true},
			}}}
		case "tools/call":
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": "remote-ok"}}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer remoteServer.Close()

	server := NewServer(logger.NewEmptyLogger(), "test")
	store := remote.NewStore("")
	server.SetRemoteStore(store)
	_, err := store.Upsert(remote.Server{Name: "demo", URL: remoteServer.URL, Enabled: true, TimeoutSeconds: 5})
	require.NoError(t, err)

	server.ReloadRemoteTools(context.Background())
	names := server.reg.Names()
	assert.Contains(t, names, "remote__demo__lookup")

	specs := server.Specs()
	found := false
	for _, spec := range specs {
		if spec.Name == "remote__demo__lookup" {
			found = true
			assert.Contains(t, spec.Description, "远程只读")
		}
	}
	assert.True(t, found)

	// 远程工具默认走人工审批：没有授权回调时直接放行，这里验证调用链路
	out, failed, err := server.CallTool(context.Background(), "remote__demo__lookup", json.RawMessage(`{"q":1}`))
	require.NoError(t, err)
	assert.False(t, failed)
	assert.Equal(t, "remote-ok", out)

	// 禁用后重新同步：远程工具被摘除，本地工具仍在
	require.NoError(t, store.SetEnabled("demo", false))
	server.ReloadRemoteTools(context.Background())
	names = server.reg.Names()
	assert.NotContains(t, names, "remote__demo__lookup")
	assert.Contains(t, names, "stress_validate_config")
}

func TestRemoteToolsUnavailableKeepsLocalTools(t *testing.T) {
	server := NewServer(logger.NewEmptyLogger(), "test")
	store := remote.NewStore("")
	server.SetRemoteStore(store)
	_, err := store.Upsert(remote.Server{Name: "down", URL: "http://127.0.0.1:1/mcp", Enabled: true, TimeoutSeconds: 1})
	require.NoError(t, err)

	server.ReloadRemoteTools(context.Background())
	assert.Contains(t, server.reg.Names(), "stress_validate_config")
	got, ok := store.Get("down")
	require.True(t, ok)
	assert.NotEmpty(t, got.LastError)
	assert.Empty(t, got.Tools)
}
