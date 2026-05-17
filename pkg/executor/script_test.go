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
