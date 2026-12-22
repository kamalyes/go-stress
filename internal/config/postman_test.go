/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-23 00:00:00
 * @FilePath: \go-stress\internal\config\postman_test.go
 * @Description: Postman Collection 导入导出测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"strings"
	"testing"
)

const testPostmanCollection = `{
  "info": {
    "name": "Demo Collection",
    "description": "演示集合",
    "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"
  },
  "variable": [
    {"key": "baseUrl", "value": "https://api.demo.com/v1"},
    {"key": "token", "value": "abc123"}
  ],
  "item": [
    {
      "name": "用户",
      "item": [
        {
          "name": "查询用户",
          "request": {
            "method": "GET",
            "header": [
              {"key": "X-Trace", "value": "{{$guid}}"},
              {"key": "Disabled", "value": "x", "disabled": true}
            ],
            "url": {
              "raw": "{{baseUrl}}/users/:id?verbose=1&flag={{token}}",
              "host": ["{{baseUrl}}"],
              "path": ["users", ":id"],
              "query": [
                {"key": "verbose", "value": "1"},
                {"key": "flag", "value": "{{token}}"}
              ],
              "variable": [{"key": "id", "value": "42"}]
            },
            "auth": {
              "type": "bearer",
              "bearer": [{"key": "token", "value": "{{token}}"}]
            }
          },
          "event": [
            {
              "listen": "test",
              "script": {
                "exec": [
                  "pm.test(\"Status code is 200\", function () {",
                  "  pm.response.to.have.status(200);",
                  "});"
                ]
              }
            }
          ]
        },
        {
          "name": "创建用户",
          "request": {
            "method": "POST",
            "header": [
              {"key": "Content-Type", "value": "application/json"}
            ],
            "body": {
              "mode": "raw",
              "raw": "{\"name\":\"{{name}}\",\"trace\":\"{{$randomInt}}\"}",
              "options": {"raw": {"language": "json"}}
            },
            "url": {
              "raw": "{{baseUrl}}/users",
              "host": ["{{baseUrl}}"],
              "path": ["users"]
            }
          }
        }
      ]
    }
  ]
}`

// TestImportPostmanCollection 校验文件夹、变量、认证、请求体与断言映射
func TestImportPostmanCollection(t *testing.T) {
	result, err := ImportPostman([]byte(testPostmanCollection), PostmanImportOptions{})
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	if result.Title != "Demo Collection" || result.BaseURL != "https://api.demo.com/v1" {
		t.Fatalf("标题或基地址不符: %+v", result)
	}
	if result.APICount != 2 {
		t.Fatalf("接口数不符: %d", result.APICount)
	}
	byName := map[string]APIConfig{}
	for _, api := range result.Config.APIs {
		byName[api.Name] = api
	}
	query, ok := byName["查询用户"]
	if !ok {
		t.Fatalf("缺少查询用户: %+v", byName)
	}
	if query.Path != "/users/{{.id}}?verbose={{.verbose}}&flag={{.token}}" {
		t.Fatalf("路径模板不符: %s", query.Path)
	}
	if query.Headers["Authorization"] != "Bearer {{.token}}" {
		t.Fatalf("Bearer 认证未转换: %+v", query.Headers)
	}
	if !strings.HasPrefix(query.Headers["X-Trace"], "{{uuid") && query.Headers["X-Trace"] != "{{uuid}}" {
		t.Fatalf("动态变量未转换: %q", query.Headers["X-Trace"])
	}
	if _, exists := query.Headers["Disabled"]; exists {
		t.Fatal("禁用请求头不应导入")
	}
	if len(query.Verify) != 1 || query.Verify[0].Expect != 200 {
		t.Fatalf("状态码断言未识别: %+v", query.Verify)
	}
	if len(query.Tags) != 1 || query.Tags[0] != "用户" {
		t.Fatalf("文件夹标签不符: %+v", query.Tags)
	}
	if result.Config.Variables["id"] != "42" || result.Config.Variables["verbose"] != "1" {
		t.Fatalf("变量默认值不符: %+v", result.Config.Variables)
	}
	if result.Config.Variables["token"] != "abc123" {
		t.Fatalf("集合变量默认值丢失: %+v", result.Config.Variables)
	}

	create, ok := byName["创建用户"]
	if !ok {
		t.Fatalf("缺少创建用户: %+v", byName)
	}
	if !strings.Contains(create.Body, `"name":"{{.name}}"`) || !strings.Contains(create.Body, "{{randomInt 0 1000}}") {
		t.Fatalf("请求体模板不符: %s", create.Body)
	}
}

