/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-23 00:00:00
 * @FilePath: \go-stress\internal\config\export_spec.go
 * @Description: 导出数据模型：把用例配置 / 接口定义统一收敛成可导出为 Postman 与 OpenAPI 3 的结构
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ExportAPI 可导出的单个接口：在 APIConfig 基础上补齐文档字段
type ExportAPI struct {
	APIConfig
	Description    string `json:"description,omitempty"`
	Group          string `json:"group,omitempty"`
	ResponseStatus int    `json:"response_status,omitempty"`
	ResponseBody   string `json:"response_body,omitempty"`
}

// ExportSpec 导出规格：一份用例或一组接口定义
type ExportSpec struct {
	Title       string         `json:"title"`
	Version     string         `json:"version"`
	Description string         `json:"description,omitempty"`
	BaseURL     string         `json:"base_url,omitempty"`
	APIs        []ExportAPI    `json:"apis"`
	Variables   map[string]any `json:"variables,omitempty"`
}

// ExportOptions 导出选项
type ExportOptions struct {
	Format string // json / yaml（Postman 固定 JSON）
}

// exportConfigDoc 读取用例正文的最小结构：不跑完整加载器，避免预检/环境变量影响导出
type exportConfigDoc struct {
	Host      string            `yaml:"host"`
	URL       string            `yaml:"url"`
	Method    string            `yaml:"method"`
	Path      string            `yaml:"path"`
	Headers   map[string]string `yaml:"headers"`
	Body      string            `yaml:"body"`
	Variables map[string]any    `yaml:"variables"`
	APIs      []APIConfig       `yaml:"apis"`
}

// ExportSpecFromCaseContent 从用例正文（YAML/JSON）解析导出规格
func ExportSpecFromCaseContent(content []byte, title, version string) (*ExportSpec, error) {
	if strings.TrimSpace(string(content)) == "" {
		return nil, fmt.Errorf("用例内容为空")
	}
	var doc exportConfigDoc
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, fmt.Errorf("解析用例正文失败: %w", err)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(doc.Host), "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(strings.TrimSpace(doc.URL), "/")
	}
	apis := doc.APIs
	if len(apis) == 0 {
		// 单接口配置：顶层字段就是唯一接口
		single := APIConfig{
			Method:  doc.Method,
			Path:    doc.Path,
			Headers: doc.Headers,
			Body:    doc.Body,
			Weight:  1,
		}
		if strings.TrimSpace(single.Method) == "" {
			single.Method = "GET"
		}
		if strings.TrimSpace(doc.URL) != "" {
			single.URL = doc.URL
		}
		apis = []APIConfig{single}
	}
	if strings.TrimSpace(title) == "" {
		title = "export"
	}
	if strings.TrimSpace(version) == "" {
		version = "1.0.0"
	}
	spec := &ExportSpec{
		Title:     strings.TrimSpace(title),
		Version:   strings.TrimSpace(version),
		BaseURL:   baseURL,
		Variables: copyExportVariables(doc.Variables),
		APIs:      make([]ExportAPI, 0, len(apis)),
	}
	for _, api := range apis {
		if strings.TrimSpace(api.Name) == "" {
			api.Name = fmt.Sprintf("%s %s", strings.ToUpper(exportFirstNonEmpty(api.Method, "GET")), exportFirstNonEmpty(api.Path, api.URL))
		}
		if strings.TrimSpace(api.Method) == "" {
			api.Method = "GET"
		}
		item := ExportAPI{APIConfig: api}
		if len(api.Tags) > 0 {
			item.Group = strings.TrimSpace(api.Tags[0])
		}
		spec.APIs = append(spec.APIs, item)
	}
	if spec.BaseURL == "" {
		spec.BaseURL = deriveExportBaseURL(spec.APIs)
	}
	return spec, nil
}

