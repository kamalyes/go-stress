/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\yaml_edit_test.go
 * @Description: 旧场景编排接口收敛到 Flow IR 与存量用例迁移行为测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	coreflow "github.com/kamalyes/go-stress/internal/core/flow"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

const flowScenarioYAML = `protocol: http
host: http://127.0.0.1:8080
concurrency: 2
requests: 10
apis:
  - name: login
    path: /login
    method: POST
  - name: query
    path: /query
    method: GET
    depends_on: [login]
flow:
  nodes:
    - id: wait1
      type: WAIT
      depends_on: [login]
      wait:
        duration: 100ms
  edges:
    - from: login
      to: wait1
`

// TestImportSwaggerWithoutHostIntoDefinitions 文档没有 host/servers 时也能导入接口定义
func TestImportSwaggerWithoutHostIntoDefinitions(t *testing.T) {
	store := newTestStore(t)
	defs := apidef.NewAPIDefStore(repo.NewFileDocument(""), logger.NewEmptyLogger())
	doc := `{"swagger":"2.0","info":{"title":"无域名文档"},"paths":{"/users/{id}":{"get":{}}}}`
	out, err := store.ImportSwagger(&consolepb.ImportCasesSwaggerRequest{
		File:   []byte(doc),
		Target: "definition",
		Name:   "demo",
	}, defs)
	if err != nil {
		t.Fatalf("缺少 host 导入定义失败: %v", err)
	}
	if out.GetCreated() != 1 {
		t.Fatalf("应创建 1 条定义: %+v", out)
	}
	list := defs.List()
	if len(list) != 1 {
		t.Fatalf("定义数量不符: %d", len(list))
	}
	if list[0].Path != "/users/{id}" {
		t.Fatalf("路径未保留: %s", list[0].Path)
	}
	if list[0].Host != "" {
		t.Fatalf("缺少 host 时基础地址应为空: %s", list[0].Host)
	}
	api := list[0].ToAPIConfig()
	if api.URL != "/users/{id}" {
		t.Fatalf("相对路径应保持可预览: %s", api.URL)
	}
}

// TestAPIDefinitionEnhancedCapabilities 定义保存并展开基础地址、思考时间、处理器与脚本
func TestAPIDefinitionEnhancedCapabilities(t *testing.T) {
	defs := apidef.NewAPIDefStore(repo.NewFileDocument(""), logger.NewEmptyLogger())
	enabled := true
	def, err := defs.Create(apidef.APIDefInput{
		Name:   "查询用户",
		Method: "GET",
		Host:   "https://api.example.com/",
		Path:   "/users/{id}",
		Rest:   []apidef.DefKV{{Key: "id", Value: "42"}},
		ThinkTime: &config.ThinkTimeConfig{
			Type:  config.ThinkTimeConstant,
			Delay: time.Second,
		},
		PreProcessors: []config.ProcessorConfig{{Type: config.ProcessorType("sql"), Enabled: &enabled, Connection: "db", Query: "select 1"}},
		Script:        &config.ScriptConfig{Engine: "js", Request: "console.log(1)"},
	})
	if err != nil {
		t.Fatalf("创建定义失败: %v", err)
	}
	api := def.ToAPIConfig()
	if api.URL != "https://api.example.com/users/42" {
		t.Fatalf("基础地址与路径未拼接: %s", api.URL)
	}
	if api.ThinkTime == nil || api.ThinkTime.Delay != time.Second {
		t.Fatalf("思考时间丢失: %+v", api.ThinkTime)
	}
	if len(api.PreProcessors) != 1 || api.Script == nil || api.Script.Request == "" {
		t.Fatalf("处理器或脚本丢失: %+v %+v", api.PreProcessors, api.Script)
	}
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	return NewStore(t.TempDir(), logger.NewEmptyLogger())
}

