/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:30:00
 * @FilePath: \go-stress\internal\config\swagger_resolve.go
 * @Description: Swagger 引用解析、安全参数与基础地址
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// decodeSwaggerOperation yaml.Node → swaggerOperation
func decodeSwaggerOperation(node yaml.Node) (swaggerOperation, error) {
	var op swaggerOperation
	if err := node.Decode(&op); err != nil {
		return op, err
	}
	return op, nil
}

// resolveSwaggerOperation 展开 $ref、合并路径级参数并应用安全认证
func resolveSwaggerOperation(doc *swaggerDocument, op swaggerOperation, pathParams []swaggerParameter) swaggerOperation {
	merged := make([]swaggerParameter, 0, len(op.Parameters)+len(pathParams))
	seen := make(map[string]bool)
	for _, param := range op.Parameters {
		resolved := resolveSwaggerParameter(doc, param)
		if strings.TrimSpace(resolved.Name) == "" {
			continue
		}
		key := resolved.In + "|" + resolved.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		merged = append(merged, resolved)
	}
	for _, param := range pathParams {
		resolved := resolveSwaggerParameter(doc, param)
		if strings.TrimSpace(resolved.Name) == "" {
			continue
		}
		key := resolved.In + "|" + resolved.Name
		if seen[key] {
			continue
		}
		seen[key] = true
		merged = append(merged, resolved)
	}
	op.Parameters = merged
	op.RequestBody = resolveSwaggerRequestBody(doc, op.RequestBody)

	security := op.Security
	if len(security) == 0 {
		security = doc.Security
	}
	op.Parameters = append(op.Parameters, swaggerSecurityParams(doc, security)...)
	return op
}

// swaggerRefName 取 $ref 末尾的名称
func swaggerRefName(ref string) string {
	ref = strings.TrimSpace(ref)
	if index := strings.LastIndex(ref, "/"); index >= 0 {
		return ref[index+1:]
	}
	return ref
}

// resolveSwaggerParameter 展开参数 $ref 并解析 schema
func resolveSwaggerParameter(doc *swaggerDocument, param swaggerParameter) swaggerParameter {
	if strings.TrimSpace(param.Ref) != "" {
		name := swaggerRefName(param.Ref)
		var base swaggerParameter
		if item, ok := doc.Components.Parameters[name]; ok {
			base = item
		} else if item, ok := doc.Parameters[name]; ok {
			base = item
		}
		param = mergeSwaggerParameter(base, param)
		param.Ref = ""
	}
	if len(param.Schema) > 0 {
		param.Schema = resolveSwaggerSchema(doc, param.Schema, 0, map[string]bool{})
	}
	// OpenAPI 3 的参数类型与示例在 schema 里，提取出来供向导展示
	if param.Type == "" && param.Schema != nil {
		param.Type = schemaType(param.Schema)
		if param.Example == nil {
			if example, ok := param.Schema["example"]; ok {
				param.Example = example
			}
		}
		if param.Default == nil {
			if def, ok := param.Schema["default"]; ok {
				param.Default = def
			}
		}
		if len(param.Enum) == 0 {
			if enum, ok := param.Schema["enum"].([]any); ok {
				param.Enum = enum
			}
		}
	}
	return param
}

// mergeSwaggerParameter 用覆盖参数的非零字段补齐引用参数
func mergeSwaggerParameter(base, override swaggerParameter) swaggerParameter {
	if strings.TrimSpace(override.Name) != "" {
		base.Name = override.Name
	}
	if strings.TrimSpace(override.In) != "" {
		base.In = override.In
	}
	if override.Required {
		base.Required = true
	}
	if strings.TrimSpace(override.Type) != "" {
		base.Type = override.Type
	}
	if override.Default != nil {
		base.Default = override.Default
	}
	if override.Example != nil {
		base.Example = override.Example
	}
	if len(override.Enum) > 0 {
		base.Enum = override.Enum
	}
	if len(override.Schema) > 0 {
		base.Schema = override.Schema
	}
	if strings.TrimSpace(override.VarName) != "" {
		base.VarName = override.VarName
	}
	return base
}

