/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 10:00:00
 * @FilePath: \go-stress\internal\mcp\stress\quick_build.go
 * @Description: 快速生成配置的步骤、断言、提取与数据文件映射
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/kamalyes/go-stress/pkg/verify"
)

func quickStepMap(step *quickStep, name string, commonHeaders map[string]string) (map[string]any, error) {
	path := strings.TrimSpace(step.Path)
	url := strings.TrimSpace(step.URL)
	if path == "" && url == "" {
		return nil, fmt.Errorf("步骤 %s 需要 path 或 url", name)
	}

	api := map[string]any{
		"name":   name,
		"method": normalizeMethod(step.Method),
	}
	if path != "" {
		api["path"] = path
	}
	if url != "" {
		api["url"] = url
	}

	headers := make(map[string]string, len(step.Headers))
	for key, value := range step.Headers {
		headers[key] = value
	}

	bodyText, structured, err := quickBodyText(step.Body)
	if err != nil {
		return nil, fmt.Errorf("步骤 %s 的 body 无法序列化: %w", name, err)
	}
	if bodyText != "" {
		api["body"] = bodyText
	}

	contentType := strings.TrimSpace(step.ContentType)
	if contentType == "" && (structured || looksLikeJSONObject(bodyText)) {
		if !hasHeader(headers, "Content-Type") && !hasHeader(commonHeaders, "Content-Type") {
			contentType = "application/json"
		}
	}
	if contentType != "" && !hasHeader(headers, "Content-Type") {
		headers["Content-Type"] = contentType
	}
	if len(headers) > 0 {
		api["headers"] = headers
	}

	if len(step.DependsOn) > 0 {
		cleaned := make([]string, 0, len(step.DependsOn))
		for _, dep := range step.DependsOn {
			if trimmed := strings.TrimSpace(dep); trimmed != "" {
				cleaned = append(cleaned, trimmed)
			}
		}
		if len(cleaned) > 0 {
			api["depends_on"] = cleaned
		}
	}
	if step.Weight > 0 {
		api["weight"] = step.Weight
	}
	if step.Repeat > 0 {
		api["repeat"] = step.Repeat
	}
	if step.Once {
		api["once"] = true
	}
	if condition := strings.TrimSpace(step.Condition); condition != "" {
		api["condition"] = condition
	}
	if len(step.ThinkTime) > 0 {
		api["think_time"] = step.ThinkTime
	}

	if len(step.Extractors) > 0 {
		extractors := make([]map[string]any, 0, len(step.Extractors))
		for i := range step.Extractors {
			item, err := quickExtractorMap(&step.Extractors[i], name, i+1)
			if err != nil {
				return nil, err
			}
			extractors = append(extractors, item)
		}
		api["extractors"] = extractors
	}

	statusCode := 200
	if step.StatusCode != nil {
		statusCode = *step.StatusCode
	}
	verifies := make([]map[string]any, 0, len(step.Verify)+1)
	hasStatus := false
	for i := range step.Verify {
		item, err := quickVerifyMap(&step.Verify[i], statusCode, name, i+1)
		if err != nil {
			return nil, err
		}
		if item["type"] == "STATUS_CODE" {
			hasStatus = true
		}
		verifies = append(verifies, item)
	}
	// 默认补状态码断言；显式 status_code=0 表示不需要（例如只关心业务字段）
	if !hasStatus && statusCode != 0 {
		verifies = append([]map[string]any{{"type": "STATUS_CODE", "expect": statusCode}}, verifies...)
	}
	if len(verifies) > 0 {
		api["verify"] = verifies
	}
	return api, nil
}

func quickBodyText(body any) (string, bool, error) {
	if body == nil {
		return "", false, nil
	}
	if text, ok := body.(string); ok {
		return text, false, nil
	}
	data, err := json.Marshal(body)
	if err != nil {
		return "", false, err
	}
	return string(data), true, nil
}

func looksLikeJSONObject(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return false
	}
	return json.Valid([]byte(trimmed))
}

func quickExtractorMap(item *quickExtractor, stepName string, position int) (map[string]any, error) {
	name := strings.TrimSpace(item.Name)
	if name == "" {
		return nil, fmt.Errorf("步骤 %s 的第 %d 个提取器缺少 name（提取结果要写进哪个变量）", stepName, position)
	}
	out := map[string]any{
		"name": name,
		"type": normalizeExtractorType(item.Type),
	}
	setIfNotEmpty(out, "source", strings.ToLower(strings.TrimSpace(item.Source)))
	setIfNotEmpty(out, "jsonpath", strings.TrimSpace(item.JSONPath))
	setIfNotEmpty(out, "regex", item.Regex)
	setIfNotEmpty(out, "left_boundary", item.LeftBoundary)
	setIfNotEmpty(out, "right_boundary", item.RightBoundary)
	if item.MatchNumber > 0 {
		out["match_number"] = item.MatchNumber
	}
	setIfNotEmpty(out, "header", strings.TrimSpace(item.Header))
	setIfNotEmpty(out, "expression", item.Expression)
	setIfNotEmpty(out, "selector", strings.TrimSpace(item.Selector))
	setIfNotEmpty(out, "attribute", strings.TrimSpace(item.Attribute))
	setIfNotEmpty(out, "default", item.Default)
	if len(item.Transforms) > 0 {
		out["transforms"] = item.Transforms
	}
	return out, nil
}