// TestExportPostmanCollectionRoundTrip 导出后再导入，关键信息保持一致
func TestExportPostmanCollectionRoundTrip(t *testing.T) {
	cfg := &Config{
		Protocol: ProtocolHTTP,
		Host:     "https://api.demo.com/v1",
		Variables: map[string]any{
			"id":    "42",
			"token": "abc",
		},
		APIs: []APIConfig{
			{
				Name:    "查询用户",
				Method:  "GET",
				Path:    "/users/{{.id}}?verbose=1",
				Headers: map[string]string{"Authorization": "Bearer {{.token}}", "X-Trace": "{{uuid}}"},
				Verify:  []VerifyConfig{{Type: VerifyTypeStatusCode, Expect: 200}},
			},
			{
				Name:    "创建用户",
				Method:  "POST",
				Path:    "/users",
				Headers: map[string]string{"Content-Type": "application/json"},
				Body:    `{"name":"tom"}`,
			},
		},
	}
	spec := ExportSpecFromConfig(cfg, "Demo", "1.0")
	data, err := ExportPostmanCollection(spec, ExportOptions{})
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	var probe map[string]any
	if err := json.Unmarshal(data, &probe); err != nil {
		t.Fatalf("导出的 Collection 不是合法 JSON: %v", err)
	}

	analysis, err := AnalyzePostman(data, PostmanImportOptions{})
	if err != nil {
		t.Fatalf("重新解析失败: %v", err)
	}
	if analysis.BaseURL != "https://api.demo.com/v1" || len(analysis.Requests) != 2 {
		t.Fatalf("重新解析结果不符: %+v", analysis)
	}
	reimported, err := ImportPostman(data, PostmanImportOptions{})
	if err != nil {
		t.Fatalf("重新导入失败: %v", err)
	}
	byName := map[string]APIConfig{}
	for _, api := range reimported.Config.APIs {
		byName[api.Name] = api
	}
	query := byName["查询用户"]
	if query.Path != "/users/{{.id}}?verbose={{.verbose}}" {
		t.Fatalf("往返后路径不符: %s", query.Path)
	}
	if query.Headers["Authorization"] != "Bearer {{.token}}" {
		t.Fatalf("往返后认证不符: %+v", query.Headers)
	}
	if len(query.Verify) != 1 || query.Verify[0].Expect != 200 {
		t.Fatalf("往返后断言丢失: %+v", query.Verify)
	}
}

// TestImportPostmanScriptAssertionsAndExtractors 识别测试脚本里的常见断言与变量提取
func TestImportPostmanScriptAssertionsAndExtractors(t *testing.T) {
	collection := `{
	  "info": {"name": "Scripts", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
	  "item": [{
	    "name": "登录",
	    "request": {"method": "POST", "url": {"raw": "https://api.demo.com/login", "host": ["api", "demo", "com"], "path": ["login"]}},
	    "event": [{
	      "listen": "test",
	      "script": {"exec": [
	        "pm.test(\"ok\", function () {",
	        "  pm.response.to.have.status(201);",
	        "  pm.expect(jsonData.data.id).to.eql(42);",
	        "  pm.expect(jsonData.data.name).to.include('tom');",
	        "  pm.expect(pm.response.text()).to.include(\"success\");",
	        "  pm.expect(pm.response.text()).to.match(/token-[0-9]+/);",
	        "  pm.expect(pm.response.headers.get(\"X-Trace\")).to.eql(\"trace-1\");",
	        "  pm.expect(pm.response.responseTime).to.be.below(800);",
	        "});",
	        "pm.environment.set(\"token\", jsonData.data.token);",
	        "pm.environment.set(\"trace\", pm.response.headers.get(\"X-Trace\"));"
	      ]}
	    }]
	  }]
	}`
	result, err := ImportPostman([]byte(collection), PostmanImportOptions{})
	if err != nil {
		t.Fatalf("导入失败: %v", err)
	}
	if result.APICount != 1 {
		t.Fatalf("接口数不符: %d", result.APICount)
	}
	api := result.Config.APIs[0]
	byType := map[VerifyType][]VerifyConfig{}
	for _, item := range api.Verify {
		byType[item.Type] = append(byType[item.Type], item)
	}
	if len(byType[VerifyTypeStatusCode]) != 1 || byType[VerifyTypeStatusCode][0].Expect != 201 {
		t.Fatalf("状态码断言不符: %+v", api.Verify)
	}
	jsonPath := byType[VerifyTypeJSONPath]
	if len(jsonPath) != 2 || jsonPath[0].JSONPath != "$.data.id" || jsonPath[0].Operator != "=" {
		t.Fatalf("JSONPath 断言不符: %+v", jsonPath)
	}
	if len(byType[VerifyTypeContains]) != 1 || byType[VerifyTypeContains][0].Expect != "success" {
		t.Fatalf("正文包含断言不符: %+v", byType[VerifyTypeContains])
	}
	if len(byType[VerifyTypeRegex]) != 1 || byType[VerifyTypeRegex][0].Expect != "token-[0-9]+" {
		t.Fatalf("正则断言不符: %+v", byType[VerifyTypeRegex])
	}
	if len(byType[VerifyType("HEADER")]) != 1 || byType[VerifyType("HEADER")][0].JSONPath != "X-Trace" {
		t.Fatalf("响应头断言不符: %+v", byType[VerifyType("HEADER")])
	}
	if len(byType[VerifyType("RESPONSE_TIME")]) != 1 || byType[VerifyType("RESPONSE_TIME")][0].Operator != "<" {
		t.Fatalf("耗时断言不符: %+v", byType[VerifyType("RESPONSE_TIME")])
	}
	if len(api.Extractors) != 2 {
		t.Fatalf("提取器数量不符: %+v", api.Extractors)
	}
	extractorByName := map[string]ExtractorConfig{}
	for _, item := range api.Extractors {
		extractorByName[item.Name] = item
	}
	if extractorByName["token"].JSONPath != "$.data.token" || extractorByName["trace"].Header != "X-Trace" {
		t.Fatalf("提取器内容不符: %+v", api.Extractors)
	}
}