// resolveSwaggerRequestBody 展开 requestBody $ref 与其中的 schema $ref
func resolveSwaggerRequestBody(doc *swaggerDocument, body swaggerRequestBody) swaggerRequestBody {
	if strings.TrimSpace(body.Ref) != "" {
		name := swaggerRefName(body.Ref)
		if item, ok := doc.Components.RequestBodies[name]; ok && len(body.Content) == 0 {
			body = item
		}
		body.Ref = ""
	}
	if len(body.Content) == 0 {
		return body
	}
	resolved := make(map[string]swaggerMedia, len(body.Content))
	for mediaType, media := range body.Content {
		if media.Schema != nil {
			media.Schema = resolveSwaggerSchema(doc, media.Schema, 0, map[string]bool{})
		}
		resolved[mediaType] = media
	}
	body.Content = resolved
	return body
}

// resolveSwaggerSchema 递归解析 schema 里的 $ref（components/schemas 与 Swagger 2 definitions）
func resolveSwaggerSchema(doc *swaggerDocument, schema map[string]any, depth int, seen map[string]bool) map[string]any {
	if schema == nil || depth > 8 {
		return schema
	}
	if ref, ok := schema["$ref"].(string); ok && strings.TrimSpace(ref) != "" {
		name := swaggerRefName(ref)
		if seen[name] {
			return map[string]any{"type": "object"}
		}
		target, ok := doc.Components.Schemas[name]
		if !ok {
			// Swagger 2 的 $ref 指向 #/definitions/X，这里同样落在 components 之外，
			// 解析不到时退化成空对象，避免把 $ref 原样塞进示例请求体
			return map[string]any{"type": "object"}
		}
		seen[name] = true
		resolved := resolveSwaggerSchema(doc, target, depth+1, seen)
		delete(seen, name)
		out := make(map[string]any, len(resolved)+len(schema))
		for key, value := range resolved {
			out[key] = value
		}
		for key, value := range schema {
			if key == "$ref" {
				continue
			}
			out[key] = value
		}
		return out
	}
	out := make(map[string]any, len(schema))
	for key, value := range schema {
		switch key {
		case "properties":
			props, ok := value.(map[string]any)
			if !ok {
				out[key] = value
				continue
			}
			resolved := make(map[string]any, len(props))
			for propName, raw := range props {
				if propSchema, ok := raw.(map[string]any); ok {
					resolved[propName] = resolveSwaggerSchema(doc, propSchema, depth+1, seen)
				} else {
					resolved[propName] = raw
				}
			}
			out[key] = resolved
		case "items":
			if itemSchema, ok := value.(map[string]any); ok {
				out[key] = resolveSwaggerSchema(doc, itemSchema, depth+1, seen)
			} else {
				out[key] = value
			}
		case "allOf", "oneOf", "anyOf":
			// 能展开的组合关键字在遍历结束后统一处理
			if !swaggerCompositionUsable(key, value) {
				out[key] = value
			}
		default:
			out[key] = value
		}
	}
	composed := composeSwaggerSchema(doc, schema, depth, seen)
	if composed == nil {
		return out
	}
	// 组合结果作底，同级字段优先：同名键以同级为准，properties 按属性名合并且同级属性覆盖组合属性
	result := make(map[string]any, len(composed)+len(out))
	for key, value := range composed {
		result[key] = value
	}
	for key, value := range out {
		siblingProps, ok := value.(map[string]any)
		if key != "properties" || !ok {
			result[key] = value
			continue
		}
		props := make(map[string]any, len(siblingProps))
		if composedProps, ok := composed["properties"].(map[string]any); ok {
			for name, prop := range composedProps {
				props[name] = prop
			}
		}
		for name, prop := range siblingProps {
			props[name] = prop
		}
		result[key] = props
	}
	return result
}

