/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\flow_test.go
 * @Description: 积木流程核心行为测试：YAML 双向无损、全控制块编译语义、校验与单节点编译
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
	"gopkg.in/yaml.v3"
)

func parseRawConfig(t *testing.T, data []byte) *config.Config {
	t.Helper()
	cfg := &config.Config{}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		t.Fatalf("解析配置失败: %v", err)
	}
	return cfg
}

// assertConfigEqual 语义比较两份配置：经 yaml 规范化后比较，nil 与空集合等价
func assertConfigEqual(t *testing.T, want, got *config.Config, rendered []byte) {
	t.Helper()
	wantYAML, err := yaml.Marshal(want)
	if err != nil {
		t.Fatalf("序列化期望配置失败: %v", err)
	}
	gotYAML, err := yaml.Marshal(got)
	if err != nil {
		t.Fatalf("序列化实际配置失败: %v", err)
	}
	if string(wantYAML) != string(gotYAML) {
		t.Fatalf("往返后配置不一致\nwant:\n%s\ngot:\n%s\nyaml:\n%s", wantYAML, gotYAML, rendered)
	}
}

func mustParse(t *testing.T, raw string) *consolepb.Flow {
	t.Helper()
	flow, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	return flow
}

func mustRender(t *testing.T, flow *consolepb.Flow) []byte {
	t.Helper()
	out, err := Render(flow)
	if err != nil {
		t.Fatalf("Render 失败: %v", err)
	}
	return out
}

// TestParseRenderExistingCaseYAML 现有用例 YAML → Flow → YAML 无损往返
func TestParseRenderExistingCaseYAML(t *testing.T) {
	files, err := filepath.Glob("../../testutil/testserver/examples/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("未找到示例用例: %v", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("读取用例失败: %v", err)
			}
			originalCfg := parseRawConfig(t, data)
			flow, err := Parse(data)
			if err != nil {
				t.Fatalf("Parse 失败: %v", err)
			}
			if len(flow.GetNodes()) == 0 {
				t.Fatalf("现有用例应至少还原出一个请求节点")
			}
			for _, node := range flow.GetNodes() {
				if !isRequestType(node.GetType()) {
					t.Fatalf("现有用例不应出现非请求节点: %v", node.GetType())
				}
			}
			rendered := mustRender(t, flow)
			if strings.Contains(string(rendered), "\nflow:") {
				t.Fatalf("现有用例渲染不应多出 flow 扩展段:\n%s", rendered)
			}
			renderedCfg := parseRawConfig(t, rendered)
			assertConfigEqual(t, originalCfg, renderedCfg, rendered)
			flow2, err := Parse(rendered)
			if err != nil {
				t.Fatalf("二次 Parse 失败: %v", err)
			}
			if !proto.Equal(flow, flow2) {
				t.Fatalf("往返后 Flow 不一致\nflow1=%v\nflow2=%v", flow, flow2)
			}
			renderedAgain := mustRender(t, flow2)
			if string(rendered) != string(renderedAgain) {
				t.Fatalf("渲染结果不幂等\nfirst:\n%s\nsecond:\n%s", rendered, renderedAgain)
			}
		})
	}
}

