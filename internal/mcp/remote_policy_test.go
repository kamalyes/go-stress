/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\remote_policy_test.go
 * @Description: 远程 MCP 端点策略测试：协议/凭据、云元数据与链路本地拦截、白名单与接口校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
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

func TestValidateRemoteEndpointPolicy(t *testing.T) {
	t.Setenv("GO_STRESS_MCP_ALLOWED_HOSTS", "")

	valid := []string{
		"https://mcp.example.com/mcp",
		"http://127.0.0.1:8080/mcp",
		"https://[::1]:8443/mcp",
	}
	for _, endpoint := range valid {
		t.Run("valid_"+endpoint, func(t *testing.T) {
			assert.NoError(t, ValidateRemoteEndpoint(endpoint))
		})
	}

	invalid := []struct {
		endpoint string
		want     string
	}{
		{endpoint: "", want: "不能为空"},
		{endpoint: "ftp://example.com/mcp", want: "http/https"},
		{endpoint: "file:///etc/passwd", want: "http/https"},
		{endpoint: "http://user:pass@example.com/mcp", want: "凭据"},
		{endpoint: "https://user@example.com/mcp", want: "凭据"},
		{endpoint: "http://169.254.169.254/latest/meta-data", want: "策略拒绝"},
		{endpoint: "http://metadata.google.internal/computeMetadata/v1", want: "策略拒绝"},
		{endpoint: "http://[fd00:ec2::254]/latest/meta-data", want: "策略拒绝"},
		{endpoint: "http://169.254.10.20/mcp", want: "策略拒绝"},
		{endpoint: "http://[fe80::1]/mcp", want: "策略拒绝"},
		{endpoint: "http://example.com\n/mcp", want: "控制字符"},
	}
	for _, item := range invalid {
		t.Run("invalid_"+strings.ReplaceAll(item.endpoint, "/", "_"), func(t *testing.T) {
			err := ValidateRemoteEndpoint(item.endpoint)
			require.Error(t, err)
			assert.Contains(t, err.Error(), item.want)
		})
	}
}

func TestValidateRemoteEndpointAllowlist(t *testing.T) {
	t.Setenv("GO_STRESS_MCP_ALLOWED_HOSTS", "example.com, internal.corp")

	assert.NoError(t, ValidateRemoteEndpoint("https://example.com/mcp"))
	assert.NoError(t, ValidateRemoteEndpoint("https://mcp.example.com/mcp"))
	assert.NoError(t, ValidateRemoteEndpoint("http://api.internal.corp:8080/mcp"))
	assert.NoError(t, ValidateRemoteEndpoint("https://example.com./mcp"))

	err := ValidateRemoteEndpoint("https://evil.com/mcp")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "白名单")

	// 白名单不能绕过云元数据拦截
	t.Setenv("GO_STRESS_MCP_ALLOWED_HOSTS", "169.254.169.254,metadata.google.internal")
	require.Error(t, ValidateRemoteEndpoint("http://169.254.169.254/latest/meta-data"))
	require.Error(t, ValidateRemoteEndpoint("http://metadata.google.internal/"))
}

func newRemotePolicyTestServer(t *testing.T) (*Server, *remote.Store) {
	t.Helper()
	server := NewServer(logger.NewEmptyLogger(), "test")
	store := remote.NewStore("")
	server.SetRemoteStore(store)
	return server, store
}

func newPolicyFakeRemote(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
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
			result = map[string]any{"tools": []any{}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
}

func TestHandleRemoteMCPRejectsUnsafeEndpoints(t *testing.T) {
	t.Setenv("GO_STRESS_MCP_ALLOWED_HOSTS", "")
	server, store := newRemotePolicyTestServer(t)

	cases := []struct {
		name string
		url  string
		want string
	}{
		{name: "metadata", url: "http://169.254.169.254/latest/meta-data", want: "策略拒绝"},
		{name: "credentials", url: "https://user:pass@example.com/mcp", want: "凭据"},
		{name: "scheme", url: "ftp://example.com/mcp", want: "http/https"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"name": "bad", "url": item.url, "enabled": true})
			require.NoError(t, err)
			recorder := httptest.NewRecorder()
			server.HandleRemoteMCP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/mcp/remote", strings.NewReader(string(body))))
			require.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.Contains(t, recorder.Body.String(), item.want)
		})
	}
	assert.Empty(t, store.List())

	// 白名单外主机拒绝
	t.Setenv("GO_STRESS_MCP_ALLOWED_HOSTS", "allowed.example.com")
	body, err := json.Marshal(map[string]any{"name": "bad", "url": "https://evil.example.net/mcp", "enabled": true})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	server.HandleRemoteMCP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/mcp/remote", strings.NewReader(string(body))))
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "白名单")
}

func TestHandleRemoteMCPSavesAllowedEndpoint(t *testing.T) {
	t.Setenv("GO_STRESS_MCP_ALLOWED_HOSTS", "127.0.0.1")
	target := newPolicyFakeRemote(t)
	defer target.Close()

	server, store := newRemotePolicyTestServer(t)
	body, err := json.Marshal(map[string]any{"name": "demo", "url": target.URL, "enabled": true, "timeout_seconds": 2})
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	server.HandleRemoteMCP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/mcp/remote", strings.NewReader(string(body))))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), `"ok":true`)
	saved, ok := store.Get("demo")
	require.True(t, ok)
	assert.Equal(t, target.URL, saved.URL)
}

func TestHandleRemoteMCPTestRejectsUnsafeEndpoint(t *testing.T) {
	t.Setenv("GO_STRESS_MCP_ALLOWED_HOSTS", "")
	server, store := newRemotePolicyTestServer(t)

	// 直接传危险 URL
	recorder := httptest.NewRecorder()
	server.HandleRemoteMCPTest(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/mcp/remote/test",
		strings.NewReader(`{"url":"http://metadata.google.internal/computeMetadata/v1"}`)))
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Contains(t, recorder.Body.String(), "策略拒绝")

	// 已保存的危险配置在连接前也要拦截
	_, err := store.Upsert(remote.Server{Name: "stored", URL: "http://169.254.169.254/latest", Enabled: true})
	require.NoError(t, err)
	storedRecorder := httptest.NewRecorder()
	server.HandleRemoteMCPTest(storedRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/mcp/remote/test",
		strings.NewReader(`{"name":"stored"}`)))
	require.Equal(t, http.StatusBadRequest, storedRecorder.Code)
	assert.Contains(t, storedRecorder.Body.String(), "策略拒绝")

	// 合法端点仍可测试连接
	target := newPolicyFakeRemote(t)
	defer target.Close()
	okRecorder := httptest.NewRecorder()
	server.HandleRemoteMCPTest(okRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/mcp/remote/test",
		strings.NewReader(`{"url":"`+target.URL+`","timeout_seconds":2}`)))
	require.Equal(t, http.StatusOK, okRecorder.Code, okRecorder.Body.String())
	assert.Contains(t, okRecorder.Body.String(), `"ok":true`)
}