// swaggerCompositionUsable 组合关键字的值能否展开：allOf 需为数组，oneOf/anyOf 需首项为对象
func swaggerCompositionUsable(key string, value any) bool {
	list, ok := value.([]any)
	if !ok {
		return false
	}
	if key == "allOf" {
		return true
	}
	if len(list) == 0 {
		return false
	}
	_, ok = list[0].(map[string]any)
	return ok
}

// composeSwaggerSchema 按 allOf → oneOf → anyOf 的固定顺序合成组合结果；没有可展开的组合关键字返回 nil
//
// oneOf/anyOf 取首个分支生成示例
func composeSwaggerSchema(doc *swaggerDocument, schema map[string]any, depth int, seen map[string]bool) map[string]any {
	var composed map[string]any
	for _, key := range []string{"allOf", "oneOf", "anyOf"} {
		value, ok := schema[key]
		if !ok || !swaggerCompositionUsable(key, value) {
			continue
		}
		list := value.([]any)
		if key != "allOf" {
			// oneOf/anyOf 单独出现时保留首个分支的完整定义
			first := resolveSwaggerSchema(doc, list[0].(map[string]any), depth+1, seen)
			if composed == nil {
				composed = make(map[string]any, len(first))
				for k, v := range first {
					composed[k] = v
				}
				// properties 另拷一份，后续合并不改到源 schema
				if props, ok := first["properties"].(map[string]any); ok {
					copied := make(map[string]any, len(props))
					for name, prop := range props {
						copied[name] = prop
					}
					composed["properties"] = copied
				}
			} else {
				mergeSwaggerSchema(composed, first)
			}
			continue
		}
		if composed == nil {
			composed = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		for _, item := range list {
			itemSchema, ok := item.(map[string]any)
			if !ok {
				continue
			}
			mergeSwaggerSchema(composed, resolveSwaggerSchema(doc, itemSchema, depth+1, seen))
		}
	}
	return composed
}

// mergeSwaggerSchema 合并 allOf 里的对象属性
func mergeSwaggerSchema(target, source map[string]any) {
	if len(source) == 0 {
		return
	}
	if sourceType := schemaType(source); sourceType != "" {
		target["type"] = sourceType
	}
	if props, ok := source["properties"].(map[string]any); ok {
		targetProps, _ := target["properties"].(map[string]any)
		if targetProps == nil {
			targetProps = map[string]any{}
			target["properties"] = targetProps
		}
		for key, value := range props {
			targetProps[key] = value
		}
	}
	for _, key := range []string{"required", "example", "default", "enum", "items"} {
		if value, ok := source[key]; ok {
			target[key] = value
		}
	}
}

// swaggerSecurityParams 把安全要求转换成请求头 / 查询参数
func swaggerSecurityParams(doc *swaggerDocument, security []map[string][]string) []swaggerParameter {
	if len(security) == 0 {
		return nil
	}
	out := make([]swaggerParameter, 0, 2)
	seen := make(map[string]bool)
	for _, requirement := range security {
		names := make([]string, 0, len(requirement))
		for name := range requirement {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if seen[name] {
				continue
			}
			seen[name] = true
			scheme, ok := doc.Components.SecuritySchemes[name]
			if !ok {
				scheme, ok = doc.SecurityDefinitions[name]
			}
			if !ok {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(scheme.Type)) {
			case "apikey":
				varName := sanitizeSwaggerVarName(scheme.Name)
				switch strings.ToLower(strings.TrimSpace(scheme.In)) {
				case "query":
					out = append(out, swaggerParameter{Name: scheme.Name, In: "query", VarName: varName, Type: "string"})
				case "header":
					out = append(out, swaggerParameter{Name: scheme.Name, In: "header", VarName: varName, Example: "{{." + varName + "}}"})
				case "cookie":
					out = append(out, swaggerParameter{Name: "Cookie", In: "header", VarName: varName, Example: scheme.Name + "={{" + "." + varName + "}}"})
				}
			case "http":
				if strings.EqualFold(strings.TrimSpace(scheme.Scheme), "basic") {
					out = append(out, swaggerParameter{Name: "Authorization", In: "header", VarName: "basic_auth", Example: "Basic {{.basic_auth}}"})
				} else {
					out = append(out, swaggerParameter{Name: "Authorization", In: "header", VarName: "token", Example: "Bearer {{.token}}"})
				}
			case "oauth2", "openidconnect":
				out = append(out, swaggerParameter{Name: "Authorization", In: "header", VarName: "token", Example: "Bearer {{.token}}"})
			}
		}
		if len(out) > 0 {
			break
		}
	}
	return out
}

// sanitizeSwaggerVarName 把请求头 / 查询参数名转成合法变量名
func sanitizeSwaggerVarName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "api_key"
	}
	var builder strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			builder.WriteRune(r)
		default:
			builder.WriteRune('_')
		}
	}
	out := strings.Trim(builder.String(), "_")
	if out == "" {
		return "api_key"
	}
	return out
}