const richCaseYAML = `
protocol: http
host: http://127.0.0.1:8080
concurrency: 10
requests: 50
duration: 30s
timeout: 5s
method: POST
headers:
  X-Common: common
body: '{"common":true}'
think_time:
  type: constant
  delay: 100ms
variables:
  username: alice
  retries: 3
  enabled: true
environment: dev
environments:
  dev:
    host: http://dev.local
    headers:
      X-Env: dev
    variables:
      tenant: dev-1
    secrets:
      password: secret.dev.password
http:
  http2: true
  keepalive: false
  follow_redirects: false
  max_conns_per_host: 32
  idle_conn_timeout: 45s
advanced:
  enable_retry: true
  max_retries: 2
  retry_interval: 250ms
  target_qps: 50
  max_concurrency: 40
verify:
  type: status
  expect: 200
thresholds:
  http_req_duration: [p(95)<500, p(99)<1000]
  server{metric=cpu}: [max<4]
abort_on_fail:
  enabled: true
  delay: 15s
  min_requests: 300
breakpoint:
  enabled: true
  p95: 800ms
  error_rate: 0.05
  sustain: 4s
  delay: 12s
apdex_t: 300ms
monitor:
  prometheus: http://prom.local:9090
  headers:
    Authorization: Bearer x
  metrics:
    - name: cpu
      query: sum(rate(process_cpu_seconds_total[30s]))
      unit: cores
outputs:
  - type: kafka
    brokers: [127.0.0.1:9092]
    topic: stress
    sample_rate: 0.5
notify:
  kind: dingtalk
  url: http://notify.local/hook
  on: failure
  timeout: 3s
pre_processors:
  - name: load-user
    type: sql
    connection: main
    query: SELECT id FROM users LIMIT 1
    output_variables: [user_id]
post_processors:
  - name: emit
    type: kafka
    connection: mq
    topic: events
    value: '{"ok":true}'
script:
  engine: lua
  timeout: 2s
  request: "console.log('req')"
token:
  apis: [login]
  trigger_status: [401]
  max_refresh: 2
connections:
  main:
    type: sql
    driver: postgres
    dsn: postgres://user:pass@localhost/db
    max_open_conns: 10
hook:
  timeout: 10s
  apis:
    - name: cleanup
      path: /cleanup
      method: DELETE
      depends_on: []
setup:
  timeout: 10s
  rounds: 2
  continue_on_error: true
  apis:
    - name: seed
      path: /seed
      method: POST
apis:
  - name: login
    path: /login
    method: POST
    repeat: 2
    once: false
    condition: '{{.need_login}}'
    think_time:
      type: uniform
      delay: 50ms
      range: 100ms
    headers:
      X-Api: login
    body: '{"username":"{{.username}}"}'
    verify:
      - type: status
        expect: 200
      - type: jsonpath
        jsonpath: $.data.token
        operator: ne
        expect: ""
    extractors:
      - name: token
        type: jsonpath
        jsonpath: $.data.token
        transforms:
          - function: trim
            args: [" "]
          - template: 'Bearer {{.value}}'
        default: none
  - name: query
    path: /query
    depends_on: [login]
  - name: cleanup-api
    path: /cleanup-api
    depends_on: [login, query]
`

// TestParseRenderRichCaseYAML 覆盖各类配置字段的往返无损
func TestParseRenderRichCaseYAML(t *testing.T) {
	originalCfg := parseRawConfig(t, []byte(richCaseYAML))
	flow := mustParse(t, richCaseYAML)
	if len(flow.GetNodes()) != 3 {
		t.Fatalf("请求节点数 = %d, want 3", len(flow.GetNodes()))
	}
	if len(flow.GetEdges()) != 3 {
		t.Fatalf("依赖边数 = %d, want 3", len(flow.GetEdges()))
	}
	first := flow.GetNodes()[0]
	if first.GetCondition() != "{{.need_login}}" {
		t.Fatalf("节点条件丢失: %q", first.GetCondition())
	}
	if first.GetThinkTime().GetType() != "uniform" || durOf(first.GetThinkTime().GetRange()) != 100*time.Millisecond {
		t.Fatalf("思考时间丢失: %+v", first.GetThinkTime())
	}
	httpCfg := flow.GetSettings().GetHttp()
	if httpCfg == nil || httpCfg.Keepalive == nil || *httpCfg.Keepalive || httpCfg.FollowRedirects == nil || *httpCfg.FollowRedirects {
		t.Fatalf("http 显式 false 未保留: %+v", httpCfg)
	}

	rendered := mustRender(t, flow)
	renderedCfg := parseRawConfig(t, rendered)
	assertConfigEqual(t, originalCfg, renderedCfg, rendered)
	flow2, err := Parse(rendered)
	if err != nil {
		t.Fatalf("二次 Parse 失败: %v", err)
	}
	if !proto.Equal(flow, flow2) {
		t.Fatalf("富配置往返后 Flow 不一致")
	}
}

