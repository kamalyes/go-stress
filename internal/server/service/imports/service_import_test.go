/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\server\service\imports\service_import_test.go
 * @Description: 导入工具箱 Postman 解析与导出测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package imports

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/repository"
)

const testPostmanSource = `{
  "info": {"name": "Toolbox Demo", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "variable": [{"key": "baseUrl", "value": "https://api.demo.com"}],
  "item": [
    {
      "name": "Ping",
      "request": {
        "method": "GET",
        "url": {"raw": "{{baseUrl}}/ping", "host": ["{{baseUrl}}"], "path": ["ping"]}
      }
    }
  ]
}`

// TestPostmanToolboxAnalyzeAndBuild 工具箱解析与生成配置
func TestPostmanToolboxAnalyzeAndBuild(t *testing.T) {
	svc := New(Settings{Logger: logger.NewEmptyLogger()})
	analysis, err := svc.PostmanAnalyze(context.Background(), &consolepb.PostmanAnalyzeRequest{Source: testPostmanSource})
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if analysis.GetTitle() != "Toolbox Demo" || analysis.GetBaseUrl() != "https://api.demo.com" {
		t.Fatalf("解析结果异常: %+v", analysis)
	}
	if len(analysis.GetRequests()) != 1 || analysis.GetRequests()[0].GetMethod() != "GET" {
		t.Fatalf("请求列表异常: %+v", analysis.GetRequests())
	}
	built, err := svc.PostmanBuild(context.Background(), &consolepb.PostmanBuildRequest{Source: testPostmanSource})
	if err != nil {
		t.Fatalf("生成配置失败: %v", err)
	}
	if built.GetApiCount() != 1 || !strings.Contains(built.GetYaml(), "/ping") {
		t.Fatalf("生成配置异常: %+v", built)
	}
	imported, err := svc.PostmanImport(context.Background(), &consolepb.PostmanImportWizardRequest{Source: testPostmanSource})
	if err != nil || imported.GetApiCount() != 1 {
		t.Fatalf("直接导入异常: %v %+v", err, imported)
	}
}

// TestExportCaseAndDefinitions 用例与接口定义均可导出 Postman / OpenAPI 3
func TestExportCaseAndDefinitions(t *testing.T) {
	store := coretestcase.NewStore(t.TempDir(), logger.NewEmptyLogger())
	defs := apidef.NewAPIDefStore(repository.NewFileDocument(""), logger.NewEmptyLogger())
	svc := New(Settings{Logger: logger.NewEmptyLogger(), Cases: store, ApiDefs: defs})

	created, err := store.Create(&consolepb.CreateCaseRequest{
		Name: "导出用例",
		Content: `protocol: http
host: https://api.demo.com
concurrency: 1
requests: 1
variables:
  id: "7"
apis:
  - name: 查询用户
    method: GET
    path: /users/{{.id}}
    headers:
      Authorization: Bearer {{.token}}
`,
	})
	if err != nil {
		t.Fatalf("创建用例失败: %v", err)
	}
	caseID := created.GetCase().GetId()

	postman, err := svc.ExportPostman(context.Background(), &consolepb.ExportSpecRequest{CaseId: caseID})
	if err != nil {
		t.Fatalf("导出 Postman 失败: %v", err)
	}
	if postman.GetApiCount() != 1 || !strings.Contains(postman.GetContent(), `"schema"`) ||
		!strings.Contains(postman.GetContent(), "/users/{{id}}") {
		t.Fatalf("Postman 导出内容异常: %+v", postman)
	}
	var collection map[string]any
	if err := json.Unmarshal([]byte(postman.GetContent()), &collection); err != nil {
		t.Fatalf("Postman 导出不是合法 JSON: %v", err)
	}

	openapi, err := svc.ExportOpenAPI(context.Background(), &consolepb.ExportSpecRequest{CaseId: caseID, Format: "yaml"})
	if err != nil {
		t.Fatalf("导出 OpenAPI 失败: %v", err)
	}
	if openapi.GetApiCount() != 1 || !strings.Contains(openapi.GetContent(), "openapi: 3.0.3") ||
		!strings.Contains(openapi.GetContent(), "/users/{id}") {
		t.Fatalf("OpenAPI 导出内容异常: %+v", openapi)
	}

	_, err = defs.Create(apidef.APIDefInput{
		Name:     "创建用户",
		Module:   "用户",
		Method:   "POST",
		Host:     "https://api.demo.com",
		Path:     "/users",
		BodyType: "json",
		Body:     `{"name":"tom"}`,
		Status:   "underway",
	})
	if err != nil {
		t.Fatalf("创建接口定义失败: %v", err)
	}
	defPostman, err := svc.ExportPostman(context.Background(), &consolepb.ExportSpecRequest{})
	if err != nil {
		t.Fatalf("导出全部接口定义失败: %v", err)
	}
	if defPostman.GetApiCount() != 1 || !strings.Contains(defPostman.GetContent(), "创建用户") {
		t.Fatalf("接口定义 Postman 导出异常: %+v", defPostman)
	}
	defOpenAPI, err := svc.ExportOpenAPI(context.Background(), &consolepb.ExportSpecRequest{Format: "json"})
	if err != nil {
		t.Fatalf("导出全部接口定义 OpenAPI 失败: %v", err)
	}
	if defOpenAPI.GetApiCount() != 1 || !strings.HasSuffix(defOpenAPI.GetFilename(), ".openapi.json") {
		t.Fatalf("接口定义 OpenAPI 导出异常: %+v", defOpenAPI)
	}
}
