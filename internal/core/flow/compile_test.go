/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\compile_test.go
 * @Description: 测试 compile.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"reflect"
	"strings"
	"testing"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
)

func strVal(t *testing.T, raw string) *structpb.Value {
	t.Helper()
	v, err := structpb.NewValue(raw)
	if err != nil {
		t.Fatalf("构造 Value 失败: %v", err)
	}
	return v
}

func httpNode(id, name, path string, deps ...string) *consolepb.FlowNode {
	return &consolepb.FlowNode{
		Id:        id,
		Type:      consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST,
		Name:      name,
		DependsOn: deps,
		Config: &consolepb.FlowNode_Http{Http: &consolepb.FlowRequestConfig{
			Path:   path,
			Method: "GET",
		}},
	}
}

func baseFlow(nodes ...*consolepb.FlowNode) *consolepb.Flow {
	return &consolepb.Flow{
		Layout: "apis",
		Settings: &consolepb.FlowSettings{
			Protocol:    "http",
			Concurrency: 2,
			Requests:    5,
			Host:        "http://example.com",
		},
		Nodes: nodes,
	}
}

func findAPI(t *testing.T, cfg *config.Config, name string) *config.APIConfig {
	t.Helper()
	for i := range cfg.APIs {
		if cfg.APIs[i].Name == name {
			return &cfg.APIs[i]
		}
	}
	t.Fatalf("编译结果缺少接口 %s: %+v", name, cfg.APIs)
	return nil
}

func issueContains(issues []*consolepb.FlowIssue, want string) bool {
	for _, issue := range issues {
		if strings.Contains(issue.GetMessage(), want) {
			return true
		}
	}
	return false
}

// TestCompileLoopOnceParallel 覆盖 LOOP / ONCE / PARALLEL 编译语义
func TestCompileLoopOnceParallel(t *testing.T) {
	login := httpNode("login", "login", "/login")
	loop := &consolepb.FlowNode{
		Id: "loop", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP, DependsOn: []string{"login"},
		Config: &consolepb.FlowNode_Loop{Loop: &consolepb.FlowLoopConfig{Times: 3}},
	}
	query := httpNode("query", "query", "/query", "loop")
	once := &consolepb.FlowNode{
		Id: "once", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_ONCE, DependsOn: []string{"query"},
		Config: &consolepb.FlowNode_Once{Once: &consolepb.FlowOnceConfig{}},
	}
	onceStep := httpNode("once_step", "once_step", "/once", "once")
	parallel := &consolepb.FlowNode{
		Id: "parallel", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_PARALLEL, DependsOn: []string{"once_step"},
		Config: &consolepb.FlowNode_Parallel{Parallel: &consolepb.FlowParallelConfig{Concurrency: 2}},
	}
	left := httpNode("left", "left", "/left", "parallel")
	right := httpNode("right", "right", "/right", "parallel")

	flow := baseFlow(login, loop, query, once, onceStep, parallel, left, right)
	cfg, err := Compile(flow)
	if err != nil {
		t.Fatalf("Compile 失败: %v", err)
	}
	if got := findAPI(t, cfg, "query").Repeat; got != 3 {
		t.Fatalf("LOOP 下游 repeat = %d, want 3", got)
	}
	if got := findAPI(t, cfg, "login").Repeat; got != 0 {
		t.Fatalf("LOOP 上游 repeat = %d, want 0", got)
	}
	if !findAPI(t, cfg, "once_step").Once {
		t.Fatalf("ONCE 下游 once 应为 true")
	}
	if findAPI(t, cfg, "query").Once {
		t.Fatalf("ONCE 上游不应被标记 once")
	}
	if got := findAPI(t, cfg, "query").DependsOn; !reflect.DeepEqual(got, []string{"login"}) {
		t.Fatalf("LOOP 下游依赖应穿透控制块指向 login: %v", got)
	}
	leftAPI, rightAPI := findAPI(t, cfg, "left"), findAPI(t, cfg, "right")
	if !reflect.DeepEqual(leftAPI.DependsOn, []string{"once_step"}) || !reflect.DeepEqual(rightAPI.DependsOn, []string{"once_step"}) {
		t.Fatalf("PARALLEL 子节点都应只依赖上游 once_step: left=%v right=%v", leftAPI.DependsOn, rightAPI.DependsOn)
	}
	if reflect.DeepEqual(leftAPI.DependsOn, rightAPI.DependsOn) && len(rightAPI.DependsOn) == 1 && rightAPI.DependsOn[0] == "left" {
		t.Fatalf("PARALLEL 子节点之间不应产生依赖")
	}
}