// TestParseRenderControlBlocksYAML 控制块 YAML 往返：渲染幂等且节点不丢失
func TestParseRenderControlBlocksYAML(t *testing.T) {
	raw := `
protocol: http
host: http://example.com
concurrency: 1
requests: 10
apis:
  - name: login
    path: /login
  - name: query
    path: /query
    depends_on: [login]
flow:
  nodes:
    - id: loop1
      type: LOOP
      name: 循环3次
      depends_on: [login]
      loop:
        times: 3
    - id: wait1
      type: WAIT
      depends_on: [loop1]
      wait:
        duration: 250ms
    - id: branch1
      type: BRANCH
      depends_on: [wait1]
      branch:
        condition: '{{.flag}}'
    - id: extract1
      type: EXTRACT
      depends_on: [query]
      extract:
        name: token
        type: jsonpath
        jsonpath: $.token
    - id: assert1
      type: ASSERT
      depends_on: [extract1]
      assert:
        rules:
          - type: status
            expect: 200
    - id: set1
      type: SET_VARIABLE
      depends_on: [assert1]
      set_variable:
        tenant: dev
  edges:
    - from: login
      to: loop1
    - from: loop1
      to: wait1
    - from: wait1
      to: branch1
    - from: branch1
      to: query
    - from: query
      to: extract1
    - from: extract1
      to: assert1
    - from: assert1
      to: set1
`
	flow := mustParse(t, raw)
	if len(flow.GetNodes()) != 8 {
		t.Fatalf("节点数 = %d, want 8", len(flow.GetNodes()))
	}
	if issues := Validate(flow); len(issues) != 0 {
		t.Fatalf("流程应通过校验: %v", issuesError(issues))
	}
	firstRender := mustRender(t, flow)
	flow2, err := Parse(firstRender)
	if err != nil {
		t.Fatalf("二次 Parse 失败: %v\n%s", err, firstRender)
	}
	secondRender := mustRender(t, flow2)
	if string(firstRender) != string(secondRender) {
		t.Fatalf("控制块渲染不幂等\nfirst:\n%s\nsecond:\n%s", firstRender, secondRender)
	}
	// 控制块与条件边都应在往返后保留
	foundLoop, foundBranch := false, false
	for _, node := range flow2.GetNodes() {
		switch node.GetType() {
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP:
			foundLoop = node.GetLoop().GetTimes() == 3
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH:
			foundBranch = node.GetBranch().GetCondition() == "{{.flag}}"
		}
	}
	if !foundLoop || !foundBranch {
		t.Fatalf("控制块往返丢失 loop=%v branch=%v\n%s", foundLoop, foundBranch, firstRender)
	}
}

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

