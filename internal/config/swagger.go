/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:30:00
 * @FilePath: \go-stress\config\swagger.go
 * @Description: Swagger 2.0 / OpenAPI 3 导入：分析接口清单并按选择组装压测配置
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// SwaggerImportOptions 解析选项
type SwaggerImportOptions struct {
	// BaseURL 覆盖文档里的 host/basePath/servers
	BaseURL string
	// Filter 只解析路径包含该关键字的接口（可选）
	Filter string
	// SourceURL 文档地址；文档没写 host/servers 时用它推导目标 Origin
	SourceURL string
}

// SwaggerImportResult 导入结果
type SwaggerImportResult struct {
	Title    string   `json:"title"`
	Version  string   `json:"version"`
	BaseURL  string   `json:"base_url"`
	APICount int      `json:"api_count"`
	Skipped  []string `json:"skipped,omitempty"`
	Config   *Config  `json:"-"`
}

// SwaggerParamInfo 接口参数摘要（向导页展示用）
type SwaggerParamInfo struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
	Type     string `json:"type,omitempty"`
	Example  any    `json:"example,omitempty"`
	Default  any    `json:"default,omitempty"`
}

// SwaggerOperationInfo 一个可导入的接口
type SwaggerOperationInfo struct {
	Index      int                `json:"index"`
	Method     string             `json:"method"`
	Path       string             `json:"path"`
	Name       string             `json:"name"`
	Summary    string             `json:"summary,omitempty"`
	Tags       []string           `json:"tags,omitempty"`
	Parameters []SwaggerParamInfo `json:"parameters,omitempty"`
	HasBody    bool               `json:"has_body"`
}

// SwaggerAnalysis 文档分析结果：向导页据此渲染接口清单与变量
type SwaggerAnalysis struct {
	Title      string                 `json:"title"`
	Version    string                 `json:"version"`
	BaseURL    string                 `json:"base_url"`
	Operations []SwaggerOperationInfo `json:"operations"`
	Variables  map[string]any         `json:"variables"`
	Skipped    []string               `json:"skipped,omitempty"`

	// entries 与 Operations 一一对应，组装阶段复用解析结果，避免二次解析
	entries []swaggerEntry
}

// SwaggerBuildOptions 组装选项
type SwaggerBuildOptions struct {
	// BaseURL 覆盖文档基地址
	BaseURL string
	// Filter 只保留路径或名称包含该关键字的接口
	Filter string
	// Order 选中的操作 index 及执行顺序；留空表示全部按文档顺序
	Order []int
	// Variables 覆盖自动推断的变量默认值
	Variables map[string]any
	// SourceURL 文档地址；文档没写 host/servers 时用它推导目标 Origin
	SourceURL string
}

// swaggerEntry 解析出的单个操作及其原始定义
type swaggerEntry struct {
	path   string
	method string
	op     swaggerOperation
}

// swaggerDocument 同时兼容 Swagger 2.0 与 OpenAPI 3 的文档结构
type swaggerDocument struct {
	Swagger string `yaml:"swagger" json:"swagger"`
	OpenAPI string `yaml:"openapi" json:"openapi"`
	Info    struct {
		Title   string `yaml:"title" json:"title"`
		Version string `yaml:"version" json:"version"`
	} `yaml:"info" json:"info"`
	Host     string   `yaml:"host" json:"host"`
	BasePath string   `yaml:"basePath" json:"basePath"`
	Schemes  []string `yaml:"schemes" json:"schemes"`
	Servers  []struct {
		URL       string `yaml:"url" json:"url"`
		Variables map[string]struct {
			Default any `yaml:"default" json:"default"`
		} `yaml:"variables" json:"variables"`
	} `yaml:"servers" json:"servers"`
	Paths               map[string]map[string]yaml.Node `yaml:"paths" json:"paths"`
	Security            []map[string][]string           `yaml:"security" json:"security"`
	SecurityDefinitions map[string]swaggerSecurity      `yaml:"securityDefinitions" json:"securityDefinitions"`
	Parameters          map[string]swaggerParameter     `yaml:"parameters" json:"parameters"`
	Components          struct {
		Schemas         map[string]map[string]any     `yaml:"schemas" json:"schemas"`
		Parameters      map[string]swaggerParameter   `yaml:"parameters" json:"parameters"`
		RequestBodies   map[string]swaggerRequestBody `yaml:"requestBodies" json:"requestBodies"`
		SecuritySchemes map[string]swaggerSecurity    `yaml:"securitySchemes" json:"securitySchemes"`
	} `yaml:"components" json:"components"`
}

