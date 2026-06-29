/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\flow\compile_nodes_test.go
 * @Description: 测试 compile_nodes.go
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
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
)

// actionCtx 构造只含 login 一个请求的编译上下文，action 依赖 login（deps 为空时无上游）
func actionCtx(t *testing.T, action *consolepb.FlowNode) *compileContext {
	t.Helper()
	ctx, err := newCompileContext(baseFlow(httpNode("login", "login", "/login"), action))
	require.NoError(t, err)
	ctx.cfg = &config.Config{APIs: []config.APIConfig{{Name: "login"}}}
	ctx.apiIndex["login"] = 0
	return ctx
}

func waitNode(id string, d time.Duration, deps ...string) *consolepb.FlowNode {
	return &consolepb.FlowNode{Id: id, Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT, DependsOn: deps,
		Config: &consolepb.FlowNode_Wait{Wait: &consolepb.FlowDelayConfig{Duration: durationpb.New(d)}}}
}

// TestEnsureNoCondition 自身条件或上游条件都报错
func TestEnsureNoCondition(t *testing.T) {
	node := waitNode("w", time.Second, "login")
	ctx := actionCtx(t, node)
	require.NoError(t, ctx.ensureNoCondition(node))

	node.Condition = "{{.x}}"
	err := ctx.ensureNoCondition(node)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WAIT")

	node.Condition = ""
	ctx.nodeCtx["w"] = execCtx{conds: []string{"{{.up}}"}}
	assert.Error(t, ctx.ensureNoCondition(node))
}

// TestApplyActionNodeWait 有上游累加到上游，无上游落到全局
func TestApplyActionNodeWait(t *testing.T) {
	ctx := actionCtx(t, waitNode("w", 200*time.Millisecond, "login"))
	require.NoError(t, ctx.applyActionNode(waitNode("w", 200*time.Millisecond, "login")))
	assert.Equal(t, &config.ThinkTimeConfig{Type: config.ThinkTimeConstant, Delay: 200 * time.Millisecond}, ctx.cfg.APIs[0].ThinkTime)
	assert.Nil(t, ctx.cfg.ThinkTime)

	orphan := waitNode("w", time.Second)
	ctx = actionCtx(t, orphan)
	require.NoError(t, ctx.applyActionNode(orphan))
	assert.Equal(t, time.Second, ctx.cfg.ThinkTime.Delay)
	assert.Nil(t, ctx.cfg.APIs[0].ThinkTime)

	zero := &consolepb.FlowNode{Id: "z", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT,
		Config: &consolepb.FlowNode_Wait{Wait: &consolepb.FlowDelayConfig{}}}
	ctx = actionCtx(t, zero)
	err := ctx.applyActionNode(zero)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "必须大于 0")
}

// TestApplyActionNodeScript 全局 / 上游挂载与冲突
func TestApplyActionNodeScript(t *testing.T) {
	script := func(deps ...string) *consolepb.FlowNode {
		return &consolepb.FlowNode{Id: "s", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT, DependsOn: deps,
			Config: &consolepb.FlowNode_Script{Script: &consolepb.FlowScriptConfig{Engine: "js", Request: "x()"}}}
	}
	node := script()
	ctx := actionCtx(t, node)
	require.NoError(t, ctx.applyActionNode(node))
	require.NotNil(t, ctx.cfg.Script)
	assert.Equal(t, "js", ctx.cfg.Script.Engine)
	err := ctx.applyActionNode(node)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "全局脚本钩子冲突")

	node = script("login")
	ctx = actionCtx(t, node)
	require.NoError(t, ctx.applyActionNode(node))
	assert.Equal(t, "x()", ctx.cfg.APIs[0].Script.Request)
	err = ctx.applyActionNode(node)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "已有脚本钩子")

	empty := &consolepb.FlowNode{Id: "s", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT}
	ctx = actionCtx(t, empty)
	assert.ErrorContains(t, ctx.applyActionNode(empty), "缺少配置")
}

