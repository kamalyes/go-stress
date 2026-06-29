/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\remote\remote_test.go
 * @Description: 远程 MCP 客户端测试：配置校验与密钥保护、工具发现、调用与超时
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeRemoteMCP 模拟远程 MCP Server：initialize / tools/list / tools/call
func fakeRemoteMCP(t *testing.T, expectedToken string, slow bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if expectedToken != "" && r.Header.Get("Authorization") != "Bearer "+expectedToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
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
				"name":        "lookup",
				"description": "查询远程数据",
				"inputSchema": map[string]any{"type": "object"},
				"annotations": map[string]any{"readOnlyHint": true},
			}}}
		case "tools/call":
			if slow {
				time.Sleep(200 * time.Millisecond)
			}
			if req.Params.Name == "boom" {
				result = map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": "远程执行失败"}}}
			} else {
				result = map[string]any{"content": []map[string]any{{"type": "text", "text": "hello " + req.Params.Name}}}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
}

func TestStoreUpsertValidationAndTokenMasking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "remote.json")
	store := NewStore(path)

	_, err := store.Upsert(Server{Name: "Bad Name", URL: "http://x"})
	require.ErrorContains(t, err, "服务名")
	_, err = store.Upsert(Server{Name: "ok", URL: "ftp://x"})
	require.ErrorContains(t, err, "URL")
	_, err = store.Upsert(Server{Name: "ok", URL: "http://127.0.0.1:1", Transport: "grpc"})
	require.ErrorContains(t, err, "传输方式")
	_, err = store.Upsert(Server{Name: "ok", URL: "http://127.0.0.1:1", TimeoutSeconds: 999})
	require.ErrorContains(t, err, "超时")

	saved, err := store.Upsert(Server{Name: "demo", URL: "https://mcp.example.com/mcp", Token: "secret", Enabled: true})
	require.NoError(t, err)
	assert.Equal(t, 15, saved.TimeoutSeconds)
	view := saved.View()
	assert.True(t, view.HasToken)
	raw, _ := json.Marshal(view)
	assert.NotContains(t, string(raw), "secret")

	// 未传 token 时保留旧密钥
	updated, err := store.Upsert(Server{Name: "demo", URL: "https://mcp.example.com/mcp", Enabled: false})
	require.NoError(t, err)
	assert.Equal(t, "secret", updated.Token)
	assert.False(t, updated.Enabled)

	// 落盘可重载
	reloaded := NewStore(path)
	got, ok := reloaded.Get("demo")
	require.True(t, ok)
	assert.Equal(t, "secret", got.Token)

	require.NoError(t, store.Delete("demo"))
	require.ErrorContains(t, store.Delete("demo"), "不存在")
}

func TestDiscoverAndCall(t *testing.T) {
	server := fakeRemoteMCP(t, "tok", false)
	defer server.Close()

	tools, err := Discover(context.Background(), Server{Name: "demo", URL: server.URL, Token: "tok", TimeoutSeconds: 5})
	require.NoError(t, err)
	require.Len(t, tools, 1)
	assert.Equal(t, "lookup", tools[0].Name)
	assert.True(t, tools[0].ReadOnly)

	text, isErr, err := Call(context.Background(), Server{Name: "demo", URL: server.URL, Token: "tok", TimeoutSeconds: 5}, "lookup", json.RawMessage(`{"q":1}`))
	require.NoError(t, err)
	assert.False(t, isErr)
	assert.Equal(t, "hello lookup", text)

	text, isErr, err = Call(context.Background(), Server{Name: "demo", URL: server.URL, Token: "tok", TimeoutSeconds: 5}, "boom", json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.True(t, isErr)
	assert.Equal(t, "远程执行失败", text)

	// 错误密钥
	_, err = Discover(context.Background(), Server{Name: "demo", URL: server.URL, Token: "wrong", TimeoutSeconds: 5})
	require.ErrorContains(t, err, "401")
}

func TestCallTimeout(t *testing.T) {
	server := fakeRemoteMCP(t, "", true)
	defer server.Close()

	_, _, err := Call(context.Background(), Server{Name: "demo", URL: server.URL, TimeoutSeconds: 1}, "lookup", json.RawMessage(`{}`))
	require.NoError(t, err)
	// 直接构造极短超时的上下文验证超时错误
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, _, err = Call(ctx, Server{Name: "demo", URL: server.URL, TimeoutSeconds: 5}, "lookup", json.RawMessage(`{}`))
	require.Error(t, err)
}