// TestCompileBranchAndConditions BRANCH 条件传播与条件组合冲突
func TestCompileBranchAndConditions(t *testing.T) {
	login := httpNode("login", "login", "/login")
	branch := &consolepb.FlowNode{
		Id: "branch", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH, DependsOn: []string{"login"},
		Config: &consolepb.FlowNode_Branch{Branch: &consolepb.FlowBranchConfig{Condition: "{{.flag}}"}},
	}
	inner := httpNode("inner", "inner", "/inner", "branch")
	flow := baseFlow(login, branch, inner)
	cfg, err := Compile(flow)
	if err != nil {
		t.Fatalf("Compile 失败: %v", err)
	}
	if got := findAPI(t, cfg, "inner").Condition; got != "{{.flag}}" {
		t.Fatalf("BRANCH 条件未传到下游: %q", got)
	}

	// 边条件同样作用到目标节点
	edgeCondFlow := baseFlow(login, httpNode("after", "after", "/after", "login"))
	edgeCondFlow.Edges = []*consolepb.FlowEdge{{From: "login", To: "after", Condition: "{{.ok}}"}}
	cfg, err = Compile(edgeCondFlow)
	if err != nil {
		t.Fatalf("边条件 Compile 失败: %v", err)
	}
	if got := findAPI(t, cfg, "after").Condition; got != "{{.ok}}" {
		t.Fatalf("边条件未传到目标节点: %q", got)
	}

	// 自身条件与分支条件冲突应报错
	conflict := httpNode("conflict", "conflict", "/conflict", "branch")
	conflict.Condition = "{{.other}}"
	bad := baseFlow(login, branch, conflict)
	if _, err := Compile(bad); err == nil || !strings.Contains(err.Error(), "条件") {
		t.Fatalf("条件冲突应编译失败，实际 err=%v", err)
	}
}

