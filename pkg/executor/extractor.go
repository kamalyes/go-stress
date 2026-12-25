/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 19:30:00
 * @FilePath: \go-stress\executor\extractor.go
 * @Description: 数据提取器 - 支持从请求和响应提取，支持数据转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"text/template"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/cssselect"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/kamalyes/go-toolbox/pkg/convert"
	"github.com/oliveagle/jsonpath"
	"golang.org/x/net/html"
)

// ExtractorContext 提取器上下文
type ExtractorContext struct {
	Request   *Request
	Response  *types.Response
	Variables map[string]string
}

// Extractor 提取器接口
type Extractor interface {
	Extract(ctx *ExtractorContext) (string, error)
}

// sourceBody 按提取源取请求体或响应体；source 为空时按响应处理
//
// 三种提取器都要先拿到同一份正文，取法与报错集中在 here，避免各写一份
//
// [EN] Picks the request or response body by extraction source, treating an empty source as the response. All three
// extractors need the same text first, so the lookup and its errors live here instead of once per extractor.
func sourceBody(ctx *ExtractorContext, source config.ExtractorSource) ([]byte, error) {
	if source == config.ExtractorSourceRequest {
		if ctx.Request == nil || ctx.Request.Body == "" {
			return nil, fmt.Errorf("请求体为空")
		}
		return []byte(ctx.Request.Body), nil
	}
	if ctx.Response == nil || len(ctx.Response.Body) == 0 {
		return nil, fmt.Errorf("响应体为空")
	}
	return ctx.Response.Body, nil
}

// normalizeSource 空的 source 按「从响应提取」处理
//
// 四种提取器与工厂函数都要做这一步，口径只留一份
func normalizeSource(source config.ExtractorSource) config.ExtractorSource {
	if source == "" {
		return config.ExtractorSourceResponse
	}
	return source
}

// ======================== JSONPath 提取器 ========================

type JSONPathExtractor struct {
	path   string
	source config.ExtractorSource
}

func NewJSONPathExtractor(path string, source config.ExtractorSource) *JSONPathExtractor {
	source = normalizeSource(source)
	return &JSONPathExtractor{path: path, source: source}
}

func (e *JSONPathExtractor) Extract(ctx *ExtractorContext) (string, error) {
	body, err := sourceBody(ctx, e.source)
	if err != nil {
		return "", err
	}

	var data interface{}
	if err := json.Unmarshal(body, &data); err != nil {
		return "", fmt.Errorf("解析JSON失败: %w", err)
	}

	result, err := jsonpath.JsonPathLookup(data, e.path)
	if err != nil {
		return "", fmt.Errorf("JSONPath提取失败: %w", err)
	}

	return convert.MustString(result), nil
}

// ======================== 正则表达式提取器 ========================

type RegexExtractor struct {
	pattern     *regexp.Regexp
	source      config.ExtractorSource
	matchNumber int
}

func NewRegexExtractor(pattern string, source config.ExtractorSource) (*RegexExtractor, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("编译正则表达式失败: %w", err)
	}
	source = normalizeSource(source)
	return &RegexExtractor{pattern: re, source: source, matchNumber: 1}, nil
}

func (e *RegexExtractor) Extract(ctx *ExtractorContext) (string, error) {
	body, err := sourceBody(ctx, e.source)
	if err != nil {
		return "", err
	}
	content := string(body)

	var matches []string
	if e.matchNumber <= 1 {
		matches = e.pattern.FindStringSubmatch(content)
	} else if all := e.pattern.FindAllStringSubmatch(content, e.matchNumber); len(all) == e.matchNumber {
		matches = all[e.matchNumber-1]
	}
	if len(matches) < 2 {
		return "", fmt.Errorf("正则表达式未匹配到数据")
	}

	return matches[1], nil
}

// BoundaryExtractor 按字面左右边界提取正文，不需要把分隔符转义成正则
type BoundaryExtractor struct {
	left, right string
	source      config.ExtractorSource
	matchNumber int
}

func NewBoundaryExtractor(left, right string, source config.ExtractorSource, matchNumber int) (*BoundaryExtractor, error) {
	if matchNumber < 0 {
		return nil, fmt.Errorf("match_number 必须是正整数，或 0 表示默认第 1 次")
	}
	if matchNumber == 0 {
		matchNumber = 1
	}
	source = normalizeSource(source)
	if source != config.ExtractorSourceRequest && source != config.ExtractorSourceResponse {
		return nil, fmt.Errorf("边界提取器不支持 source=%q", source)
	}
	return &BoundaryExtractor{left: left, right: right, source: source, matchNumber: matchNumber}, nil
}

