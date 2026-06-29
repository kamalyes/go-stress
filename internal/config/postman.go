/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\config\postman.go
 * @Description: Postman Collection v2.1 导入：集合 / 文件夹 / 请求 / 变量 / 认证 / 请求体 / 脚本映射
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// PostmanImportOptions Postman Collection 解析选项
type PostmanImportOptions struct {
	// BaseURL 覆盖集合变量/请求里的基地址
	BaseURL string
	// Filter 只解析 URL/名称包含该关键字的请求（可选）
	Filter string
	// SourceURL 文档地址；文档没写基地址时用它推导目标 Origin
	SourceURL string
}

// PostmanBuildOptions Postman Collection 组装选项
type PostmanBuildOptions struct {
	BaseURL   string
	Order     []int
	Variables map[string]any
	Filter    string
	SourceURL string
}

// PostmanParamInfo 请求头 / Query 参数摘要（向导页展示用）
type PostmanParamInfo struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
	Type     string `json:"type,omitempty"`
	Example  any    `json:"example,omitempty"`
	Default  any    `json:"default,omitempty"`
}

// PostmanRequestInfo 一个可导入的 Postman 请求
type PostmanRequestInfo struct {
	Index    int                `json:"index"`
	Name     string             `json:"name"`
	Folder   string             `json:"folder,omitempty"`
	Method   string             `json:"method"`
	URL      string             `json:"url"`
	Path     string             `json:"path"`
	Summary  string             `json:"summary,omitempty"`
	Headers  []PostmanParamInfo `json:"headers,omitempty"`
	Query    []PostmanParamInfo `json:"query,omitempty"`
	HasBody  bool               `json:"has_body"`
	BodyMode string             `json:"body_mode,omitempty"`
}

// PostmanAnalysis 集合分析结果：向导页据此渲染请求清单与变量
type PostmanAnalysis struct {
	Title       string               `json:"title"`
	Description string               `json:"description,omitempty"`
	BaseURL     string               `json:"base_url"`
	Requests    []PostmanRequestInfo `json:"requests"`
	Variables   map[string]any       `json:"variables"`
	Skipped     []string             `json:"skipped,omitempty"`
	Warnings    []string             `json:"warnings,omitempty"`

	entries []postmanEntry
}