// swaggerOperation 单个接口定义（只取生成配置需要的字段）
type swaggerOperation struct {
	OperationID string                `yaml:"operationId" json:"operationId"`
	Summary     string                `yaml:"summary" json:"summary"`
	Tags        []string              `yaml:"tags" json:"tags"`
	Consumes    []string              `yaml:"consumes" json:"consumes"`
	Parameters  []swaggerParameter    `yaml:"parameters" json:"parameters"`
	RequestBody swaggerRequestBody    `yaml:"requestBody" json:"requestBody"`
	Security    []map[string][]string `yaml:"security" json:"security"`
}

// swaggerRequestBody OpenAPI 3 请求体定义
type swaggerRequestBody struct {
	Ref     string                  `yaml:"$ref" json:"$ref"`
	Content map[string]swaggerMedia `yaml:"content" json:"content"`
}

// swaggerMedia OpenAPI 3 的 media type 定义
type swaggerMedia struct {
	Example any            `yaml:"example" json:"example"`
	Schema  map[string]any `yaml:"schema" json:"schema"`
}

// swaggerSecurity 安全方案（OpenAPI 3 securitySchemes 与 Swagger 2 securityDefinitions 共用）
type swaggerSecurity struct {
	Type         string         `yaml:"type" json:"type"`
	In           string         `yaml:"in" json:"in"`
	Name         string         `yaml:"name" json:"name"`
	Scheme       string         `yaml:"scheme" json:"scheme"`
	BearerFormat string         `yaml:"bearerFormat" json:"bearerFormat"`
	Flows        map[string]any `yaml:"flows" json:"flows"`
}

type swaggerParameter struct {
	Ref      string         `yaml:"$ref" json:"$ref"`
	Name     string         `yaml:"name" json:"name"`
	In       string         `yaml:"in" json:"in"`
	Required bool           `yaml:"required" json:"required"`
	Type     string         `yaml:"type" json:"type"`
	Default  any            `yaml:"default" json:"default"`
	Example  any            `yaml:"example" json:"example"`
	Enum     []any          `yaml:"enum" json:"enum"`
	Schema   map[string]any `yaml:"schema" json:"schema"`
	// VarName 变量名覆盖：安全认证生成的参数用稳定的变量名，避免请求头名带连字符
	VarName string `yaml:"-" json:"-"`
}

// httpMethods 文档里需要导入的方法，其余键（parameters/$ref/summary）忽略
var httpMethods = map[string]bool{
	"get": true, "post": true, "put": true, "patch": true, "delete": true, "head": true, "options": true,
}

// swaggerTemplateVarPattern 匹配请求头模板里的变量名
var swaggerTemplateVarPattern = regexp.MustCompile(`\{\{\s*\.([A-Za-z0-9_.-]+)\s*\}\}`)

