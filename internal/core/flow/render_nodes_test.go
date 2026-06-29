/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\flow\render_nodes_test.go
 * @Description: 测试 render_nodes.go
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
)

// TestSplitNodes 按请求类与其他分组，跳过 nil
func TestSplitNodes(t *testing.T) {
	req, other := splitNodes([]*consolepb.FlowNode{httpNode("a", "a", "/a"), nil, loopNode("l", 2), httpNode("b", "b", "/b")})
	assert.Equal(t, []string{"a", "b"}, nodeIDs(req))
	assert.Equal(t, []string{"l"}, nodeIDs(other))
}

// TestFindNodeAndResolveRef ID 优先于名称，空引用找不到
func TestFindNodeAndResolveRef(t *testing.T) {
	nodes := []*consolepb.FlowNode{httpNode("n1", "login", "/l"), httpNode("login", "other", "/o"), {Id: "x"}}
	node, ok := findNode(nodes, " login ")
	require.True(t, ok)
	assert.Equal(t, "login", node.GetId(), "ID 命中优先")
	node, ok = findNode(nodes, "other")
	require.True(t, ok)
	assert.Equal(t, "login", node.GetId())
	_, ok = findNode(nodes, "  ")
	assert.False(t, ok)
	_, ok = findNode(nodes, "ghost")
	assert.False(t, ok)

	assert.Equal(t, "login", resolveRef(nodes, "other"))
	assert.Equal(t, "ghost", resolveRef(nodes, " ghost "))
}

// TestEffectiveDeps depends_on 与入边并集、按名解析、去重保序
func TestEffectiveDeps(t *testing.T) {
	flow := baseFlow(httpNode("a", "alpha", "/a"), httpNode("b", "beta", "/b"), httpNode("c", "c", "/c", "alpha", "a"))
	flow.Edges = []*consolepb.FlowEdge{{From: "beta", To: "c"}, {From: "a", To: "c"}, {From: "a", To: "b"}}
	assert.Equal(t, []string{"a", "b"}, effectiveDeps(flow, flow.GetNodes()[2]))
	assert.Equal(t, []string{"a"}, effectiveDeps(flow, flow.GetNodes()[1]))
	assert.Nil(t, effectiveDeps(flow, flow.GetNodes()[0]))
}

// TestIncomingEdgeCondition 只返回指定起止且条件非空的边
func TestIncomingEdgeCondition(t *testing.T) {
	flow := baseFlow(httpNode("a", "alpha", "/a"), httpNode("b", "b", "/b"))
	flow.Edges = []*consolepb.FlowEdge{
		{From: "alpha", To: "b", Condition: "{{.x}}"},
		{From: "a", To: "b", Condition: " "},
		{From: "b", To: "a", Condition: "{{.y}}"},
	}
	assert.Equal(t, []string{"{{.x}}"}, incomingEdgeCondition(flow, "a", "b"))
	assert.Nil(t, incomingEdgeCondition(flow, "a", "ghost"))
}

// TestCompileName 名称去空白优先，缺省用 ID
func TestCompileName(t *testing.T) {
	assert.Equal(t, "", compileName(nil))
	assert.Equal(t, "name", compileName(&consolepb.FlowNode{Id: "id", Name: " name "}))
	assert.Equal(t, "id", compileName(&consolepb.FlowNode{Id: "id", Name: "  "}))
}

// TestFlowNodeMetaWithID 与默认 ID 相同不写出，其余元信息原样带出
func TestFlowNodeMetaWithID(t *testing.T) {
	assert.True(t, metaIsEmpty(flowNodeMetaWithID(&consolepb.FlowNode{Id: "api_1"}, "api_1")))

	enabled := false
	meta := flowNodeMetaWithID(&consolepb.FlowNode{Id: "custom", Retry: 2, Timeout: durationpb.New(time.Second), Enabled: &enabled}, "api_1")
	require.NotNil(t, meta.Enabled)
	assert.False(t, *meta.Enabled)
	assert.Equal(t, config.FlowNodeMeta{ID: "custom", Retry: 2, Timeout: time.Second, Enabled: meta.Enabled}, meta)
	assert.NotSame(t, &enabled, meta.Enabled)
}

