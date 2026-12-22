/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-23 00:00:00
 * @FilePath: \go-stress\internal\config\openapi_export.go
 * @Description: OpenAPI 3.0 导出：用例配置 / 接口定义 → OpenAPI 3 文档（JSON / YAML）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// openAPISanitizePattern 匹配用于 JSON 解析的模板占位符
var openAPISanitizePattern = regexp.MustCompile(`\{\{\s*\.?([A-Za-z0-9_.-]+)\s*\}\}`)

// ExportOpenAPI3 把导出规格转成 OpenAPI 3.0 文档
func ExportOpenAPI3(spec *ExportSpec, opts ExportOptions) ([]byte, error) {
	if spec == nil {
		return nil, fmt.Errorf("导出内容为空")
	}
	if len(spec.APIs) == 0 {
		return nil, fmt.Errorf("没有可导出的接口")
	}
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = "go-stress"
	}
	version := strings.TrimSpace(spec.Version)
	if version == "" {
		version = "1.0.0"
	}
	baseURL := strings.TrimRight(strings.TrimSpace(spec.BaseURL), "/")
	if baseURL == "" {
		baseURL = deriveExportBaseURL(spec.APIs)
	}

	doc := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":   title,
			"version": version,
		},
	}
	if strings.TrimSpace(spec.Description) != "" {
		doc["info"].(map[string]any)["description"] = spec.Description
	}
	if baseURL != "" {
		doc["servers"] = []map[string]any{{"url": baseURL}}
	}

	paths := make(map[string]any)
	securitySchemes := make(map[string]any)
	operationIDs := make(map[string]int)

	for _, api := range spec.APIs {
		apiHost, rawPath, rawQuery := exportSplitTarget(api, baseURL)
		openPath := goStressToOpenAPIPath(rawPath)
		if !strings.HasPrefix(openPath, "/") {
			openPath = "/" + openPath
		}
		method := strings.ToLower(strings.TrimSpace(exportFirstNonEmpty(api.Method, "GET")))
		operation := buildOpenAPIOperation(api, openPath, rawQuery, apiHost, baseURL, spec.Variables, securitySchemes, operationIDs)

		pathItem, ok := paths[openPath].(map[string]any)
		if !ok {
			pathItem = make(map[string]any)
			paths[openPath] = pathItem
		}
		pathItem[method] = operation
	}
	doc["paths"] = paths
	if len(securitySchemes) > 0 {
		doc["components"] = map[string]any{"securitySchemes": securitySchemes}
	}

	switch strings.ToLower(strings.TrimSpace(opts.Format)) {
	case "yaml", "yml":
		data, err := yaml.Marshal(doc)
		if err != nil {
			return nil, fmt.Errorf("序列化 OpenAPI YAML 失败: %w", err)
		}
		return data, nil
	default:
		data, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("序列化 OpenAPI JSON 失败: %w", err)
		}
		return append(data, '\n'), nil
	}
}

// buildOpenAPIOperation 构造单个 operation
func buildOpenAPIOperation(
	api ExportAPI,
	openPath, rawQuery, apiHost, baseURL string,
	variables map[string]any,
	securitySchemes map[string]any,
	operationIDs map[string]int,
) map[string]any {
	operation := map[string]any{
		"summary": strings.TrimSpace(api.Name),
	}
	if operationID := uniqueOpenAPIOperationID(api.Name, api.Method, openPath, operationIDs); operationID != "" {
		operation["operationId"] = operationID
	}
	if strings.TrimSpace(api.Description) != "" {
		operation["description"] = api.Description
	}
	if len(api.Tags) > 0 {
		operation["tags"] = api.Tags
	} else if strings.TrimSpace(api.Group) != "" {
		operation["tags"] = []string{strings.TrimSpace(api.Group)}
	}
	if apiHost != "" && baseURL != "" && !strings.EqualFold(strings.TrimRight(apiHost, "/"), baseURL) {
		operation["servers"] = []map[string]any{{"url": strings.TrimRight(apiHost, "/")}}
	}

	parameters := make([]map[string]any, 0)
	// 路径参数
	for _, name := range exportPathVariables(openPath) {
		parameters = append(parameters, map[string]any{
			"name":     name,
			"in":       "path",
			"required": true,
			"schema":   openAPIParamSchema(variables[name], variables, name),
		})
	}
	// 查询参数
	for _, pair := range exportSplitQuery(rawQuery) {
		key := strings.TrimSpace(pair[0])
		if key == "" {
			continue
		}
		example := exportResolveValue(pair[1], variables)
		parameters = append(parameters, map[string]any{
			"name":   key,
			"in":     "query",
			"schema": openAPIExampleSchema(example),
		})
	}
	// 请求头参数 + 认证
	for _, key := range sortedMapKeys(api.Headers) {
		value := api.Headers[key]
		if strings.EqualFold(key, "Content-Type") || strings.EqualFold(key, "Host") {
			continue
		}
		if strings.EqualFold(key, "Authorization") {
			if schemeName, scheme := openAPISecurityFromAuthorization(value); scheme != nil {
				securitySchemes[schemeName] = scheme
				operation["security"] = []map[string]any{{schemeName: []string{}}}
				continue
			}
		}
		parameters = append(parameters, map[string]any{
			"name":   key,
			"in":     "header",
			"schema": openAPIExampleSchema(exportResolveValue(value, variables)),
		})
	}
	if len(parameters) > 0 {
		operation["parameters"] = parameters
	}

	// 请求体
	if requestBody := buildOpenAPIRequestBody(api, variables); requestBody != nil {
		operation["requestBody"] = requestBody
	}

	// 响应
	operation["responses"] = buildOpenAPIResponses(api, variables)
	return operation
}