// TestApplyActionNodeErrors 各动作块缺配置或无上游时的报错
func TestApplyActionNodeErrors(t *testing.T) {
	cases := []struct {
		name string
		node *consolepb.FlowNode
		want string
	}{
		{"EXTRACT 缺变量名", &consolepb.FlowNode{Id: "e", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT, DependsOn: []string{"login"},
			Config: &consolepb.FlowNode_Extract{Extract: &consolepb.FlowExtractorConfig{Jsonpath: "$.a"}}}, "缺少提取变量名"},
		{"ASSERT 无规则", &consolepb.FlowNode{Id: "a", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT, DependsOn: []string{"login"},
			Config: &consolepb.FlowNode_Assert{Assert: &consolepb.FlowAssertConfig{}}}, "至少需要一条断言规则"},
		{"ASSERT 无上游", &consolepb.FlowNode{Id: "a", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT,
			Config: &consolepb.FlowNode_Assert{Assert: &consolepb.FlowAssertConfig{Rules: []*consolepb.FlowVerifyConfig{{Type: "status"}}}}}, "没有上游请求节点"},
		{"SET_VARIABLE 无变量", &consolepb.FlowNode{Id: "v", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE,
			Config: &consolepb.FlowNode_SetVariable{SetVariable: &consolepb.FlowSetVariableConfig{}}}, "至少需要一个变量"},
		{"SET_VARIABLE 重名", &consolepb.FlowNode{Id: "v", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE,
			Config: &consolepb.FlowNode_SetVariable{SetVariable: &consolepb.FlowSetVariableConfig{Variables: []*consolepb.FlowVariable{
				{Name: "a"}, {Name: "a"}}}}}, "重复定义"},
		{"CHAOS 缺配置", &consolepb.FlowNode{Id: "c", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT}, "缺少配置"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := actionCtx(t, tc.node)
			assert.ErrorContains(t, ctx.applyActionNode(tc.node), tc.want)
		})
	}
}

// TestApplyActionNodeSetVariableAndChaos 变量合并与混沌唯一来源
func TestApplyActionNodeSetVariableAndChaos(t *testing.T) {
	setVar := &consolepb.FlowNode{Id: "v", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE,
		Config: &consolepb.FlowNode_SetVariable{SetVariable: &consolepb.FlowSetVariableConfig{Variables: []*consolepb.FlowVariable{
			{Name: "n", Value: structpb.NewNumberValue(3)}}}}}
	ctx := actionCtx(t, setVar)
	ctx.cfg.Variables = map[string]any{"keep": "yes"}
	require.NoError(t, ctx.applyActionNode(setVar))
	assert.Equal(t, map[string]any{"keep": "yes", "n": int64(3)}, ctx.cfg.Variables)

	chaos := &consolepb.FlowNode{Id: "c", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT,
		Config: &consolepb.FlowNode_Chaos{Chaos: &consolepb.FlowChaosConfig{Enabled: true, ErrorRate: 0.1}}}
	ctx = actionCtx(t, chaos)
	require.NoError(t, ctx.applyActionNode(chaos))
	assert.Equal(t, &config.ChaosConfig{Enabled: true, ErrorRate: 0.1}, ctx.cfg.Chaos)
	assert.ErrorContains(t, ctx.applyActionNode(chaos), "仅支持一个混沌来源")
}

// TestApplyActionNodeNoop 请求节点、控制块与空节点不改配置
func TestApplyActionNodeNoop(t *testing.T) {
	ctx := actionCtx(t, loopNode("l", 2, "login"))
	for _, node := range []*consolepb.FlowNode{nil, httpNode("login", "login", "/login"), loopNode("l", 2, "login"),
		{Id: "u", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_UNSPECIFIED}} {
		require.NoError(t, ctx.applyActionNode(node))
	}
	assert.Equal(t, &config.Config{APIs: []config.APIConfig{{Name: "login"}}}, ctx.cfg)
}

