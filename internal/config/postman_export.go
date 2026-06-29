/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\config\postman_export.go
 * @Description: Postman Collection v2.1 导出：用例配置 / 接口定义 → Collection JSON
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// PostmanCollectionSchema Postman Collection v2.1 的 schema 地址
const PostmanCollectionSchema = "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"

// postmanExportCollection 导出用的 Collection 结构
type postmanExportCollection struct {
	Info     postmanExportInfo       `json:"info"`
	Item     []postmanExportItem     `json:"item"`
	Variable []postmanExportVariable `json:"variable,omitempty"`
}

type postmanExportInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Schema      string `json:"schema"`
}

type postmanExportItem struct {
	Name    string                `json:"name"`
	Item    []postmanExportItem   `json:"item,omitempty"`
	Request *postmanExportRequest `json:"request,omitempty"`
	Event   []postmanExportEvent  `json:"event,omitempty"`
}

type postmanExportRequest struct {
	Method      string             `json:"method"`
	Header      []postmanExportKV  `json:"header,omitempty"`
	Body        *postmanExportBody `json:"body,omitempty"`
	URL         postmanExportURL   `json:"url"`
	Auth        *postmanExportAuth `json:"auth,omitempty"`
	Description string             `json:"description,omitempty"`
}

type postmanExportURL struct {
	Raw      string                  `json:"raw"`
	Host     []string                `json:"host,omitempty"`
	Path     []string                `json:"path,omitempty"`
	Query    []postmanExportKV       `json:"query,omitempty"`
	Variable []postmanExportVariable `json:"variable,omitempty"`
}

type postmanExportKV struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled,omitempty"`
	Type     string `json:"type,omitempty"`
}

type postmanExportVariable struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Type  string `json:"type,omitempty"`
}

type postmanExportBody struct {
	Mode       string            `json:"mode"`
	Raw        string            `json:"raw,omitempty"`
	URLEncoded []postmanExportKV `json:"urlencoded,omitempty"`
	Options    map[string]any    `json:"options,omitempty"`
}

type postmanExportAuth struct {
	Type   string            `json:"type"`
	Bearer []postmanExportKV `json:"bearer,omitempty"`
	Basic  []postmanExportKV `json:"basic,omitempty"`
	APIKey []postmanExportKV `json:"apikey,omitempty"`
}

type postmanExportEvent struct {
	Listen string `json:"listen"`
	Script struct {
		Type string   `json:"type"`
		Exec []string `json:"exec"`
	} `json:"script"`
}

// ExportPostmanCollection 把导出规格转成 Postman Collection v2.1 JSON
func ExportPostmanCollection(spec *ExportSpec, opts ExportOptions) ([]byte, error) {
	if spec == nil {
		return nil, fmt.Errorf("导出内容为空")
	}
	if len(spec.APIs) == 0 {
		return nil, fmt.Errorf("没有可导出的接口")
	}
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = "go-stress"
	}

	collection := postmanExportCollection{
		Info: postmanExportInfo{
			Name:        title,
			Description: spec.Description,
			Schema:      PostmanCollectionSchema,
		},
		Item: make([]postmanExportItem, 0, len(spec.APIs)),
	}

	// 集合变量：baseUrl + 用例变量
	baseURL := strings.TrimRight(strings.TrimSpace(spec.BaseURL), "/")
	if baseURL != "" {
		collection.Variable = append(collection.Variable, postmanExportVariable{
			Key:   "baseUrl",
			Value: goStressToPostmanTemplate(baseURL),
			Type:  "string",
		})
	}
	if len(spec.Variables) > 0 {
		keys := make([]string, 0, len(spec.Variables))
		for key := range spec.Variables {
			if strings.TrimSpace(key) == "" || key == "baseUrl" {
				continue
			}
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			collection.Variable = append(collection.Variable, postmanExportVariable{
				Key:   key,
				Value: goStressToPostmanTemplate(fmt.Sprint(spec.Variables[key])),
				Type:  "string",
			})
		}
	}

	// 按 Group 归入文件夹：保持首次出现顺序
	folders := make(map[string]int)
	for _, api := range spec.APIs {
		item := buildPostmanExportItem(api, baseURL, spec.Variables)
		group := strings.TrimSpace(api.Group)
		if group == "" {
			collection.Item = append(collection.Item, item)
			continue
		}
		index, exists := folders[group]
		if !exists {
			collection.Item = append(collection.Item, postmanExportItem{
				Name: group,
				Item: []postmanExportItem{},
			})
			index = len(collection.Item) - 1
			folders[group] = index
		}
		collection.Item[index].Item = append(collection.Item[index].Item, item)
	}

	data, err := json.MarshalIndent(collection, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("序列化 Postman Collection 失败: %w", err)
	}
	return append(data, '\n'), nil
}