// uniqueOpenAPIOperationID 生成唯一 operationId
func uniqueOpenAPIOperationID(name, method, path string, used map[string]int) string {
	raw := strings.TrimSpace(name)
	if raw == "" {
		raw = strings.TrimSpace(method) + " " + strings.TrimSpace(path)
	}
	var builder strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			builder.WriteRune(r)
		case r == '_' || r == '-':
			builder.WriteRune('_')
		default:
			builder.WriteRune('_')
		}
	}
	id := strings.Trim(builder.String(), "_")
	if id == "" {
		// 纯中文名称无法生成合法 operationId：留空让导入端回退到 summary
		return ""
	}
	used[id]++
	if used[id] > 1 {
		id = fmt.Sprintf("%s_%d", id, used[id])
	}
	return id
}

// openAPISecurityFromAuthorization 把 Authorization 头转成 OpenAPI securityScheme
func openAPISecurityFromAuthorization(value string) (string, map[string]any) {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "bearer "):
		return "bearerAuth", map[string]any{"type": "http", "scheme": "bearer"}
	case strings.HasPrefix(lower, "basic "):
		return "basicAuth", map[string]any{"type": "http", "scheme": "basic"}
	}
	return "", nil
}

// buildOpenAPIRequestBody 构造 requestBody
func buildOpenAPIRequestBody(api ExportAPI, variables map[string]any) map[string]any {
	raw := strings.TrimSpace(api.Body)
	if raw == "" {
		return nil
	}
	contentType := strings.ToLower(exportContentType(api.Headers))
	if contentType == "" {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			contentType = "application/json"
		} else {
			contentType = "text/plain"
		}
	}
	mediaType := strings.TrimSpace(strings.Split(contentType, ";")[0])
	if strings.Contains(mediaType, "application/x-www-form-urlencoded") {
		properties := make(map[string]any)
		for _, pair := range exportSplitQuery(raw) {
			key := strings.TrimSpace(pair[0])
			if key == "" {
				continue
			}
			example := exportResolveValue(pair[1], variables)
			properties[key] = openAPIExampleSchema(example)
		}
		return map[string]any{
			"content": map[string]any{
				mediaType: map[string]any{
					"schema": map[string]any{
						"type":       "object",
						"properties": properties,
					},
				},
			},
		}
	}
	if strings.Contains(mediaType, "json") {
		if schema := openAPIJSONSchema(raw, variables); schema != nil {
			return map[string]any{
				"content": map[string]any{
					mediaType: map[string]any{"schema": schema},
				},
			}
		}
	}
	return map[string]any{
		"content": map[string]any{
			mediaType: map[string]any{
				"schema": map[string]any{
					"type":    "string",
					"example": exportResolveValue(raw, variables),
				},
			},
		},
	}
}

// buildOpenAPIResponses 构造 responses
func buildOpenAPIResponses(api ExportAPI, variables map[string]any) map[string]any {
	status := api.ResponseStatus
	if status <= 0 {
		if codes := exportStatusCodes(api); len(codes) > 0 {
			status = codes[0]
		}
	}
	if status <= 0 {
		status = 200
	}
	description := "OK"
	if status >= 400 {
		description = "Error"
	}
	response := map[string]any{"description": description}
	body := strings.TrimSpace(api.ResponseBody)
	if body != "" {
		if schema := openAPIJSONSchema(body, variables); schema != nil {
			response["content"] = map[string]any{
				"application/json": map[string]any{"schema": schema},
			}
		} else {
			response["content"] = map[string]any{
				"text/plain": map[string]any{
					"schema": map[string]any{"type": "string", "example": exportResolveValue(body, variables)},
				},
			}
		}
	}
	return map[string]any{strconv.Itoa(status): response}
}

