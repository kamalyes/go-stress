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