// swaggerBaseURL 计算压测目标基地址
//
// 优先级：显式 base_url > 文档 host/servers > 文档地址的 Origin
// 很多内网文档（如 Swagger UI 导出的 JSON）不写 host，此时用文档所在域名兜底，
// 避免用户一进来就卡在「缺少 host/servers」
func swaggerBaseURL(doc *swaggerDocument, override, sourceURL string) (string, error) {
	if base := strings.TrimSpace(override); base != "" {
		return strings.TrimRight(base, "/"), nil
	}

	origin := sourceOrigin(sourceURL)

	// OpenAPI 3：servers[0].url，支持模板变量与相对地址
	for _, server := range doc.Servers {
		raw := strings.TrimSpace(server.URL)
		if raw == "" {
			continue
		}
		for name, variable := range server.Variables {
			if variable.Default == nil {
				continue
			}
			raw = strings.ReplaceAll(raw, "{"+name+"}", fmt.Sprint(variable.Default))
		}
		raw = strings.ReplaceAll(raw, "{", "")
		raw = strings.ReplaceAll(raw, "}", "")
		if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
			return strings.TrimRight(raw, "/"), nil
		}
		if origin != "" {
			return strings.TrimRight(origin+ensureLeadingSlash(raw), "/"), nil
		}
		return strings.TrimRight(raw, "/"), nil
	}

	// Swagger 2：schemes[0] + host + basePath
	if doc.Host != "" {
		scheme := "https"
		if len(doc.Schemes) > 0 {
			scheme = doc.Schemes[0]
		}
		basePath := strings.TrimRight(doc.BasePath, "/")
		return fmt.Sprintf("%s://%s%s", scheme, doc.Host, basePath), nil
	}

	// 文档没写 host/servers：用文档地址的 Origin 兜底
	if origin != "" {
		return origin + strings.TrimRight(doc.BasePath, "/"), nil
	}

	// 还是没有就把基地址留空：接口路径照样能导入，用户之后在基础地址或压测目标里补
	return "", nil
}

// sourceOrigin 取文档地址的 scheme://host；不是 URL 时返回空
func sourceOrigin(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}

// ensureLeadingSlash 相对路径补前导斜杠
func ensureLeadingSlash(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "/") {
		return path
	}
	return "/" + path
}

// LoadSwaggerSource 读取文档：source 既可以是 URL，也可以是文档原文
//
// 与 HAR 导入保持同一形态：粘贴内容或给个地址都能用，省得先下载到本地
func LoadSwaggerSource(source string, timeout time.Duration) ([]byte, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, fmt.Errorf("文档内容不能为空")
	}
	// 文档原文一定带有 { 或 openapi/swagger 字段，不会以 http 开头
	if !strings.HasPrefix(source, "http://") && !strings.HasPrefix(source, "https://") {
		return []byte(source), nil
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(source)
	if err != nil {
		return nil, fmt.Errorf("下载接口文档失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载接口文档失败: HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 20<<20))
}