// TestMetaIsEmpty 任一字段非零即非空
func TestMetaIsEmpty(t *testing.T) {
	on := true
	cases := []struct {
		meta config.FlowNodeMeta
		want bool
	}{
		{config.FlowNodeMeta{}, true},
		{config.FlowNodeMeta{ID: "x"}, false},
		{config.FlowNodeMeta{Retry: 1}, false},
		{config.FlowNodeMeta{Timeout: time.Second}, false},
		{config.FlowNodeMeta{Enabled: &on}, false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, metaIsEmpty(tc.meta), "%+v", tc.meta)
	}
}

// TestValidateSingleNode single 布局只允许基础字段
func TestValidateSingleNode(t *testing.T) {
	plain := &consolepb.FlowRequestConfig{Url: "http://x", Method: "GET", Headers: map[string]string{"A": "1"}, Body: "b", Topic: "t"}
	require.NoError(t, validateSingleNode(&consolepb.FlowNode{}, plain))
	assert.ErrorContains(t, validateSingleNode(&consolepb.FlowNode{Name: "n"}, plain), "不支持 name")

	cases := map[string]struct {
		node *consolepb.FlowNode
		req  *consolepb.FlowRequestConfig
	}{
		"path":      {&consolepb.FlowNode{}, &consolepb.FlowRequestConfig{Path: "/p"}},
		"weight":    {&consolepb.FlowNode{}, &consolepb.FlowRequestConfig{Weight: 2}},
		"verify":    {&consolepb.FlowNode{}, &consolepb.FlowRequestConfig{Verify: []*consolepb.FlowVerifyConfig{{}}}},
		"script":    {&consolepb.FlowNode{}, &consolepb.FlowRequestConfig{Script: &consolepb.FlowScriptConfig{}}},
		"once":      {&consolepb.FlowNode{}, &consolepb.FlowRequestConfig{Once: true}},
		"condition": {&consolepb.FlowNode{Condition: "{{.x}}"}, plain},
		"thinkTime": {&consolepb.FlowNode{ThinkTime: &consolepb.FlowThinkTimeConfig{}}, plain},
	}
	for name, tc := range cases {
		assert.ErrorContains(t, validateSingleNode(tc.node, tc.req), "只支持", name)
	}
}

// TestRequestConfigOfTypedNode 各请求类型取出对应配置，缺配置或非请求节点报错
func TestRequestConfigOfTypedNode(t *testing.T) {
	req := &consolepb.FlowRequestConfig{Path: "/x"}
	ok := []*consolepb.FlowNode{
		{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST, Config: &consolepb.FlowNode_Http{Http: req}},
		{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST, Config: &consolepb.FlowNode_Grpc{Grpc: &consolepb.FlowGRPCRequestConfig{Request: req}}},
		{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION, Config: &consolepb.FlowNode_Ws{Ws: &consolepb.FlowWSSessionConfig{Request: req}}},
		{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST, Config: &consolepb.FlowNode_Kafka{Kafka: req}},
		{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND, Config: &consolepb.FlowNode_Redis{Redis: req}},
		{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH, Config: &consolepb.FlowNode_Mqtt{Mqtt: req}},
		{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST, Config: &consolepb.FlowNode_Socket{Socket: req}},
	}
	for _, node := range ok {
		got, err := requestConfigOfTypedNode(node)
		require.NoError(t, err, node.GetType().String())
		assert.Same(t, req, got)
	}

	bad := []struct {
		node *consolepb.FlowNode
		want string
	}{
		{&consolepb.FlowNode{Id: "h", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST, Config: &consolepb.FlowNode_Kafka{Kafka: req}}, "缺少 http 配置"},
		{&consolepb.FlowNode{Id: "g", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST, Config: &consolepb.FlowNode_Grpc{Grpc: &consolepb.FlowGRPCRequestConfig{}}}, "缺少 grpc 配置"},
		{&consolepb.FlowNode{Id: "w", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION}, "缺少 ws 配置"},
		{&consolepb.FlowNode{Id: "k", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST}, "缺少 kafka 配置"},
		{&consolepb.FlowNode{Id: "r", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND}, "缺少 redis 配置"},
		{&consolepb.FlowNode{Id: "m", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH}, "缺少 mqtt 配置"},
		{&consolepb.FlowNode{Id: "s", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST}, "缺少 socket 配置"},
		{&consolepb.FlowNode{Id: "l", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP}, "不是请求节点"},
	}
	for _, tc := range bad {
		_, err := requestConfigOfTypedNode(tc.node)
		assert.ErrorContains(t, err, tc.want)
	}
}