func (e *BoundaryExtractor) Extract(ctx *ExtractorContext) (string, error) {
	body, err := sourceBody(ctx, e.source)
	if err != nil {
		return "", err
	}
	content := string(body)
	if strings.TrimSpace(content) == "" {
		return "", fmt.Errorf("%s体为空", e.source)
	}
	for found, offset := 1, 0; offset <= len(content); found++ {
		left := strings.Index(content[offset:], e.left)
		if left < 0 {
			break
		}
		start := offset + left + len(e.left)
		end := len(content)
		if e.right != "" {
			right := strings.Index(content[start:], e.right)
			if right < 0 {
				break
			}
			end = start + right
		}
		if found == e.matchNumber {
			return content[start:end], nil
		}
		// 与 JMeter 一致，从下一个左边界继续；空边界的结果只有一组
		if e.left == "" || e.right == "" {
			break
		}
		offset = start
	}
	return "", fmt.Errorf("边界提取未找到第 %d 次匹配", e.matchNumber)
}

// ======================== Header 提取器 ========================

type HeaderExtractor struct {
	headerName string
	source     config.ExtractorSource
}

func NewHeaderExtractor(headerName string, source config.ExtractorSource) *HeaderExtractor {
	source = normalizeSource(source)
	return &HeaderExtractor{headerName: headerName, source: source}
}

func (e *HeaderExtractor) Extract(ctx *ExtractorContext) (string, error) {
	headers := e.getHeaders(ctx)
	if headers == nil {
		return "", fmt.Errorf("%s头为空", e.source)
	}

	value, exists := headers[e.headerName]
	if !exists {
		for name, candidate := range headers {
			if strings.EqualFold(name, e.headerName) {
				return candidate, nil
			}
		}
		return "", fmt.Errorf("响应头 [%s] 不存在", e.headerName)
	}

	return value, nil
}

func (e *HeaderExtractor) getHeaders(ctx *ExtractorContext) map[string]string {
	if e.source == config.ExtractorSourceRequest {
		if ctx.Request == nil {
			return nil
		}
		return ctx.Request.Headers
	}
	if ctx.Response != nil {
		return ctx.Response.Headers
	}
	return nil
}

// ======================== 表达式提取器 ========================

type ExpressionExtractor struct {
	tmpl *template.Template
}

// NewExpressionExtractor 编译表达式提取器
//
// funcs 传 config.TemplateFuncMap()：表达式和请求模板、脚本共用同一套函数，
// 否则 {{md5 .token}} 这类写法会报「function not defined」，等于函数只在部分场景可用
func NewExpressionExtractor(expression string, funcs template.FuncMap) (*ExpressionExtractor, error) {
	tmpl, err := template.New("expr").Funcs(funcs).Parse(expression)
	if err != nil {
		return nil, fmt.Errorf("解析表达式失败: %w", err)
	}
	return &ExpressionExtractor{tmpl: tmpl}, nil
}

func (e *ExpressionExtractor) Extract(ctx *ExtractorContext) (string, error) {
	if ctx.Variables == nil {
		return "", fmt.Errorf("变量上下文为空")
	}

	var buf bytes.Buffer
	if err := e.tmpl.Execute(&buf, ctx.Variables); err != nil {
		return "", fmt.Errorf("执行表达式失败: %w", err)
	}

	return buf.String(), nil
}

// ======================== 数据转换管道 ========================

type TransformPipeline struct {
	resolver *config.VariableResolver
	// templates 已解析的转换模板（按模板串缓存）
	//
	// 此前每个请求、每条转换都要 template.Parse 一遍：文本模板的解析是
	// 词法 + 语法分析，比它要做的字符串拼接贵几个数量级，而模板串来自配置、
	// 运行期恒定不变管线由 Worker 独占，无需加锁
	templates map[string]*template.Template
}

func NewTransformPipeline(resolver *config.VariableResolver) *TransformPipeline {
	return &TransformPipeline{
		resolver:  resolver,
		templates: make(map[string]*template.Template),
	}
}