// TestCompileActionNodes WAIT / EXTRACT / ASSERT / SCRIPT / SET_VARIABLE / CHAOS_INJECT
func TestCompileActionNodes(t *testing.T) {
	login := httpNode("login", "login", "/login")
	wait := &consolepb.FlowNode{
		Id: "wait", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT, DependsOn: []string{"login"},
		Config: &consolepb.FlowNode_Wait{Wait: &consolepb.FlowDelayConfig{Duration: durationpb.New(250 * time.Millisecond)}},
	}
	query := httpNode("query", "query", "/query", "wait")
	extract := &consolepb.FlowNode{
		Id: "extract", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT, DependsOn: []string{"query"},
		Config: &consolepb.FlowNode_Extract{Extract: &consolepb.FlowExtractorConfig{
			Name: "token", Type: "jsonpath", Jsonpath: "$.token",
		}},
	}
	assert := &consolepb.FlowNode{
		Id: "assert", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT, DependsOn: []string{"extract"},
		Config: &consolepb.FlowNode_Assert{Assert: &consolepb.FlowAssertConfig{Rules: []*consolepb.FlowVerifyConfig{
			{Type: "status", Expect: structpb.NewNumberValue(200)},
		}}},
	}
	script := &consolepb.FlowNode{
		Id: "script", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT, DependsOn: []string{"assert"},
		Config: &consolepb.FlowNode_Script{Script: &consolepb.FlowScriptConfig{Engine: "lua", Response: "console.log(status)"}},
	}
	setVar := &consolepb.FlowNode{
		Id: "set", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE, DependsOn: []string{"script"},
		Config: &consolepb.FlowNode_SetVariable{SetVariable: &consolepb.FlowSetVariableConfig{
			Variables: []*consolepb.FlowVariable{{Name: "tenant", Value: strVal(t, "dev")}},
		}},
	}
	chaos := &consolepb.FlowNode{
		Id: "chaos", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT, DependsOn: []string{"set"},
		Config: &consolepb.FlowNode_Chaos{Chaos: &consolepb.FlowChaosConfig{
			Enabled: true, Latency: durationpb.New(10 * time.Millisecond),
		}},
	}
	flow := baseFlow(login, wait, query, extract, assert, script, setVar, chaos)
	cfg, err := Compile(flow)
	if err != nil {
		t.Fatalf("Compile 失败: %v", err)
	}
	loginAPI := findAPI(t, cfg, "login")
	if loginAPI.ThinkTime == nil || loginAPI.ThinkTime.Delay != 250*time.Millisecond {
		t.Fatalf("WAIT 应累加到上游 login 的思考时间: %+v", loginAPI.ThinkTime)
	}
	queryAPI := findAPI(t, cfg, "query")
	if queryAPI.ThinkTime != nil {
		t.Fatalf("WAIT 不应加给下游 query: %+v", queryAPI.ThinkTime)
	}
	if len(queryAPI.Extractors) != 1 || queryAPI.Extractors[0].Name != "token" {
		t.Fatalf("EXTRACT 应挂到上游 query: %+v", queryAPI.Extractors)
	}
	if len(queryAPI.Verify) != 1 || queryAPI.Verify[0].Type != "status" {
		t.Fatalf("ASSERT 应挂到上游 query: %+v", queryAPI.Verify)
	}
	if queryAPI.Script == nil || queryAPI.Script.Engine != "lua" {
		t.Fatalf("SCRIPT 应挂到上游 query: %+v", queryAPI.Script)
	}
	if cfg.Variables["tenant"] != "dev" {
		t.Fatalf("SET_VARIABLE 未写入变量: %+v", cfg.Variables)
	}
	if cfg.Chaos == nil || !cfg.Chaos.Enabled || cfg.Chaos.Latency != 10*time.Millisecond {
		t.Fatalf("CHAOS_INJECT 未写入配置: %+v", cfg.Chaos)
	}

	// 没有上游请求的 EXTRACT / ASSERT 应编译失败
	orphanFlow := baseFlow(httpNode("a", "a", "/a"))
	orphanExtract := &consolepb.FlowNode{
		Id: "orphan", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT,
		Config: &consolepb.FlowNode_Extract{Extract: &consolepb.FlowExtractorConfig{Name: "x"}},
	}
	orphanFlow.Nodes = append(orphanFlow.Nodes, orphanExtract)
	if _, err := Compile(orphanFlow); err == nil || !strings.Contains(err.Error(), "上游请求") {
		t.Fatalf("孤立 EXTRACT 应编译失败，实际 err=%v", err)
	}
}

