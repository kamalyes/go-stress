/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\scripting\lua\tick_test.go
 * @Description: Lua 后台保活脚本测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package lua

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTickRunsWithoutRequest 保活脚本不挂任何请求：req/resp 均为 nil，phase 为 tick
func TestTickRunsWithoutRequest(t *testing.T) {
	program := mustCompile(t, `
if req ~= nil or resp ~= nil then
  error("保活脚本不该看到请求对象")
end
vars.phase = phase
vars.token = "t-" .. timestamp()
`)

	session := newTestSession(t, map[string]string{"base_url": "http://example.com"})
	ticker, ok := session.(scripting.Ticker)
	require.True(t, ok, "Lua 引擎必须支持后台保活")

	vars := map[string]string{"base_url": "http://example.com"}
	require.NoError(t, ticker.Tick(context.Background(), program, time.Second, vars))
	assert.Equal(t, "tick", vars["phase"])
	assert.NotEmpty(t, vars["token"])
}

// TestTickCallsHTTP 保活脚本能自己发请求换新会话，并把结果写回变量表
func TestTickCallsHTTP(t *testing.T) {
	var calls int
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		assert.Equal(t, "s3cr3t", r.Header.Get("X-Secret"))
		_, _ = w.Write([]byte(`{"access_token":"fresh-token","expires_in":60}`))
	}))
	defer server.Close()

	program := mustCompile(t, `
local status, body, err = http("POST", vars.login_url, {["X-Secret"] = vars.secret}, "{}")
if err ~= nil then
  error(err)
end
if status ~= 200 then
  error("登录失败: " .. tostring(status))
end
vars.token = jsonPath(body, "$.access_token")
vars.expires_in = jsonPath(body, "$.expires_in")
`)

	session := newTestSession(t, nil)
	ticker := session.(scripting.Ticker)

	vars := map[string]string{
		"login_url": server.URL,
		"secret":    "s3cr3t",
	}
	require.NoError(t, ticker.Tick(context.Background(), program, 2*time.Second, vars))
	assert.Equal(t, "fresh-token", vars["token"])
	assert.Equal(t, "60", vars["expires_in"])
	assert.Equal(t, 1, calls)
}

// TestTickSerializesWithRequestHook 保活脚本与请求钩子共用一份 LState，必须互斥执行
func TestTickSerializesWithRequestHook(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(30 * time.Millisecond)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	tickProgram := mustCompile(t, `
http("GET", vars.probe_url, nil, "")
vars.ticks = tostring((tonumber(vars.ticks) or 0) + 1)
`)
	requestProgram := mustCompile(t, `vars.hits = tostring((tonumber(vars.hits) or 0) + 1)`)

	session := newTestSession(t, nil)
	ticker := session.(scripting.Ticker)
	tickVars := map[string]string{"probe_url": server.URL}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 5; i++ {
			assert.NoError(t, ticker.Tick(context.Background(), tickProgram, time.Second, tickVars))
		}
	}()
	go func() {
		defer wg.Done()
		vars := map[string]string{}
		for i := 0; i < 20; i++ {
			assert.NoError(t, session.Run(context.Background(), requestProgram, time.Second,
				vars, &scripting.Request{Method: "GET", URL: "http://example.com"}, nil))
		}
	}()
	wg.Wait()

	assert.Equal(t, "5", tickVars["ticks"])
}
