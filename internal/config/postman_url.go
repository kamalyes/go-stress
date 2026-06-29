/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\config\postman_url.go
 * @Description: Postman URL、变量与查询串处理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"net/url"
	"strings"
)

// postmanAPIName 生成 API 名
func postmanAPIName(entry postmanEntry) string {
	if strings.TrimSpace(entry.info.Name) != "" {
		return entry.info.Name
	}
	return entryLabel(&entry)
}

// postmanAPITags Postman 文件夹路径作为标签，用于接口定义自动归类目录
func postmanAPITags(entry postmanEntry) []string {
	if strings.TrimSpace(entry.folder) == "" {
		return nil
	}
	return []string{entry.folder}
}

// buildPostmanRawURL 从 url 对象的 host/path/query 还原 raw
func buildPostmanRawURL(u postmanURL) string {
	if strings.TrimSpace(u.Raw) != "" {
		return u.Raw
	}
	host := strings.Join(u.Host, ".")
	if u.Port != "" {
		host += ":" + u.Port
	}
	path := strings.Join(u.Path, "/")
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	query := make([]string, 0, len(u.Query))
	for _, kv := range u.Query {
		if kv.Disabled || strings.TrimSpace(kv.Key) == "" {
			continue
		}
		if string(kv.Value) == "" {
			query = append(query, kv.Key)
			continue
		}
		query = append(query, kv.Key+"="+string(kv.Value))
	}
	raw := ""
	if u.Protocol != "" {
		raw = u.Protocol + "://"
	}
	raw += host + path
	if len(query) > 0 {
		raw += "?" + strings.Join(query, "&")
	}
	if u.Hash != "" {
		raw += "#" + u.Hash
	}
	return raw
}

// postmanURLAbsoluteOrigin 取请求 URL 的 scheme://host；不是绝对地址返回空
func postmanURLAbsoluteOrigin(req *postmanRequest) string {
	if req == nil {
		return ""
	}
	raw := strings.TrimSpace(req.URL.Raw)
	if raw == "" {
		raw = buildPostmanRawURL(req.URL)
	}
	raw = strings.TrimSpace(raw)
	if !hasPostmanHTTPScheme(raw) {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return ""
	}
	// url.Parse 已把 scheme 转成小写
	return parsed.Scheme + "://" + parsed.Host
}

// hasPostmanHTTPScheme 判断是否以 http:// 或 https:// 开头，scheme 不区分大小写
func hasPostmanHTTPScheme(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// postmanBaseVarKeys 找出可能承载基地址的变量名
func postmanBaseVarKeys(vars map[string]string) []string {
	candidates := []string{"baseUrl", "base_url", "baseURL", "host", "url", "apiUrl", "api_url"}
	out := make([]string, 0, len(candidates))
	for _, key := range candidates {
		if _, ok := vars[key]; ok {
			out = append(out, key)
		}
	}
	return out
}

// firstPostmanBaseVar 取第一个值为绝对地址的基地址变量
func firstPostmanBaseVar(vars map[string]string) (string, string) {
	for _, key := range postmanBaseVarKeys(vars) {
		value := strings.TrimSpace(vars[key])
		if hasPostmanHTTPScheme(value) {
			return key, value
		}
	}
	return "", ""
}

// stripPostmanBasePrefix 去掉 raw URL 开头的 {{baseUrl}} 占位符
func stripPostmanBasePrefix(raw string, baseKeys []string) string {
	trimmed := strings.TrimSpace(raw)
	for _, key := range baseKeys {
		for _, token := range []string{"{{" + key + "}}", "{{ " + key + " }}"} {
			if strings.HasPrefix(trimmed, token) {
				rest := strings.TrimPrefix(trimmed, token)
				if rest == "" {
					return "/"
				}
				if !strings.HasPrefix(rest, "/") && !strings.HasPrefix(rest, "?") {
					rest = "/" + rest
				}
				return rest
			}
		}
	}
	return trimmed
}

// convertPostmanTemplate 把 Postman 的 {{变量}} 转成 go-stress 的 {{.变量}}
//
// 动态变量（{{$guid}} 等）映射到内置函数；集合变量的默认值同步登记到上下文
func convertPostmanTemplate(text string, ctx *postmanContext) string {
	return expandPostmanTemplate(text, ctx, map[string]bool{})
}

// expandPostmanTemplate 递归展开集合变量；expanding 记录展开链上的变量，
// 自引用或成环时不再展开，只保留变量引用
func expandPostmanTemplate(text string, ctx *postmanContext, expanding map[string]bool) string {
	if text == "" || !strings.Contains(text, "{{") {
		return text
	}
	return postmanVarPattern.ReplaceAllStringFunc(text, func(match string) string {
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}"))
		if inner == "" {
			return match
		}
		if strings.HasPrefix(inner, "$") {
			if replacement, ok := postmanDynamicVars[inner]; ok {
				return replacement
			}
			return "{{." + strings.TrimPrefix(inner, "$") + "}}"
		}
		// 已经是 go-stress 写法（{{.x}}）时不重复转换
		if strings.HasPrefix(inner, ".") {
			name := strings.TrimPrefix(inner, ".")
			ensurePostmanVariable(ctx, name)
			return "{{" + inner + "}}"
		}
		if value, ok := ctx.collectionVar[inner]; ok {
			if !expanding[inner] {
				expanding[inner] = true
				setPostmanVariableDefault(ctx, inner, expandPostmanTemplate(value, ctx, expanding))
				delete(expanding, inner)
			}
		} else {
			ensurePostmanVariable(ctx, inner)
		}
		return "{{." + inner + "}}"
	})
}

// ensurePostmanVariable 登记变量（默认空串），供向导页填写
func ensurePostmanVariable(ctx *postmanContext, name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if _, exists := ctx.variables[name]; exists {
		return
	}
	ctx.variables[name] = ""
}

// setPostmanVariableDefault 写入变量默认值：集合变量已有非空值时保留集合值
func setPostmanVariableDefault(ctx *postmanContext, name, value string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if existing, ok := ctx.variables[name]; ok {
		if existing != nil && strings.TrimSpace(fmt.Sprint(existing)) != "" {
			return
		}
	}
	ctx.variables[name] = value
}

// postmanQueryPair 查询串拆出的键值对
type postmanQueryPair struct {
	Key   string
	Value string
}

// splitPostmanQuery 按 & 与 = 拆分查询串，保留模板原文
func splitPostmanQuery(raw string) []postmanQueryPair {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "?")
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "&")
	out := make([]postmanQueryPair, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		if decoded, err := url.QueryUnescape(key); err == nil {
			key = decoded
		}
		if decoded, err := url.QueryUnescape(value); err == nil {
			value = decoded
		}
		out = append(out, postmanQueryPair{Key: key, Value: value})
	}
	return out
}
