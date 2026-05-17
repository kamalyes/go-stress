/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\scripting\golang\tick_test.go
 * @Description: Go 后台保活脚本测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package golang

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTickCallsHTTP Go 脚本的 func Tick 能用 c.HTTP 主动换新会话
func TestTickCallsHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "s3cr3t", r.Header.Get("X-Secret"))
		_, _ = w.Write([]byte(`{"access_token":"fresh-token"}`))
	}))
	defer server.Close()

	program := mustCompile(t, `
package script

import (
	"fmt"

	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Tick(c *rt.GoContext) error {
	status, body, err := c.HTTP("POST", c.Get("login_url"),
		map[string]string{"X-Secret": c.Get("secret")}, "{}")
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("登录失败: %d", status)
	}
	token, err := rt.JSONPath(body, "$.access_token")
	if err != nil {
		return err
	}
	c.Set("token", token.(string))
	return nil
}
`)

	session := newTestSession(t)
	ticker, ok := session.(scripting.Ticker)
	require.True(t, ok, "Go 引擎必须支持后台保活")

	vars := map[string]string{"login_url": server.URL, "secret": "s3cr3t"}
	require.NoError(t, ticker.Tick(context.Background(), program, 2*time.Second, vars))
	assert.Equal(t, "fresh-token", vars["token"])
}

// TestTickNotDeclared Go 脚本没写 func Tick 时要返回明确信号，让调用方停掉任务
func TestTickNotDeclared(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	c.Set("a", "1")
	return nil
}
`)

	session := newTestSession(t)
	ticker := session.(scripting.Ticker)

	err := ticker.Tick(context.Background(), program, time.Second, map[string]string{})
	require.Error(t, err)
	assert.True(t, errors.Is(err, scripting.ErrTickNotDeclared))
	assert.Contains(t, err.Error(), "Tick")
}

// TestTickSerializesWithRequestHook 保活与请求钩子共用一台解释器，必须互斥执行
func TestTickSerializesWithRequestHook(t *testing.T) {
	program := mustCompile(t, `
package script

import (
	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Tick(c *rt.GoContext) error {
	c.Set("tick_phase", string(c.Phase))
	return nil
}

func Request(c *rt.GoContext) error {
	c.SetHeader("X-Phase", string(c.Phase))
	return nil
}
`)

	session := newTestSession(t)
	ticker := session.(scripting.Ticker)

	done := make(chan struct{})
	go func() {
		defer close(done)
		// 同一份编译产物在两个阶段交替执行：解释器被串行化后不会互相踩状态
		for i := 0; i < 10; i++ {
			assert.NoError(t, ticker.Tick(context.Background(), program, time.Second, map[string]string{}))
			req := &scripting.Request{Method: "GET", URL: "http://example.com"}
			assert.NoError(t, session.Run(context.Background(), program, time.Second, map[string]string{}, req, nil))
			assert.Equal(t, "request", req.Headers["X-Phase"])
		}
	}()
	<-done
}
