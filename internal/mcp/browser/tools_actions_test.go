/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\mcp\browser\tools_actions_test.go
 * @Description: 测试 tools_actions.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unlaunchableRuntime 白名单放开本机、Chrome 路径不存在的运行时：启动浏览器必然失败
func unlaunchableRuntime(t *testing.T) *Runtime {
	t.Helper()
	runtime, _ := testRuntime(t, true)
	dir := t.TempDir()
	runtime.cfg = Config{
		Enabled:    true,
		Timeout:    5 * time.Second,
		ChromePath: filepath.Join(dir, "no-such-chrome"),
		ProfileDir: filepath.Join(dir, "profile"),
		AuditPath:  filepath.Join(dir, "audit.log"),
	}
	return runtime
}

// readAudit 读取审计日志全文
func readAudit(t *testing.T, r *Runtime) string {
	t.Helper()
	data, err := os.ReadFile(r.cfg.AuditPath)
	require.NoError(t, err)
	return string(data)
}

// TestBrowserOpenToolRejectsBadInput 参数非法与地址越界在启动浏览器之前拒绝
func TestBrowserOpenToolRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		args string
		want string
	}{
		{"JSON 非法", `{`, "参数解析失败"},
		{"地址为空", `{"url":"  "}`, "url 不能为空"},
		{"协议不支持", `{"url":"ftp://localhost/a"}`, "只支持 http / https"},
		{"缺主机名", `{"url":"http:///path"}`, "缺少主机名"},
		{"白名单外", `{"url":"https://example.com"}`, "不在白名单内"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := unlaunchableRuntime(t)
			out, err := r.browserOpenTool(context.Background(), json.RawMessage(tc.args))
			require.Error(t, err)
			assert.Nil(t, out)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// TestBrowserOpenToolAuditsDenied 地址校验失败写一行 deny 审计并更新实时状态
func TestBrowserOpenToolAuditsDenied(t *testing.T) {
	r := unlaunchableRuntime(t)
	_, err := r.browserOpenTool(context.Background(), json.RawMessage(`{"url":"ftp://localhost"}`))
	require.Error(t, err)
	assert.Contains(t, readAudit(t, r), "\tbrowser_open\tdeny\tftp://localhost\t")

	live := r.Live(context.Background())
	assert.Equal(t, "browser_open", live.Tool)
	assert.False(t, live.Allowed)
}

// TestBrowserOpenToolLaunchFailure 白名单内地址在浏览器启动失败时返回启动错误并审计
func TestBrowserOpenToolLaunchFailure(t *testing.T) {
	r := unlaunchableRuntime(t)
	_, err := r.browserOpenTool(context.Background(), json.RawMessage(`{"url":"http://127.0.0.1:1/x"}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GO_STRESS_BROWSER_CHROME 指向的文件不可用")
	assert.Contains(t, readAudit(t, r), "\tbrowser_open\tdeny\thttp://127.0.0.1:1/x\t")
}

// TestBrowserSnapshotTool 参数非法直接报错；浏览器启动失败时审计
func TestBrowserSnapshotTool(t *testing.T) {
	r := unlaunchableRuntime(t)
	_, err := r.browserSnapshotTool(context.Background(), json.RawMessage(`{"max_elements":"x"}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "参数解析失败")

	_, err = r.browserSnapshotTool(context.Background(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "指向的文件不可用")
	assert.Contains(t, readAudit(t, r), "\tbrowser_snapshot\tdeny\t")
}

// TestBrowserClickTool 定位参数缺失或 JSON 非法时不触达浏览器
func TestBrowserClickTool(t *testing.T) {
	cases := []struct {
		name string
		args string
		want string
	}{
		{"JSON 非法", `[`, "参数解析失败"},
		{"缺定位", `{}`, "需要提供 ref"},
		{"ref 非正", `{"ref":0,"selector":"  "}`, "需要提供 ref"},
		{"定位合法但浏览器不可用", `{"ref":3}`, "指向的文件不可用"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := unlaunchableRuntime(t)
			_, err := r.browserClickTool(context.Background(), json.RawMessage(tc.args))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// TestBrowserTypeTool 定位校验与点击一致，审计目标带上 selector
func TestBrowserTypeTool(t *testing.T) {
	r := unlaunchableRuntime(t)
	_, err := r.browserTypeTool(context.Background(), json.RawMessage(`{"text":"hi"}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "需要提供 ref")

	_, err = r.browserTypeTool(context.Background(), json.RawMessage(`{"text":1}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "参数解析失败")

	_, err = r.browserTypeTool(context.Background(), json.RawMessage(`{"selector":"#q","text":"中文","submit":true}`))
	require.Error(t, err)
	assert.Contains(t, readAudit(t, r), "\tbrowser_type\tdeny\tselector=#q\t")
}

// TestBrowserEvalTool 表达式为空拒绝
func TestBrowserEvalTool(t *testing.T) {
	r := unlaunchableRuntime(t)
	for _, args := range []string{`{}`, `{"expression":"   "}`} {
		_, err := r.browserEvalTool(context.Background(), json.RawMessage(args))
		assert.EqualError(t, err, "expression 不能为空", args)
	}
	_, err := r.browserEvalTool(context.Background(), json.RawMessage(`{`))
	assert.ErrorContains(t, err, "参数解析失败")

	_, err = r.browserEvalTool(context.Background(), json.RawMessage(`{"expression":"1+1"}`))
	assert.ErrorContains(t, err, "指向的文件不可用")
}

// TestBrowserScreenshotTool 参数非法、路径解析失败在启动浏览器前返回
func TestBrowserScreenshotTool(t *testing.T) {
	r := unlaunchableRuntime(t)
	_, err := r.browserScreenshotTool(context.Background(), json.RawMessage(`{"path":1}`))
	assert.ErrorContains(t, err, "参数解析失败")

	pathErr := errors.New("越出工作目录")
	r.opts.ResolvePath = func(string) (string, error) { return "", pathErr }
	_, err = r.browserScreenshotTool(context.Background(), json.RawMessage(`{"path":"../x.png"}`))
	assert.ErrorIs(t, err, pathErr)
	_, statErr := os.Stat(r.cfg.AuditPath)
	assert.True(t, os.IsNotExist(statErr), "路径校验失败不审计")

	_, err = r.browserScreenshotTool(context.Background(), nil)
	assert.ErrorContains(t, err, "指向的文件不可用")
	assert.Contains(t, readAudit(t, r), "\tbrowser_screenshot\tdeny\t")
}

// TestBrowserCloseToolNotRunning 浏览器未启动时直接返回
func TestBrowserCloseToolNotRunning(t *testing.T) {
	r := unlaunchableRuntime(t)
	out, err := r.browserCloseTool(context.Background(), nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"ok": true, "summary": "浏览器未启动，无需关闭"}, out)
}

// TestBrowserTargetInputLabel selector 优先，其次 ref，都没有为空
func TestBrowserTargetInputLabel(t *testing.T) {
	cases := []struct {
		in   browserTargetInput
		want string
	}{
		{browserTargetInput{Selector: " #a ", Ref: 2}, "selector=#a"},
		{browserTargetInput{Ref: 5}, "ref=5"},
		{browserTargetInput{Ref: -1, Selector: "  "}, ""},
		{browserTargetInput{}, ""},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, tc.in.Label())
	}
}

// TestRunBrowserActionLaunchFailure 浏览器启动失败时返回错误并写 deny 审计
func TestRunBrowserActionLaunchFailure(t *testing.T) {
	r := unlaunchableRuntime(t)
	out, err := r.runBrowserAction(context.Background(), "browser_click", "ref=1", "1")
	require.Error(t, err)
	assert.Nil(t, out)
	assert.Contains(t, readAudit(t, r), "\tbrowser_click\tdeny\tref=1\t")
}
