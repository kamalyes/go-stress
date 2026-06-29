/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\flow\convert_steps_test.go
 * @Description: 测试 convert_steps.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"testing"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestThinkTimeExportedRoundTrip 导出的思考时间转换往返一致
func TestThinkTimeExportedRoundTrip(t *testing.T) {
	in := &config.ThinkTimeConfig{Type: config.ThinkTimeUniform, Delay: time.Second, Range: 2 * time.Second, Deviation: 100 * time.Millisecond}
	pb := ThinkTimeFromConfig(in)
	assert.Equal(t, "uniform", pb.GetType())
	assert.Equal(t, in, ThinkTimeToConfig(pb))
	assert.Nil(t, ThinkTimeFromConfig(nil))
	assert.Nil(t, ThinkTimeToConfig(nil))
}

// TestProcessorsExportedRoundTrip 处理器全字段往返一致
func TestProcessorsExportedRoundTrip(t *testing.T) {
	enabled := true
	in := []config.ProcessorConfig{{
		Name: "p", Type: config.ProcessorType("redis"), Enabled: &enabled, Connection: "r", Timeout: time.Second,
		OnError: config.ProcessorErrorPolicy("abort"), Output: "out", OutputVariables: []string{"a"}, MaxRows: 3,
		Query: "select 1", Command: "GET", Args: []string{"k"}, Mode: config.KafkaProcessorMode("produce"),
		Topic: "t", Key: "k", Value: "v", ReadCount: 2,
	}, {Name: "bare"}}
	assert.Equal(t, in, ProcessorsToConfig(ProcessorsFromConfig(in)))
	assert.Nil(t, ProcessorsFromConfig(nil))
	assert.Nil(t, ProcessorsToConfig(nil))
	assert.Equal(t, config.ProcessorConfig{}, processorToConfig(nil))
}

// TestScriptExportedRoundTrip 脚本钩子含外部命令往返一致
func TestScriptExportedRoundTrip(t *testing.T) {
	in := &config.ScriptConfig{Engine: "js", Timeout: time.Second, Request: "req()", Response: "resp()", File: "a.js",
		ResponseFile: "b.js", Tick: 5 * time.Second, OnTick: "tick()", OnTickFile: "c.js",
		Exec: &config.ExecScriptConfig{Command: []string{"python3", "x.py"}, Env: map[string]string{"K": "V"}}}
	assert.Equal(t, in, ScriptToConfig(ScriptFromConfig(in)))
	noExec := &config.ScriptConfig{Engine: "lua"}
	assert.Equal(t, noExec, ScriptToConfig(ScriptFromConfig(noExec)))
	assert.Nil(t, ScriptFromConfig(nil))
	assert.Nil(t, ScriptToConfig(nil))
}

// TestVerifyRoundTrip 断言的期望值经 structpb 往返，整数为 int64
func TestVerifyRoundTrip(t *testing.T) {
	in := config.VerifyConfig{Type: config.VerifyTypeStatusCode, JSONPath: "$.a", Custom: "c", Operator: config.ExpectOperator("eq"),
		Expect: []any{int64(1), "x"}, Regex: true, Description: "d", ContinueOnFailure: true}
	assert.Equal(t, in, verifyToConfig(verifyFromConfig(in)))
	assert.Equal(t, config.VerifyConfig{}, verifyToConfig(nil))

	list := []config.VerifyConfig{in, {Type: config.VerifyTypeStatusCode}}
	assert.Equal(t, list, verifiesToConfig(verifiesFromConfig(list)))
	assert.Nil(t, verifiesFromConfig(nil))
	assert.Nil(t, verifiesToConfig(nil))
}

// TestTransformsRoundTrip 转换函数参数保留顺序与类型
func TestTransformsRoundTrip(t *testing.T) {
	in := []config.TransformConfig{{Function: "substr", Args: []any{int64(0), int64(3)}}, {Template: "{{.v}}"}}
	assert.Equal(t, in, transformsToConfig(transformsFromConfig(in)))
	assert.Nil(t, transformsFromConfig(nil))
	assert.Nil(t, transformsToConfig(nil))
}

// TestExtractorsRoundTrip 提取器全字段往返一致
func TestExtractorsRoundTrip(t *testing.T) {
	in := []config.ExtractorConfig{{
		Name: "id", Source: config.ExtractorSource("request"), Type: config.ExtractorType("BOUNDARY"), JSONPath: "$.id",
		Regex: `(\d+)`, LeftBoundary: "<", RightBoundary: ">", MatchNumber: -1, Header: "X-Id", Expression: "e",
		Transforms: []config.TransformConfig{{Function: "upper"}}, Default: "0",
	}}
	assert.Equal(t, in, extractorsToConfig(extractorsFromConfig(in)))
	assert.Nil(t, extractorsFromConfig(nil))
	assert.Nil(t, extractorsToConfig(nil))
	assert.Equal(t, config.ExtractorConfig{}, extractorToConfig(nil))
}

// TestHookAndSetupRoundTrip 前置钩子与准备阶段的接口列表往返一致
func TestHookAndSetupRoundTrip(t *testing.T) {
	apis := []config.APIConfig{{Name: "login", URL: "http://h/login", Method: "POST", DependsOn: []string{"warm"},
		Condition: "{{.c}}", ThinkTime: &config.ThinkTimeConfig{Type: config.ThinkTimeConstant, Delay: time.Second}}}
	hook := &config.HookConfig{Timeout: 3 * time.Second, APIs: apis}
	assert.Equal(t, hook, hookToConfig(hookFromConfig(hook)))

	setup := &config.SetupConfig{Timeout: time.Second, Rounds: 3, ContinueOnError: true, APIs: apis}
	assert.Equal(t, setup, setupToConfig(setupFromConfig(setup)))

	assert.Nil(t, hookFromConfig(nil))
	assert.Nil(t, hookToConfig(nil))
	assert.Nil(t, setupFromConfig(nil))
	assert.Nil(t, setupToConfig(nil))

	pb := hookFromConfig(&config.HookConfig{})
	require.NotNil(t, pb)
	assert.Nil(t, pb.GetTimeout())
	assert.Equal(t, &config.HookConfig{}, hookToConfig(&consolepb.FlowHookConfig{}))
}