func quickVerifyMap(item *quickVerify, defaultStatus int, stepName string, position int) (map[string]any, error) {
	verifyType := normalizeVerifyType(item.Type)
	if verifyType == "" {
		if strings.TrimSpace(item.JSONPath) != "" {
			verifyType = "JSONPATH"
		} else {
			verifyType = "STATUS_CODE"
		}
	}
	// 与实际注册表对齐：不支持的类型在生成阶段就报错，不要等到运行期变成「验证器不存在」
	if !isRegisteredVerifyType(verifyType) {
		return nil, fmt.Errorf("步骤 %s 的第 %d 条断言类型 %q 不支持（可用: %s）",
			stepName, position, item.Type, strings.Join(verifyTypeNames(), ", "))
	}
	out := map[string]any{"type": verifyType}
	setIfNotEmpty(out, "jsonpath", strings.TrimSpace(item.JSONPath))
	setIfNotEmpty(out, "custom", strings.TrimSpace(item.Custom))
	if operator := normalizeOperator(item.Operator); operator != "" {
		out["operator"] = operator
	}
	expect := item.Expect
	if expect == nil && verifyType == "STATUS_CODE" {
		expect = defaultStatus
	}
	if expect != nil {
		out["expect"] = expect
	}
	if item.Regex {
		out["regex"] = true
	}
	setIfNotEmpty(out, "description", strings.TrimSpace(item.Description))
	if item.ContinueOnFailure {
		out["continue_on_failure"] = true
	}
	return out, nil
}

// isRegisteredVerifyType 判断断言类型是否真的在 pkg/verify 注册过
func isRegisteredVerifyType(name string) bool {
	for _, item := range verify.RegisteredTypes() {
		if string(item) == name {
			return true
		}
	}
	return false
}

func validateQuickCSV(csv *quickCSV) error {
	if strings.TrimSpace(csv.Path) == "" {
		return fmt.Errorf("csv.path 不能为空")
	}
	if sharing := strings.ToLower(strings.TrimSpace(csv.Sharing)); sharing != "" && sharing != "all" && sharing != "worker" {
		return fmt.Errorf("csv.sharing 只能是 all 或 worker，收到 %q", csv.Sharing)
	}
	if csv.RotateRows < 0 {
		return fmt.Errorf("csv.rotate_rows 不能为负数: %d", csv.RotateRows)
	}
	return nil
}

func quickCSVMap(csv *quickCSV) map[string]any {
	out := map[string]any{"path": strings.TrimSpace(csv.Path)}
	if len(csv.Variables) > 0 {
		out["variables"] = csv.Variables
	}
	setIfNotEmpty(out, "delimiter", csv.Delimiter)
	setIfNotEmpty(out, "sharing", strings.ToLower(strings.TrimSpace(csv.Sharing)))
	if csv.Recycle != nil {
		out["recycle"] = *csv.Recycle
	}
	if csv.BindRow {
		out["bind_row"] = true
	}
	if csv.IgnoreFirstLine {
		out["ignore_first_line"] = true
	}
	if csv.RotateRows > 0 {
		out["rotate_rows"] = csv.RotateRows
	}
	return out
}

func normalizeMethod(raw string) string {
	method := strings.ToUpper(strings.TrimSpace(raw))
	if method == "" {
		return "GET"
	}
	return method
}

func normalizeVerifyType(raw string) string {
	value := strings.ToUpper(strings.TrimSpace(raw))
	if value == "" {
		return ""
	}
	value = strings.ReplaceAll(value, "-", "_")
	value = strings.ReplaceAll(value, " ", "_")
	switch value {
	case "STATUS", "CODE", "STATUSCODE":
		return "STATUS_CODE"
	case "JSON_PATH":
		return "JSONPATH"
	case "JSONEQUAL":
		return "JSON_EQUAL"
	case "JSONSUBSET":
		return "JSON_SUBSET"
	case "JSONSCHEMA":
		return "JSON_SCHEMA"
	case "JSONVALID":
		return "JSON_VALID"
	case "RESPONSETIME":
		return "RESPONSE_TIME"
	case "RESPONSESIZE":
		return "RESPONSE_SIZE"
	case "NOTEMPTY":
		return "NOT_EMPTY"
	}
	return value
}

func normalizeExtractorType(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.ReplaceAll(value, "-", "_")
	switch value {
	case "", "json_path", "json":
		return "jsonpath"
	case "expr":
		return "expression"
	}
	return value
}

func normalizeOperator(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "", "=":
		return value
	case "==", "eq", "equal", "equals":
		return "="
	case "!=", "ne", "not_equal":
		return "!="
	case ">", "gt":
		return ">"
	case ">=", "gte":
		return ">="
	case "<", "lt":
		return "<"
	case "<=", "lte":
		return "<="
	case "notcontains", "not_contains":
		return "not_contains"
	case "hasprefix", "has_prefix":
		return "has_prefix"
	case "hassuffix", "has_suffix":
		return "has_suffix"
	case "notempty", "not_empty":
		return "not_empty"
	}
	return value
}

func hasHeader(headers map[string]string, name string) bool {
	for key := range headers {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

func setIfNotEmpty(target map[string]any, key, value string) {
	if value != "" {
		target[key] = value
	}
}

var quickPathSanitizer = regexp.MustCompile(`[^\p{L}\p{N}_-]+`)

// quickSuggestedPath 根据用例名给一个建议保存路径；只用于提示，不自动落盘
func quickSuggestedPath(name, format string) string {
	slug := strings.TrimSpace(name)
	if slug != "" {
		slug = quickPathSanitizer.ReplaceAllString(slug, "-")
		slug = strings.Trim(slug, "-")
	}
	if slug == "" {
		slug = "case"
	}
	ext := "yaml"
	if strings.EqualFold(strings.TrimSpace(format), "json") {
		ext = "json"
	}
	return "cases/" + slug + "." + ext
}