// openAPIJSONSchema 解析 JSON 示例并生成 schema；解析不了返回 nil
func openAPIJSONSchema(raw string, variables map[string]any) map[string]any {
	example, ok := parseJSONExample(raw, variables)
	if !ok {
		return nil
	}
	return inferOpenAPISchema(example, 0)
}

// parseJSONExample 解析 JSON 示例；含模板占位符时先做占位替换再尝试
func parseJSONExample(raw string, variables map[string]any) (any, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err == nil {
		return value, true
	}
	sanitized := openAPISanitizePattern.ReplaceAllStringFunc(trimmed, func(match string) string {
		name := openAPISanitizePattern.FindStringSubmatch(match)
		if len(name) == 2 {
			if value, ok := variables[name[1]]; ok && value != nil {
				data, err := json.Marshal(value)
				if err == nil {
					// 值在字符串里时不能带引号；统一用 0 做可解析占位，避免上下文判断
					text := strings.TrimSpace(string(data))
					if strings.HasPrefix(text, `"`) {
						text = strings.Trim(text, `"`)
					}
					if text != "" && !strings.ContainsAny(text, `"{}[],:`) {
						return text
					}
				}
			}
		}
		return "0"
	})
	if err := json.Unmarshal([]byte(sanitized), &value); err == nil {
		return value, true
	}
	return nil, false
}

// inferOpenAPISchema 按示例值推断 schema（最多展开四层）
func inferOpenAPISchema(value any, depth int) map[string]any {
	if depth > 4 {
		return map[string]any{}
	}
	switch typed := value.(type) {
	case nil:
		return map[string]any{"type": "string", "nullable": true}
	case bool:
		return map[string]any{"type": "boolean", "example": typed}
	case float64:
		if typed == float64(int64(typed)) {
			return map[string]any{"type": "integer", "example": int64(typed)}
		}
		return map[string]any{"type": "number", "example": typed}
	case int:
		return map[string]any{"type": "integer", "example": typed}
	case int64:
		return map[string]any{"type": "integer", "example": typed}
	case string:
		return map[string]any{"type": "string", "example": typed}
	case []any:
		schema := map[string]any{"type": "array"}
		if len(typed) > 0 {
			schema["items"] = inferOpenAPISchema(typed[0], depth+1)
		} else {
			schema["items"] = map[string]any{"type": "string"}
		}
		return schema
	case map[string]any:
		properties := make(map[string]any, len(typed))
		for key, item := range typed {
			properties[key] = inferOpenAPISchema(item, depth+1)
		}
		return map[string]any{"type": "object", "properties": properties}
	default:
		return map[string]any{"type": "string", "example": fmt.Sprint(typed)}
	}
}

// openAPIExampleSchema 按示例值推断单个参数 schema
func openAPIExampleSchema(example string) map[string]any {
	trimmed := strings.TrimSpace(example)
	if trimmed == "" {
		return map[string]any{"type": "string"}
	}
	if code, err := strconv.Atoi(trimmed); err == nil {
		return map[string]any{"type": "integer", "example": code}
	}
	if trimmed == "true" || trimmed == "false" {
		return map[string]any{"type": "boolean", "example": trimmed == "true"}
	}
	return map[string]any{"type": "string", "example": trimmed}
}

// openAPIParamSchema 路径参数 schema：优先使用变量默认值的真实类型
func openAPIParamSchema(value any, variables map[string]any, name string) map[string]any {
	if value == nil {
		if raw, ok := variables[name]; ok {
			value = raw
		}
	}
	switch typed := value.(type) {
	case int:
		return map[string]any{"type": "integer", "example": typed}
	case int64:
		return map[string]any{"type": "integer", "example": typed}
	case float64:
		if typed == float64(int64(typed)) {
			return map[string]any{"type": "integer", "example": int64(typed)}
		}
		return map[string]any{"type": "number", "example": typed}
	case bool:
		return map[string]any{"type": "boolean", "example": typed}
	case string:
		if typed != "" {
			return openAPIExampleSchema(typed)
		}
	}
	return map[string]any{"type": "string"}
}

// sortedMapKeys 返回稳定排序的键列表
func sortedMapKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sortStrings(keys)
	return keys
}

// sortStrings 简单插入排序，避免为单处排序引入依赖
func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
