/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\scripting\execscript\tick_test.go
 * @Description: exec 插件引擎的后台保活测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package execscript

import (
	"context"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 编译期确认插件运行态支持后台保活
var _ scripting.Ticker = (*Session)(nil)

// TestTickPhaseTick 协议里的 tick 阶段：req/resp 为 null，phase 全局可见
func TestTickPhaseTick(t *testing.T) {
	session := newTestSession(t, map[string]string{"base_url": "http://example.com"})

	program := mustCompile(t, `
assert phase == "tick", "phase 应为 tick，实际为 %r" % (phase,)
assert req is None, "保活脚本不该看到请求对象"
assert resp is None
vars["token"] = "t-" + str(timestamp())
vars["base"] = vars["base_url"]
`)

	vars := map[string]string{}
	require.NoError(t, session.Tick(context.Background(), program, 5*time.Second, vars))
	assert.NotEmpty(t, vars["token"])
	assert.Equal(t, "http://example.com", vars["base"])
}

// TestTickFailureKeepsProcessAlive 保活脚本抛异常只算这一轮失败，进程继续服务
func TestTickFailureKeepsProcessAlive(t *testing.T) {
	session := newTestSession(t, nil)

	broken := mustCompile(t, `raise RuntimeError("登录接口挂了")`)
	err := session.Tick(context.Background(), broken, 5*time.Second, map[string]string{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "登录接口挂了")

	ok := mustCompile(t, `vars["alive"] = "1"`)
	vars := map[string]string{}
	require.NoError(t, session.Tick(context.Background(), ok, 5*time.Second, vars))
	assert.Equal(t, "1", vars["alive"])
}