// TestCompileSubflowInlining SUBFLOW 内联展开、变量合并与上下游重连
func TestCompileSubflowInlining(t *testing.T) {
	child := baseFlow(
		httpNode("c1", "child_c1", "/c1"),
		httpNode("c2", "child_c2", "/c2", "c1"),
	)
	child.Variables = []*consolepb.FlowVariable{{Name: "child_var", Value: strVal(t, "from-child")}}
	sf := &consolepb.FlowNode{
		Id: "sf", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW, DependsOn: []string{"login"},
		Config: &consolepb.FlowNode_Subflow{Subflow: &consolepb.FlowSubflowConfig{Flow: child}},
	}
	parent := baseFlow(
		httpNode("login", "login", "/login"),
		sf,
		httpNode("after", "after", "/after", "sf"),
	)
	parent.Variables = []*consolepb.FlowVariable{{Name: "parent_var", Value: strVal(t, "from-parent")}}

	cfg, err := Compile(parent)
	if err != nil {
		t.Fatalf("Compile 失败: %v", err)
	}
	c1 := findAPI(t, cfg, "child_c1")
	c2 := findAPI(t, cfg, "child_c2")
	after := findAPI(t, cfg, "after")
	if !reflect.DeepEqual(c1.DependsOn, []string{"login"}) {
		t.Fatalf("子流程入口应继承 SUBFLOW 上游 login: %v", c1.DependsOn)
	}
	if !reflect.DeepEqual(c2.DependsOn, []string{"child_c1"}) {
		t.Fatalf("子流程内依赖应保留: %v", c2.DependsOn)
	}
	if !reflect.DeepEqual(after.DependsOn, []string{"child_c2"}) {
		t.Fatalf("SUBFLOW 下游应依赖子流程出口: %v", after.DependsOn)
	}
	if cfg.Variables["child_var"] != "from-child" || cfg.Variables["parent_var"] != "from-parent" {
		t.Fatalf("子流程变量未合并: %+v", cfg.Variables)
	}

	// 子流程内的控制块修饰应作用于子流程节点，且下游继续继承
	loopChild := baseFlow(httpNode("only", "looped", "/only"))
	loopSf := &consolepb.FlowNode{
		Id: "sf2", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW, DependsOn: []string{"login"},
		Config: &consolepb.FlowNode_Subflow{Subflow: &consolepb.FlowSubflowConfig{Flow: loopChild}},
	}
	outerLoop := &consolepb.FlowNode{
		Id: "outer_loop", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP, DependsOn: []string{"login"},
		Config: &consolepb.FlowNode_Loop{Loop: &consolepb.FlowLoopConfig{Times: 4}},
	}
	loopSf.DependsOn = []string{"outer_loop"}
	parent2 := baseFlow(httpNode("login", "login", "/login"), outerLoop, loopSf)
	cfg2, err := Compile(parent2)
	if err != nil {
		t.Fatalf("带循环的 SUBFLOW Compile 失败: %v", err)
	}
	if got := findAPI(t, cfg2, "looped").Repeat; got != 4 {
		t.Fatalf("子流程节点应继承外层 LOOP repeat = 4, got %d", got)
	}

	// 仅 flow_id 且无内嵌定义的子流程无法编译
	external := &consolepb.FlowNode{
		Id: "ext", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW, DependsOn: []string{"login"},
		Config: &consolepb.FlowNode_Subflow{Subflow: &consolepb.FlowSubflowConfig{FlowId: "saved-flow"}},
	}
	parent3 := baseFlow(httpNode("login", "login", "/login"), external)
	if _, err := Compile(parent3); err == nil || !strings.Contains(err.Error(), "未解析") {
		t.Fatalf("未解析子流程应报错，实际 err=%v", err)
	}
}

