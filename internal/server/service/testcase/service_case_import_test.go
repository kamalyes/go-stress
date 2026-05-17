/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\cases\service_case_import_test.go
 * @Description: 用例导入、Swagger 定时同步与调试的网关测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/infra/gateway"
	"github.com/kamalyes/go-stress/internal/server/service/swagger"
)

const testSwaggerDoc = `{
  "openapi": "3.0.0",
  "info": {"title": "Demo", "version": "1.0"},
  "servers": [{"url": "https://api.demo.com/v1"}],
  "paths": {
    "/ping": {
      "get": {
        "operationId": "ping",
        "summary": "ping"
      }
    }
  }
}`

// newGatewayWithSettings 用给定依赖组装网关
func newGatewayWithSettings(t *testing.T, settings Settings) http.Handler {
	t.Helper()
	svc := New(settings)
	mux := gateway.NewMux(true)
	if err := consolepb.RegisterCaseServiceHandlerServer(context.Background(), mux, svc); err != nil {
		t.Fatalf("注册网关失败: %v", err)
	}
	return mux
}

// TestImportCasesZipThroughGateway zip 包走 proto bytes（JSON base64）上传导入
func TestImportCasesZipThroughGateway(t *testing.T) {
	store, handler := newTestCaseGateway(t)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("demo/config.yaml")
	if err != nil {
		t.Fatalf("创建 zip 条目失败: %v", err)
	}
	if _, err := w.Write([]byte(serviceCaseConfig)); err != nil {
		t.Fatalf("写入 zip 内容失败: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}

	rec := doJSON(t, handler, http.MethodPost, "/api/v1/cases/import", map[string]any{
		"file":     base64.StdEncoding.EncodeToString(buf.Bytes()),
		"filename": "demo.zip",
		"tags":     []string{"zip"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("zip 导入状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var result struct {
		Workspace string `json:"workspace"`
		Scanned   int    `json:"scanned"`
		Cases     []struct {
			ID     string   `json:"id"`
			Source string   `json:"source"`
			Tags   []string `json:"tags"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("解析 zip 导入响应失败: %v", err)
	}
	if len(result.Cases) != 1 || result.Cases[0].ID == "" {
		t.Fatalf("zip 导入结果异常: %s", rec.Body.String())
	}
	if result.Cases[0].Source != "zip" {
		t.Fatalf("来源应为 zip: %+v", result.Cases[0])
	}
	if _, ok := store.Get(result.Cases[0].ID); !ok {
		t.Fatal("导入的用例未落库")
	}
}

// TestImportCasesSwaggerThroughGateway Swagger 文档走 base64 导入成用例
func TestImportCasesSwaggerThroughGateway(t *testing.T) {
	_, handler := newTestCaseGateway(t)
	rec := doJSON(t, handler, http.MethodPost, "/api/v1/cases/import-swagger", map[string]any{
		"file": base64.StdEncoding.EncodeToString([]byte(testSwaggerDoc)),
		"name": "Demo 用例",
		"tags": []string{"swagger"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("Swagger 导入状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var result struct {
		Case struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Content string `json:"content"`
		} `json:"case"`
		APICount int      `json:"api_count"`
		Skipped  []string `json:"skipped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("解析 Swagger 导入响应失败: %v", err)
	}
	if result.APICount != 1 || result.Case.ID == "" || result.Case.Name != "Demo 用例" {
		t.Fatalf("Swagger 导入结果异常: %s", rec.Body.String())
	}
}

// TestSwaggerScheduleRoutes 静态路径不被 {case_id} 通配捕获，且列表、新建、同步、删除可用
func TestSwaggerScheduleRoutes(t *testing.T) {
	dir := t.TempDir()
	log := logger.NewEmptyLogger()
	store := coretestcase.NewStore(dir, log)
	schedules := swagger.NewSwaggerScheduleStore(swagger.StorePath(dir), log)
	handler := newGatewayWithSettings(t, Settings{Store: store, SwaggerSchedules: schedules})

	docServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(testSwaggerDoc))
	}))
	defer docServer.Close()

	createdCase, err := store.Create(&consolepb.CreateCaseRequest{Name: "目标用例", Content: serviceCaseConfig})
	if err != nil {
		t.Fatalf("创建用例失败: %v", err)
	}

	// 新建定时任务
	rec := doJSON(t, handler, http.MethodPost, "/api/v1/cases/swagger-schedules", map[string]any{
		"name":             "定时同步",
		"source_url":       docServer.URL + "/doc.json",
		"case_id":          createdCase.GetCase().GetId(),
		"interval_minutes": 5,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("新建定时任务状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		Schedule struct {
			ID string `json:"id"`
		} `json:"schedule"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Schedule.ID == "" {
		t.Fatalf("新建定时任务响应异常: %v body=%s", err, rec.Body.String())
	}

	// 列表：静态路径优先于 {case_id} 通配
	rec = doJSON(t, handler, http.MethodGet, "/api/v1/cases/swagger-schedules", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("定时任务列表状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Schedules []struct {
			ID string `json:"id"`
		} `json:"schedules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("解析定时任务列表失败: %v", err)
	}
	if len(listed.Schedules) != 1 || listed.Schedules[0].ID != created.Schedule.ID {
		t.Fatalf("定时任务列表异常: %s", rec.Body.String())
	}

	// 立即同步
	rec = doJSON(t, handler, http.MethodPost, "/api/v1/cases/swagger-schedules/"+created.Schedule.ID, map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("立即同步状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}

	// 删除
	rec = doJSON(t, handler, http.MethodDelete, "/api/v1/cases/swagger-schedules/"+created.Schedule.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("删除定时任务状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	if len(schedules.List()) != 0 {
		t.Fatalf("删除后仍有定时任务: %d", len(schedules.List()))
	}
}

// TestDebugCaseThroughGateway 单接口调试真实发请求，并可保存为新用例
func TestDebugCaseThroughGateway(t *testing.T) {
	store, handler := newTestCaseGateway(t)

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Reply", "yes")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()

	content := fmt.Sprintf(`protocol: http
host: %s
concurrency: 1
requests: 1
apis:
  - name: ping
    method: POST
    path: /ping
    body: '{"hello":"world"}'
`, target.URL)
	created, err := store.Create(&consolepb.CreateCaseRequest{Name: "调试用例", Content: content})
	if err != nil {
		t.Fatalf("创建用例失败: %v", err)
	}

	rec := doJSON(t, handler, http.MethodPost, "/api/v1/cases/"+created.GetCase().GetId()+"/debug", map[string]any{
		"api_name": "ping",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("调试状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var result struct {
		API       string `json:"api"`
		Method    string `json:"method"`
		Status    int    `json:"status"`
		Body      string `json:"body"`
		ElapsedMs int    `json:"elapsed_ms"`
		BodyBytes int    `json:"body_bytes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("解析调试响应失败: %v", err)
	}
	if result.API != "ping" || result.Method != "POST" || result.Status != http.StatusCreated {
		t.Fatalf("调试结果异常: %s", rec.Body.String())
	}
	if result.Body != `{"ok":true}` || result.BodyBytes == 0 {
		t.Fatalf("响应体回显异常: %s", rec.Body.String())
	}

	// 把调试请求保存成新用例
	rec = doJSON(t, handler, http.MethodPost, "/api/v1/cases/"+created.GetCase().GetId()+"/debug-save", map[string]any{
		"name":    "保存的调试用例",
		"method":  "PUT",
		"url":     target.URL + "/saved?from=debug",
		"headers": map[string]string{"X-Test": "1"},
		"body":    "payload",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("调试保存状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var saved struct {
		Case struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"case"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatalf("解析调试保存响应失败: %v", err)
	}
	if saved.Case.ID == "" || saved.Case.Name != "保存的调试用例" {
		t.Fatalf("调试保存结果异常: %s", rec.Body.String())
	}
	text, err := store.Content(saved.Case.ID)
	if err != nil || !bytes.Contains([]byte(text), []byte("/saved?from=debug")) {
		t.Fatalf("保存的用例正文异常: err=%v content=%s", err, text)
	}
}
