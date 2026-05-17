/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:30:00
 * @FilePath: \go-stress\config\swagger_test.go
 * @Description: Swagger / OpenAPI 导入测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"testing"
)

// TestImportSwaggerOpenAPI3 校验 OpenAPI 3：servers 基地址、路径参数、示例请求体
func TestImportSwaggerOpenAPI3(t *testing.T) {
	doc := `{
	  "openapi": "3.0.0",
	  "info": {"title": "Demo", "version": "1.0"},
	  "servers": [{"url": "https://api.demo.com/v1/"}],
	  "paths": {
	    "/users/{id}": {
	      "get": {
	        "operationId": "getUser",
	        "parameters": [
	          {"name": "id", "in": "path", "required": true, "schema": {"type": "string", "example": "42"}}
	        ]
	      }
	    },
	    "/users": {
	      "post": {
	        "summary": "Create user",
	        "requestBody": {
	          "content": {
	            "application/json": {
	              "schema": {
	                "type": "object",
	                "properties": {
	                  "name": {"type": "string", "example": "tom"},
	                  "age": {"type": "integer"}
	                }
	              }
	            }
	          }
	        }
	      }
	    }
	  }
	}`

	result, err := ImportSwagger([]byte(doc), SwaggerImportOptions{})
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	if result.BaseURL != "https://api.demo.com/v1" {
		t.Fatalf("基地址不符: %s", result.BaseURL)
	}
	if result.APICount != 2 {
		t.Fatalf("接口数不符: %d", result.APICount)
	}

	byName := map[string]APIConfig{}
	for _, api := range result.Config.APIs {
		byName[api.Name] = api
	}

	getUser, ok := byName["getUser"]
	if !ok {
		t.Fatalf("缺少 getUser: %+v", byName)
	}
	if getUser.Path != "/users/{{.id}}" {
		t.Fatalf("路径参数未模板化: %s", getUser.Path)
	}
	if result.Config.Variables["id"] != "42" {
		t.Fatalf("路径参数示例值未写入 variables: %+v", result.Config.Variables)
	}

	createUser, ok := byName["Create user"]
	if !ok {
		t.Fatalf("缺少 Create user: %+v", byName)
	}
	if createUser.Headers["Content-Type"] != "application/json" {
		t.Fatalf("缺少 Content-Type: %+v", createUser.Headers)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(createUser.Body), &body); err != nil {
		t.Fatalf("请求体不是合法 JSON: %s", createUser.Body)
	}
	if body["name"] != "tom" || body["age"] != float64(0) {
		t.Fatalf("请求体示例不符: %s", createUser.Body)
	}
}

// TestImportSwaggerV2 校验 Swagger 2.0：schemes + host + basePath 与 body 参数
func TestImportSwaggerV2(t *testing.T) {
	doc := `
swagger: "2.0"
info:
  title: Legacy
  version: "2.0"
schemes: [http]
host: legacy.example.com:8080
basePath: /api
paths:
  /orders:
    post:
      operationId: createOrder
      parameters:
        - name: body
          in: body
          required: true
          schema:
            type: object
            properties:
              sku:
                type: string
                default: A001
`
	result, err := ImportSwagger([]byte(doc), SwaggerImportOptions{})
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	if result.BaseURL != "http://legacy.example.com:8080/api" {
		t.Fatalf("基地址不符: %s", result.BaseURL)
	}
	api := result.Config.APIs[0]
	if api.Method != "POST" || api.Body != `{"sku":"A001"}` {
		t.Fatalf("接口不符: %+v", api)
	}
}

// TestImportSwaggerBaseURLOverride 显式基地址优先于文档
func TestImportSwaggerBaseURLOverride(t *testing.T) {
	doc := `{"swagger":"2.0","info":{"title":"t"},"host":"a.com","paths":{"/ping":{"get":{}}}}`
	result, err := ImportSwagger([]byte(doc), SwaggerImportOptions{BaseURL: "http://127.0.0.1:9000/"})
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	if result.BaseURL != "http://127.0.0.1:9000" {
		t.Fatalf("覆盖失败: %s", result.BaseURL)
	}
}

// TestImportSwaggerRejectsUnknown 非接口文档要明确报错
func TestImportSwaggerRejectsUnknown(t *testing.T) {
	if _, err := ImportSwagger([]byte(`{"hello":"world"}`), SwaggerImportOptions{}); err == nil {
		t.Fatal("非 Swagger 文档应当报错")
	}
}