// buildPostmanExportItem 把单个接口转成 Collection 里的请求项
func buildPostmanExportItem(api ExportAPI, baseURL string, variables map[string]any) postmanExportItem {
	apiHost, path, rawQuery := exportSplitTarget(api, baseURL)
	postmanPath := convertPathToPostman(path)
	queryPairs := exportSplitQuery(rawQuery)

	// 路径变量：补齐 url.variable 默认值
	pathVars := exportPathVariables(path)
	urlVars := make([]postmanExportVariable, 0, len(pathVars))
	for _, name := range pathVars {
		value := ""
		if raw, ok := variables[name]; ok && raw != nil {
			value = fmt.Sprint(raw)
		}
		urlVars = append(urlVars, postmanExportVariable{Key: name, Value: goStressToPostmanTemplate(value)})
	}

	// URL 对象
	queryItems := make([]postmanExportKV, 0, len(queryPairs))
	for _, pair := range queryPairs {
		queryItems = append(queryItems, postmanExportKV{
			Key:   goStressToPostmanTemplate(pair[0]),
			Value: goStressToPostmanTemplate(pair[1]),
		})
	}
	useBaseVar := baseURL != "" && strings.EqualFold(strings.TrimRight(apiHost, "/"), baseURL)
	rawURL := ""
	urlObj := postmanExportURL{
		Query:    queryItems,
		Variable: urlVars,
	}
	if useBaseVar {
		rawURL = "{{baseUrl}}" + postmanPath
		urlObj.Host = []string{"{{baseUrl}}"}
	} else if apiHost != "" {
		rawURL = strings.TrimRight(apiHost, "/") + postmanPath
		urlObj.Host = strings.Split(strings.TrimPrefix(strings.TrimPrefix(apiHost, "http://"), "https://"), ".")
	} else {
		rawURL = postmanPath
	}
	if rawQuery != "" {
		rawURL += "?" + goStressToPostmanTemplate(rawQuery)
	}
	urlObj.Raw = rawURL
	urlObj.Path = splitPostmanPath(postmanPath)

	// 请求头：Authorization 转成 Postman auth
	headers := make([]postmanExportKV, 0, len(api.Headers))
	var auth *postmanExportAuth
	headerKeys := make([]string, 0, len(api.Headers))
	for key := range api.Headers {
		headerKeys = append(headerKeys, key)
	}
	sort.Strings(headerKeys)
	for _, key := range headerKeys {
		value := goStressToPostmanTemplate(api.Headers[key])
		if strings.EqualFold(key, "Authorization") {
			if converted := parseAuthorizationHeader(value); converted != nil {
				auth = converted
				continue
			}
		}
		headers = append(headers, postmanExportKV{Key: key, Value: value})
	}

	// 请求体
	body := buildPostmanExportBody(api)

	request := &postmanExportRequest{
		Method:      strings.ToUpper(strings.TrimSpace(exportFirstNonEmpty(api.Method, "GET"))),
		Header:      headers,
		Body:        body,
		URL:         urlObj,
		Auth:        auth,
		Description: strings.TrimSpace(api.Description),
	}

	item := postmanExportItem{
		Name:    strings.TrimSpace(api.Name),
		Request: request,
	}
	if item.Name == "" {
		item.Name = request.Method + " " + postmanPath
	}
	// 状态码断言转成 Postman 测试脚本
	if event := buildPostmanTestEvent(api); event != nil {
		item.Event = []postmanExportEvent{*event}
	}
	return item
}

// convertPathToPostman 把路径模板转成 Postman 写法（{{var}}）
func convertPathToPostman(path string) string {
	// 先把 OpenAPI 风格 {id} 转成 {{id}}，再把 go-stress 的 {{.id}} 转成 {{id}}；
	// 顺序反过来会把 {{id}} 里的 {id} 再包一层，变成 {{{id}}}
	out := exportSingleBracePlaceholder.ReplaceAllString(path, "{{$1}}")
	out = goStressToPostmanTemplate(out)
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	return out
}

// splitPostmanPath 把路径拆成 Postman 的 path 数组
func splitPostmanPath(path string) []string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// parseAuthorizationHeader 尝试把 Authorization 头转成 Postman auth
func parseAuthorizationHeader(value string) *postmanExportAuth {
	trimmed := strings.TrimSpace(value)
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "bearer "):
		token := strings.TrimSpace(trimmed[len("bearer "):])
		return &postmanExportAuth{
			Type:   "bearer",
			Bearer: []postmanExportKV{{Key: "token", Value: token, Type: "string"}},
		}
	case strings.HasPrefix(lower, "basic "):
		raw := strings.TrimSpace(trimmed[len("basic "):])
		decoded, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil
		}
		user, pass, _ := strings.Cut(string(decoded), ":")
		return &postmanExportAuth{
			Type: "basic",
			Basic: []postmanExportKV{
				{Key: "username", Value: user, Type: "string"},
				{Key: "password", Value: pass, Type: "string"},
			},
		}
	}
	return nil
}

