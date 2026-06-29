/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\config\postman_body.go
 * @Description: Postman 鉴权、请求体与模板值转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

// applyPostmanAuth 把 Postman 认证转换成请求头或查询参数
func applyPostmanAuth(auth *postmanAuth, ctx *postmanContext, headers map[string]string, queryParts *[]string) {
	if auth == nil {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(auth.Type))
	if kind == "" || kind == "noauth" || kind == "none" {
		return
	}
	param := func(keys ...string) string {
		for _, key := range keys {
			if value, ok := auth.Params[key]; ok && strings.TrimSpace(value) != "" {
				return value
			}
		}
		return ""
	}
	switch kind {
	case "bearer":
		token := convertPostmanTemplate(param("token"), ctx)
		if token != "" {
			headers["Authorization"] = "Bearer " + token
			for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(token, -1) {
				ensurePostmanVariable(ctx, match[1])
			}
		}
	case "basic":
		username := param("username", "user")
		password := param("password", "pass")
		resolvedUser := resolvePostmanDefault(username, ctx.collectionVar)
		resolvedPass := resolvePostmanDefault(password, ctx.collectionVar)
		if !strings.Contains(resolvedUser, "{{") && !strings.Contains(resolvedPass, "{{") {
			headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(resolvedUser+":"+resolvedPass))
			return
		}
		// 变量还没填默认值时：保留模板，交给用户补 basic_auth 变量
		ensurePostmanVariable(ctx, "basic_auth")
		headers["Authorization"] = "Basic {{.basic_auth}}"
		ctx.warnings = append(ctx.warnings, "Basic 认证包含未填默认值的变量，已写入 basic_auth 变量，请补充 Base64 后的凭据")
	case "apikey":
		name := param("key", "name")
		value := convertPostmanTemplate(param("value"), ctx)
		where := strings.ToLower(strings.TrimSpace(param("in")))
		if name == "" || value == "" {
			return
		}
		if where == "query" {
			*queryParts = append(*queryParts, name+"="+value)
			for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(value, -1) {
				ensurePostmanVariable(ctx, match[1])
			}
			return
		}
		headers[name] = value
		for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(value, -1) {
			ensurePostmanVariable(ctx, match[1])
		}
	case "oauth2":
		token := convertPostmanTemplate(param("accessToken", "token"), ctx)
		if token != "" {
			headers["Authorization"] = "Bearer " + token
		}
	default:
		ctx.warnings = append(ctx.warnings, fmt.Sprintf("Postman 认证类型 %s 暂不支持自动转换，已忽略", auth.Type))
	}
}

// resolvePostmanDefault 用集合变量默认值替换 {{var}}，便于计算 Basic 凭据等静态值
func resolvePostmanDefault(text string, vars map[string]string) string {
	if text == "" || !strings.Contains(text, "{{") {
		return text
	}
	return postmanVarPattern.ReplaceAllStringFunc(text, func(match string) string {
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}"))
		if value, ok := vars[inner]; ok {
			return value
		}
		return match
	})
}

// buildPostmanBody 转换请求体，返回正文、模式与提示
func buildPostmanBody(body *postmanBody, headers map[string]string, ctx *postmanContext) (string, string, []string) {
	if body == nil {
		return "", "", nil
	}
	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	warnings := make([]string, 0)
	switch mode {
	case "raw":
		raw := convertPostmanTemplate(string(body.Raw), ctx)
		if strings.TrimSpace(raw) == "" {
			return "", "none", nil
		}
		setPostmanContentType(headers, bodyRawContentType(body, raw))
		for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(raw, -1) {
			ensurePostmanVariable(ctx, match[1])
		}
		return raw, "raw", nil
	case "urlencoded":
		parts := make([]string, 0, len(body.URLEncoded))
		for _, kv := range body.URLEncoded {
			key := strings.TrimSpace(kv.Key)
			if key == "" || kv.Disabled {
				continue
			}
			value := convertPostmanTemplate(string(kv.Value), ctx)
			for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(value, -1) {
				ensurePostmanVariable(ctx, match[1])
			}
			parts = append(parts, key+"="+value)
		}
		if len(parts) == 0 {
			return "", "none", nil
		}
		setPostmanContentType(headers, "application/x-www-form-urlencoded")
		return strings.Join(parts, "&"), "urlencoded", nil
	case "formdata":
		parts := make([]string, 0, len(body.FormData))
		for _, kv := range body.FormData {
			key := strings.TrimSpace(kv.Key)
			if key == "" || kv.Disabled {
				continue
			}
			if strings.EqualFold(kv.Type, "file") {
				warnings = append(warnings, fmt.Sprintf("form-data 文件字段 %s 不支持导入，已跳过", key))
				continue
			}
			value := convertPostmanTemplate(string(kv.Value), ctx)
			for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(value, -1) {
				ensurePostmanVariable(ctx, match[1])
			}
			parts = append(parts, key+"="+value)
		}
		if len(parts) == 0 {
			return "", "none", warnings
		}
		warnings = append(warnings, "form-data 请求体已按 urlencoded 文本导入，二进制文件字段需人工处理")
		setPostmanContentType(headers, "application/x-www-form-urlencoded")
		return strings.Join(parts, "&"), "formdata", warnings
	case "graphql":
		payload := map[string]any{}
		for key, value := range body.GraphQL {
			payload[key] = convertPostmanAny(value, ctx)
		}
		if len(payload) == 0 {
			return "", "none", nil
		}
		data, err := json.Marshal(payload)
		if err != nil {
			warnings = append(warnings, "GraphQL 请求体序列化失败，已忽略")
			return "", "none", warnings
		}
		setPostmanContentType(headers, "application/json")
		return string(data), "graphql", warnings
	case "file":
		warnings = append(warnings, "文件类型请求体不支持导入，已忽略")
		return "", "file", warnings
	case "", "none":
		return "", "none", nil
	default:
		raw := convertPostmanTemplate(string(body.Raw), ctx)
		if strings.TrimSpace(raw) == "" {
			return "", "none", nil
		}
		return raw, mode, nil
	}
}

// bodyRawContentType 根据 raw 内容与 options 推断 Content-Type
func bodyRawContentType(body *postmanBody, raw string) string {
	language := ""
	if body.Options != nil {
		if rawOpts, ok := body.Options["raw"].(map[string]any); ok {
			if value, ok := rawOpts["language"].(string); ok {
				language = strings.ToLower(strings.TrimSpace(value))
			}
		}
	}
	switch language {
	case "json":
		return "application/json"
	case "xml":
		return "application/xml"
	case "text":
		return "text/plain"
	case "html":
		return "text/html"
	case "javascript":
		return "application/javascript"
	}
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return "application/json"
	}
	if strings.HasPrefix(trimmed, "<") {
		return "application/xml"
	}
	return "text/plain"
}

// setPostmanContentType 请求头没有 Content-Type 时补上
func setPostmanContentType(headers map[string]string, contentType string) {
	if contentType == "" {
		return
	}
	for key := range headers {
		if strings.EqualFold(key, "content-type") {
			return
		}
	}
	headers["Content-Type"] = contentType
}

// convertPostmanAny 递归转换 GraphQL 等任意结构里的模板
func convertPostmanAny(value any, ctx *postmanContext) any {
	switch typed := value.(type) {
	case string:
		return convertPostmanTemplate(typed, ctx)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = convertPostmanAny(item, ctx)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = convertPostmanAny(item, ctx)
		}
		return out
	default:
		return value
	}
}