// ExportSpecFromConfig 从配置对象构造导出规格
func ExportSpecFromConfig(cfg *Config, title, version string) *ExportSpec {
	if cfg == nil {
		return &ExportSpec{Title: title, Version: version}
	}
	if strings.TrimSpace(title) == "" {
		title = "export"
	}
	if strings.TrimSpace(version) == "" {
		version = "1.0.0"
	}
	spec := &ExportSpec{
		Title:     strings.TrimSpace(title),
		Version:   strings.TrimSpace(version),
		BaseURL:   strings.TrimRight(exportFirstNonEmpty(cfg.Host, cfg.URL), "/"),
		Variables: copyExportVariables(cfg.Variables),
		APIs:      make([]ExportAPI, 0, len(cfg.APIs)),
	}
	for _, api := range cfg.APIs {
		item := ExportAPI{APIConfig: api}
		if len(api.Tags) > 0 {
			item.Group = strings.TrimSpace(api.Tags[0])
		}
		spec.APIs = append(spec.APIs, item)
	}
	if spec.BaseURL == "" {
		spec.BaseURL = deriveExportBaseURL(spec.APIs)
	}
	return spec
}

// copyExportVariables 复制变量表，空表返回 nil
func copyExportVariables(values map[string]any) map[string]any {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		out[key] = value
	}
	return out
}

// deriveExportBaseURL 从绝对 URL 接口推导基地址
func deriveExportBaseURL(apis []ExportAPI) string {
	for _, api := range apis {
		raw := strings.TrimSpace(exportFirstNonEmpty(api.URL, api.Path))
		if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
			continue
		}
		parsed, err := url.Parse(raw)
		if err == nil && parsed.Scheme != "" && parsed.Host != "" {
			return parsed.Scheme + "://" + parsed.Host
		}
	}
	return ""
}

// exportFirstNonEmpty 返回第一个非空字符串
func exportFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// exportTemplatePattern 匹配 go-stress 模板里的变量引用 {{.name}}
var exportTemplatePattern = regexp.MustCompile(`\{\{\s*\.([A-Za-z0-9_.-]+)\s*\}\}`)