// buildPostmanExportBody 按 Content-Type 生成 raw 或 urlencoded 请求体
func buildPostmanExportBody(api ExportAPI) *postmanExportBody {
	raw := strings.TrimSpace(api.Body)
	if raw == "" {
		return nil
	}
	contentType := strings.ToLower(exportContentType(api.Headers))
	if strings.Contains(contentType, "application/x-www-form-urlencoded") {
		pairs := exportSplitQuery(raw)
		if len(pairs) > 0 {
			items := make([]postmanExportKV, 0, len(pairs))
			for _, pair := range pairs {
				items = append(items, postmanExportKV{
					Key:   goStressToPostmanTemplate(pair[0]),
					Value: goStressToPostmanTemplate(pair[1]),
				})
			}
			return &postmanExportBody{Mode: "urlencoded", URLEncoded: items}
		}
	}
	language := "text"
	trimmed := strings.TrimSpace(raw)
	switch {
	case strings.Contains(contentType, "json") || strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "["):
		language = "json"
	case strings.Contains(contentType, "xml") || strings.HasPrefix(trimmed, "<"):
		language = "xml"
	case strings.Contains(contentType, "html"):
		language = "html"
	}
	return &postmanExportBody{
		Mode: "raw",
		Raw:  goStressToPostmanTemplate(api.Body),
		Options: map[string]any{
			"raw": map[string]any{"language": language},
		},
	}
}

// buildPostmanTestEvent 把断言与提取器转成 Postman 测试脚本
func buildPostmanTestEvent(api ExportAPI) *postmanExportEvent {
	lines := make([]string, 0)
	codes := exportStatusCodes(api)
	if len(codes) == 1 {
		lines = append(lines,
			fmt.Sprintf("pm.test(\"Status code is %d\", function () {", codes[0]),
			fmt.Sprintf("    pm.response.to.have.status(%d);", codes[0]),
			"});",
		)
	} else if len(codes) > 1 {
		list := make([]string, 0, len(codes))
		for _, code := range codes {
			list = append(list, fmt.Sprintf("%d", code))
		}
		lines = append(lines,
			fmt.Sprintf("pm.test(\"Status code is one of [%s]\", function () {", strings.Join(list, ", ")),
			fmt.Sprintf("    pm.expect(pm.response.code).to.be.oneOf([%s]);", strings.Join(list, ", ")),
			"});",
		)
	}
	for _, verify := range api.Verify {
		normalized, ok := NormalizeVerifyType(verify.Type)
		if !ok || normalized == VerifyTypeStatusCode {
			continue
		}
		lines = append(lines, buildPostmanVerifyLines(verify, normalized)...)
	}
	for _, extractor := range api.Extractors {
		lines = append(lines, buildPostmanExtractorLines(extractor)...)
	}
	if len(lines) == 0 {
		return nil
	}
	event := &postmanExportEvent{Listen: "test"}
	event.Script.Type = "text/javascript"
	event.Script.Exec = lines
	return event
}

