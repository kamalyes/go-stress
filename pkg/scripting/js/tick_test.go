/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\scripting\js\tick_test.go
 * @Description: JS 后台保活脚本测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package js

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTickRunsWithoutRequest 保活脚本不挂任何请求：req/resp 均为 null，phase 为 tick
func TestTickRunsWithoutRequest(t *testing.T) {
	program := mustCompile(t, `
if (req !== null || resp !== null) {
  throw new Error("保活脚本不该看到请求对象")
}
vars.phase = phase;
vars.token = "t-" + timestamp();
`)

	session := newTestSession(t, nil)
	ticker, ok := session.(scripting.Ticker)
	require.True(t, ok, "JS 引擎必须支持后台保活")

	vars := map[string]string{}
	require.NoError(t, ticker.Tick(context.Background(), program, time.Second, vars))
	assert.Equal(t, "tick", vars["phase"])
	assert.NotEmpty(t, vars["token"])
}

// TestTickCallsHTTP JS 里的 http() 返回 {status, body, error}
func TestTickCallsHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "s3cr3t", r.Header.Get("X-Secret"))
		_, _ = w.Write([]byte(`{"access_token":"fresh-token"}`))
	}))
	defer server.Close()

	program := mustCompile(t, `
const res = http("POST", vars.login_url, {"X-Secret": vars.secret}, "{}");
if (res.error !== "") {
  throw new Error(res.error);
}
if (res.status !== 200) {
  throw new Error("登录失败: " + res.status);
}
vars.token = jsonPath(res.body, "$.access_token");
`)

	session := newTestSession(t, nil)
	ticker := session.(scripting.Ticker)

	vars := map[string]string{"login_url": server.URL, "secret": "s3cr3t"}
	require.NoError(t, ticker.Tick(context.Background(), program, 2*time.Second, vars))
	assert.Equal(t, "fresh-token", vars["token"])
}

// TestTickTimeout 保活脚本超时后按失败返回，且不把运行态弄脏
func TestTickTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)

	program := mustCompile(t, `http("GET", vars.probe_url, null, "")`)

	session := newTestSession(t, nil)
	ticker := session.(scripting.Ticker)

	vars := map[string]string{"probe_url": server.URL}
	err := ticker.Tick(context.Background(), program, 50*time.Millisecond, vars)
	require.Error(t, err)

	// 超时后中断标记已清掉，下一次调用能正常执行
	ok := mustCompile(t, `vars.ok = "1"`)
	require.NoError(t, ticker.Tick(context.Background(), ok, time.Second, vars))
	assert.Equal(t, "1", vars["ok"])
}