// TestFillProtocolConfigFromNodes 协议按 gRPC > WS > Kafka > Redis > MQTT > Socket 优先，已设置不覆盖
func TestFillProtocolConfigFromNodes(t *testing.T) {
	node := func(typ consolepb.FlowNodeType) *consolepb.FlowNode { return &consolepb.FlowNode{Type: typ} }
	cfg := &config.Config{}
	fillProtocolConfigFromNodes(cfg, []*consolepb.FlowNode{
		node(consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST),
		node(consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST),
		{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION, Config: &consolepb.FlowNode_Ws{Ws: &consolepb.FlowWSSessionConfig{PingInterval: durationpb.New(time.Second)}}},
	})
	assert.Equal(t, config.ProtocolWebSocket, cfg.Protocol)
	assert.Equal(t, &config.WebSocketConfig{PingInterval: time.Second}, cfg.WebSocket)
	assert.Nil(t, cfg.GRPC)

	cases := []struct {
		typ  consolepb.FlowNodeType
		want config.ProtocolType
	}{
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST, config.ProtocolKafka},
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND, config.ProtocolRedis},
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH, config.ProtocolMQTT},
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST, config.ProtocolSocket},
		{consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST, ""},
	}
	for _, tc := range cases {
		c := &config.Config{}
		fillProtocolConfigFromNodes(c, []*consolepb.FlowNode{node(tc.typ)})
		assert.Equal(t, tc.want, c.Protocol, tc.typ.String())
	}

	grpc := &config.Config{Protocol: config.ProtocolHTTP}
	fillProtocolConfigFromNodes(grpc, []*consolepb.FlowNode{{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST,
		Config: &consolepb.FlowNode_Grpc{Grpc: &consolepb.FlowGRPCRequestConfig{Service: "s", Method: "m", Codec: "json"}}}})
	assert.Equal(t, config.ProtocolHTTP, grpc.Protocol, "已设置协议不覆盖")
	assert.Equal(t, &config.GRPCConfig{Service: "s", Method: "m", Codec: "json"}, grpc.GRPC)
}

