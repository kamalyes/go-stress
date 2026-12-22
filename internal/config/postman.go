/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-23 00:00:00
 * @FilePath: \go-stress\internal\config\postman.go
 * @Description: Postman Collection v2.1 导入：集合 / 文件夹 / 请求 / 变量 / 认证 / 请求体 / 脚本映射
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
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

type postmanCollection struct {
	Info     postmanInfo       `json:"info"`
	Item     []postmanItem     `json:"item"`
	Variable []postmanVariable `json:"variable"`
	Auth     *postmanAuth      `json:"auth"`
	Event    []postmanEvent    `json:"event"`
}

type postmanInfo struct {
	Name        postmanText `json:"name"`
	Description postmanText `json:"description"`
	Schema      string      `json:"schema"`
	Version     any         `json:"version"`
}

type postmanItem struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description postmanText       `json:"description"`
	Item        []postmanItem     `json:"item"`
	Request     *postmanRequest   `json:"request"`
	Event       []postmanEvent    `json:"event"`
	Auth        *postmanAuth      `json:"auth"`
	Variable    []postmanVariable `json:"variable"`
}

type postmanRequest struct {
	Method      string       `json:"method"`
	Header      []postmanKV  `json:"header"`
	Body        *postmanBody `json:"body"`
	URL         postmanURL   `json:"url"`
	Auth        *postmanAuth `json:"auth"`
	Description postmanText  `json:"description"`
}

type postmanURL struct {
	Raw      string
	Protocol string
	Host     []string
	Port     string
	Path     []string
	Query    []postmanKV
	Variable []postmanVariable
	Hash     string
}

type postmanKV struct {
	Key         string      `json:"key"`
	Value       postmanText `json:"value"`
	Disabled    bool        `json:"disabled"`
	Type        string      `json:"type"`
	Description postmanText `json:"description"`
}

type postmanVariable struct {
	Key   string      `json:"key"`
	Value postmanText `json:"value"`
	Type  string      `json:"type"`
}

type postmanBody struct {
	Mode       string         `json:"mode"`
	Raw        postmanText    `json:"raw"`
	URLEncoded []postmanKV    `json:"urlencoded"`
	FormData   []postmanKV    `json:"formdata"`
	GraphQL    map[string]any `json:"graphql"`
	File       map[string]any `json:"file"`
	Options    map[string]any `json:"options"`
}

type postmanAuth struct {
	Type   string
	Params map[string]string
}

type postmanEvent struct {
	Listen string `json:"listen"`
	Script struct {
		Exec postmanStringList `json:"exec"`
		Type string            `json:"type"`
	} `json:"script"`
}

// postmanText 兼容 Postman 里「字符串或 {content} 对象」的文本字段
type postmanText string

func (t *postmanText) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*t = ""
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*t = postmanText(text)
		return nil
	}
	var obj struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(data, &obj); err == nil && obj.Content != "" {
		*t = postmanText(obj.Content)
		return nil
	}
	var value any
	if err := json.Unmarshal(data, &value); err == nil {
		*t = postmanText(fmt.Sprint(value))
		return nil
	}
	return fmt.Errorf("无法解析文本字段: %s", string(data))
}

// postmanStringList 兼容字符串或字符串数组
type postmanStringList []string

func (l *postmanStringList) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*l = []string{text}
		return nil
	}
	var values []any
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == nil {
			continue
		}
		out = append(out, fmt.Sprint(value))
	}
	*l = out
	return nil
}