// TestApplyNodeProtocolDefaults 按节点类型补协议与协议配置，已设置时不覆盖
func TestApplyNodeProtocolDefaults(t *testing.T) {
	cases := []struct {
		typ  consolepb.FlowNodeType
		want config.ProtocolType
	}{
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST, config.ProtocolGRPC},
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION, config.ProtocolWebSocket},
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST, config.ProtocolKafka},
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND, config.ProtocolRedis},
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH, config.ProtocolMQTT},
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST, config.ProtocolSocket},
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST, ""},
	}
	for _, tc := range cases {
		t.Run(tc.typ.String(), func(t *testing.T) {
			cfg := &config.Config{}
			applyNodeProtocolDefaults(cfg, &consolepb.FlowNode{Type: tc.typ})
			assert.Equal(t, tc.want, cfg.Protocol)
			preset := &config.Config{Protocol: config.ProtocolHTTP}
			applyNodeProtocolDefaults(preset, &consolepb.FlowNode{Type: tc.typ})
			assert.Equal(t, config.ProtocolHTTP, preset.Protocol)
		})
	}

	grpcNode := &consolepb.FlowNode{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST,
		Config: &consolepb.FlowNode_Grpc{Grpc: &consolepb.FlowGRPCRequestConfig{
			Service: "svc", Method: "Do", UseReflection: true, Metadata: map[string]string{"k": "v"}, Codec: "json",
			Tls:    &consolepb.FlowTLSConfig{Enabled: true},
			Stream: &consolepb.FlowGRPCStreamConfig{Messages: 3, Interval: durationpb.New(time.Second)},
		}}}
	cfg := &config.Config{}
	applyNodeProtocolDefaults(cfg, grpcNode)
	assert.Equal(t, &config.GRPCConfig{Service: "svc", Method: "Do", UseReflection: true, Metadata: map[string]string{"k": "v"},
		Codec: "json", TLS: &config.TLSConfig{Enabled: true}, Stream: &config.GRPCStreamConfig{Messages: 3, Interval: time.Second}}, cfg.GRPC)
	existing := &config.GRPCConfig{Service: "kept"}
	cfg = &config.Config{GRPC: existing}
	applyNodeProtocolDefaults(cfg, grpcNode)
	assert.Same(t, existing, cfg.GRPC)

	wsNode := &consolepb.FlowNode{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION,
		Config: &consolepb.FlowNode_Ws{Ws: &consolepb.FlowWSSessionConfig{PingInterval: durationpb.New(5 * time.Second), PingTimeout: durationpb.New(time.Second)}}}
	cfg = &config.Config{}
	applyNodeProtocolDefaults(cfg, wsNode)
	assert.Equal(t, &config.WebSocketConfig{PingInterval: 5 * time.Second, PingTimeout: time.Second}, cfg.WebSocket)
}

// TestAddThinkDelay 新建、累加（不改原对象）与无效输入
func TestAddThinkDelay(t *testing.T) {
	var target *config.ThinkTimeConfig
	addThinkDelay(&target, 0)
	assert.Nil(t, target)
	addThinkDelay(nil, time.Second)

	addThinkDelay(&target, time.Second)
	assert.Equal(t, &config.ThinkTimeConfig{Type: config.ThinkTimeConstant, Delay: time.Second}, target)

	original := &config.ThinkTimeConfig{Delay: 100 * time.Millisecond}
	target = original
	addThinkDelay(&target, 200*time.Millisecond)
	assert.Equal(t, &config.ThinkTimeConfig{Type: config.ThinkTimeConstant, Delay: 300 * time.Millisecond}, target)
	assert.Equal(t, 100*time.Millisecond, original.Delay, "原对象不被修改")

	target = &config.ThinkTimeConfig{Type: config.ThinkTimeUniform, Delay: time.Second, Range: time.Second}
	addThinkDelay(&target, time.Second)
	assert.Equal(t, config.ThinkTimeUniform, target.Type)
	assert.Equal(t, 2*time.Second, target.Delay)
}