// buildPostmanVerifyLines 把单条断言转成 Postman 测试脚本行
func buildPostmanVerifyLines(verify VerifyConfig, normalized VerifyType) []string {
	switch normalized {
	case VerifyTypeJSONPath:
		expr := postmanJSONPathExpression(verify.JSONPath)
		if expr == "" {
			return nil
		}
		operator := strings.ToLower(strings.TrimSpace(string(verify.Operator)))
		if verify.Regex {
			operator = "regex"
		}
		if operator == "" {
			operator = "="
		}
		expect := formatPostmanExpect(verify.Expect)
		switch operator {
		case "!=":
			return []string{fmt.Sprintf("pm.expect(%s).to.not.eql(%s);", expr, expect)}
		case ">":
			return []string{fmt.Sprintf("pm.expect(%s).to.be.above(%s);", expr, expect)}
		case ">=":
			return []string{fmt.Sprintf("pm.expect(%s).to.be.at.least(%s);", expr, expect)}
		case "<":
			return []string{fmt.Sprintf("pm.expect(%s).to.be.below(%s);", expr, expect)}
		case "<=":
			return []string{fmt.Sprintf("pm.expect(%s).to.be.at.most(%s);", expr, expect)}
		case "contains":
			return []string{fmt.Sprintf("pm.expect(%s).to.include(%s);", expr, expect)}
		case "regex":
			return []string{fmt.Sprintf("pm.expect(String(%s)).to.match(/%s/);", expr, escapePostmanRegex(fmt.Sprint(verify.Expect)))}
		default:
			return []string{fmt.Sprintf("pm.expect(%s).to.eql(%s);", expr, expect)}
		}
	case VerifyTypeContains:
		return []string{fmt.Sprintf("pm.expect(pm.response.text()).to.include(%s);", formatPostmanExpect(verify.Expect))}
	case VerifyTypeRegex:
		return []string{fmt.Sprintf("pm.expect(pm.response.text()).to.match(/%s/);", escapePostmanRegex(fmt.Sprint(verify.Expect)))}
	case VerifyType("HEADER"):
		header := strings.TrimSpace(verify.JSONPath)
		if header == "" {
			return nil
		}
		if verify.Expect == nil || strings.TrimSpace(fmt.Sprint(verify.Expect)) == "" {
			return []string{fmt.Sprintf("pm.response.to.have.header(%q);", header)}
		}
		return []string{fmt.Sprintf("pm.expect(pm.response.headers.get(%q)).to.eql(%s);", header, formatPostmanExpect(verify.Expect))}
	case VerifyType("RESPONSE_TIME"):
		limit := exportParseStatus(verify.Expect)
		if limit <= 0 {
			return nil
		}
		assertion := "below"
		switch strings.TrimSpace(string(verify.Operator)) {
		case ">":
			assertion = "above"
		case ">=":
			assertion = "at.least"
		case "<=":
			assertion = "at.most"
		}
		return []string{fmt.Sprintf("pm.expect(pm.response.responseTime).to.be.%s(%d);", assertion, limit)}
	case VerifyType("JSON_VALID"):
		return []string{"pm.response.to.be.json;"}
	default:
		return nil
	}
}

// buildPostmanExtractorLines 把提取器转成 Postman 变量写入脚本
func buildPostmanExtractorLines(extractor ExtractorConfig) []string {
	name := strings.TrimSpace(extractor.Name)
	if name == "" {
		return nil
	}
	kind := strings.ToUpper(strings.TrimSpace(string(extractor.Type)))
	if kind == "" {
		kind = "JSONPATH"
	}
	switch kind {
	case "JSONPATH":
		expr := postmanJSONPathExpression(extractor.JSONPath)
		if expr == "" {
			return nil
		}
		return []string{fmt.Sprintf("pm.environment.set(%q, %s);", name, expr)}
	case "HEADER":
		header := strings.TrimSpace(extractor.Header)
		if header == "" {
			return nil
		}
		return []string{fmt.Sprintf("pm.environment.set(%q, pm.response.headers.get(%q));", name, header)}
	case "REGEX":
		pattern := strings.TrimSpace(extractor.Regex)
		if pattern == "" {
			return nil
		}
		return []string{fmt.Sprintf("pm.environment.set(%q, pm.response.text().match(/%s/)[1]);", name, escapePostmanRegex(pattern))}
	default:
		return nil
	}
}

// postmanJSONPathExpression 把 JSONPath 转成 Postman 脚本里的 jsonData 表达式
func postmanJSONPathExpression(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, "$") {
		trimmed = "$." + strings.TrimPrefix(trimmed, ".")
	}
	rest := strings.TrimPrefix(trimmed, "$")
	if rest == "" {
		return "jsonData"
	}
	// 单引号下标换成双引号，Postman 脚本里通用
	rest = strings.ReplaceAll(rest, "['", `["`)
	rest = strings.ReplaceAll(rest, "']", `"]`)
	if !strings.HasPrefix(rest, ".") && !strings.HasPrefix(rest, "[") {
		rest = "." + rest
	}
	return "jsonData" + rest
}

// formatPostmanExpect 把断言期望值格式化成脚本字面量
func formatPostmanExpect(value any) string {
	if value == nil {
		return "null"
	}
	switch typed := value.(type) {
	case string:
		data, err := json.Marshal(typed)
		if err == nil {
			return string(data)
		}
		return fmt.Sprintf("%q", typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		if typed == float64(int64(typed)) {
			return fmt.Sprintf("%d", int64(typed))
		}
		return fmt.Sprint(typed)
	default:
		data, err := json.Marshal(typed)
		if err == nil {
			return string(data)
		}
		return fmt.Sprintf("%v", typed)
	}
}

// escapePostmanRegex 转义脚本正则字面量里的斜杠
func escapePostmanRegex(pattern string) string {
	return strings.ReplaceAll(strings.TrimSpace(pattern), "/", `\/`)
}
