/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\flow\service_test.go
 * @Description: 积木流程 RPC 测试：网关取数、保存版本、校验、编译与单步试跑
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreflow "github.com/kamalyes/go-stress/internal/core/flow"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/infra/gateway"
)

const flowCaseYAML = `protocol: http
host: http://127.0.0.1:3000
concurrency: 2
requests: 5
timeout: 5s
apis:
  - name: login
    path: /api/login
    method: POST
    body: '{"username":"demo"}'
    extractors:
      - name: token
        type: jsonpath
        jsonpath: $.data.token
  - name: query
    path: /api/query
    method: GET
    depends_on: [login]
`

func newFlowService(t *testing.T) (*Service, *coretestcase.Store) {
	t.Helper()
	store := coretestcase.NewStore(t.TempDir(), logger.NewEmptyLogger())
	return New(Settings{Store: store, Logger: logger.NewEmptyLogger()}), store
}

func createFlowCase(t *testing.T, store *coretestcase.Store, content string) string {
	t.Helper()
	resp, err := store.Create(&consolepb.CreateCaseRequest{Name: "flow-case", Content: content})
	if err != nil {
		t.Fatalf("创建用例失败: %v", err)
	}
	id := resp.GetCase().GetId()
	if id == "" {
		t.Fatalf("创建用例未返回 ID")
	}
	return id
}

func TestFlowGetGatewaySmoke(t *testing.T) {
	svc, store := newFlowService(t)
	caseID := createFlowCase(t, store, flowCaseYAML)

	mux := gateway.NewMux(true)
	if err := consolepb.RegisterFlowServiceHandlerServer(context.Background(), mux, svc); err != nil {
		t.Fatalf("注册网关失败: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/cases/"+caseID+"/flow", nil)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("FlowGet 状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Flow struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Nodes []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"nodes"`
		} `json:"flow"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if got.Flow.ID != caseID || got.Flow.Name != "flow-case" || len(got.Flow.Nodes) != 2 {
		t.Fatalf("FlowGet 响应不符: %s", rec.Body.String())
	}
	if got.Flow.Nodes[0].Name != "login" || got.Flow.Nodes[1].Name != "query" {
		t.Fatalf("请求节点顺序不符: %s", rec.Body.String())
	}

	// 校验接口：非法流程返回 ok=false
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/flows/validate", bytes.NewReader([]byte(`{"flow":{"nodes":[{"id":"a","type":"FLOW_NODE_TYPE_LOOP"}]}}`)))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("FlowValidate 状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var validateResp struct {
		Ok     bool `json:"ok"`
		Issues []struct {
			Message string `json:"message"`
		} `json:"issues"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &validateResp); err != nil {
		t.Fatalf("解析校验响应失败: %v", err)
	}
	if validateResp.Ok || len(validateResp.Issues) == 0 {
		t.Fatalf("非法流程应校验失败: %s", rec.Body.String())
	}
}

const loopCaseYAML = `protocol: http
host: http://127.0.0.1:3000
concurrency: 2
requests: 5
apis:
  - name: login
    path: /api/login
  - name: query
    path: /api/query
flow:
  nodes:
    - id: loop1
      type: LOOP
      depends_on: [login]
      loop:
        times: 3
  edges:
    - from: login
      to: loop1
    - from: loop1
      to: query
`

func TestFlowSavePersistsControlBlocksAndRevisions(t *testing.T) {
	svc, store := newFlowService(t)
	caseID := createFlowCase(t, store, flowCaseYAML)

	parsed, err := coreflow.Parse([]byte(loopCaseYAML))
	if err != nil {
		t.Fatalf("解析流程失败: %v", err)
	}
	resp, err := svc.FlowSave(context.Background(), &consolepb.FlowSaveRequest{
		CaseId:  caseID,
		Flow:    parsed,
		Message: "加入循环块",
	})
	if err != nil {
		t.Fatalf("FlowSave 失败: %v", err)
	}
	if resp.GetCase() == nil || resp.GetRevision() == nil {
		t.Fatalf("FlowSave 应返回用例信息与版本")
	}
	if resp.GetRevision().GetMessage() != "加入循环块" {
		t.Fatalf("提交说明不符: %+v", resp.GetRevision())
	}
	content, err := store.Content(caseID)
	if err != nil {
		t.Fatalf("读取用例正文失败: %v", err)
	}
	if !strings.Contains(content, "LOOP") || !strings.Contains(content, "times: 3") {
		t.Fatalf("保存后的正文应包含控制块:\n%s", content)
	}

	got, err := svc.FlowGet(context.Background(), &consolepb.FlowGetRequest{CaseId: caseID})
	if err != nil {
		t.Fatalf("FlowGet 失败: %v", err)
	}
	foundLoop := false
	for _, node := range got.GetFlow().GetNodes() {
		if node.GetType() == consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP && node.GetLoop().GetTimes() == 3 {
			foundLoop = true
		}
	}
	if !foundLoop {
		t.Fatalf("FlowGet 应还原 LOOP 节点: %+v", got.GetFlow().GetNodes())
	}

	// 编译接口与保存结果一致：query 应继承 repeat=3
	compiled, err := svc.FlowCompile(context.Background(), &consolepb.FlowCompileRequest{Flow: got.GetFlow()})
	if err != nil {
		t.Fatalf("FlowCompile 失败: %v", err)
	}
	if !strings.Contains(compiled.GetYaml(), "repeat: 3") {
		t.Fatalf("编译结果应包含 repeat: 3:\n%s", compiled.GetYaml())
	}
	if !strings.Contains(compiled.GetJson(), `"repeat": 3`) {
		t.Fatalf("编译 JSON 应包含 repeat: 3: %+v", compiled.GetJson())
	}
}