func TestSaveScenarioConvergesToFlowIR(t *testing.T) {
	store := newTestStore(t)
	created, err := store.Create(&consolepb.CreateCaseRequest{Name: "scenario", Content: flowScenarioYAML})
	if err != nil {
		t.Fatalf("创建用例失败: %v", err)
	}
	id := created.GetCase().GetId()

	resp, err := store.SaveScenario(&consolepb.ScenarioSaveRequest{
		CaseId:      id,
		LinkDepends: true,
		Steps: []*consolepb.CaseScenarioStep{
			{Name: "query", Repeat: 2, ThinkTimeMs: 150, Once: true, Condition: "{{.ok}}"},
			{Name: "login", Repeat: 1},
		},
	})
	if err != nil {
		t.Fatalf("SaveScenario 失败: %v", err)
	}
	if resp.GetRevision() == nil {
		t.Fatalf("应生成新版本")
	}
	content, err := store.Content(id)
	if err != nil {
		t.Fatalf("读取正文失败: %v", err)
	}
	if !strings.Contains(content, "flow:") || !strings.Contains(content, "WAIT") {
		t.Fatalf("保存后应保留 flow 扩展段与控制块:\n%s", content)
	}
	parsed, err := coreflow.Parse([]byte(content))
	if err != nil {
		t.Fatalf("解析保存结果失败: %v", err)
	}
	var order []string
	var queryNode, loginNode, waitNode *consolepb.FlowNode
	for _, node := range parsed.GetNodes() {
		switch node.GetType() {
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST:
			order = append(order, node.GetName())
			switch node.GetName() {
			case "query":
				queryNode = node
			case "login":
				loginNode = node
			}
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT:
			waitNode = node
		}
	}
	if len(order) != 2 || order[0] != "query" || order[1] != "login" {
		t.Fatalf("请求节点顺序未按步骤重排: %v", order)
	}
	req, err := coreflow.RequestConfigOfNode(queryNode)
	if err != nil {
		t.Fatalf("读取请求配置失败: %v", err)
	}
	if req.GetRepeat() != 2 || !req.GetOnce() {
		t.Fatalf("控制器字段未写入: repeat=%d once=%v", req.GetRepeat(), req.GetOnce())
	}
	if queryNode.GetCondition() != "{{.ok}}" {
		t.Fatalf("条件未写入: %q", queryNode.GetCondition())
	}
	if queryNode.GetThinkTime().GetDelay().AsDuration().Milliseconds() != 150 {
		t.Fatalf("思考时间未写入: %+v", queryNode.GetThinkTime())
	}
	if len(loginNode.GetDependsOn()) != 1 || loginNode.GetDependsOn()[0] != "query" {
		t.Fatalf("串联依赖未写入: %v", loginNode.GetDependsOn())
	}
	if waitNode == nil {
		t.Fatalf("控制块丢失")
	}
}

func TestAddStepsConvergesToFlowIR(t *testing.T) {
	store := newTestStore(t)
	defs := apidef.NewAPIDefStore(repo.NewFileDocument(""), logger.NewEmptyLogger())
	def, err := defs.Create(apidef.APIDefInput{Name: "from-def", Module: "demo", Method: "POST", Path: "/def"})
	if err != nil {
		t.Fatalf("创建接口定义失败: %v", err)
	}
	created, err := store.Create(&consolepb.CreateCaseRequest{Name: "steps", Content: testCaseConfig})
	if err != nil {
		t.Fatalf("创建用例失败: %v", err)
	}
	id := created.GetCase().GetId()

	resp, err := store.AddSteps(&consolepb.AddCaseStepsRequest{
		CaseId:      id,
		LinkDepends: true,
		Steps: []*consolepb.CaseStepInput{
			{Kind: "manual", Name: "ping", Method: "GET", Url: "http://example.com/ping2"},
			{Kind: "def", Ref: def.ID},
		},
	}, defs)
	if err != nil {
		t.Fatalf("AddSteps 失败: %v", err)
	}
	if len(resp.GetAdded()) != 2 {
		t.Fatalf("应添加 2 个步骤: %v", resp.GetAdded())
	}
	content, err := store.Content(id)
	if err != nil {
		t.Fatalf("读取正文失败: %v", err)
	}
	parsed, err := coreflow.Parse([]byte(content))
	if err != nil {
		t.Fatalf("解析保存结果失败: %v", err)
	}
	if len(parsed.GetNodes()) != 3 {
		t.Fatalf("节点数 = %d, want 3", len(parsed.GetNodes()))
	}
	names := []string{}
	for _, node := range parsed.GetNodes() {
		names = append(names, node.GetName())
	}
	if names[0] != "ping" || names[1] != "ping-2" || names[2] != "from-def" {
		t.Fatalf("追加节点命名或顺序不符: %v", names)
	}
	last := parsed.GetNodes()[2]
	if len(last.GetDependsOn()) != 1 || last.GetDependsOn()[0] != "ping-2" {
		t.Fatalf("追加节点未串联依赖: %v", last.GetDependsOn())
	}
	if issues := coreflow.Validate(parsed); len(issues) != 0 {
		t.Fatalf("追加后的流程应合法: %+v", issues)
	}
}