// AnalyzeSwagger 解析文档，返回接口清单与变量候选
//
// 只做「能直接发压」的静态展开：每个 path+method 一条；$ref 等无法展开的结构
// 记入 Skipped向导页拿到清单后由用户选接口、排顺序，再调 BuildSwaggerConfig
func AnalyzeSwagger(data []byte, opts SwaggerImportOptions) (*SwaggerAnalysis, error) {
	doc, baseURL, err := parseSwaggerDocument(data, opts.BaseURL, opts.SourceURL)
	if err != nil {
		return nil, err
	}

	analysis := &SwaggerAnalysis{
		Title:     doc.Info.Title,
		Version:   doc.Info.Version,
		BaseURL:   baseURL,
		Variables: map[string]any{},
	}
	if analysis.Title == "" {
		analysis.Title = "swagger-import"
	}

	paths := make([]string, 0, len(doc.Paths))
	for path := range doc.Paths {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	for _, path := range paths {
		if opts.Filter != "" && !strings.Contains(path, opts.Filter) {
			continue
		}
		item := doc.Paths[path]
		if _, ref := item["$ref"]; ref {
			analysis.Skipped = append(analysis.Skipped, fmt.Sprintf("%s: 使用 $ref 引用，未展开", path))
			continue
		}

		// 路径级参数：OpenAPI 允许在 path item 上声明参数，操作未覆盖时继承
		var pathParams []swaggerParameter
		if node, ok := item["parameters"]; ok {
			if err := node.Decode(&pathParams); err != nil {
				pathParams = nil
			}
		}

		methods := make([]string, 0, len(item))
		for method := range item {
			if httpMethods[strings.ToLower(method)] {
				methods = append(methods, strings.ToLower(method))
			}
		}
		sort.Strings(methods)

		for _, method := range methods {
			op, err := decodeSwaggerOperation(item[method])
			if err != nil {
				analysis.Skipped = append(analysis.Skipped, fmt.Sprintf("%s %s: %v", strings.ToUpper(method), path, err))
				continue
			}
			op = resolveSwaggerOperation(doc, op, pathParams)

			info := SwaggerOperationInfo{
				Index:   len(analysis.entries),
				Method:  strings.ToUpper(method),
				Path:    path,
				Name:    swaggerOperationName(method, path, op),
				Summary: op.Summary,
				Tags:    op.Tags,
			}
			for _, param := range op.Parameters {
				info.Parameters = append(info.Parameters, SwaggerParamInfo{
					Name:     param.Name,
					In:       param.In,
					Required: param.Required,
					Type:     param.Type,
					Example:  param.Example,
					Default:  param.Default,
				})
				// 路径参数与查询参数都进变量表：查询参数即使非必填也让用户能看到并填值，
				// 值为空时组装阶段自动跳过，不会生成 name= 这种空参数
				if param.In == "path" || param.In == "query" {
					setSwaggerVariable(analysis.Variables, param)
				} else if param.VarName != "" {
					if _, exists := analysis.Variables[param.VarName]; !exists {
						analysis.Variables[param.VarName] = ""
					}
				}
			}
			info.HasBody = swaggerOperationHasBody(op)
			analysis.Operations = append(analysis.Operations, info)
			analysis.entries = append(analysis.entries, swaggerEntry{path: path, method: method, op: op})
		}
	}

	return analysis, nil
}

// BuildSwaggerConfig 按选择与顺序组装压测配置
func BuildSwaggerConfig(data []byte, opts SwaggerBuildOptions) (*SwaggerAnalysis, *Config, error) {
	analysis, err := AnalyzeSwagger(data, SwaggerImportOptions{
		BaseURL:   opts.BaseURL,
		Filter:    opts.Filter,
		SourceURL: opts.SourceURL,
	})
	if err != nil {
		return nil, nil, err
	}

	// 变量覆盖要发生在生成 API 之前：路径模板与查询串引用的是覆盖后的值
	for name, value := range opts.Variables {
		analysis.Variables[name] = value
	}

	order := opts.Order
	if len(order) == 0 {
		order = make([]int, 0, len(analysis.entries))
		for i := range analysis.entries {
			order = append(order, i)
		}
	}

	values := buildSwaggerVariables(analysis)
	variables := map[string]any{}
	apis := make([]APIConfig, 0, len(order))
	for _, index := range order {
		if index < 0 || index >= len(analysis.entries) {
			continue
		}
		entry := analysis.entries[index]
		api := buildSwaggerAPI(entry.method, entry.path, entry.op, values, variables)
		apis = append(apis, api)
	}
	if len(apis) == 0 {
		return nil, nil, fmt.Errorf("没有选中任何接口")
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

// ImportSwagger 把 Swagger/OpenAPI 文档整体转成压测配置
//
// 与向导共用 BuildSwaggerConfig 这一套组装逻辑，避免两条路径在变量/过滤上行为漂移。
func ImportSwagger(data []byte, opts SwaggerImportOptions) (*SwaggerImportResult, error) {
	analysis, cfg, err := BuildSwaggerConfig(data, SwaggerBuildOptions{
		BaseURL:   opts.BaseURL,
		Filter:    opts.Filter,
		SourceURL: opts.SourceURL,
	})
	if err != nil {
		return nil, err
	}
	return &SwaggerImportResult{
		Title:    analysis.Title,
		Version:  analysis.Version,
		BaseURL:  analysis.BaseURL,
		APICount: len(cfg.APIs),
		Skipped:  analysis.Skipped,
		Config:   cfg,
	}, nil
}

// buildSwaggerVariables 复制一份变量表，避免多次组装时互相污染
func buildSwaggerVariables(analysis *SwaggerAnalysis) map[string]any {
	vars := make(map[string]any, len(analysis.Variables))
	for name, value := range analysis.Variables {
		vars[name] = value
	}
	return vars
}

// parseSwaggerDocument 解析文档并计算基地址
func parseSwaggerDocument(data []byte, baseOverride, sourceURL string) (*swaggerDocument, string, error) {
	var doc swaggerDocument
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, "", fmt.Errorf("解析接口文档失败: %w", err)
	}
	if doc.Swagger == "" && doc.OpenAPI == "" {
		return nil, "", fmt.Errorf("不是 Swagger/OpenAPI 文档：缺少 swagger 或 openapi 字段")
	}
	baseURL, err := swaggerBaseURL(&doc, baseOverride, sourceURL)
	if err != nil {
		return nil, "", err
	}
	return &doc, baseURL, nil
}

// buildSwaggerAPI 把单个操作转成 APIConfig
//
// values 是变量取值表，used 收集本次真正引用到的变量，最终只把用到的写进配置
func buildSwaggerAPI(method, path string, op swaggerOperation, values, used map[string]any) APIConfig {
	// 路径参数替换成模板变量：{user_id} → {{.user_id}}
	fullPath := path
	for _, param := range op.Parameters {
		if param.In == "path" {
			varName := swaggerParamVarName(param)
			fullPath = strings.ReplaceAll(fullPath, "{"+param.Name+"}", "{{."+varName+"}}")
			used[varName] = swaggerParamValue(values, param)
		}
	}

	// 查询参数全部参与组装，值为空时跳过：非必填参数留空即表示不传，
	// 避免生成一堆 name= 的空参数把被测服务的行为带偏
	query := make([]string, 0)
	headers := map[string]string{}
	formFields := make([][2]string, 0)
	for _, param := range op.Parameters {
		switch param.In {
		case "query":
			varName := swaggerParamVarName(param)
			value := swaggerParamValue(values, param)
			if isEmptySwaggerValue(value) {
				continue
			}
			query = append(query, fmt.Sprintf("%s={{.%s}}", param.Name, varName))
			used[varName] = value
		case "header":
			if value := swaggerHeaderValue(param, values, used); strings.TrimSpace(value) != "" {
				headers[param.Name] = value
			}
		case "formData":
			varName := swaggerParamVarName(param)
			value := swaggerParamValue(values, param)
			if isEmptySwaggerValue(value) {
				continue
			}
			formFields = append(formFields, [2]string{param.Name, "{{." + varName + "}}"})
			used[varName] = value
		}
	}
	if len(query) > 0 {
		fullPath += "?" + strings.Join(query, "&")
	}

	api := APIConfig{
		Name:    swaggerOperationName(method, path, op),
		Tags:    append([]string(nil), op.Tags...),
		Path:    fullPath,
		Method:  strings.ToUpper(method),
		Headers: headers,
		Weight:  1,
	}

	// 请求头与请求体：Swagger 2 的 body / formData 参数、OpenAPI 3 的 requestBody
	for _, param := range op.Parameters {
		if param.In == "body" {
			api.Body = swaggerSampleBody(param.Schema, 0)
			setSwaggerContentType(api.Headers, "application/json")
			break
		}
	}
	if api.Body == "" && len(formFields) > 0 {
		parts := make([]string, 0, len(formFields))
		for _, field := range formFields {
			parts = append(parts, field[0]+"="+field[1])
		}
		api.Body = strings.Join(parts, "&")
		setSwaggerContentType(api.Headers, "application/x-www-form-urlencoded")
	}
	if api.Body == "" && len(op.RequestBody.Content) > 0 {
		mediaType, media := pickSwaggerMedia(op.RequestBody.Content)
		switch {
		case strings.Contains(mediaType, "json"):
			if media.Example != nil {
				if data, err := json.Marshal(media.Example); err == nil {
					api.Body = string(data)
				}
			}
			if api.Body == "" {
				api.Body = swaggerSampleBody(media.Schema, 0)
			}
		case strings.Contains(mediaType, "x-www-form-urlencoded"), strings.Contains(mediaType, "multipart/form-data"):
			api.Body = swaggerFormBody(media.Schema)
		default:
			if media.Example != nil {
				api.Body = fmt.Sprint(media.Example)
			}
			if api.Body == "" && media.Schema != nil {
				api.Body = swaggerSampleBody(media.Schema, 0)
			}
		}
		if api.Body != "" {
			setSwaggerContentType(api.Headers, mediaType)
		}
	}
	if len(api.Headers) == 0 {
		api.Headers = nil
	}
	return api
}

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
	for mediaType, media := range content {
		lower := strings.ToLower(mediaType)
		for _, wanted := range priority {
			if strings.HasPrefix(lower, wanted) {
				return mediaType, media
			}
		}
	}
	keys := make([]string, 0, len(content))
	for mediaType := range content {
		keys = append(keys, mediaType)
	}
	sort.Strings(keys)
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

// jsonContent 取 application/json 的请求体定义，兼容带 charset 的写法
func jsonContent(content map[string]swaggerMedia) (swaggerMedia, bool) {
	if media, ok := content["application/json"]; ok {
		return media, true
	}
	for key, media := range content {
		if strings.HasPrefix(strings.ToLower(key), "application/json") {
			return media, true
		}
	}
	return swaggerMedia{}, false
}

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
		case "allOf":
			list, ok := value.([]any)
			if !ok {
				out[key] = value
				continue
			}
			merged := map[string]any{"type": "object", "properties": map[string]any{}}
			for _, item := range list {
				itemSchema, ok := item.(map[string]any)
				if !ok {
					continue
				}
				mergeSwaggerSchema(merged, resolveSwaggerSchema(doc, itemSchema, depth+1, seen))
			}
			out = merged
		case "oneOf", "anyOf":
			list, ok := value.([]any)
			if ok && len(list) > 0 {
				if itemSchema, ok := list[0].(map[string]any); ok {
					out = resolveSwaggerSchema(doc, itemSchema, depth+1, seen)
					continue
				}
			}
			out[key] = value
		default:
			out[key] = value
		}
	}
	return out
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