// TestExportPostmanAssertionsAndExtractors 导出断言与提取器后能重新解析回来
func TestExportPostmanAssertionsAndExtractors(t *testing.T) {
	cfg := &Config{
		Protocol: ProtocolHTTP,
		Host:     "https://api.demo.com",
		APIs: []APIConfig{{
			Name:   "登录",
			Method: "POST",
			Path:   "/login",
			Verify: []VerifyConfig{
				{Type: VerifyTypeStatusCode, Expect: 200},
				{Type: VerifyTypeJSONPath, JSONPath: "$.data.id", Operator: "=", Expect: 42},
				{Type: VerifyTypeContains, Expect: "success"},
				{Type: VerifyTypeRegex, Expect: "token-[0-9]+"},
				{Type: VerifyType("HEADER"), JSONPath: "X-Trace", Expect: "trace-1"},
				{Type: VerifyType("RESPONSE_TIME"), Operator: "<", Expect: 800},
			},
			Extractors: []ExtractorConfig{
				{Name: "token", Type: ExtractorTypeJSONPath, JSONPath: "$.data.token"},
				{Name: "trace", Type: ExtractorTypeHeader, Header: "X-Trace"},
			},
		}},
	}
	data, err := ExportPostmanCollection(ExportSpecFromConfig(cfg, "Scripts", "1.0"), ExportOptions{})
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "pm.environment.set") || !strings.Contains(text, "to.match") {
		t.Fatalf("导出脚本缺少断言或提取器: %s", text)
	}
	reimported, err := ImportPostman(data, PostmanImportOptions{})
	if err != nil {
		t.Fatalf("重新导入失败: %v", err)
	}
	api := reimported.Config.APIs[0]
	if len(api.Verify) < 6 || len(api.Extractors) != 2 {
		t.Fatalf("往返后断言或提取器丢失: verify=%+v extractors=%+v", api.Verify, api.Extractors)
	}
	foundToken := false
	for _, item := range api.Extractors {
		if item.Name == "token" && item.JSONPath == "$.data.token" {
			foundToken = true
		}
	}
	if !foundToken {
		t.Fatalf("往返后 JSONPath 提取器不符: %+v", api.Extractors)
	}
}

// TestPostmanRejectsNonCollection 非 Postman 文档应明确报错
func TestPostmanRejectsNonCollection(t *testing.T) {
	if _, err := AnalyzePostman([]byte(`{"openapi":"3.0.0"}`), PostmanImportOptions{}); err == nil {
		t.Fatal("OpenAPI 文档应当被拒绝")
	}
	if _, err := AnalyzePostman([]byte(`{"hello":"world"}`), PostmanImportOptions{}); err == nil {
		t.Fatal("非 Postman 文档应当报错")
	}
}