// exportBracePlaceholder 匹配 {{name}} / {name} 占位符
var exportBracePlaceholder = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}`)

// exportSingleBracePlaceholder 匹配 OpenAPI 路径参数 {name}
var exportSingleBracePlaceholder = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// goStressToPostmanTemplate 把 go-stress 模板转成 Postman 变量写法
func goStressToPostmanTemplate(text string) string {
	if text == "" || !strings.Contains(text, "{{") {
		return text
	}
	// 先处理变量 {{.var}} → {{var}}
	out := exportTemplatePattern.ReplaceAllString(text, "{{$1}}")
	// 常见内置函数映射回 Postman 动态变量
	replacements := []struct {
		pattern *regexp.Regexp
		value   string
	}{
		{regexp.MustCompile(`\{\{\s*(?:uuid|randomUUID)\s*\}\}`), "{{$guid}}"},
		{regexp.MustCompile(`\{\{\s*(?:unix|unixTime|timestamp)\s*\}\}`), "{{$timestamp}}"},
		{regexp.MustCompile(`\{\{\s*randomInt\s+[^{}]*\}\}`), "{{$randomInt}}"},
		{regexp.MustCompile(`\{\{\s*randomEmail\s*\}\}`), "{{$randomEmail}}"},
		{regexp.MustCompile(`\{\{\s*randomBool\s*\}\}`), "{{$randomBoolean}}"},
		{regexp.MustCompile(`\{\{\s*randomPhone\s*\}\}`), "{{$randomPhoneNumber}}"},
		{regexp.MustCompile(`\{\{\s*randomIP\s*\}\}`), "{{$randomIP}}"},
		{regexp.MustCompile(`\{\{\s*randomColor\s*\}\}`), "{{$randomColor}}"},
		{regexp.MustCompile(`\{\{\s*randomHexColor\s*\}\}`), "{{$randomHexColor}}"},
		{regexp.MustCompile(`\{\{\s*randomName\s*\}\}`), "{{$randomFullName}}"},
		{regexp.MustCompile(`\{\{\s*randomCity\s*\}\}`), "{{$randomCity}}"},
		{regexp.MustCompile(`\{\{\s*randomCountry\s*\}\}`), "{{$randomCountry}}"},
		{regexp.MustCompile(`\{\{\s*randomString\s+[^{}]*\}\}`), "{{$randomAlphaNumeric}}"},
		{regexp.MustCompile(`\{\{\s*randomAlpha\s+[^{}]*\}\}`), "{{$randomAlphaNumeric}}"},
	}
	for _, item := range replacements {
		out = item.pattern.ReplaceAllString(out, item.value)
	}
	return out
}

// goStressToOpenAPIPath 把路径里的模板与占位符统一成 OpenAPI 的 {var}
func goStressToOpenAPIPath(path string) string {
	out := exportTemplatePattern.ReplaceAllString(path, "{$1}")
	out = exportBracePlaceholder.ReplaceAllString(out, "{$1}")
	out = postmanColonParam.ReplaceAllString(out, "$1{$2}")
	return out
}

// exportResolveValue 用变量默认值解析模板；解析不了时保留占位符
func exportResolveValue(text string, variables map[string]any) string {
	if text == "" || !strings.Contains(text, "{{") {
		return text
	}
	return exportTemplatePattern.ReplaceAllStringFunc(text, func(match string) string {
		name := exportTemplatePattern.FindStringSubmatch(match)[1]
		if value, ok := variables[name]; ok && value != nil {
			return fmt.Sprint(value)
		}
		return "{{" + name + "}}"
	})
}

// exportSplitQuery 拆分查询串，保留键值原文
func exportSplitQuery(raw string) [][2]string {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "?")
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "&")
	out := make([][2]string, 0, len(parts))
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
		out = append(out, [2]string{key, value})
	}
	return out
}

// exportPathVariables 从路径模板里提取变量名（保持出现顺序去重）
func exportPathVariables(path string) []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	for _, match := range exportTemplatePattern.FindAllStringSubmatch(path, -1) {
		add(match[1])
	}
	for _, match := range exportBracePlaceholder.FindAllStringSubmatch(path, -1) {
		add(match[1])
	}
	for _, match := range exportSingleBracePlaceholder.FindAllStringSubmatch(path, -1) {
		add(match[1])
	}
	for _, match := range postmanColonParam.FindAllStringSubmatch(path, -1) {
		add(match[2])
	}
	return out
}

// exportSplitTarget 拆出接口的 host 与 path/query
func exportSplitTarget(api ExportAPI, baseURL string) (apiHost, path, rawQuery string) {
	raw := strings.TrimSpace(api.URL)
	host := strings.TrimRight(strings.TrimSpace(api.Host), "/")
	if raw == "" {
		raw = strings.TrimSpace(api.Path)
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		if parsed, err := url.Parse(raw); err == nil {
			apiHost = parsed.Scheme + "://" + parsed.Host
			path = parsed.Path
			rawQuery = parsed.RawQuery
			if path == "" {
				path = "/"
			}
			return apiHost, path, rawQuery
		}
	}
	path, rawQuery, _ = strings.Cut(raw, "?")
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	apiHost = host
	if apiHost == "" {
		apiHost = baseURL
	}
	return apiHost, path, rawQuery
}

// exportContentType 取请求头里的 Content-Type（忽略大小写）
func exportContentType(headers map[string]string) string {
	for key, value := range headers {
		if strings.EqualFold(key, "content-type") {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// exportParseStatus 把断言期望值解析成状态码
func exportParseStatus(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int32:
		return int(typed)
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		code, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return code
		}
	}
	return 0
}

// exportStatusCodes 提取接口断言里的状态码
func exportStatusCodes(api ExportAPI) []int {
	out := make([]int, 0, 2)
	seen := map[int]bool{}
	for _, verify := range api.Verify {
		normalized, ok := NormalizeVerifyType(verify.Type)
		if !ok || string(normalized) != "STATUS_CODE" {
			continue
		}
		code := exportParseStatus(verify.Expect)
		if code <= 0 || seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, code)
	}
	return out
}
