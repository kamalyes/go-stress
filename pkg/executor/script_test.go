/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\executor\script_test.go
 * @Description: Lua 脚本执行器测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestScriptRunnerCompilesAndMerges 启动时编译，运行期按 API 合并两级配置
func TestScriptRunnerCompilesAndMerges(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Script = &config.ScriptConfig{
		Request: `req.headers["X-Global"] = "1"`,
	}
	cfg.APIs = []config.APIConfig{{
		Name:   "create",
		URL:    "http://localhost:3000/b",
		Script: &config.ScriptConfig{Response: `vars.ok = "1"`},
	}}

	runner, err := NewScriptRunner(cfg, logger.NewEmptyLogger())
	require.NoError(t, err)
	require.True(t, runner.Enabled())

	// API 级覆盖：request 来自顶层，response 来自本 API
	hooks, err := runner.HooksFor(&cfg.APIs[0])
	require.NoError(t, err)
	require.NotNil(t, hooks)
	assert.NotNil(t, hooks.Request)
	assert.NotNil(t, hooks.Response)
	assert.Equal(t, config.DefaultScriptTimeout, hooks.Timeout)

	// 没有 API 级脚本时只用顶层
	plain := &config.APIConfig{Name: "plain", URL: "http://localhost:3000/c"}
	hooks, err = runner.HooksFor(plain)
	require.NoError(t, err)
	require.NotNil(t, hooks)
	assert.NotNil(t, hooks.Request)
	assert.Nil(t, hooks.Response)
}

// TestScriptRunnerReportsSyntaxError 语法错误必须在启动时报出，并带上作用域
func TestScriptRunnerReportsSyntaxError(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Script = &config.ScriptConfig{Engine: "lua", Request: "if then"}

	_, err := NewScriptRunner(cfg, logger.NewEmptyLogger())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "script.request")
}

// TestScriptRunnerDisabled 未配置脚本时不产生任何开销
func TestScriptRunnerDisabled(t *testing.T) {
	runner, err := NewScriptRunner(config.DefaultConfig(), logger.NewEmptyLogger())
	require.NoError(t, err)
	assert.False(t, runner.Enabled())

	hooks, err := runner.HooksFor(&config.APIConfig{Name: "x"})
	require.NoError(t, err)
	assert.Nil(t, hooks)
}

// TestScriptRunnerHooksForCached 同一 API 重复取钩子必须复用缓存结果
func TestScriptRunnerHooksForCached(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Script = &config.ScriptConfig{Request: `req.headers["X-Global"] = "1"`}
	cfg.APIs = []config.APIConfig{{
		Name:   "create",
		URL:    "http://localhost:3000/b",
		Script: &config.ScriptConfig{Response: `vars.ok = "1"`},
	}}
	runner, err := NewScriptRunner(cfg, logger.NewEmptyLogger())
	require.NoError(t, err)

	api := &cfg.APIs[0]
	h1, err := runner.HooksFor(api)
	require.NoError(t, err)
	h2, err := runner.HooksFor(api)
	require.NoError(t, err)
	assert.NotNil(t, h1)
	assert.Same(t, h1, h2, "同一 API 指针应命中缓存")

	// 未声明 API 级脚本时直接复用顶层钩子
	other := &config.APIConfig{Name: "plain", URL: "http://localhost:3000/c"}
	h3, err := runner.HooksFor(other)
	require.NoError(t, err)
	h4, err := runner.HooksFor(other)
	require.NoError(t, err)
	assert.Same(t, h3, h4)
	assert.NotNil(t, h3, "顶层脚本应回退生效")
}

// BenchmarkScriptRunnerHooksForDisabled 未配置脚本时按 API 取钩子的热路径开销
func BenchmarkScriptRunnerHooksForDisabled(b *testing.B) {
	runner, err := NewScriptRunner(config.DefaultConfig(), logger.NewEmptyLogger())
	if err != nil {
		b.Fatal(err)
	}
	api := &config.APIConfig{Name: "x", URL: "http://localhost/x"}
	b.ReportAllocs()
	for b.Loop() {
		hooks, err := runner.HooksFor(api)
		if err != nil || hooks != nil {
			b.Fatalf("unexpected hooks=%v err=%v", hooks, err)
		}
	}
}

// BenchmarkScriptRunnerHooksForCached 配置脚本后重复取同一 API 的钩子
func BenchmarkScriptRunnerHooksForCached(b *testing.B) {
	cfg := config.DefaultConfig()
	cfg.Script = &config.ScriptConfig{Request: `req.headers["X-Global"] = "1"`}
	cfg.APIs = []config.APIConfig{{
		Name:   "create",
		URL:    "http://localhost:3000/b",
		Script: &config.ScriptConfig{Response: `vars.ok = "1"`},
	}}
	runner, err := NewScriptRunner(cfg, logger.NewEmptyLogger())
	if err != nil {
		b.Fatal(err)
	}
	api := &cfg.APIs[0]
	b.ReportAllocs()
	for b.Loop() {
		hooks, err := runner.HooksFor(api)
		if err != nil || hooks == nil {
			b.Fatalf("unexpected hooks=%v err=%v", hooks, err)
		}
	}
}

// TestScriptRunnerDispatchesByEngine 配置里的 engine 决定用哪个引擎编译
func TestScriptRunnerDispatchesByEngine(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Script = &config.ScriptConfig{
		Engine:  "js",
		Request: `req.headers["X-From"] = "js"`,
	}

	runner, err := NewScriptRunner(cfg, logger.NewEmptyLogger())
	require.NoError(t, err)

	hooks, err := runner.HooksFor(&config.APIConfig{Name: "x"})
	require.NoError(t, err)
	require.NotNil(t, hooks)
	assert.Equal(t, "js", hooks.Engine.Name())
	assert.NotNil(t, hooks.Request)
}

// TestScriptRunnerRejectsUnknownEngine 未注册的引擎必须在启动时报错并列出可用引擎
func TestScriptRunnerRejectsUnknownEngine(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Script = &config.ScriptConfig{Engine: "ruby", Request: "puts 1"}

	_, err := NewScriptRunner(cfg, logger.NewEmptyLogger())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ruby")
	assert.Contains(t, err.Error(), "lua")
}
