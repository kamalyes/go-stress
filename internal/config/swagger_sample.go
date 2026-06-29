/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:30:00
 * @FilePath: \go-stress\internal\config\swagger_sample.go
 * @Description: Swagger 参数、请求体与示例值生成
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// swaggerParamVarName 参数对应的变量名：安全参数用 VarName，普通参数用参数名
func swaggerParamVarName(param swaggerParameter) string {
	if strings.TrimSpace(param.VarName) != "" {
		return strings.TrimSpace(param.VarName)
	}
	return param.Name
}

// swaggerHeaderValue 请求头参数取值：支持安全参数里的模板值
func swaggerHeaderValue(param swaggerParameter, values, used map[string]any) string {
	var value any
	switch {
	case param.Example != nil:
		value = param.Example
	case param.Default != nil:
		value = param.Default
	case len(param.Enum) > 0:
		value = param.Enum[0]
	case param.Schema != nil:
		if example, ok := param.Schema["example"]; ok {
			value = example
		} else if def, ok := param.Schema["default"]; ok {
			value = def
		}
	}
	if value == nil {
		return ""
	}
	text := fmt.Sprint(value)
	if strings.Contains(text, "{{") {
		for _, match := range swaggerTemplateVarPattern.FindAllStringSubmatch(text, -1) {
			name := match[1]
			if _, exists := used[name]; exists {
				continue
			}
			if raw, ok := values[name]; ok {
				used[name] = raw
			} else {
				used[name] = ""
			}
		}
	}
	return text
}

// setSwaggerContentType 请求头没有 Content-Type 时补上
func setSwaggerContentType(headers map[string]string, contentType string) {
	if headers == nil || contentType == "" {
		return
	}
	for key := range headers {
		if strings.EqualFold(key, "content-type") {
			return
		}
	}
	headers["Content-Type"] = contentType
}

// pickSwaggerMedia 选择请求体媒体类型：JSON 优先，其次表单，再其次任意
func pickSwaggerMedia(content map[string]swaggerMedia) (string, swaggerMedia) {
	priority := []string{"application/json", "application/x-www-form-urlencoded", "multipart/form-data", "application/xml", "text/plain"}
	for _, mediaType := range priority {
		if media, ok := content[mediaType]; ok {
			return mediaType, media
		}
	}
	keys := make([]string, 0, len(content))
	for mediaType := range content {
		keys = append(keys, mediaType)
	}
	sort.Strings(keys)
	// 带参数的写法（application/json;charset=utf-8）按同一优先级前缀匹配，同级取字典序最小
	for _, wanted := range priority {
		for _, mediaType := range keys {
			if strings.HasPrefix(strings.ToLower(mediaType), wanted) {
				return mediaType, content[mediaType]
			}
		}
	}
	if len(keys) == 0 {
		return "", swaggerMedia{}
	}
	return keys[0], content[keys[0]]
}

// swaggerFormBody 按 schema 属性生成 urlencoded 请求体
func swaggerFormBody(schema map[string]any) string {
	if schema == nil {
		return ""
	}
	props, _ := schema["properties"].(map[string]any)
	if len(props) == 0 {
		return ""
	}
	keys := make([]string, 0, len(props))
	for key := range props {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		prop, _ := props[key].(map[string]any)
		parts = append(parts, key+"="+fmt.Sprint(swaggerSampleValue(prop, 1)))
	}
	return strings.Join(parts, "&")
}

// swaggerParamValue 取变量表里的值；缺失时按参数默认值补一次
func swaggerParamValue(values map[string]any, param swaggerParameter) any {
	name := swaggerParamVarName(param)
	if value, ok := values[name]; ok {
		return value
	}
	setSwaggerVariable(values, param)
	return values[name]
}

// isEmptySwaggerValue 判断变量是否为空：空值不生成查询参数
func isEmptySwaggerValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	}
	return false
}

// setSwaggerVariable 参数示例值写进 variables，让生成的配置能直接跑
func setSwaggerVariable(variables map[string]any, param swaggerParameter) {
	name := swaggerParamVarName(param)
	if _, exists := variables[name]; exists {
		return
	}
	switch {
	case param.Example != nil:
		variables[name] = param.Example
	case param.Default != nil:
		variables[name] = param.Default
	case len(param.Enum) > 0:
		variables[name] = param.Enum[0]
	case param.Schema != nil:
		if example, ok := param.Schema["example"]; ok {
			variables[name] = example
			return
		}
		if enum, ok := param.Schema["enum"].([]any); ok && len(enum) > 0 {
			variables[name] = enum[0]
			return
		}
		variables[name] = swaggerPrimitive(schemaType(param.Schema))
	default:
		variables[name] = swaggerPrimitive(param.Type)
	}
}

// swaggerSampleBody 按 schema 生成一个可直接发出去的示例请求体
//
// 只展开三层：再深的嵌套在压测配置里反而难读，用户按需改成 {{.变量}}
func swaggerSampleBody(schema map[string]any, depth int) string {
	if schema == nil {
		return "{}"
	}
	sample := swaggerSampleValue(schema, depth)
	data, err := json.Marshal(sample)
	if err != nil {
		return "{}"
	}
	return string(data)
}

func swaggerSampleValue(schema map[string]any, depth int) any {
	if schema == nil {
		return nil
	}
	if example, ok := schema["example"]; ok {
		return example
	}
	if def, ok := schema["default"]; ok {
		return def
	}
	if depth >= 3 {
		return nil
	}
	switch schemaType(schema) {
	case "object":
		result := map[string]any{}
		if props, ok := schema["properties"].(map[string]any); ok {
			for name, raw := range props {
				prop, _ := raw.(map[string]any)
				result[name] = swaggerSampleValue(prop, depth+1)
			}
		}
		return result
	case "array":
		items, _ := schema["items"].(map[string]any)
		return []any{swaggerSampleValue(items, depth+1)}
	default:
		return swaggerPrimitive(schemaType(schema))
	}
}

// schemaType 取 schema 类型：OpenAPI 3 可能用 type 数组，取第一个非 null
func schemaType(schema map[string]any) string {
	switch value := schema["type"].(type) {
	case string:
		return value
	case []any:
		for _, item := range value {
			if text, ok := item.(string); ok && text != "null" {
				return text
			}
		}
	}
	return ""
}

func swaggerPrimitive(schemaType string) any {
	switch schemaType {
	case "integer":
		return 0
	case "number":
		return 0
	case "boolean":
		return false
	case "array":
		return []any{}
	case "object":
		return map[string]any{}
	default:
		return ""
	}
}

func swaggerOperationName(method, path string, op swaggerOperation) string {
	if op.OperationID != "" {
		return op.OperationID
	}
	if op.Summary != "" {
		return op.Summary
	}
	return fmt.Sprintf("%s %s", strings.ToUpper(method), path)
}

// swaggerOperationHasBody 是否带请求体
func swaggerOperationHasBody(op swaggerOperation) bool {
	for _, param := range op.Parameters {
		if param.In == "body" || param.In == "formData" {
			return true
		}
	}
	return len(op.RequestBody.Content) > 0
}