// TestMigrateLegacyAddsFlowSection 旧用例迁移：补出 flow 段且解析语义不变、迁移幂等
func TestMigrateLegacyAddsFlowSection(t *testing.T) {
	legacy := []byte(`protocol: http
host: http://example.com
concurrency: 2
requests: 5
apis:
  - name: login
    path: /login
  - name: query
    path: /query
    depends_on: [login]
`)
	before, err := Parse(legacy)
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	migrated, changed, err := MigrateLegacy(legacy)
	if err != nil || !changed {
		t.Fatalf("旧用例应被迁移: changed=%v err=%v", changed, err)
	}
	if !strings.Contains(string(migrated), "\nflow:") || !strings.Contains(string(migrated), "layout: apis") {
		t.Fatalf("迁移结果缺少 flow 段:\n%s", migrated)
	}
	after, err := Parse(migrated)
	if err != nil {
		t.Fatalf("迁移结果解析失败: %v", err)
	}
	if !proto.Equal(before, after) {
		t.Fatalf("迁移前后流程 IR 不一致\nbefore=%v\nafter=%v\n%s", before, after, migrated)
	}
	if _, changed, err := MigrateLegacy(migrated); err != nil || changed {
		t.Fatalf("已迁移用例不应重复迁移: changed=%v err=%v", changed, err)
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

// TestKafkaRedisProtocolNodes Kafka/Redis 用例还原成对应协议积木并可无损往返与编译
func TestKafkaRedisProtocolNodes(t *testing.T) {
	cases := []struct {
		name     string
		content  string
		wantType consolepb.FlowNodeType
		check    func(t *testing.T, flow *consolepb.Flow, cfg *config.Config)
	}{
		{
			name: "kafka_single",
			content: `protocol: kafka
concurrency: 2
duration: 5s
topic: stream.facts.direct
key: "a-{{randomInt 1 10}}"
body: '{"x":1}'
kafka:
  brokers: ["127.0.0.1:9092"]
  acks: all
  idempotent: true
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if cfg.Protocol != config.ProtocolKafka {
					t.Fatalf("协议应为 kafka，实际 %s", cfg.Protocol)
				}
				if cfg.Kafka == nil || len(cfg.Kafka.Brokers) != 1 || cfg.Kafka.Brokers[0] != "127.0.0.1:9092" {
					t.Fatalf("Kafka 连接配置丢失: %+v", cfg.Kafka)
				}
				if cfg.Topic != "stream.facts.direct" {
					t.Fatalf("顶层 topic 丢失: %q", cfg.Topic)
				}
				if len(cfg.APIs) != 1 || cfg.APIs[0].Topic != "stream.facts.direct" || cfg.APIs[0].Key == "" {
					t.Fatalf("Kafka 请求节点字段丢失: %+v", cfg.APIs)
				}
			},
		},
		{
			name: "kafka_apis",
			content: `protocol: kafka
concurrency: 2
duration: 5s
kafka:
  brokers: ["127.0.0.1:9092"]
apis:
  - name: direct_message
    topic: stream.facts.direct
    key: "a"
    body: '{"x":1}'
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if len(cfg.APIs) != 1 || cfg.APIs[0].Topic != "stream.facts.direct" || cfg.APIs[0].Key != "a" {
					t.Fatalf("Kafka API 字段丢失: %+v", cfg.APIs)
				}
			},
		},
		{
			name: "redis_single",
			content: `protocol: redis
concurrency: 2
duration: 5s
command: "SET k v EX 60"
args: ["extra"]
redis:
  addr: 127.0.0.1:6379
  pool_size: 200
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if cfg.Protocol != config.ProtocolRedis {
					t.Fatalf("协议应为 redis，实际 %s", cfg.Protocol)
				}
				if cfg.Redis == nil || cfg.Redis.Addr != "127.0.0.1:6379" || cfg.Redis.PoolSize != 200 {
					t.Fatalf("Redis 连接配置丢失: %+v", cfg.Redis)
				}
				if len(cfg.APIs) != 1 || cfg.APIs[0].Command != "SET k v EX 60" || len(cfg.APIs[0].Args) != 1 {
					t.Fatalf("Redis 命令字段丢失: %+v", cfg.APIs)
				}
			},
		},
		{
			name: "redis_apis",
			content: `protocol: redis
concurrency: 2
requests: 1
redis:
  addr: 127.0.0.1:6379
apis:
  - name: set_key
    command: SET k v
    args: ["x"]
`,
			wantType: consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND,
			check: func(t *testing.T, flow *consolepb.Flow, cfg *config.Config) {
				if len(cfg.APIs) != 1 || cfg.APIs[0].Command != "SET k v" || len(cfg.APIs[0].Args) != 1 {
					t.Fatalf("Redis API 字段丢失: %+v", cfg.APIs)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			originalCfg := parseRawConfig(t, []byte(tc.content))
			flow, err := Parse([]byte(tc.content))
			if err != nil {
				t.Fatalf("Parse 失败: %v", err)
			}
			if len(flow.GetNodes()) != 1 || flow.GetNodes()[0].GetType() != tc.wantType {
				t.Fatalf("节点类型不符: %+v", flow.GetNodes())
			}
			rendered := mustRender(t, flow)
			assertConfigEqual(t, originalCfg, parseRawConfig(t, rendered), rendered)
			flow2, err := Parse(rendered)
			if err != nil {
				t.Fatalf("二次 Parse 失败: %v", err)
			}
			if !proto.Equal(flow, flow2) {
				t.Fatalf("往返后 Flow 不一致\nflow1=%v\nflow2=%v", flow, flow2)
			}
			cfg, err := Compile(flow)
			if err != nil {
				t.Fatalf("Compile 失败: %v", err)
			}
			tc.check(t, flow, cfg)
		})
	}
}

// TestMigrateLegacyKafkaRedis Kafka/Redis 用例迁移后语义不变且幂等
func TestMigrateLegacyKafkaRedis(t *testing.T) {
	content := `protocol: kafka
concurrency: 2
duration: 5s
topic: stream.facts.direct
key: "a"
body: '{"x":1}'
kafka:
  brokers: ["127.0.0.1:9092"]
`
	before, err := Parse([]byte(content))
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	migrated, changed, err := MigrateLegacy([]byte(content))
	if err != nil || !changed {
		t.Fatalf("Kafka 用例应被迁移: changed=%v err=%v", changed, err)
	}
	after, err := Parse(migrated)
	if err != nil {
		t.Fatalf("迁移结果解析失败: %v", err)
	}
	if !proto.Equal(before, after) {
		t.Fatalf("迁移前后流程 IR 不一致\nbefore=%v\nafter=%v\n%s", before, after, migrated)
	}
	if _, changed, err := MigrateLegacy(migrated); err != nil || changed {
		t.Fatalf("已迁移用例不应重复迁移: changed=%v err=%v", changed, err)
	}
}
