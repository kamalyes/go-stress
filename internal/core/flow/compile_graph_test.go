/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\flow\compile_graph_test.go
 * @Description: 测试 compile_graph.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"testing"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loopNode(id string, times int32, deps ...string) *consolepb.FlowNode {
	return &consolepb.FlowNode{
		Id: id, Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP, DependsOn: deps,
		Config: &consolepb.FlowNode_Loop{Loop: &consolepb.FlowLoopConfig{Times: times}},
	}
}

func branchNode(id, cond string, deps ...string) *consolepb.FlowNode {
	return &consolepb.FlowNode{
		Id: id, Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH, DependsOn: deps,
		Config: &consolepb.FlowNode_Branch{Branch: &consolepb.FlowBranchConfig{Condition: cond}},
	}
}

func subflowNode(id string, child *consolepb.Flow, deps ...string) *consolepb.FlowNode {
	return &consolepb.FlowNode{
		Id: id, Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW, DependsOn: deps,
		Config: &consolepb.FlowNode_Subflow{Subflow: &consolepb.FlowSubflowConfig{Flow: child}},
	}
}

func depsOf(flow *consolepb.Flow) map[string][]string {
	deps := map[string][]string{}
	for _, node := range flow.GetNodes() {
		deps[node.GetId()] = effectiveDeps(flow, node)
	}
	return deps
}

func nodeIDs(nodes []*consolepb.FlowNode) []string {
	out := make([]string, 0, len(nodes))
	for _, node := range nodes {
		out = append(out, node.GetId())
	}
	return out
}

// TestMergeCond 空条件忽略、相同去重、不同冲突
func TestMergeCond(t *testing.T) {
	var conds []string
	require.NoError(t, mergeCond(&conds, "  "))
	assert.Empty(t, conds)
	require.NoError(t, mergeCond(&conds, " {{.a}} "))
	assert.Equal(t, []string{"{{.a}}"}, conds)
	require.NoError(t, mergeCond(&conds, "{{.a}}"))
	assert.Equal(t, []string{"{{.a}}"}, conds)
	assert.Error(t, mergeCond(&conds, "{{.b}}"))
	assert.Equal(t, []string{"{{.a}}"}, conds)
}

