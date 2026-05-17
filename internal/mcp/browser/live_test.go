/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 22:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:56:00
 * @FilePath: \go-stress\mcp\browser\browser_live_test.go
 * @Description: 浏览器实时状态测试：未启动、动作记录与帧接口的错误语义
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBrowserLiveWithoutBrowser(t *testing.T) {
	runtime, _ := testRuntime(t, false)
	live := runtime.Live(context.Background())
	assert.False(t, live.Enabled, "关闭时前端要能据此隐藏面板")
	assert.False(t, live.Running)

	_, err := runtime.Frame(context.Background())
	assert.ErrorIs(t, err, ErrBrowserNotRunning)
}

func TestBrowserLiveRecordsLastAction(t *testing.T) {
	runtime, _ := testRuntime(t, true)
	runtime.auditBrowser("browser_open", "https://example.com", true, "Example Domain", 0)

	live := runtime.Live(context.Background())
	assert.True(t, live.Enabled)
	assert.False(t, live.Running)
	assert.Equal(t, "browser_open", live.Tool)
	assert.Equal(t, "https://example.com", live.Target)
	assert.Equal(t, "Example Domain", live.Detail)
	assert.True(t, live.Allowed)
	assert.False(t, live.At.IsZero(), "动作时间要下发，前端据此显示新鲜度")
}

func TestBrowserLiveRecordsDenied(t *testing.T) {
	runtime, _ := testRuntime(t, true)
	runtime.auditBrowser("browser_open:approval", "evil.com", false, "用户拒绝或超时", 0)

	live := runtime.Live(context.Background())
	assert.False(t, live.Allowed)
	assert.Equal(t, "browser_open:approval", live.Tool)
}