func (p *TransformPipeline) Apply(value string, transforms []config.TransformConfig) (string, error) {
	result := value

	for i, transform := range transforms {
		transformed, err := p.applyTransform(result, transform)
		if err != nil {
			return "", fmt.Errorf("第 %d 个转换失败: %w", i+1, err)
		}
		result = transformed
	}

	return result, nil
}

func (p *TransformPipeline) applyTransform(value string, transform config.TransformConfig) (string, error) {
	// 模板方式
	if transform.Template != "" {
		tmpl, ok := p.templates[transform.Template]
		if !ok {
			parsed, err := template.New("transform").Parse(transform.Template)
			if err != nil {
				return "", fmt.Errorf("解析模板失败: %w", err)
			}
			p.templates[transform.Template] = parsed
			tmpl = parsed
		}

		data := map[string]interface{}{"value": value}
		for i, arg := range transform.Args {
			data[fmt.Sprintf("arg%d", i)] = arg
		}

		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, data); err != nil {
			return "", fmt.Errorf("执行模板失败: %w", err)
		}

		return buf.String(), nil
	}

	// 函数方式：直接使用 VariableResolver 执行函数
	if transform.Function != "" {
		if p.resolver == nil {
			return "", fmt.Errorf("VariableResolver 未初始化")
		}

		// 构造函数调用字符串：{{function "value" "arg1" "arg2"}}
		funcCall := fmt.Sprintf("{{%s %q", transform.Function, value)
		for _, arg := range transform.Args {
			funcCall += fmt.Sprintf(" %q", fmt.Sprint(arg))
		}
		funcCall += "}}"

		// 使用 VariableResolver 解析
		resolved, err := p.resolver.Resolve(funcCall)
		if err != nil {
			return "", fmt.Errorf("执行函数 %s 失败: %w", transform.Function, err)
		}
		return resolved, nil
	}

	return value, nil
}

// ======================== 提取器管理器 ========================

type ExtractorManager struct {
	extractors map[string]Extractor
	transforms map[string][]config.TransformConfig
	pipeline   *TransformPipeline
	logger     logger.ILogger
}

func NewExtractorManager(configs []config.ExtractorConfig, log logger.ILogger) (*ExtractorManager, error) {
	manager := &ExtractorManager{
		extractors: make(map[string]Extractor),
		transforms: make(map[string][]config.TransformConfig),
		pipeline:   NewTransformPipeline(config.NewVariableResolver()),
		logger:     log,
	}

	for _, cfg := range configs {
		extractor, err := createExtractor(cfg)
		if err != nil {
			return nil, fmt.Errorf("创建提取器 [%s] 失败: %w", cfg.Name, err)
		}
		manager.extractors[cfg.Name] = extractor

		// 保存转换配置
		if len(cfg.Transforms) > 0 {
			manager.transforms[cfg.Name] = cfg.Transforms
		}
	}

	return manager, nil
}

func createExtractor(cfg config.ExtractorConfig) (Extractor, error) {
	// 类型统一按大写比对：配置里写 jsonpath / JsonPath / JSONPATH 都是同一个东西
	// 此前直接拿原值与 "JSONPATH" 比较，于是文档与示例里最常见的小写写法
	// 会在运行期报「不支持的提取器类型: jsonpath」，而且每个请求都报一次
	extractorType := types.ExtractorType(strings.ToUpper(strings.TrimSpace(string(cfg.Type))))
	if extractorType == "" {
		extractorType = types.ExtractorTypeJSONPath
	}

	source := cfg.Source
	source = normalizeSource(source)

	switch extractorType {
	case types.ExtractorTypeJSONPath:
		if cfg.JSONPath == "" {
			return nil, fmt.Errorf("JSONPath不能为空")
		}
		return NewJSONPathExtractor(cfg.JSONPath, source), nil

	case types.ExtractorTypeRegex:
		if cfg.Regex == "" {
			return nil, fmt.Errorf("正则表达式不能为空")
		}
		if cfg.MatchNumber < 0 {
			return nil, fmt.Errorf("match_number 必须是正整数，或 0 表示默认第 1 次")
		}
		extractor, err := NewRegexExtractor(cfg.Regex, source)
		if err == nil && cfg.MatchNumber > 0 {
			extractor.matchNumber = cfg.MatchNumber
		}
		return extractor, err

	case types.ExtractorTypeBoundary:
		return NewBoundaryExtractor(cfg.LeftBoundary, cfg.RightBoundary, source, cfg.MatchNumber)

	case types.ExtractorTypeHeader:
		if cfg.Header == "" {
			return nil, fmt.Errorf("Header名称不能为空")
		}
		return NewHeaderExtractor(cfg.Header, source), nil

	case types.ExtractorTypeCSS:
		return NewCSSExtractor(cfg.Selector, cfg.Attribute, source, cfg.MatchNumber)

	case types.ExtractorTypeExpression:
		if cfg.Expression == "" {
			return nil, fmt.Errorf("表达式不能为空")
		}
		return NewExpressionExtractor(cfg.Expression, config.TemplateFuncMap())

	default:
		return nil, fmt.Errorf("不支持的提取器类型: %s", extractorType)
	}
}