// TestDocumentFromFlowNode 各动作与控制块写入 YAML 文档节点
func TestDocumentFromFlowNode(t *testing.T) {
	enabled := true
	base := &consolepb.FlowNode{Id: "w", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT, Name: "wait", DependsOn: []string{"a"},
		Condition: "{{.c}}", Retry: 1, Timeout: durationpb.New(time.Second), Enabled: &enabled,
		ThinkTime: &consolepb.FlowThinkTimeConfig{Type: "constant", Delay: durationpb.New(time.Second)},
		Config:    &consolepb.FlowNode_Wait{Wait: &consolepb.FlowDelayConfig{Duration: durationpb.New(2 * time.Second)}}}
	dn, err := documentFromFlowNode(base)
	require.NoError(t, err)
	assert.Equal(t, config.FlowDocumentNode{ID: "w", Type: "WAIT", Name: "wait", DependsOn: []string{"a"}, Condition: "{{.c}}",
		Retry: 1, Timeout: time.Second, Enabled: dn.Enabled, ThinkTime: &config.ThinkTimeConfig{Type: "constant", Delay: time.Second},
		Wait: &config.FlowWaitDocument{Duration: 2 * time.Second}}, dn)

	ok := []struct {
		node  *consolepb.FlowNode
		check func(t *testing.T, dn config.FlowDocumentNode)
	}{
		{&consolepb.FlowNode{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT, Config: &consolepb.FlowNode_Script{Script: &consolepb.FlowScriptConfig{Engine: "js"}}},
			func(t *testing.T, dn config.FlowDocumentNode) { assert.Equal(t, "js", dn.Script.Engine) }},
		{&consolepb.FlowNode{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT, Config: &consolepb.FlowNode_Extract{Extract: &consolepb.FlowExtractorConfig{Name: "tok"}}},
			func(t *testing.T, dn config.FlowDocumentNode) { assert.Equal(t, "tok", dn.Extract.Name) }},
		{&consolepb.FlowNode{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT, Config: &consolepb.FlowNode_Assert{Assert: &consolepb.FlowAssertConfig{Rules: []*consolepb.FlowVerifyConfig{{Type: "status_code"}}}}},
			func(t *testing.T, dn config.FlowDocumentNode) { assert.Len(t, dn.Assert.Rules, 1) }},
		{&consolepb.FlowNode{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE, Config: &consolepb.FlowNode_SetVariable{SetVariable: &consolepb.FlowSetVariableConfig{
			Variables: []*consolepb.FlowVariable{{Name: "k", Value: strVal(t, "v")}}}}},
			func(t *testing.T, dn config.FlowDocumentNode) { assert.Equal(t, map[string]any{"k": "v"}, dn.SetVar) }},
		{loopNode("l", 3), func(t *testing.T, dn config.FlowDocumentNode) { assert.Equal(t, 3, dn.Loop.Times) }},
		{branchNode("b", "{{.x}}"), func(t *testing.T, dn config.FlowDocumentNode) { assert.Equal(t, "{{.x}}", dn.Branch.Condition) }},
		{&consolepb.FlowNode{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_PARALLEL, Config: &consolepb.FlowNode_Parallel{Parallel: &consolepb.FlowParallelConfig{Concurrency: 4}}},
			func(t *testing.T, dn config.FlowDocumentNode) { assert.Equal(t, 4, dn.Parallel.Concurrency) }},
		{&consolepb.FlowNode{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_ONCE},
			func(t *testing.T, dn config.FlowDocumentNode) { assert.NotNil(t, dn.Once) }},
		{&consolepb.FlowNode{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW, Config: &consolepb.FlowNode_Subflow{Subflow: &consolepb.FlowSubflowConfig{FlowId: "f1"}}},
			func(t *testing.T, dn config.FlowDocumentNode) { assert.Equal(t, "f1", dn.Subflow.FlowID) }},
		{&consolepb.FlowNode{Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT, Config: &consolepb.FlowNode_Chaos{Chaos: &consolepb.FlowChaosConfig{DropRate: 0.5}}},
			func(t *testing.T, dn config.FlowDocumentNode) { assert.InDelta(t, 0.5, dn.Chaos.DropRate, 1e-9) }},
	}
	for _, tc := range ok {
		t.Run(tc.node.GetType().String(), func(t *testing.T) {
			dn, err := documentFromFlowNode(tc.node)
			require.NoError(t, err)
			tc.check(t, dn)
		})
	}
}