// PostmanImportResult 导入结果
type PostmanImportResult struct {
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	BaseURL     string   `json:"base_url"`
	APICount    int      `json:"api_count"`
	Skipped     []string `json:"skipped,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
	Config      *Config  `json:"-"`
}

// ===== Postman Collection v2.1 原始结构 =====

// ===== 解析与转换 =====

// AnalyzePostman 解析 Postman Collection，返回请求清单与变量候选
func AnalyzePostman(data []byte, opts PostmanImportOptions) (*PostmanAnalysis, error) {
	collection, err := parsePostmanCollection(data)
	if err != nil {
		return nil, err
	}

	ctx := &postmanContext{
		variables:     make(map[string]any),
		collectionVar: make(map[string]string),
		urlVariables:  make(map[string]string),
	}
	// 集合变量先收口：值里也可能引用别的变量
	for _, variable := range collection.Variable {
		key := strings.TrimSpace(variable.Key)
		if key == "" {
			continue
		}
		ctx.collectionVar[key] = string(variable.Value)
	}
	for key, value := range ctx.collectionVar {
		ctx.variables[key] = value
	}

	entries := flattenPostmanItems(collection.Item, nil, collection.Auth, collection.Event, nil)
	if len(entries) == 0 {
		return nil, fmt.Errorf("Postman Collection 里没有可导入的请求")
	}

	// 先确定基地址：显式覆盖 > 集合 baseUrl 变量 > 首个绝对 URL 的 Origin > 文档地址
	baseURL := strings.TrimSpace(opts.BaseURL)
	baseVarKeys := postmanBaseVarKeys(ctx.collectionVar)
	ctx.baseVarKeys = append(ctx.baseVarKeys, baseVarKeys...)
	if baseURL == "" {
		if key, value := firstPostmanBaseVar(ctx.collectionVar); key != "" {
			baseURL = strings.TrimRight(value, "/")
			if !containsString(ctx.baseVarKeys, key) {
				ctx.baseVarKeys = append(ctx.baseVarKeys, key)
			}
		}
	}
	if baseURL == "" {
		for _, entry := range entries {
			if origin := postmanURLAbsoluteOrigin(entry.request); origin != "" {
				baseURL = origin
				break
			}
		}
	}
	if baseURL == "" {
		baseURL = sourceOrigin(opts.SourceURL)
	}
	baseURL = strings.TrimRight(baseURL, "/")
	ctx.baseURL = baseURL

	analysis := &PostmanAnalysis{
		Title:       strings.TrimSpace(string(collection.Info.Name)),
		Description: strings.TrimSpace(string(collection.Info.Description)),
		BaseURL:     baseURL,
		Variables:   ctx.variables,
	}
	if analysis.Title == "" {
		analysis.Title = "postman-import"
	}

	for i := range entries {
		entry := &entries[i]
		if entry.request == nil {
			continue
		}
		entry.index = len(analysis.entries)
		convertPostmanEntry(entry, ctx)
		if !entry.ok {
			if strings.TrimSpace(entry.skipWhy) != "" {
				analysis.Skipped = append(analysis.Skipped, entry.skipWhy)
			}
			continue
		}
		info := entry.info
		if opts.Filter != "" && !strings.Contains(strings.ToLower(info.URL+" "+info.Name+" "+info.Folder), strings.ToLower(opts.Filter)) {
			continue
		}
		info.Index = len(analysis.entries)
		analysis.Requests = append(analysis.Requests, info)
		entry.info = info
		analysis.entries = append(analysis.entries, *entry)
	}
	// 变量表只保留仍被引用的候选：避免把无关变量带给用户
	analysis.Variables = ctx.variables
	analysis.Warnings = append(analysis.Warnings, ctx.warnings...)
	return analysis, nil
}

// BuildPostmanConfig 按选择与顺序组装压测配置
func BuildPostmanConfig(data []byte, opts PostmanBuildOptions) (*PostmanAnalysis, *Config, error) {
	analysis, err := AnalyzePostman(data, PostmanImportOptions{
		BaseURL:   opts.BaseURL,
		Filter:    opts.Filter,
		SourceURL: opts.SourceURL,
	})
	if err != nil {
		return nil, nil, err
	}
	// 变量覆盖发生在生成 API 之前：URL/请求头/请求体里引用的是覆盖后的值
	for name, value := range opts.Variables {
		if _, exists := analysis.Variables[name]; exists {
			analysis.Variables[name] = value
			continue
		}
		analysis.Variables[name] = value
	}
	order := opts.Order
	if len(order) == 0 {
		order = make([]int, 0, len(analysis.entries))
		for i := range analysis.entries {
			order = append(order, i)
		}
	}
	apis := make([]APIConfig, 0, len(order))
	variables := map[string]any{}
	for _, index := range order {
		if index < 0 || index >= len(analysis.entries) {
			continue
		}
		entry := analysis.entries[index]
		api := entry.api
		api.Name = postmanAPIName(entry)
		api.Tags = postmanAPITags(entry)
		api.Weight = 1
		apis = append(apis, api)
	}
	if len(apis) == 0 {
		return nil, nil, fmt.Errorf("没有选中任何请求")
	}
	// 只把实际引用到的变量写入配置：URL、请求头、请求体与断言里出现的 {{.var}}
	for _, api := range apis {
		collectTemplateVariables(api.Path, analysis.Variables, variables)
		collectTemplateVariables(api.URL, analysis.Variables, variables)
		collectTemplateVariables(api.Body, analysis.Variables, variables)
		for _, value := range api.Headers {
			collectTemplateVariables(value, analysis.Variables, variables)
		}
	}
	// 即使请求里没有引用，用户手动填写的变量也一并带上（方便在变量表里维护）
	for name, value := range analysis.Variables {
		if _, exists := variables[name]; exists {
			continue
		}
		if value != nil && fmt.Sprint(value) != "" {
			variables[name] = value
		}
	}

	cfg := &Config{
		Protocol:    ProtocolHTTP,
		Host:        analysis.BaseURL,
		URL:         analysis.BaseURL,
		Concurrency: 10,
		Duration:    time.Minute,
		Timeout:     30 * time.Second,
		APIs:        apis,
		Variables:   variables,
	}
	analysis.Variables = variables
	return analysis, cfg, nil
}

// ImportPostman 把 Postman Collection 整体转成压测配置
func ImportPostman(data []byte, opts PostmanImportOptions) (*PostmanImportResult, error) {
	analysis, cfg, err := BuildPostmanConfig(data, PostmanBuildOptions{
		BaseURL:   opts.BaseURL,
		Filter:    opts.Filter,
		SourceURL: opts.SourceURL,
	})
	if err != nil {
		return nil, err
	}
	if len(cfg.APIs) == 0 {
		return nil, fmt.Errorf("Postman Collection 里没有可导入的请求")
	}
	return &PostmanImportResult{
		Title:       analysis.Title,
		Description: analysis.Description,
		BaseURL:     analysis.BaseURL,
		APICount:    len(cfg.APIs),
		Skipped:     analysis.Skipped,
		Warnings:    analysis.Warnings,
		Config:      cfg,
	}, nil
}

// parsePostmanCollection 解析并校验 Postman Collection
func parsePostmanCollection(data []byte) (*postmanCollection, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, fmt.Errorf("Postman Collection 内容不能为空")
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("解析 Postman Collection 失败: %w", err)
	}
	if _, hasOpenAPI := probe["openapi"]; hasOpenAPI {
		return nil, fmt.Errorf("这是 OpenAPI 文档，不是 Postman Collection")
	}
	if _, hasSwagger := probe["swagger"]; hasSwagger {
		return nil, fmt.Errorf("这是 Swagger 文档，不是 Postman Collection")
	}
	var collection postmanCollection
	if err := json.Unmarshal(data, &collection); err != nil {
		return nil, fmt.Errorf("解析 Postman Collection 失败: %w", err)
	}
	if len(collection.Item) == 0 && !strings.Contains(collection.Info.Schema, "postman") {
		return nil, fmt.Errorf("不是 Postman Collection 文档：缺少 item 与 info.schema")
	}
	return &collection, nil
}

// flattenPostmanItems 递归展开文件夹与请求，继承文件夹级 auth / event
func flattenPostmanItems(items []postmanItem, folderParts []string, auth *postmanAuth, events []postmanEvent, out []postmanEntry) []postmanEntry {
	for _, item := range items {
		itemAuth := auth
		if item.Auth != nil && strings.TrimSpace(item.Auth.Type) != "" {
			itemAuth = item.Auth
		}
		itemEvents := append([]postmanEvent(nil), events...)
		itemEvents = append(itemEvents, item.Event...)

		if len(item.Item) > 0 {
			nextFolder := append(append([]string(nil), folderParts...), strings.TrimSpace(item.Name))
			out = flattenPostmanItems(item.Item, nextFolder, itemAuth, itemEvents, out)
			continue
		}
		if item.Request == nil {
			continue
		}
		entryAuth := itemAuth
		if item.Request.Auth != nil && strings.TrimSpace(item.Request.Auth.Type) != "" {
			entryAuth = item.Request.Auth
		}
		out = append(out, postmanEntry{
			name:    strings.TrimSpace(item.Name),
			folder:  strings.Join(folderParts, " / "),
			request: item.Request,
			auth:    entryAuth,
			events:  itemEvents,
		})
	}
	return out
}

// convertPostmanEntry 把单个 Postman 请求转换成 APIConfig 与展示信息
func convertPostmanEntry(entry *postmanEntry, ctx *postmanContext) {
	req := entry.request
	if req == nil {
		return
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = "GET"
	}

	// URL 变量（Postman url.variable）作为路径参数默认值
	urlVars := map[string]string{}
	for _, variable := range req.URL.Variable {
		key := strings.TrimSpace(variable.Key)
		if key == "" {
			continue
		}
		urlVars[key] = string(variable.Value)
		ctx.urlVariables[key] = string(variable.Value)
	}

	rawURL := strings.TrimSpace(req.URL.Raw)
	if rawURL == "" {
		rawURL = buildPostmanRawURL(req.URL)
	}
	if rawURL == "" {
		entry.ok = false
		entry.skipWhy = fmt.Sprintf("请求 %s 缺少 URL，已跳过", entryLabel(entry))
		return
	}

	// 去掉集合 baseUrl 变量前缀，让请求落到相对路径上
	relative := stripPostmanBasePrefix(rawURL, ctx.baseVarKeys)
	apiHost := ""
	if hasPostmanHTTPScheme(relative) {
		parsed, err := url.Parse(relative)
		if err == nil && parsed.Host != "" {
			origin := parsed.Scheme + "://" + parsed.Host
			if ctx.baseURL != "" && strings.EqualFold(origin, ctx.baseURL) {
				relative = parsed.RequestURI()
			} else if ctx.baseURL == "" {
				ctx.baseURL = origin
				relative = parsed.RequestURI()
			} else {
				apiHost = origin
				relative = parsed.RequestURI()
			}
		}
	}
	if relative == "" {
		relative = "/"
	}
	if !strings.HasPrefix(relative, "/") && !strings.HasPrefix(relative, "?") {
		relative = "/" + relative
	}

	pathPart, rawQuery, _ := strings.Cut(relative, "?")
	pathPart = convertPostmanTemplate(pathPart, ctx)
	pathPart = postmanBraceParam.ReplaceAllString(pathPart, "{{.$1}}")
	pathPart = postmanColonParam.ReplaceAllString(pathPart, "$1{{.$2}}")

	// 路径参数默认值写入变量表
	for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(pathPart, -1) {
		name := match[1]
		if value, ok := urlVars[name]; ok {
			setPostmanVariableDefault(ctx, name, value)
		} else {
			ensurePostmanVariable(ctx, name)
		}
	}

	queryInfo := make([]PostmanParamInfo, 0)
	queryPairs := splitPostmanQuery(rawQuery)
	if len(queryPairs) == 0 && len(req.URL.Query) > 0 {
		for _, kv := range req.URL.Query {
			if kv.Disabled || strings.TrimSpace(kv.Key) == "" {
				continue
			}
			queryPairs = append(queryPairs, postmanQueryPair{Key: kv.Key, Value: string(kv.Value)})
		}
	}
	queryParts := make([]string, 0, len(queryPairs))
	for _, pair := range queryPairs {
		key := strings.TrimSpace(pair.Key)
		if key == "" {
			continue
		}
		value := convertPostmanTemplate(pair.Value, ctx)
		example := any(value)
		if value == "" {
			example = ""
		}
		queryInfo = append(queryInfo, PostmanParamInfo{
			Name:    key,
			In:      "query",
			Example: example,
		})
		if strings.Contains(value, "{{") {
			// 值本身已经是模板：直接拼到查询串，避免再套一层变量
			queryParts = append(queryParts, key+"="+value)
			for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(value, -1) {
				ensurePostmanVariable(ctx, match[1])
			}
			continue
		}
		ensurePostmanVariable(ctx, key)
		if value != "" {
			setPostmanVariableDefault(ctx, key, value)
		}
		queryParts = append(queryParts, key+"={{."+key+"}}")
	}
	// 请求头
	headers := make(map[string]string)
	headerInfo := make([]PostmanParamInfo, 0, len(req.Header))
	for _, header := range req.Header {
		key := strings.TrimSpace(header.Key)
		if key == "" || header.Disabled {
			continue
		}
		if strings.EqualFold(key, "content-length") {
			continue
		}
		value := convertPostmanTemplate(string(header.Value), ctx)
		for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(value, -1) {
			ensurePostmanVariable(ctx, match[1])
		}
		headers[key] = value
		headerInfo = append(headerInfo, PostmanParamInfo{
			Name:    key,
			In:      "header",
			Example: value,
		})
	}

	// 认证
	applyPostmanAuth(entry.auth, ctx, headers, &queryParts)

	pathWithQuery := pathPart
	if len(queryParts) > 0 {
		pathWithQuery += "?" + strings.Join(queryParts, "&")
	}

	// 请求体
	body, bodyMode, bodyWarnings := buildPostmanBody(req.Body, headers, ctx)
	if bodyMode == "" {
		bodyMode = "none"
	}
	for _, warning := range bodyWarnings {
		ctx.warnings = append(ctx.warnings, warning)
	}

	// 测试脚本：识别状态码、JSONPath/文本/正则/响应头/耗时断言与常见变量提取
	verify, extractors := extractPostmanScript(entry, ctx)

	summary := strings.TrimSpace(string(req.Description))
	if summary == "" {
		summary = strings.TrimSpace(string(entry.name))
	}

	name := entryLabel(entry)
	info := PostmanRequestInfo{
		Name:     name,
		Folder:   entry.folder,
		Method:   method,
		URL:      rawURL,
		Path:     pathWithQuery,
		Summary:  summary,
		Headers:  headerInfo,
		Query:    queryInfo,
		HasBody:  body != "",
		BodyMode: bodyMode,
	}
	api := APIConfig{
		Name:       name,
		Method:     method,
		Host:       apiHost,
		Path:       pathWithQuery,
		Headers:    headers,
		Body:       body,
		Verify:     verify,
		Extractors: extractors,
		Weight:     1,
	}
	if apiHost != "" && !strings.HasPrefix(pathWithQuery, "/") {
		api.Path = "/" + pathWithQuery
	}
	entry.info = info
	entry.api = api
	entry.ok = true
}

// entryLabel 请求展示名：优先名称，其次方法 + 路径
func entryLabel(entry *postmanEntry) string {
	if strings.TrimSpace(entry.name) != "" {
		return strings.TrimSpace(entry.name)
	}
	method := strings.ToUpper(strings.TrimSpace(entry.request.Method))
	if method == "" {
		method = "GET"
	}
	raw := strings.TrimSpace(entry.request.URL.Raw)
	if raw == "" {
		raw = buildPostmanRawURL(entry.request.URL)
	}
	if raw == "" {
		return method
	}
	return method + " " + raw
}

// LoadPostmanSource 读取 Postman Collection：支持 URL 与原文
func LoadPostmanSource(source string, timeout time.Duration) ([]byte, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return LoadSwaggerSource(source, timeout)
}

// containsString 判断切片里是否包含目标值
func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