// TestTopoOrder 依赖先出、未知依赖忽略、环报错
func TestTopoOrder(t *testing.T) {
	a, b, c := httpNode("a", "a", "/a"), httpNode("b", "b", "/b"), httpNode("c", "c", "/c")
	order, err := topoOrder([]*consolepb.FlowNode{c, b, a}, map[string][]string{
		"a": nil, "b": {"a"}, "c": {"b", "external"},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b", "c"}, nodeIDs(order))

	_, err = topoOrder([]*consolepb.FlowNode{a, b}, map[string][]string{"a": {"b"}, "b": {"a"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "循环依赖")
}

// TestComputeNodeContexts LOOP 乘积、ONCE 传播、BRANCH 条件与边条件
func TestComputeNodeContexts(t *testing.T) {
	once := &consolepb.FlowNode{Id: "once", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_ONCE, DependsOn: []string{"l2"},
		Config: &consolepb.FlowNode_Once{Once: &consolepb.FlowOnceConfig{}}}
	flow := baseFlow(
		httpNode("a", "a", "/a"),
		loopNode("l1", 2, "a"),
		loopNode("l2", 3, "l1"),
		once,
		branchNode("br", "{{.ok}}", "once"),
		httpNode("x", "x", "/x", "br"),
		httpNode("y", "y", "/y"),
	)
	flow.Edges = []*consolepb.FlowEdge{{From: "a", To: "y", Condition: "{{.edge}}"}}
	ctx, err := computeNodeContexts(flow, flow.GetNodes(), depsOf(flow))
	require.NoError(t, err)
	assert.Equal(t, execCtx{repeat: 1}, ctx["a"])
	assert.Equal(t, 2, ctx["l2"].repeat)
	assert.Equal(t, 6, ctx["once"].repeat)
	assert.False(t, ctx["once"].once)
	assert.True(t, ctx["br"].once)
	assert.Empty(t, ctx["br"].conds)
	assert.Equal(t, execCtx{once: true, repeat: 6, conds: []string{"{{.ok}}"}}, ctx["x"])
	assert.Equal(t, []string{"{{.edge}}"}, ctx["y"].conds)
}

// TestComputeNodeContextsErrors 上游循环次数不一致与条件冲突报错
func TestComputeNodeContextsErrors(t *testing.T) {
	cases := []struct {
		name string
		flow *consolepb.Flow
		want string
	}{
		{
			name: "上游循环次数不一致",
			flow: baseFlow(httpNode("a", "a", "/a"), loopNode("l2", 2, "a"), loopNode("l3", 3, "a"),
				httpNode("j", "j", "/j", "l2", "l3")),
			want: "循环次数不一致",
		},
		{
			name: "两个分支条件汇合",
			flow: baseFlow(httpNode("a", "a", "/a"), branchNode("b1", "{{.x}}", "a"), branchNode("b2", "{{.y}}", "a"),
				httpNode("j", "j", "/j", "b1", "b2")),
			want: "收到多个条件",
		},
		{
			name: "控制块自身条件与上游条件冲突",
			flow: func() *consolepb.Flow {
				l := loopNode("l", 2, "b")
				l.Condition = "{{.own}}"
				return baseFlow(httpNode("a", "a", "/a"), branchNode("b", "{{.x}}", "a"), l)
			}(),
			want: "自身条件与上游条件",
		},
		{
			name: "分支嵌在分支下",
			flow: baseFlow(httpNode("a", "a", "/a"), branchNode("b1", "{{.x}}", "a"), branchNode("b2", "{{.y}}", "b1")),
			want: "上游条件与分支条件",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := computeNodeContexts(tc.flow, tc.flow.GetNodes(), depsOf(tc.flow))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// TestNearestUpstreamRequests 穿透控制块找到最近请求节点并去重
func TestNearestUpstreamRequests(t *testing.T) {
	flow := baseFlow(
		httpNode("a", "a", "/a"),
		httpNode("b", "b", "/b"),
		loopNode("l", 2, "a", "b"),
		branchNode("br", "{{.x}}", "l", "a"),
		httpNode("c", "c", "/c", "br"),
	)
	byID := map[string]*consolepb.FlowNode{}
	for _, node := range flow.GetNodes() {
		byID[node.GetId()] = node
	}
	deps := depsOf(flow)
	assert.Equal(t, []string{"a", "b"}, nearestUpstreamRequests("c", deps, byID))
	assert.Nil(t, nearestUpstreamRequests("a", deps, byID))
	assert.Nil(t, nearestUpstreamRequests("ghost", map[string][]string{"ghost": {"missing"}}, byID))
}

// TestExpandSubflows 多个子流程依次展开，ID 加前缀
func TestExpandSubflows(t *testing.T) {
	first := baseFlow(httpNode("m1", "first_m1", "/m1"))
	second := baseFlow(httpNode("m1", "second_m1", "/m1"))
	root := baseFlow(httpNode("login", "login", "/login"), subflowNode("sf", first, "login"), subflowNode("sf2", second, "sf"))

	out, err := expandSubflows(root)
	require.NoError(t, err)
	assert.Equal(t, []string{"login", "sf", "sf2", "sf/m1", "sf2/m1"}, nodeIDs(out.GetNodes()))
	assert.Equal(t, []string{"sf/m1"}, out.GetNodes()[2].GetDependsOn(), "后一个子流程改为依赖前一个的出口")
	assert.Nil(t, out.GetNodes()[1].GetSubflow().GetFlow(), "展开后清掉内嵌定义")
	assert.NotNil(t, root.GetNodes()[1].GetSubflow().GetFlow(), "不修改入参")

	// 空子流程只清掉定义、不插入节点
	empty, err := expandSubflows(baseFlow(httpNode("a", "a", "/a"), subflowNode("sf", &consolepb.Flow{}, "a")))
	require.NoError(t, err)
	assert.Len(t, empty.GetNodes(), 2)
}

// TestExpandSubflowsNested 子流程内再嵌套子流程（三层）逐层加前缀展开并保持依赖
func TestExpandSubflowsNested(t *testing.T) {
	innermost := &consolepb.Flow{Nodes: []*consolepb.FlowNode{httpNode("x1", "x1", "/x1")}}
	inner := &consolepb.Flow{Nodes: []*consolepb.FlowNode{httpNode("i1", "i1", "/i1"), subflowNode("deeper", innermost, "i1")}}
	middle := &consolepb.Flow{Nodes: []*consolepb.FlowNode{httpNode("m1", "m1", "/m1"), subflowNode("deep", inner, "m1")}}
	root := baseFlow(httpNode("login", "login", "/login"), subflowNode("sf", middle, "login"), httpNode("after", "after", "/after", "sf"))

	out, err := expandSubflows(root)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"login", "sf", "after", "sf/m1", "sf/deep", "sf/deep/i1", "sf/deep/deeper", "sf/deep/deeper/x1"},
		nodeIDs(out.GetNodes()))
	deps := depsOf(out)
	assert.Equal(t, []string{"sf/deep/deeper/x1"}, deps["after"], "下游接最内层出口")
	assert.Contains(t, deps["sf/deep/deeper/x1"], "sf/deep/deeper")
	assert.Contains(t, deps["sf/deep/i1"], "sf/deep")
	assert.Contains(t, deps["sf/deep"], "sf/m1")

	cfg, err := Compile(root)
	require.NoError(t, err)
	for _, name := range []string{"login", "m1", "i1", "x1", "after"} {
		findAPI(t, cfg, name)
	}
}

// TestExpandSubflowsErrors 缺配置 / 仅 flow_id / 缺内嵌定义
func TestExpandSubflowsErrors(t *testing.T) {
	cases := []struct {
		name string
		node *consolepb.FlowNode
		want string
	}{
		{"缺少配置", &consolepb.FlowNode{Id: "sf", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW}, "缺少配置"},
		{"仅 flow_id", &consolepb.FlowNode{Id: "sf", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW,
			Config: &consolepb.FlowNode_Subflow{Subflow: &consolepb.FlowSubflowConfig{FlowId: "saved"}}}, "子流程 saved 未解析"},
		{"缺内嵌定义", &consolepb.FlowNode{Id: "sf", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW,
			Config: &consolepb.FlowNode_Subflow{Subflow: &consolepb.FlowSubflowConfig{}}}, "缺少内嵌 flow 定义"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := expandSubflows(baseFlow(httpNode("a", "a", "/a"), tc.node))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// TestMergeSubflowVars 父流程同名变量优先，空名跳过
func TestMergeSubflowVars(t *testing.T) {
	parent := &consolepb.Flow{Variables: []*consolepb.FlowVariable{{Name: "env", Value: strVal(t, "parent")}}}
	child := &consolepb.Flow{Variables: []*consolepb.FlowVariable{
		{Name: "env", Value: strVal(t, "child")},
		{Name: " ", Value: strVal(t, "blank")},
		{Name: "tenant", Value: strVal(t, "t1")},
	}}
	require.NoError(t, mergeSubflowVars(parent, child))
	vars, err := mapFromVariables(parent.GetVariables())
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"env": "parent", "tenant": "t1"}, vars)

	require.NoError(t, mergeSubflowVars(parent, &consolepb.Flow{}))
	assert.Len(t, parent.GetVariables(), 2)
}

// TestInlineChildFlow 上下游重连、边改写与入口连线
func TestInlineChildFlow(t *testing.T) {
	child := baseFlow(httpNode("c1", "child_c1", "/c1"), httpNode("c2", "child_c2", "/c2"))
	child.Edges = []*consolepb.FlowEdge{{From: "child_c1", To: "c2", Condition: "{{.go}}"}}
	sf := subflowNode("sf", nil, "login")
	parent := baseFlow(httpNode("login", "login", "/login"), sf, httpNode("after", "after", "/after", "sf", "login"))
	parent.Edges = []*consolepb.FlowEdge{{From: "sf", To: "tail", Condition: "{{.t}}"}, nil}

	require.NoError(t, inlineChildFlow(parent, sf, child))
	assert.Equal(t, []string{"sf/c2", "login"}, parent.GetNodes()[2].GetDependsOn(), "依赖 SUBFLOW 改为依赖出口")
	assert.Equal(t, []string{"sf/c1", "sf/c2"}, nodeIDs(parent.GetNodes()[3:]))

	type edge struct{ from, to, cond string }
	var got []edge
	for _, e := range parent.GetEdges() {
		got = append(got, edge{e.GetFrom(), e.GetTo(), e.GetCondition()})
	}
	assert.Equal(t, []edge{
		{"sf/c2", "tail", "{{.t}}"},
		{"sf/c1", "sf/c2", "{{.go}}"},
		{"sf", "sf/c1", ""},
	}, got)
}

// TestInlineChildFlowConflicts 展开后 ID 冲突与接口名冲突
func TestInlineChildFlowConflicts(t *testing.T) {
	sf := subflowNode("sf", nil)
	parent := baseFlow(httpNode("sf/x", "taken", "/t"), sf)
	err := inlineChildFlow(parent, sf, baseFlow(httpNode("x", "other", "/x")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "节点 ID 冲突: sf/x")

	parent = baseFlow(httpNode("login", "login", "/login"), sf)
	err = inlineChildFlow(parent, sf, baseFlow(httpNode("c", "login", "/c")))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "接口名 login 与节点 login 冲突")
}
