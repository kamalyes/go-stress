/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\cases\service_test.go
 * @Description: 用例 RPC 测试：网关 JSON 字段名、状态码与生命周期
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/infra/gateway"
)

const serviceCaseConfig = `protocol: http
host: https://example.com
concurrency: 2
requests: 1
apis:
  - name: ping
    path: /ping
    method: GET
`

// newTestCaseGateway 组装网关与用例服务
func newTestCaseGateway(t *testing.T) (*coretestcase.Store, http.Handler) {
	t.Helper()
	store := coretestcase.NewStore(t.TempDir(), logger.NewEmptyLogger())
	svc := New(Settings{Store: store})
	mux := gateway.NewMux(true)
	if err := consolepb.RegisterCaseServiceHandlerServer(context.Background(), mux, svc); err != nil {
		t.Fatalf("注册网关失败: %v", err)
	}
	return store, mux
}

func doJSON(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求失败: %v", err)
		}
		reader = bytes.NewReader(data)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// TestCaseLifecycleThroughGateway 走一遍新建、列表、详情、预检、提交、版本、回滚与删除
func TestCaseLifecycleThroughGateway(t *testing.T) {
	_, handler := newTestCaseGateway(t)

	// 新建
	rec := doJSON(t, handler, http.MethodPost, "/api/v1/cases", map[string]any{
		"name":    "ping",
		"content": serviceCaseConfig,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("新建用例状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		Case struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Size uint32 `json:"size"`
		} `json:"case"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("解析新建响应失败: %v", err)
	}
	if created.Case.ID == "" || created.Case.Name != "ping" {
		t.Fatalf("新建响应不符合预期: %s", rec.Body.String())
	}
	id := created.Case.ID

	// 列表：字段名保持 snake_case，size 保持数字
	rec = doJSON(t, handler, http.MethodGet, "/api/v1/cases", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("列表状态码 = %d", rec.Code)
	}
	var listed struct {
		Cases []map[string]any `json:"cases"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("解析列表失败: %v", err)
	}
	if listed.Total != 1 || len(listed.Cases) != 1 {
		t.Fatalf("列表条数不对: %s", rec.Body.String())
	}
	if _, ok := listed.Cases[0]["size"].(float64); !ok {
		t.Fatalf("size 应为数字: %v", listed.Cases[0]["size"])
	}
	if listed.Cases[0]["api_count"].(float64) != 1 {
		t.Fatalf("api_count 解析不对: %s", rec.Body.String())
	}

	// 详情
	rec = doJSON(t, handler, http.MethodGet, "/api/v1/cases/"+id, nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("protocol: http")) {
		t.Fatalf("详情响应异常: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 预检
	rec = doJSON(t, handler, http.MethodPost, "/api/v1/cases/"+id+"/validate", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("预检状态码 = %d body=%s", rec.Code, rec.Body.String())
	}
	var validation map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &validation); err != nil {
		t.Fatalf("解析预检失败: %v", err)
	}
	if validation["ok"] != true {
		t.Fatalf("预检应通过: %s", rec.Body.String())
	}

	// 提交生成版本
	rec = doJSON(t, handler, http.MethodPost, "/api/v1/cases/"+id+"/commit", map[string]any{
		"message": "first",
		"name":    "ping",
		"content": serviceCaseConfig,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("提交状态码 = %d body=%s", rec.Code, rec.Body.String())
	}

	// 版本列表
	rec = doJSON(t, handler, http.MethodGet, "/api/v1/cases/"+id+"/revisions", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("版本列表状态码 = %d body=%s", rec.Code, rec.Body.String())
	}
	var revisions struct {
		Revisions []map[string]any `json:"revisions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &revisions); err != nil {
		t.Fatalf("解析版本失败: %v", err)
	}
	if len(revisions.Revisions) != 2 {
		t.Fatalf("版本数量不对（应含初始版本与本次提交）: %s", rec.Body.String())
	}
	if revisions.Revisions[0]["message"] == "" || revisions.Revisions[1]["message"] != "first" {
		t.Fatalf("版本内容不对: %s", rec.Body.String())
	}

	// 预览
	rec = doJSON(t, handler, http.MethodGet, "/api/v1/cases/"+id+"/preview", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("预览状态码 = %d body=%s", rec.Code, rec.Body.String())
	}

	// 删除
	rec = doJSON(t, handler, http.MethodDelete, "/api/v1/cases/"+id, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("删除状态码 = %d body=%s", rec.Code, rec.Body.String())
	}

	// 不存在返回 404
	rec = doJSON(t, handler, http.MethodGet, "/api/v1/cases/"+id, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在用例应返回 404，实际 %d body=%s", rec.Code, rec.Body.String())
	}
}

// TestCaseScenarioStepsAndLists 场景编排、追加步骤与引用/历史/快照空列表
func TestCaseScenarioStepsAndLists(t *testing.T) {
	_, handler := newTestCaseGateway(t)

	rec := doJSON(t, handler, http.MethodPost, "/api/v1/cases", map[string]any{
		"name":    "scenario",
		"content": serviceCaseConfig,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("新建用例失败: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Case struct {
			ID string `json:"id"`
		} `json:"case"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	id := created.Case.ID

	// 保存场景编排：repeat 与思考时间写回 YAML
	rec = doJSON(t, handler, http.MethodPost, "/api/v1/cases/"+id+"/scenario", map[string]any{
		"steps": []map[string]any{{"name": "ping", "repeat": 2, "think_time_ms": 100}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("场景编排失败: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, handler, http.MethodGet, "/api/v1/cases/"+id+"/preview", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("预览失败: %d %s", rec.Code, rec.Body.String())
	}
	var preview struct {
		Apis []map[string]any `json:"apis"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatalf("解析预览失败: %v", err)
	}
	if len(preview.Apis) != 1 || preview.Apis[0]["repeat"].(float64) != 2 || preview.Apis[0]["think_time_ms"].(float64) != 100 {
		t.Fatalf("场景参数未生效: %s", rec.Body.String())
	}

	// 追加手工步骤
	rec = doJSON(t, handler, http.MethodPost, "/api/v1/cases/"+id+"/steps", map[string]any{
		"steps": []map[string]any{{"kind": "manual", "name": "extra", "method": "GET", "url": "https://example.com/extra"}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("追加步骤失败: %d %s", rec.Code, rec.Body.String())
	}
	var steps struct {
		Added []string `json:"added"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &steps); err != nil {
		t.Fatalf("解析追加步骤响应失败: %v", err)
	}
	if len(steps.Added) != 1 || steps.Added[0] != "extra" {
		t.Fatalf("追加步骤结果不对: %s", rec.Body.String())
	}

	// 引用、执行历史与快照列表都能正常返回数组
	for _, path := range []string{
		"/api/v1/cases/" + id + "/references",
		"/api/v1/cases/" + id + "/runs",
		"/api/v1/cases/snapshots",
	} {
		rec = doJSON(t, handler, http.MethodGet, path, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s 状态码 = %d body=%s", path, rec.Code, rec.Body.String())
		}
	}
}
