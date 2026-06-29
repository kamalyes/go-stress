/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\config\openapi_export_test.go
 * @Description: OpenAPI 3 导入增强与导出测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestImportOpenAPI3RefAndSecurity 校验 $ref、路径级参数与安全方案解析
func TestImportOpenAPI3RefAndSecurity(t *testing.T) {
	doc := `{
	  "openapi": "3.0.1",
	  "info": {"title": "Ref API", "version": "1.0"},
	  "servers": [{"url": "https://{env}.demo.com/{basePath}", "variables": {
	    "env": {"default": "api"},
	    "basePath": {"default": "v2"}
	  }}],
	  "components": {
	    "securitySchemes": {
	      "apiKey": {"type": "apiKey", "in": "header", "name": "X-API-Key"},
	      "bearerAuth": {"type": "http", "scheme": "bearer"}
	    },
	    "schemas": {
	      "User": {
	        "type": "object",
	        "properties": {
	          "name": {"type": "string", "example": "tom"},
	          "role": {"$ref": "#/components/schemas/Role"}
	        }
	      },
	      "Role": {"type": "string", "example": "admin"}
	    },
	    "parameters": {
	      "TraceId": {"name": "X-Trace-Id", "in": "header", "schema": {"type": "string", "example": "t-1"}}
	    },
	    "requestBodies": {
	      "CreateUser": {
	        "content": {
	          "application/json": {"schema": {"$ref": "#/components/schemas/User"}}
	        }
	      }
	    }
	  },
	  "security": [{"bearerAuth": []}],
	  "paths": {
	    "/users/{id}": {
	      "parameters": [
	        {"name": "id", "in": "path", "required": true, "schema": {"type": "string", "example": "7"}}
	      ],
	      "post": {
	        "operationId": "createUser",
	        "summary": "Create user",
	        "security": [{"apiKey": []}],
	        "parameters": [
	          {"$ref": "#/components/parameters/TraceId"},
	          {"name": "dry_run", "in": "query", "schema": {"type": "boolean", "default": false}}
	        ],
	        "requestBody": {"$ref": "#/components/requestBodies/CreateUser"}
	      }
	    }
	  }
	}`
	result, err := ImportSwagger([]byte(doc), SwaggerImportOptions{})
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	if result.BaseURL != "https://api.demo.com/v2" {
		t.Fatalf("servers 变量未替换: %s", result.BaseURL)
	}
	api := result.Config.APIs[0]
	if api.Path != "/users/{{.id}}?dry_run={{.dry_run}}" {
		t.Fatalf("路径参数未模板化: %s", api.Path)
	}
	if api.Headers["X-API-Key"] != "{{.x_api_key}}" {
		t.Fatalf("apiKey 安全方案未转成请求头: %+v", api.Headers)
	}
	if api.Headers["X-Trace-Id"] != "t-1" {
		t.Fatalf("参数 $ref 未展开: %+v", api.Headers)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(api.Body), &body); err != nil {
		t.Fatalf("请求体不是合法 JSON: %s", api.Body)
	}
	if body["name"] != "tom" || body["role"] != "admin" {
		t.Fatalf("schema $ref 未展开: %s", api.Body)
	}
}

// TestExportOpenAPI3RoundTrip 导出 OpenAPI 3 后再用同一解析器导入
func TestExportOpenAPI3RoundTrip(t *testing.T) {
	cfg := &Config{
		Protocol: ProtocolHTTP,
		Host:     "https://api.demo.com/v1",
		Variables: map[string]any{
			"id":    "42",
			"token": "secret",
		},
		APIs: []APIConfig{
			{
				Name:    "查询用户",
				Method:  "GET",
				Path:    "/users/{{.id}}?verbose=true",
				Headers: map[string]string{"Authorization": "Bearer {{.token}}", "X-Trace": "abc"},
				Verify:  []VerifyConfig{{Type: VerifyTypeStatusCode, Expect: 200}},
			},
			{
				Name:    "创建用户",
				Method:  "POST",
				Path:    "/users",
				Headers: map[string]string{"Content-Type": "application/json"},
				Body:    `{"name":"tom","age":18}`,
			},
		},
	}
	spec := ExportSpecFromConfig(cfg, "Demo API", "2.0")
	data, err := ExportOpenAPI3(spec, ExportOptions{Format: "json"})
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("导出的文档不是合法 JSON: %v", err)
	}
	if doc["openapi"] != "3.0.3" {
		t.Fatalf("openapi 版本不符: %v", doc["openapi"])
	}
	paths, _ := doc["paths"].(map[string]any)
	if _, ok := paths["/users/{id}"]; !ok {
		t.Fatalf("路径参数未转成 {id}: %+v", paths)
	}

	analysis, err := AnalyzeSwagger(data, SwaggerImportOptions{})
	if err != nil {
		t.Fatalf("重新解析失败: %v", err)
	}
	if analysis.BaseURL != "https://api.demo.com/v1" || len(analysis.Operations) != 2 {
		t.Fatalf("重新解析结果不符: %+v", analysis)
	}
	result, err := ImportSwagger(data, SwaggerImportOptions{})
	if err != nil {
		t.Fatalf("重新导入失败: %v", err)
	}
	byName := map[string]APIConfig{}
	for _, api := range result.Config.APIs {
		byName[api.Name] = api
	}
	query, ok := byName["查询用户"]
	if !ok {
		t.Fatalf("缺少查询用户: %+v", byName)
	}
	if query.Path != "/users/{{.id}}?verbose={{.verbose}}" {
		t.Fatalf("往返路径不符: %s", query.Path)
	}
	if query.Headers["Authorization"] != "Bearer {{.token}}" {
		t.Fatalf("往返认证不符: %+v", query.Headers)
	}
	if query.Headers["X-Trace"] != "abc" {
		t.Fatalf("往返请求头丢失: %+v", query.Headers)
	}
	create, ok := byName["创建用户"]
	if !ok || !strings.Contains(create.Body, `"age":18`) {
		t.Fatalf("往返请求体丢失: %+v", byName)
	}
}

// TestExportOpenAPI3YAML 导出 YAML 时字段稳定可读
func TestExportOpenAPI3YAML(t *testing.T) {
	spec := &ExportSpec{
		Title:   "YAML API",
		Version: "1.0",
		BaseURL: "https://api.demo.com",
		APIs: []ExportAPI{
			{APIConfig: APIConfig{Name: "ping", Method: "GET", Path: "/ping"}},
		},
	}
	data, err := ExportOpenAPI3(spec, ExportOptions{Format: "yaml"})
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "openapi: 3.0.3") || !strings.Contains(text, "/ping:") {
		t.Fatalf("YAML 输出异常: %s", text)
	}
}
