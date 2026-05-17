/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\scripting\http_test.go
 * @Description: 脚本发起 HTTP 调用的测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package scripting

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestScriptHTTPReadsBodyAndHeaders 脚本侧的 HTTP 调用能带上方法/头/体，并拿回状态码与响应体
func TestScriptHTTPReadsBodyAndHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "v1", r.Header.Get("X-Api-Key"))
		body := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(body)
		assert.Equal(t, `{"user":"u"}`, string(body))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"token":"t-1"}`))
	}))
	defer server.Close()

	status, body, err := ScriptHTTP(context.Background(), "post", server.URL,
		map[string]string{"X-Api-Key": "v1"}, `{"user":"u"}`)
	require.NoError(t, err)
	assert.Equal(t, http.StatusCreated, status, "非 2xx 也算拿到了响应，交给脚本判断")
	assert.JSONEq(t, `{"token":"t-1"}`, body)
}

// TestScriptHTTPErrorStatusIsNotError 4xx 不算调用失败：脚本要按状态码自己兜底
func TestScriptHTTPErrorStatusIsNotError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	status, _, err := ScriptHTTP(context.Background(), "", server.URL, nil, "")
	require.NoError(t, err)
	assert.Equal(t, http.StatusUnauthorized, status)
}

// TestScriptHTTPRejectsUnsupportedInput 只放行 http/https，且 url 必填
func TestScriptHTTPRejectsUnsupportedInput(t *testing.T) {
	_, _, err := ScriptHTTP(context.Background(), "GET", "", nil, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "url")

	_, _, err = ScriptHTTP(context.Background(), "GET", "file:///etc/passwd", nil, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "http/https")
}

// TestScriptHTTPHonorsContext 保活脚本的超时必须能打断在途请求
func TestScriptHTTPHonorsContext(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	_, _, err := ScriptHTTP(ctx, "GET", server.URL, nil, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "请求失败")
}