func (m *ExtractorManager) ExtractAll(ctx *ExtractorContext, defaultValues map[string]string) map[string]string {
	results := make(map[string]string, len(m.extractors))

	for name, extractor := range m.extractors {
		value, err := extractor.Extract(ctx)
		if err != nil {
			if defaultVal, exists := defaultValues[name]; exists {
				m.logger.Warnf("提取变量 [%s] 失败，使用默认值: %s, 错误: %v", name, defaultVal, err)
				results[name] = defaultVal
			} else {
				m.logger.Warnf("提取变量 [%s] 失败且无默认值: %v", name, err)
			}
			continue
		}

		// 应用转换
		if transforms, hasTransforms := m.transforms[name]; hasTransforms && len(transforms) > 0 {
			transformed, err := m.pipeline.Apply(value, transforms)
			if err != nil {
				m.logger.Warnf("转换变量 [%s] 失败: %v，使用原始值", name, err)
			} else {
				// 先打日志再覆盖 value：顺序颠倒会把"转换前 -> 转换后"打成"后 -> 后"
				m.logger.Debugf("转换变量 [%s]: %s -> %s", name, value, transformed)
				value = transformed
			}
		}

		results[name] = value
		m.logger.Debugf("成功提取变量 [%s] = %s", name, value)
	}

	return results
}

// CSSExtractor 按 CSS 选择器从 HTML 里取值：配了属性取属性值，否则取元素文本
//
// 对应 k6 的 parseHTML、JMeter 的 CSS Selector Extractor、Gatling 的 css()，
// 常用于从页面里取 CSRF token、表单隐藏字段
type CSSExtractor struct {
	selector    cssselect.Selector
	attribute   string
	source      config.ExtractorSource
	matchNumber int
}

// NewCSSExtractor 创建 CSS 选择器提取器；选择器在这里解析，写错了建提取器时就报错
func NewCSSExtractor(selector, attribute string, source config.ExtractorSource, matchNumber int) (*CSSExtractor, error) {
	if matchNumber < 0 {
		return nil, fmt.Errorf("match_number 必须是正整数，或 0 表示默认第 1 次")
	}
	if matchNumber == 0 {
		matchNumber = 1
	}
	sel, err := cssselect.Parse(selector)
	if err != nil {
		return nil, err
	}
	source = normalizeSource(source)
	if source != config.ExtractorSourceRequest && source != config.ExtractorSourceResponse {
		return nil, fmt.Errorf("CSS 提取器不支持 source=%q", source)
	}
	return &CSSExtractor{selector: sel, attribute: strings.TrimSpace(attribute), source: source, matchNumber: matchNumber}, nil
}

func (e *CSSExtractor) Extract(ctx *ExtractorContext) (string, error) {
	body, err := sourceBody(ctx, e.source)
	if err != nil {
		return "", err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return "", fmt.Errorf("%s体为空", e.source)
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("解析 HTML 失败: %w", err)
	}
	nodes := e.selector.MatchAll(doc)
	if len(nodes) < e.matchNumber {
		return "", fmt.Errorf("CSS 选择器只命中 %d 个元素，取不到第 %d 个", len(nodes), e.matchNumber)
	}
	node := nodes[e.matchNumber-1]
	if e.attribute == "" {
		return cssselect.Text(node), nil
	}
	v, ok := cssselect.Attr(node, e.attribute)
	if !ok {
		return "", fmt.Errorf("第 %d 个命中的 <%s> 没有属性 %s", e.matchNumber, node.Data, e.attribute)
	}
	return v, nil
}