// TestValidateFlowRules 结构校验规则
func TestValidateFlowRules(t *testing.T) {
	cases := []struct {
		name string
		flow *consolepb.Flow
		want string
	}{
		{
			name: "空流程",
			flow: &consolepb.Flow{},
			want: "没有任何节点",
		},
		{
			name: "节点 ID 重复",
			flow: baseFlow(httpNode("a", "a", "/a"), httpNode("a", "b", "/b")),
			want: "ID 重复",
		},
		{
			name: "依赖不存在",
			flow: baseFlow(httpNode("a", "a", "/a", "missing")),
			want: "不存在",
		},
		{
			name: "循环依赖",
			flow: baseFlow(httpNode("a", "a", "/a", "b"), httpNode("b", "b", "/b", "a")),
			want: "循环依赖",
		},
		{
			name: "LOOP 次数非法",
			flow: baseFlow(httpNode("a", "a", "/a"), &consolepb.FlowNode{
				Id: "loop", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP, DependsOn: []string{"a"},
				Config: &consolepb.FlowNode_Loop{Loop: &consolepb.FlowLoopConfig{Times: 0}},
			}),
			want: "循环次数必须大于 0",
		},
		{
			name: "节点配置缺失",
			flow: baseFlow(httpNode("a", "a", "/a"), &consolepb.FlowNode{
				Id: "wait", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT, DependsOn: []string{"a"},
			}),
			want: "缺少 wait 配置",
		},
		{
			name: "配置与类型不匹配",
			flow: baseFlow(httpNode("a", "a", "/a"), &consolepb.FlowNode{
				Id: "wait", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT, DependsOn: []string{"a"},
				Config: &consolepb.FlowNode_Loop{Loop: &consolepb.FlowLoopConfig{Times: 2}},
			}),
			want: "缺少 wait 配置",
		},
		{
			name: "接口名重复",
			flow: baseFlow(httpNode("a", "same", "/a"), httpNode("b", "same", "/b")),
			want: "接口名重复",
		},
		{
			name: "重复边",
			flow: func() *consolepb.Flow {
				f := baseFlow(httpNode("a", "a", "/a"), httpNode("b", "b", "/b", "a"))
				f.Edges = []*consolepb.FlowEdge{{From: "a", To: "b"}, {From: "a", To: "b"}}
				return f
			}(),
			want: "重复的边",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			issues := Validate(tc.flow)
			if len(issues) == 0 || !issueContains(issues, tc.want) {
				t.Fatalf("校验未命中 %q: %v", tc.want, issues)
			}
			if _, err := Compile(tc.flow); err == nil {
				t.Fatalf("非法流程 Compile 应失败")
			}
		})
	}

	// 合法流程无问题
	okFlow := baseFlow(httpNode("a", "a", "/a"), httpNode("b", "b", "/b", "a"))
	if issues := Validate(okFlow); len(issues) != 0 {
		t.Fatalf("合法流程不应报错: %v", issuesError(issues))
	}
}

// TestCompileNode 单节点编译供单步试跑
func TestCompileNode(t *testing.T) {
	flow := baseFlow(httpNode("a", "a", "/a"))
	flow.Variables = []*consolepb.FlowVariable{{Name: "who", Value: strVal(t, "alice")}}
	node := httpNode("debug", "ping", "/ping")
	node.ThinkTime = &consolepb.FlowThinkTimeConfig{Type: "constant", Delay: durationpb.New(50 * time.Millisecond)}

	cfg, api, err := CompileNode(flow, node)
	if err != nil {
		t.Fatalf("CompileNode 失败: %v", err)
	}
	if api.Name != "ping" || api.Path != "/ping" || cfg.Host != "http://example.com" {
		t.Fatalf("单节点编译结果不符: api=%+v host=%s", api, cfg.Host)
	}
	if api.ThinkTime == nil || api.ThinkTime.Delay != 50*time.Millisecond {
		t.Fatalf("单节点思考时间丢失: %+v", api.ThinkTime)
	}
	if cfg.Variables["who"] != "alice" {
		t.Fatalf("单节点应继承流程变量: %+v", cfg.Variables)
	}
	if len(cfg.APIs) != 1 {
		t.Fatalf("单节点编译应只有一个 API: %d", len(cfg.APIs))
	}

	if _, _, err := CompileNode(flow, &consolepb.FlowNode{
		Id: "loop", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP,
		Config: &consolepb.FlowNode_Loop{Loop: &consolepb.FlowLoopConfig{Times: 2}},
	}); err == nil {
		t.Fatalf("非请求节点不应支持单步试跑")
	}
}