// UnmarshalJSON 兼容 url 为字符串或对象两种写法
func (u *postmanURL) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err == nil {
		u.Raw = raw
		return nil
	}
	var aux struct {
		Raw      string            `json:"raw"`
		Protocol string            `json:"protocol"`
		Host     postmanStringList `json:"host"`
		Port     string            `json:"port"`
		Path     postmanStringList `json:"path"`
		Query    []postmanKV       `json:"query"`
		Variable []postmanVariable `json:"variable"`
		Hash     string            `json:"hash"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	u.Raw = aux.Raw
	u.Protocol = aux.Protocol
	u.Host = aux.Host
	u.Port = aux.Port
	u.Path = aux.Path
	u.Query = aux.Query
	u.Variable = aux.Variable
	u.Hash = aux.Hash
	return nil
}

// UnmarshalJSON 把 Postman auth 的数组参数摊平成 key → value
func (a *postmanAuth) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	a.Params = make(map[string]string)
	for key, value := range raw {
		if key == "type" {
			_ = json.Unmarshal(value, &a.Type)
			continue
		}
		var list []postmanKV
		if err := json.Unmarshal(value, &list); err == nil {
			for _, kv := range list {
				if strings.TrimSpace(kv.Key) == "" || kv.Disabled {
					continue
				}
				a.Params[kv.Key] = string(kv.Value)
			}
			continue
		}
		var text string
		if err := json.Unmarshal(value, &text); err == nil {
			a.Params[key] = text
		}
	}
	return nil
}

// ===== 解析与转换 =====

// postmanEntry 展平后的一个请求及其继承上下文
type postmanEntry struct {
	name    string
	folder  string
	request *postmanRequest
	auth    *postmanAuth
	events  []postmanEvent
	index   int
	info    PostmanRequestInfo
	api     APIConfig
	ok      bool
	skipWhy string
}

// postmanContext 转换上下文：集合变量、基地址与提示
type postmanContext struct {
	baseURL       string
	variables     map[string]any
	collectionVar map[string]string
	baseVarKeys   []string
	warnings      []string
	urlVariables  map[string]string
}

var (
	postmanVarPattern         = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)
	postmanGoStressVarPattern = regexp.MustCompile(`\{\{\s*\.([A-Za-z0-9_.-]+)\s*\}\}`)
	postmanColonParam         = regexp.MustCompile(`(^|/):([A-Za-z0-9_]+)`)
	postmanBraceParam         = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)
	postmanStatusTest         = regexp.MustCompile(`pm\.response\.to\.have\.status\(\s*(\d{3})\s*\)`)
	postmanJSONPathExpect     = regexp.MustCompile(`pm\.expect\(\s*(?:jsonData|pm\.response\.json\(\))((?:\.[A-Za-z0-9_$-]+|\[['"][^'"]+['"]\])+)\s*\)\.to\.(?:be\.)?(eql|equal|deep\.equal|include|contain|above|below|at\.least|at\.most|match)\(\s*([^)]*?)\s*\)`)
	postmanTextInclude        = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.text\(\)\s*\)\.to\.(?:include|contain)\(\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')\s*\)`)
	postmanTextMatch          = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.text\(\)\s*\)\.to\.match\(\s*/((?:[^/\\]|\\.)*)/[a-z]*\s*\)`)
	postmanHeaderExpect       = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.headers\.get\(\s*["']([^"']+)["']\s*\)\s*\)\.to\.(?:be\.)?(?:eql|equal|include)\(\s*([^)]*?)\s*\)`)
	postmanResponseTime       = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.responseTime\s*\)\.to\.be\.(below|above|at\.most|at\.least)\(\s*(\d+)\s*\)`)
	postmanExtractorJSONPath  = regexp.MustCompile(`pm\.(?:environment|collectionVariables|globals|variables)\.set\(\s*["']([^"']+)["']\s*,\s*(?:jsonData|pm\.response\.json\(\))((?:\.[A-Za-z0-9_$-]+|\[['"][^'"]+['"]\])+)\s*\)`)
	postmanExtractorHeader    = regexp.MustCompile(`pm\.(?:environment|collectionVariables|globals|variables)\.set\(\s*["']([^"']+)["']\s*,\s*pm\.response\.headers\.get\(\s*["']([^"']+)["']\s*\)\s*\)`)
	postmanUnmatchedScript    = regexp.MustCompile(`pm\.(?:expect|environment|collectionVariables|globals|variables|response\.to|response\.json)`)
)

// postmanDynamicVars Postman 动态变量 → go-stress 内置函数
var postmanDynamicVars = map[string]string{
	"$guid":               "{{uuid}}",
	"$randomUUID":         "{{uuid}}",
	"$randomInt":          "{{randomInt 0 1000}}",
	"$timestamp":          "{{unix}}",
	"$isoTimestamp":       `{{date "2006-01-02T15:04:05Z07:00"}}`,
	"$randomAlphaNumeric": "{{randomString 1}}",
	"$randomBoolean":      "{{randomBool}}",
	"$randomEmail":        "{{randomEmail}}",
	"$randomFirstName":    "{{randomName}}",
	"$randomLastName":     "{{randomName}}",
	"$randomFullName":     "{{randomName}}",
	"$randomCity":         "{{randomCity}}",
	"$randomCountry":      "{{randomCountry}}",
	"$randomPhoneNumber":  "{{randomPhone}}",
	"$randomIP":           "{{randomIP}}",
	"$randomColor":        "{{randomColor}}",
	"$randomHexColor":     "{{randomHexColor}}",
	"$randomDateRecent":   "{{randomDate}}",
	"$randomTime":         "{{randomTime}}",
	"$randomPrice":        "{{randomPrice 1 100}}",
	"$randomParagraph":    "{{randomString 32}}",
	"$randomWord":         "{{randomAlpha 6}}",
	"$randomStreetName":   "{{randomAlpha 8}}",
	"$randomJobTitle":     "{{randomAlpha 8}}",
}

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
	if strings.HasPrefix(relative, "http://") || strings.HasPrefix(relative, "https://") {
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
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	return strings.ToLower(parsed.Scheme) + "://" + parsed.Host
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
		if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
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
			setPostmanVariableDefault(ctx, inner, convertPostmanTemplate(value, ctx))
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

// extractPostmanScript 从 Postman 测试脚本里识别断言与变量提取器
func extractPostmanScript(entry *postmanEntry, ctx *postmanContext) ([]VerifyConfig, []ExtractorConfig) {
	if len(entry.events) == 0 {
		return nil, nil
	}
	verify := make([]VerifyConfig, 0)
	extractors := make([]ExtractorConfig, 0)
	seenVerify := map[string]bool{}
	seenExtractor := map[string]bool{}
	for _, event := range entry.events {
		listen := strings.ToLower(strings.TrimSpace(event.Listen))
		script := strings.TrimSpace(strings.Join(event.Script.Exec, "\n"))
		if script == "" {
			continue
		}
		switch listen {
		case "test":
			remaining := script
			// 状态码断言
			for _, match := range postmanStatusTest.FindAllStringSubmatch(script, -1) {
				code := 0
				_, _ = fmt.Sscanf(match[1], "%d", &code)
				key := fmt.Sprintf("status:%d", code)
				if code > 0 && !seenVerify[key] {
					seenVerify[key] = true
					verify = append(verify, VerifyConfig{
						Type:        VerifyTypeStatusCode,
						Operator:    "=",
						Expect:      code,
						Description: "Postman 测试脚本状态码断言",
					})
				}
			}
			remaining = postmanStatusTest.ReplaceAllString(remaining, "")
			// JSONPath 断言：pm.expect(jsonData.data.id).to.eql(1)
			for _, match := range postmanJSONPathExpect.FindAllStringSubmatch(script, -1) {
				jsonPath := postmanSelectorToJSONPath(match[1])
				operator := postmanExpectOperator(match[2])
				if jsonPath == "" || operator == "" {
					continue
				}
				expectRaw := strings.TrimSpace(match[3])
				expect := any(expectRaw)
				if operator == "regex" {
					expect = trimPostmanRegexLiteral(expectRaw)
				} else if literal, ok := parsePostmanLiteral(expectRaw); ok {
					expect = literal
				} else {
					continue
				}
				key := fmt.Sprintf("jsonpath:%s:%s:%v", jsonPath, operator, expect)
				if seenVerify[key] {
					continue
				}
				seenVerify[key] = true
				verify = append(verify, VerifyConfig{
					Type:        VerifyTypeJSONPath,
					JSONPath:    jsonPath,
					Operator:    ExpectOperator(operator),
					Expect:      expect,
					Description: "Postman 测试脚本 JSONPath 断言",
				})
			}
			remaining = postmanJSONPathExpect.ReplaceAllString(remaining, "")
			// 响应正文包含 / 正则
			for _, match := range postmanTextInclude.FindAllStringSubmatch(script, -1) {
				text, ok := parsePostmanLiteral(match[1])
				if !ok {
					continue
				}
				expect, _ := text.(string)
				key := "contains:" + expect
				if seenVerify[key] {
					continue
				}
				seenVerify[key] = true
				verify = append(verify, VerifyConfig{
					Type:        VerifyTypeContains,
					Expect:      expect,
					Description: "Postman 测试脚本正文包含断言",
				})
			}
			remaining = postmanTextInclude.ReplaceAllString(remaining, "")
			for _, match := range postmanTextMatch.FindAllStringSubmatch(script, -1) {
				pattern := unescapePostmanRegex(match[1])
				key := "regex:" + pattern
				if seenVerify[key] {
					continue
				}
				seenVerify[key] = true
				verify = append(verify, VerifyConfig{
					Type:        VerifyTypeRegex,
					Expect:      pattern,
					Description: "Postman 测试脚本正则断言",
				})
			}
			remaining = postmanTextMatch.ReplaceAllString(remaining, "")
			// 响应头断言
			for _, match := range postmanHeaderExpect.FindAllStringSubmatch(script, -1) {
				expectRaw := strings.TrimSpace(match[2])
				literal, ok := parsePostmanLiteral(expectRaw)
				if !ok {
					literal = strings.Trim(expectRaw, `"'`)
				}
				expect := fmt.Sprint(literal)
				key := "header:" + strings.ToLower(match[1]) + ":" + expect
				if seenVerify[key] {
					continue
				}
				seenVerify[key] = true
				verify = append(verify, VerifyConfig{
					Type:        VerifyType("HEADER"),
					JSONPath:    match[1],
					Operator:    "=",
					Expect:      expect,
					Description: "Postman 测试脚本响应头断言",
				})
			}
			remaining = postmanHeaderExpect.ReplaceAllString(remaining, "")
			// 响应耗时断言
			for _, match := range postmanResponseTime.FindAllStringSubmatch(script, -1) {
				code := 0
				_, _ = fmt.Sscanf(match[2], "%d", &code)
				if code <= 0 {
					continue
				}
				operator := map[string]string{
					"below":    "<",
					"at.most":  "<=",
					"above":    ">",
					"at.least": ">=",
				}[match[1]]
				key := fmt.Sprintf("time:%s:%d", operator, code)
				if seenVerify[key] {
					continue
				}
				seenVerify[key] = true
				verify = append(verify, VerifyConfig{
					Type:        VerifyType("RESPONSE_TIME"),
					Operator:    ExpectOperator(operator),
					Expect:      code,
					Description: "Postman 测试脚本响应耗时断言",
				})
			}
			remaining = postmanResponseTime.ReplaceAllString(remaining, "")
			// 变量提取：pm.environment.set("token", jsonData.data.token)
			for _, match := range postmanExtractorJSONPath.FindAllStringSubmatch(script, -1) {
				name := strings.TrimSpace(match[1])
				jsonPath := postmanSelectorToJSONPath(match[2])
				if name == "" || jsonPath == "" || seenExtractor["var:"+name] {
					continue
				}
				seenExtractor["var:"+name] = true
				extractors = append(extractors, ExtractorConfig{
					Name:     name,
					Source:   ExtractorSourceResponse,
					Type:     ExtractorTypeJSONPath,
					JSONPath: jsonPath,
				})
			}
			remaining = postmanExtractorJSONPath.ReplaceAllString(remaining, "")
			for _, match := range postmanExtractorHeader.FindAllStringSubmatch(script, -1) {
				name := strings.TrimSpace(match[1])
				header := strings.TrimSpace(match[2])
				if name == "" || header == "" || seenExtractor["var:"+name] {
					continue
				}
				seenExtractor["var:"+name] = true
				extractors = append(extractors, ExtractorConfig{
					Name:   name,
					Source: ExtractorSourceResponse,
					Type:   ExtractorTypeHeader,
					Header: header,
				})
			}
			remaining = postmanExtractorHeader.ReplaceAllString(remaining, "")
			if postmanUnmatchedScript.MatchString(remaining) {
				ctx.warnings = append(ctx.warnings, fmt.Sprintf("请求 %s 的测试脚本部分内容未自动转换，已识别常见断言与变量提取", entryLabel(entry)))
			}
		case "prerequest":
			ctx.warnings = append(ctx.warnings, fmt.Sprintf("请求 %s 的 Pre-request 脚本未自动转换，请按需迁移到脚本钩子", entryLabel(entry)))
		}
	}
	if len(verify) == 0 {
		verify = nil
	}
	if len(extractors) == 0 {
		extractors = nil
	}
	return verify, extractors
}