// TestAnalyzeAndBuildSwagger 向导链路：先分析接口清单，再按选择与顺序组装
func TestAnalyzeAndBuildSwagger(t *testing.T) {
	doc := `{
	  "openapi": "3.0.0",
	  "info": {"title": "Flow", "version": "1.0"},
	  "servers": [{"url": "https://api.demo.com"}],
	  "paths": {
	    "/a": {"get": {"operationId": "opA"}},
	    "/b": {"post": {"operationId": "opB", "requestBody": {"content": {"application/json": {"schema": {"type": "object"}}}}}},
	    "/c/{id}": {"get": {"operationId": "opC", "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string", "example": "7"}}]}}
	  }
	}`

	analysis, err := AnalyzeSwagger([]byte(doc), SwaggerImportOptions{})
	if err != nil {
		t.Fatalf("分析失败: %v", err)
	}
	if len(analysis.Operations) != 3 {
		t.Fatalf("接口数不符: %d", len(analysis.Operations))
	}
	if analysis.Variables["id"] != "7" {
		t.Fatalf("变量候选不符: %+v", analysis.Variables)
	}

	_, cfg, err := BuildSwaggerConfig([]byte(doc), SwaggerBuildOptions{
		Order:     []int{2, 0},
		Variables: map[string]any{"id": "99"},
	})
	if err != nil {
		t.Fatalf("组装失败: %v", err)
	}
	if len(cfg.APIs) != 2 {
		t.Fatalf("选中接口数不符: %d", len(cfg.APIs))
	}
	if cfg.APIs[0].Name != "opC" || cfg.APIs[1].Name != "opA" {
		t.Fatalf("顺序不符: %s, %s", cfg.APIs[0].Name, cfg.APIs[1].Name)
	}
	if cfg.Variables["id"] != "99" {
		t.Fatalf("变量覆盖未生效: %+v", cfg.Variables)
	}
	if cfg.APIs[0].Path != "/c/{{.id}}" {
		t.Fatalf("路径模板不符: %s", cfg.APIs[0].Path)
	}
}

// TestSwaggerBaseURLFromSource 文档没写 host/servers 时用文档地址兜底
func TestSwaggerBaseURLFromSource(t *testing.T) {
	doc := `{"swagger":"2.0","info":{"title":"t"},"paths":{"/ping":{"get":{}}}}`
	result, err := ImportSwagger([]byte(doc), SwaggerImportOptions{
		SourceURL: "https://dev-sw.78ku.com/services/Dashboard.json?view=ui",
	})
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	if result.BaseURL != "https://dev-sw.78ku.com" {
		t.Fatalf("兜底基地址不符: %s", result.BaseURL)
	}
}

// TestSwaggerMissingHostAllowed 文档没写 host/servers 且没有来源地址时不再报错，基地址留空
func TestSwaggerMissingHostAllowed(t *testing.T) {
	doc := `{"swagger":"2.0","info":{"title":"t"},"paths":{"/ping":{"get":{}}}}`
	result, err := ImportSwagger([]byte(doc), SwaggerImportOptions{})
	if err != nil {
		t.Fatalf("缺少 host 时不应导入失败: %v", err)
	}
	if result.BaseURL != "" {
		t.Fatalf("基地址应为空: %s", result.BaseURL)
	}
	if len(result.Config.APIs) != 1 || result.Config.APIs[0].Path != "/ping" {
		t.Fatalf("接口路径应按原样保留: %+v", result.Config.APIs)
	}
}

// TestSwaggerRelativeServerResolved OpenAPI 3 的相对 servers 地址按文档 Origin 解析
func TestSwaggerRelativeServerResolved(t *testing.T) {
	doc := `{"openapi":"3.0.0","info":{"title":"t"},"servers":[{"url":"/v1/"}],"paths":{"/ping":{"get":{}}}}`
	result, err := ImportSwagger([]byte(doc), SwaggerImportOptions{SourceURL: "https://api.demo.com/docs/openapi.json"})
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	if result.BaseURL != "https://api.demo.com/v1" {
		t.Fatalf("相对 servers 未解析: %s", result.BaseURL)
	}
}

// TestSwaggerOptionalQueryParams 可选查询参数也识别：有默认值的生成，空值跳过
func TestSwaggerOptionalQueryParams(t *testing.T) {
	doc := `{"swagger":"2.0","info":{"title":"t"},"host":"a.com","paths":{"/q":{"get":{"parameters":[
	  {"name":"preset","in":"query","required":false,"type":"string","default":"TODAY"},
	  {"name":"keyword","in":"query","required":false,"type":"string"}
	]}}}}`
	result, err := ImportSwagger([]byte(doc), SwaggerImportOptions{})
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	api := result.Config.APIs[0]
	if api.Path != "/q?preset={{.preset}}" {
		t.Fatalf("查询参数组装不符: %s", api.Path)
	}
	if result.Config.Variables["preset"] != "TODAY" {
		t.Fatalf("默认值未写入变量: %+v", result.Config.Variables)
	}
	if _, exists := result.Config.Variables["keyword"]; exists {
		t.Fatalf("空值参数不应写入变量: %+v", result.Config.Variables)
	}
}

// TestSwaggerOptionalQueryOverride 向导里给可选参数填值后应出现在 URL 中
func TestSwaggerOptionalQueryOverride(t *testing.T) {
	doc := `{"swagger":"2.0","info":{"title":"t"},"host":"a.com","paths":{"/q":{"get":{"parameters":[
	  {"name":"keyword","in":"query","required":false,"type":"string"}
	]}}}}`
	analysis, cfg, err := BuildSwaggerConfig([]byte(doc), SwaggerBuildOptions{
		Variables: map[string]any{"keyword": "abc"},
	})
	if err != nil {
		t.Fatalf("组装失败: %v", err)
	}
	if cfg.APIs[0].Path != "/q?keyword={{.keyword}}" {
		t.Fatalf("填值后应带查询参数: %s", cfg.APIs[0].Path)
	}
	if analysis.Variables["keyword"] != "abc" {
		t.Fatalf("变量覆盖未生效: %+v", analysis.Variables)
	}
}