// TestDocumentFromFlowNodeErrors 缺配置、内嵌子流程、缺 flow_id 与不支持的类型
func TestDocumentFromFlowNodeErrors(t *testing.T) {
	missing := []consolepb.FlowNodeType{
		consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT, consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT,
		consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT, consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT,
		consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE, consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP,
		consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH, consolepb.FlowNodeType_FLOW_NODE_TYPE_PARALLEL,
		consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW, consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT,
	}
	for _, typ := range missing {
		_, err := documentFromFlowNode(&consolepb.FlowNode{Id: "n", Type: typ})
		assert.ErrorContains(t, err, "缺少配置", typ.String())
	}
	cases := []struct {
		node *consolepb.FlowNode
		want string
	}{
		{subflowNode("s", baseFlow()), "不支持内嵌子流程"},
		{&consolepb.FlowNode{Id: "s", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW,
			Config: &consolepb.FlowNode_Subflow{Subflow: &consolepb.FlowSubflowConfig{FlowId: " "}}}, "缺少 flow_id"},
		{&consolepb.FlowNode{Id: "v", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE,
			Config: &consolepb.FlowNode_SetVariable{SetVariable: &consolepb.FlowSetVariableConfig{Variables: []*consolepb.FlowVariable{{Name: ""}}}}}, "变量名不能为空"},
		{httpNode("h", "h", "/h"), "不支持写入 YAML"},
	}
	for _, tc := range cases {
		_, err := documentFromFlowNode(tc.node)
		assert.ErrorContains(t, err, tc.want)
	}
}

func edgeKeys(edges []config.FlowDocumentEdge) []string {
	out := make([]string, 0, len(edges))
	for _, e := range edges {
		out = append(out, e.From+"->"+e.To+"|"+e.Condition)
	}
	return out
}

// TestDeriveEdges 由有效依赖推导边并去重
func TestDeriveEdges(t *testing.T) {
	flow := baseFlow(httpNode("a", "a", "/a"), httpNode("b", "b", "/b", "a", "a"), loopNode("l", 2, "b"))
	req, other := splitNodes(flow.GetNodes())
	var got []string
	for _, e := range deriveEdges(flow, req, other) {
		got = append(got, e.GetFrom()+"->"+e.GetTo())
	}
	assert.Equal(t, []string{"a->b", "b->l"}, got)
}

// TestRenderEdges 无控制块且无条件边时省略；有控制块时推导或改写边
func TestRenderEdges(t *testing.T) {
	plain := baseFlow(httpNode("a", "alpha", "/a"), httpNode("b", "b", "/b", "a"))
	req, other := splitNodes(plain.GetNodes())
	assert.Nil(t, renderEdges(plain, req, other))

	plain.Edges = []*consolepb.FlowEdge{{From: "alpha", To: "b", Condition: "{{.x}}"}, {From: "a", To: "b"}}
	assert.Equal(t, []string{"a->b|{{.x}}", "a->b|"}, edgeKeys(renderEdges(plain, req, other)))

	ctrl := baseFlow(httpNode("a", "alpha", "/a"), loopNode("l", 2, "alpha"))
	req, other = splitNodes(ctrl.GetNodes())
	assert.Equal(t, []string{"a->l|"}, edgeKeys(renderEdges(ctrl, req, other)))
	ctrl.Edges = []*consolepb.FlowEdge{{From: "alpha", To: "l", Condition: "c"}}
	assert.Equal(t, []string{"a->l|c"}, edgeKeys(renderEdges(ctrl, req, other)))
}

// TestRenderDerivedEdges 显式边去重并丢弃空端点，无边时推导
func TestRenderDerivedEdges(t *testing.T) {
	flow := baseFlow(httpNode("a", "alpha", "/a"), httpNode("b", "b", "/b", "a"))
	req, other := splitNodes(flow.GetNodes())
	assert.Equal(t, []string{"a->b|"}, edgeKeys(renderDerivedEdges(flow, req, other)))

	flow.Edges = []*consolepb.FlowEdge{
		{From: "alpha", To: "b", Condition: "first"},
		{From: "a", To: "b", Condition: "dup"},
		{From: "", To: "b"},
	}
	assert.Equal(t, []string{"a->b|first"}, edgeKeys(renderDerivedEdges(flow, req, other)))
}