// postmanSelectorToJSONPath 把 Postman 的 jsonData.foo['bar'] 选择器转成 JSONPath
func postmanSelectorToJSONPath(selector string) string {
	trimmed := strings.TrimSpace(selector)
	if trimmed == "" {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("$")
	for i := 0; i < len(trimmed); i++ {
		switch trimmed[i] {
		case '\'':
			builder.WriteByte('"')
		case '"':
			builder.WriteByte('"')
		default:
			builder.WriteByte(trimmed[i])
		}
	}
	return builder.String()
}

// postmanExpectOperator 把 Postman chai 断言映射成 go-stress 操作符
func postmanExpectOperator(raw string) string {
	switch strings.TrimSpace(raw) {
	case "eql", "equal", "deep.equal":
		return "="
	case "include", "contain":
		return "contains"
	case "above":
		return ">"
	case "below":
		return "<"
	case "at.least":
		return ">="
	case "at.most":
		return "<="
	case "match":
		return "regex"
	default:
		return ""
	}
}

// trimPostmanRegexLiteral 去掉 /pattern/flags 的外层
func trimPostmanRegexLiteral(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "/") {
		if idx := strings.LastIndex(trimmed, "/"); idx > 0 {
			return unescapePostmanRegex(trimmed[1:idx])
		}
	}
	return unescapePostmanRegex(strings.Trim(trimmed, `"'`))
}

// unescapePostmanRegex 还原脚本里的正则转义
func unescapePostmanRegex(raw string) string {
	replacer := strings.NewReplacer(`\/`, `/`, `\\`, `\`)
	return replacer.Replace(raw)
}

// parsePostmanLiteral 解析 Postman 断言里的字面量（字符串 / 数字 / 布尔 / null）
func parsePostmanLiteral(raw string) (any, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}
	if strings.HasPrefix(trimmed, "'") && strings.HasSuffix(trimmed, "'") && len(trimmed) >= 2 {
		trimmed = `"` + strings.ReplaceAll(strings.Trim(trimmed, "'"), `"`, `\"`) + `"`
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err == nil {
		return value, true
	}
	if code, err := strconv.Atoi(trimmed); err == nil {
		return code, true
	}
	return nil, false
}

// collectTemplateVariables 把模板里引用的变量从候选表复制到最终变量表
func collectTemplateVariables(text string, candidates, used map[string]any) {
	if text == "" || !strings.Contains(text, "{{") {
		return
	}
	for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(text, -1) {
		name := match[1]
		if _, exists := used[name]; exists {
			continue
		}
		if value, ok := candidates[name]; ok {
			used[name] = value
		}
	}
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