func TestCreateFromDefsConvergesToFlowIR(t *testing.T) {
	store := newTestStore(t)
	defs := apidef.NewAPIDefStore(repo.NewFileDocument(""), logger.NewEmptyLogger())
	first, err := defs.Create(apidef.APIDefInput{Name: "login", Module: "demo", Method: "POST", Path: "/login"})
	if err != nil {
		t.Fatalf("创建定义失败: %v", err)
	}
	second, err := defs.Create(apidef.APIDefInput{Name: "query", Module: "demo", Method: "GET", Path: "/query"})
	if err != nil {
		t.Fatalf("创建定义失败: %v", err)
	}
	resp, err := store.CreateFromDefs(defs, &consolepb.CreateCaseFromDefsRequest{
		DefIds: []string{first.ID, second.ID},
		Name:   "from defs",
	})
	if err != nil {
		t.Fatalf("CreateFromDefs 失败: %v", err)
	}
	if resp.GetApis() != 2 {
		t.Fatalf("接口数 = %d, want 2", resp.GetApis())
	}
	content, err := store.Content(resp.GetCase().GetId())
	if err != nil {
		t.Fatalf("读取正文失败: %v", err)
	}
	parsed, err := coreflow.Parse([]byte(content))
	if err != nil {
		t.Fatalf("解析保存结果失败: %v", err)
	}
	if len(parsed.GetNodes()) != 2 || parsed.GetNodes()[0].GetName() != "login" || parsed.GetNodes()[1].GetName() != "query" {
		t.Fatalf("生成节点不符: %+v", parsed.GetNodes())
	}
	if len(parsed.GetNodes()[1].GetDependsOn()) != 1 || parsed.GetNodes()[1].GetDependsOn()[0] != "login" {
		t.Fatalf("生成节点未串联依赖: %v", parsed.GetNodes()[1].GetDependsOn())
	}
	if issues := coreflow.Validate(parsed); len(issues) != 0 {
		t.Fatalf("生成的流程应合法: %+v", issues)
	}
}

func TestMigrateLegacyCaseOnLoad(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir, logger.NewEmptyLogger())
	created, err := store.Create(&consolepb.CreateCaseRequest{Name: "legacy", Content: testCaseConfig})
	if err != nil {
		t.Fatalf("创建用例失败: %v", err)
	}
	id := created.GetCase().GetId()
	before := store.List()
	if len(before) != 1 {
		t.Fatalf("用例数不符")
	}

	// 重启加载：没有 flow 段的旧用例应自动迁移，并留存一条新版本
	reloaded := NewStore(dir, logger.NewEmptyLogger())
	content, err := reloaded.Content(id)
	if err != nil {
		t.Fatalf("读取迁移后正文失败: %v", err)
	}
	if !strings.Contains(content, "flow:") {
		t.Fatalf("旧用例应迁移出 flow 扩展段:\n%s", content)
	}
	parsed, err := coreflow.Parse([]byte(content))
	if err != nil {
		t.Fatalf("迁移后正文解析失败: %v", err)
	}
	if len(parsed.GetNodes()) != 1 || parsed.GetNodes()[0].GetName() != "ping" {
		t.Fatalf("迁移后节点丢失: %+v", parsed.GetNodes())
	}
	revisions, err := reloaded.Revisions(id)
	if err != nil || len(revisions) != 2 {
		t.Fatalf("迁移应新增 1 条版本（初始版本+迁移版本）: %v err=%v", revisions, err)
	}
	if !strings.Contains(revisions[1].Message, "迁移") {
		t.Fatalf("迁移版本说明不符: %+v", revisions[1])
	}

	// 再次重启：已带 flow 段，不再重复迁移
	again := NewStore(dir, logger.NewEmptyLogger())
	revisions, err = again.Revisions(id)
	if err != nil || len(revisions) != 2 {
		t.Fatalf("已迁移用例不应重复写入版本: %v err=%v", revisions, err)
	}
}
