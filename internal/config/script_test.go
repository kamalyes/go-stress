/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\config\script_test.go
 * @Description: 脚本配置合并与校验测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMergeScriptOverridesPerField API 级配置只覆盖写了值的字段
func TestMergeScriptOverridesPerField(t *testing.T) {
	global := &ScriptConfig{
		Engine:   "js",
		Request:  "global-request",
		Response: "global-response",
		Timeout:  time.Second,
	}
	api := &ScriptConfig{Request: "api-request"}

	merged := MergeScript(global, api)
	require.NotNil(t, merged)
	assert.Equal(t, "js", merged.Engine)
	assert.Equal(t, "api-request", merged.Request)
	assert.Equal(t, "global-response", merged.Response, "API 没写 response 时应继续用顶层脚本")
	assert.Equal(t, time.Second, merged.Timeout)
}

// TestMergeScriptLegacyBlockRemoved 未配置 request/response 时不应产生钩子
func TestMergeScriptLegacyBlockRemoved(t *testing.T) {
	global := &ScriptConfig{Timeout: 50 * time.Millisecond}
	assert.Nil(t, MergeScript(global, nil), "没有 request/response 时不应产生钩子")
	assert.False(t, global.Enabled())
}

// TestMergeScriptSwitchingEngineDropsFallback API 切换引擎时不能回退到另一种语言的源码
func TestMergeScriptSwitchingEngineDropsFallback(t *testing.T) {
	global := &ScriptConfig{Engine: "lua", Request: "lua-request", Response: "lua-response"}
	api := &ScriptConfig{Engine: "js", Request: "js-request"}

	merged := MergeScript(global, api)
	require.NotNil(t, merged)
	assert.Equal(t, "js", merged.Engine)
	assert.Equal(t, "js-request", merged.Request)
	assert.Empty(t, merged.Response, "跨引擎时顶层 Lua 脚本不能当作 JS 执行")
}

// TestMergeScriptNilWhenNoHooks 只有超时、没有脚本时不应产生任何钩子
// TestMergeScriptBothNilAndEmpty 两层都为空时直接返回 nil（覆盖快速路径）
func TestMergeScriptBothNilAndEmpty(t *testing.T) {
	assert.Nil(t, MergeScript(nil, nil))
	assert.Nil(t, MergeScript(&ScriptConfig{}, &ScriptConfig{}))
	assert.Nil(t, MergeScript(&ScriptConfig{Timeout: 3}, nil), "只有超时没有钩子同样视为空")
}

func TestMergeScriptNilWhenNoHooks(t *testing.T) {
	assert.Nil(t, MergeScript(nil, nil))
	assert.Nil(t, MergeScript(&ScriptConfig{Timeout: time.Second}, nil))
	assert.Nil(t, MergeScript(nil, &ScriptConfig{Timeout: time.Second}))
}

// TestScriptValidateNegativeTimeout 负超时会让每次钩子立刻失败，必须在启动时拦下
func TestScriptValidateNegativeTimeout(t *testing.T) {
	cfg := &ScriptConfig{Request: "x", Timeout: -time.Second}
	err := cfg.Validate("script")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "script.timeout")

	var nilCfg *ScriptConfig
	assert.NoError(t, nilCfg.Validate("script"), "未配置脚本时校验应直接通过")
}

// TestValidateExecRequiresCommand exec 引擎必须给出启动命令
func TestValidateExecRequiresCommand(t *testing.T) {
	cfg := &ScriptConfig{Engine: "exec", Request: "x"}
	err := cfg.Validate("script")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exec.command")

	cfg.Exec = &ExecScriptConfig{Command: []string{"python3", "runner.py"}}
	assert.NoError(t, cfg.Validate("script"))
}

// TestScriptTimeoutOrDefault 未配置或非法超时取默认值
func TestScriptTimeoutOrDefault(t *testing.T) {
	assert.Equal(t, DefaultScriptTimeout, (*EffectiveScript)(nil).TimeoutOrDefault())
	assert.Equal(t, 5*time.Millisecond,
		(&EffectiveScript{Timeout: 5 * time.Millisecond}).TimeoutOrDefault())
}

// TestScriptTickValidate 保活任务的间隔与脚本必须成对出现
func TestScriptTickValidate(t *testing.T) {
	cases := []struct {
		name    string
		cfg     *ScriptConfig
		wantErr string
	}{
		{name: "只写间隔", cfg: &ScriptConfig{Tick: 30 * time.Second}, wantErr: "on_tick"},
		{name: "只写脚本", cfg: &ScriptConfig{OnTick: `vars.a = "1"`}, wantErr: "tick"},
		{name: "间隔为负", cfg: &ScriptConfig{Tick: -time.Second, OnTick: "x"}, wantErr: "不能为负数"},
		{name: "成对配置", cfg: &ScriptConfig{Tick: 30 * time.Second, OnTick: "x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate("script")
			if tc.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

// TestMergeScriptTickOnlyFromGlobal 保活任务只认顶层配置
//
// API 级写 tick 不会被采纳（Loader 会直接报错），合并时也不能让它污染生效配置
func TestMergeScriptTickOnlyFromGlobal(t *testing.T) {
	global := &ScriptConfig{
		Request: "global-request",
		Tick:    30 * time.Second,
		OnTick:  "global-tick",
	}
	api := &ScriptConfig{
		Response: "api-response",
		Tick:     time.Minute,
		OnTick:   "api-tick",
	}

	merged := MergeScript(global, api)
	require.NotNil(t, merged)
	assert.Equal(t, 30*time.Second, merged.TickInterval)
	assert.Equal(t, "global-tick", merged.Tick)
	assert.Equal(t, "api-response", merged.Response)
	assert.True(t, merged.HasHooks())
}

// TestOnlyTickStillProducesHooks 只配保活任务时也要产出生效配置
//
// 否则 ScriptRunner 会认为「没有钩子」，连启动时的语法检查都跳过
func TestOnlyTickStillProducesHooks(t *testing.T) {
	merged := MergeScript(&ScriptConfig{Tick: time.Second, OnTick: "x"}, nil)
	require.NotNil(t, merged)
	assert.Equal(t, "x", merged.Tick)
	assert.Empty(t, merged.Request)
}

// TestScriptTickTimeout 保活脚本的超时默认比请求钩子宽松
func TestScriptTickTimeout(t *testing.T) {
	assert.Equal(t, DefaultTickTimeout, (*EffectiveScript)(nil).TickTimeout())
	assert.Equal(t, DefaultTickTimeout,
		(&EffectiveScript{}).TickTimeout(), "未配置 timeout 时保活脚本不能沿用 100ms")
	assert.Equal(t, 2*time.Second,
		(&EffectiveScript{Timeout: 2 * time.Second}).TickTimeout(), "显式配置优先")
}

// TestScriptHasTick 用于拦住「把保活任务写在 API 上」的配置
func TestScriptHasTick(t *testing.T) {
	var nilCfg *ScriptConfig
	assert.False(t, nilCfg.HasTick())
	assert.False(t, (&ScriptConfig{Request: "x"}).HasTick())
	assert.True(t, (&ScriptConfig{Tick: time.Second}).HasTick())
	assert.True(t, (&ScriptConfig{OnTick: "x"}).HasTick())
	assert.True(t, (&ScriptConfig{OnTickFile: "x.lua"}).HasTick())
}