func TestFlowValidateAndCompileErrors(t *testing.T) {
	svc, _ := newFlowService(t)

	resp, err := svc.FlowValidate(context.Background(), &consolepb.FlowValidateRequest{Content: loopCaseYAML})
	if err != nil {
		t.Fatalf("FlowValidate 失败: %v", err)
	}
	if !resp.GetOk() || len(resp.GetIssues()) != 0 {
		t.Fatalf("合法流程应通过校验: %+v", resp.GetIssues())
	}

	// 语法错误正文返回 ok=false 与 issue，而不是 RPC 异常
	badResp, err := svc.FlowValidate(context.Background(), &consolepb.FlowValidateRequest{Content: "apis: [not-a-map"})
	if err != nil {
		t.Fatalf("语法错误应返回 issues 而非错误: %v", err)
	}
	if badResp.GetOk() || len(badResp.GetIssues()) == 0 {
		t.Fatalf("非法正文应返回 issue: %+v", badResp)
	}

	// 不存在的用例
	if _, err := svc.FlowSave(context.Background(), &consolepb.FlowSaveRequest{CaseId: "missing", Flow: mustParseFlow(t, loopCaseYAML)}); err == nil {
		t.Fatalf("保存不存在的用例应失败")
	}
	// 条件冲突导致编译失败
	conflictFlow := mustParseFlow(t, loopCaseYAML)
	for _, node := range conflictFlow.GetNodes() {
		if node.GetName() == "query" {
			node.Condition = "{{.own}}"
		}
		if node.GetType() == consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP {
			node.Condition = "{{.loop}}"
		}
	}
	if _, err := svc.FlowCompile(context.Background(), &consolepb.FlowCompileRequest{Flow: conflictFlow}); err == nil || !strings.Contains(err.Error(), "条件") {
		t.Fatalf("条件冲突应编译失败，实际 err=%v", err)
	}
}

func mustParseFlow(t *testing.T, raw string) *consolepb.Flow {
	t.Helper()
	flow, err := coreflow.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("解析流程失败: %v", err)
	}
	return flow
}

func TestFlowDebugNodeReusesDebugEngine(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/login" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"token":"token-123"}}`))
	}))
	defer server.Close()

	svc, store := newFlowService(t)
	caseYAML := strings.Replace(flowCaseYAML, "http://127.0.0.1:3000", server.URL, 1)
	caseID := createFlowCase(t, store, caseYAML)

	flow := mustParseFlow(t, caseYAML)
	var loginNode *consolepb.FlowNode
	for _, node := range flow.GetNodes() {
		if node.GetName() == "login" {
			loginNode = node
		}
	}
	if loginNode == nil {
		t.Fatalf("未找到 login 节点")
	}
	resp, err := svc.FlowDebugNode(context.Background(), &consolepb.FlowDebugNodeRequest{
		CaseId: caseID,
		Node:   loginNode,
	})
	if err != nil {
		t.Fatalf("FlowDebugNode 失败: %v", err)
	}
	if resp.GetResult().GetStatus() != 200 || resp.GetResult().GetError() != "" {
		t.Fatalf("单步试跑结果不符: %+v", resp.GetResult())
	}
	if resp.GetVariables()["token"] != "token-123" {
		t.Fatalf("提取变量未回填: %+v", resp.GetVariables())
	}

	// 非请求节点试跑返回参数错误
	_, err = svc.FlowDebugNode(context.Background(), &consolepb.FlowDebugNodeRequest{
		Node: &consolepb.FlowNode{
			Id: "loop1", Type: consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP,
			Config: &consolepb.FlowNode_Loop{Loop: &consolepb.FlowLoopConfig{Times: 2}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "暂不支持单步试跑") {
		t.Fatalf("非请求节点试跑应报错，实际 err=%v", err)
	}
}
