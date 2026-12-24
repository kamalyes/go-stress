/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-25 22:56:39
 * @FilePath: \go-stress\verify\builtin.go
 * @Description: 内置验证器实现 - 完全使用 go-toolbox/validator
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package verify

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	validator "github.com/kamalyes/go-argus"
	"github.com/kamalyes/go-stress/internal/config"
)

// ===== HTTP验证器（统一入口） =====

// HTTPVerifier HTTP验证器 - 使用 go-toolbox/validator
type HTTPVerifier struct {
	config *config.VerifyConfig
}

// NewHTTPVerifier 创建HTTP验证器
func NewHTTPVerifier(cfg *config.VerifyConfig) *HTTPVerifier {
	if cfg == nil {
		cfg = &config.VerifyConfig{
			Type:   VerifyTypeStatusCode,
			Expect: 200,
		}
	}
	return &HTTPVerifier{config: cfg}
}

// Verify 验证HTTP响应
func (v *HTTPVerifier) Verify(resp *Response) (bool, error) {
	if resp.Error != nil {
		return false, resp.Error
	}

	// 初始化验证结果列表
	if resp.Verifications == nil {
		resp.Verifications = make([]VerificationResult, 0)
	}

	switch v.config.Type {
	// 基础验证
	case VerifyTypeStatusCode:
		return v.verifyStatusCode(resp)
	case VerifyTypeJSONPath:
		return v.verifyJSONPath(resp)
	case VerifyTypeContains:
		return v.verifyContains(resp)
	case VerifyTypeRegex:
		return v.verifyRegex(resp)

	// JSON 相关验证
	case VerifyTypeJSONSchema:
		return v.verifyJSONSchema(resp)
	case VerifyTypeJSONValid:
		return v.verifyJSONValid(resp)
	case VerifyTypeJSONEqual:
		return v.verifyJSONEqual(resp)
	case VerifyTypeJSONSubset:
		return v.verifyJSONSubset(resp)

	// HTTP 相关验证
	case VerifyTypeHeader:
		return v.verifyHeader(resp)
	case VerifyTypeResponseTime:
		return v.verifyResponseTime(resp)
	case VerifyTypeResponseSize:
		return v.verifyResponseSize(resp)

	// 数据格式验证
	case VerifyTypeEmail:
		return v.verifyEmail(resp)
	case VerifyTypeIP:
		return v.verifyIP(resp)
	case VerifyTypeURL:
		return v.verifyURL(resp)
	case VerifyTypeUUID:
		return v.verifyUUID(resp)
	case VerifyTypeBase64:
		return v.verifyBase64(resp)

	// 字符串验证
	case VerifyTypeLength:
		return v.verifyLength(resp)
	case VerifyTypePrefix:
		return v.verifyPrefix(resp)
	case VerifyTypeSuffix:
		return v.verifySuffix(resp)
	case VerifyTypeEmpty:
		return v.verifyEmpty(resp)
	case VerifyTypeNotEmpty:
		return v.verifyNotEmpty(resp)

	default:
		return false, fmt.Errorf("不支持的断言类型: %s", v.config.Type)
	}
}

// verifyStatusCode 验证状态码 - 使用 validator.ValidateStatusCode
func (v *HTTPVerifier) verifyStatusCode(resp *Response) (bool, error) {
	expectedCode := 200 // 默认期望200
	operator := v.config.Operator
	if operator == "" {
		operator = validator.OpEqual
	}

	// 处理 Expect 字段,支持int和string类型
	switch exp := v.config.Expect.(type) {
	case int:
		expectedCode = exp
	case float64: // JSON解析时数字会变成float64
		expectedCode = int(exp)
	case string:
		if len(exp) > 0 && exp[0] != '{' {
			if parsed, err := strconv.Atoi(strings.TrimSpace(exp)); err == nil {
				expectedCode = parsed
			}
		}
	}

	// 使用 validator.ValidateStatusCode 进行验证
	return v.record(resp, validator.ValidateStatusCode(resp.StatusCode, expectedCode, operator))
}

// verifyJSONPath 验证JSON路径 - 使用 validator.ValidateJSONPath
func (v *HTTPVerifier) verifyJSONPath(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	// 确定操作符
	operator := v.config.Operator
	if v.config.Regex {
		operator = validator.OpRegex
	}
	if operator == "" {
		operator = validator.OpEqual
	}

	// 使用 validator.ValidateJSONPath 进行验证
	// 快路径：按路径扫描字节取值，不反序列化整个响应；
	// 取不到（JSON 非法或路径不存在）时退回 go-argus，保证失败文案一致
	var compareResult validator.CompareResult
	actual, found := lookupJSONPath(resp.Body, v.config.JSONPath)
	switch {
	case found && v.config.Expect != nil:
		compareResult = validator.CompareStrings(fmt.Sprint(actual), fmt.Sprint(v.config.Expect), operator)
	case found:
		compareResult = validator.CompareResult{Expect: "path exists", Success: true}
	case v.config.Expect != nil:
		compareResult = validator.ValidateJSONPath(resp.Body, v.config.JSONPath, v.config.Expect, operator)
	default:
		// 没有期望值，只验证路径存在
		compareResult = validator.ValidateJSONPathExists(resp.Body, v.config.JSONPath)
	}

	// 如果有描述信息，添加到验证结果中
	if v.config.Description != "" && compareResult.Message != "" {
		if compareResult.Success {
			compareResult.Message = v.config.Description + ": 验证通过"
		} else {
			compareResult.Message = v.config.Description + ": " + compareResult.Message
		}
	}

	result := NewVerificationResultFromCompare(v.config.Type, compareResult)
	// 添加额外字段
	result.Field = v.config.JSONPath
	result.Operator = operator.String()
	result.Description = v.config.Description

	return v.recordResult(resp, result)
}

// verifyContains 验证包含字符串 - 使用 validator.ValidateContains
func (v *HTTPVerifier) verifyContains(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	containsStr, ok := v.config.Expect.(string)
	if !ok {
		return v.typeMismatch(resp, "contains 验证需要字符串类型的 expect 值")
	}

	return v.record(resp, validator.ValidateContains(resp.Body, containsStr))
}

// verifyRegex 验证正则表达式 - 使用 validator.ValidateRegex
func (v *HTTPVerifier) verifyRegex(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	pattern, ok := v.config.Expect.(string)
	if !ok {
		return v.typeMismatch(resp, "regex 验证需要字符串类型的 expect 值")
	}

	return v.record(resp, validator.ValidateRegex(resp.Body, pattern))
}

// ===== JSON 相关验证 =====

// verifyJSONSchema 验证 JSON Schema
func (v *HTTPVerifier) verifyJSONSchema(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	schema, ok := v.config.Expect.(map[string]interface{})
	if !ok {
		return v.typeMismatch(resp, "JSON Schema 验证需要 object 类型的 expect 值")
	}

	return v.record(resp, validator.ValidateJSONSchema(resp.Body, schema))
}

// verifyJSONValid 验证 JSON 格式是否有效
func (v *HTTPVerifier) verifyJSONValid(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	// 使用 validator.ValidateJSON - 它返回 error，需要转换为 CompareResult
	err := validator.ValidateJSON(resp.Body)
	result := VerificationResult{
		Type:    v.config.Type,
		Success: err == nil,
		Expect:  "valid JSON",
		Actual:  "JSON response",
	}
	if err != nil {
		result.Message = fmt.Sprintf("JSON 格式验证失败: %s", err.Error())
	} else {
		result.Message = "JSON 格式验证通过"
	}

	return v.recordResult(resp, result)
}

// ===== HTTP 相关验证 =====

// verifyHeader 验证 HTTP 响应头
func (v *HTTPVerifier) verifyHeader(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	// 获取要验证的 header 名称（从 JSONPath 字段或其他配置）
	headerName := v.config.JSONPath
	if headerName == "" {
		result := VerificationResult{
			Type:    v.config.Type,
			Success: false,
			Message: "Header 验证需要指定 header 名称（使用 jsonpath 字段）",
			Expect:  "header name",
			Actual:  "未指定",
		}
		resp.Verifications = append(resp.Verifications, result)
		return false, fmt.Errorf("配置错误: %s", result.Message)
	}

	actualValue := resp.Headers[headerName]
	operator := v.config.Operator
	if operator == "" {
		operator = validator.OpEqual
	}

	// 使用 validator.ValidateString 进行验证
	expectStr, ok := v.config.Expect.(string)
	if !ok {
		expectStr = fmt.Sprintf("%v", v.config.Expect)
	}

	compareResult := validator.ValidateString(actualValue, expectStr, operator)
	compareResult.Message = fmt.Sprintf("Header[%s] %s", headerName, compareResult.Message)
	result := NewVerificationResultFromCompare(v.config.Type, compareResult)
	resp.Verifications = append(resp.Verifications, result)

	if !result.Success {
		return false, fmt.Errorf("%s", result.Message)
	}

	return true, nil
}

// expectNumber 取数值型 expect 值：float64 与 int 都接受
//
// 响应时间、响应大小与长度三种验证都要先把 expect 转成数值，转换与类型判断集中在这里
//
// [EN] Reads a numeric expect value, accepting both float64 and int. The response-time, size and length verifications all
// need a number first, so the conversion and its type check live here.
func (v *HTTPVerifier) expectNumber() (float64, bool) {
	switch value := v.config.Expect.(type) {
	case float64:
		return value, true
	case int:
		return float64(value), true
	default:
		return 0, false
	}
}

// require2xx HTTP 状态码不在 2xx 时记录一条失败结果并返回错误
//
// 除 JSONPath/状态码验证外的每个验证器都以同一段状态码检查开头，此前逐份复制；
// 收敛成一处后，状态码不达标时记录的字段与消息不会再出现细节差异
//
// [EN] Records a failure and returns an error when the status is outside 2xx. Every validator except the status and
// JSONPath ones used to repeat this block, and one copy keeps the recorded fields and messages identical.
func (v *HTTPVerifier) require2xx(resp *Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	result := VerificationResult{
		Type:    v.config.Type,
		Success: false,
		Message: fmt.Sprintf("HTTP请求失败，状态码: %d", resp.StatusCode),
		Expect:  "2xx",
		Actual:  fmt.Sprintf("%d", resp.StatusCode),
	}
	resp.Verifications = append(resp.Verifications, result)
	return fmt.Errorf("HTTP请求失败: %s", result.Message)
}

// record 记录一条比较结果；验证失败时把结果消息作为错误返回
func (v *HTTPVerifier) record(resp *Response, compareResult validator.CompareResult) (bool, error) {
	return v.recordResult(resp, NewVerificationResultFromCompare(v.config.Type, compareResult))
}

// recordResult 记录一条现成的验证结果；失败时把结果消息作为错误返回
//
// 由比较结果生成的、以及各处自行拼装的结果（JSON 格式验证等）都走这里，
// 「追加记录 + 失败即返回错误」的口径只留一份
func (v *HTTPVerifier) recordResult(resp *Response, result VerificationResult) (bool, error) {
	resp.Verifications = append(resp.Verifications, result)
	if !result.Success {
		return false, fmt.Errorf("%s", result.Message)
	}
	return true, nil
}

// typeMismatch 记录一条 expect 类型不匹配的失败结果
func (v *HTTPVerifier) typeMismatch(resp *Response, message string) (bool, error) {
	result := VerificationResult{
		Type:    v.config.Type,
		Success: false,
		Message: message,
		Expect:  fmt.Sprintf("%v", v.config.Expect),
		Actual:  "类型错误",
	}
	resp.Verifications = append(resp.Verifications, result)
	return false, fmt.Errorf("类型错误: %s", result.Message)
}

// checkBody 取待验证文本：配置了 JSONPath 就从中提取，否则用整个响应体
//
// trim 表示是否去掉首尾空白：格式类验证（邮箱/IP/URL/UUID/Base64）要去掉包裹的换行，
// 而长度、前缀、后缀与空值验证必须按原始字节判断
//
// [EN] Returns the text to verify: extracted via JSONPath when configured, otherwise the whole body. trim strips
// surrounding whitespace for format checks, while length/prefix/suffix/empty checks must see the raw bytes.
func (v *HTTPVerifier) checkBody(resp *Response, trim bool) (string, error) {
	if v.config.JSONPath == "" {
		if trim {
			return strings.TrimSpace(string(resp.Body)), nil
		}
		return string(resp.Body), nil
	}

	if value, found := lookupJSONPath(resp.Body, v.config.JSONPath); found {
		text := jsonValueText(value)
		if trim {
			text = strings.TrimSpace(text)
		}
		return text, nil
	}

	extractResult := validator.ValidateJSONPathExists(resp.Body, v.config.JSONPath)
	if !extractResult.Success {
		result := NewVerificationResultFromCompare(v.config.Type, extractResult)
		resp.Verifications = append(resp.Verifications, result)
		return "", fmt.Errorf("%s", result.Message)
	}

	// ValidateJSONPathExists 只回答「路径是否存在」，Actual 恒为空；
	// UUID / EMAIL / LENGTH 这类格式校验需要真实值，必须重新取一次
	data, err := validator.ValidateJSONWithData(resp.Body)
	if err != nil {
		result := NewVerificationResultFromCompare(v.config.Type, validator.CompareResult{Message: err.Error()})
		resp.Verifications = append(resp.Verifications, result)
		return "", fmt.Errorf("%s", result.Message)
	}
	value, ok := validator.LookupJSONPath(data, v.config.JSONPath)
	if !ok {
		result := NewVerificationResultFromCompare(v.config.Type,
			validator.CompareResult{Message: fmt.Sprintf("JSONPath %s 不存在", v.config.JSONPath)})
		resp.Verifications = append(resp.Verifications, result)
		return "", fmt.Errorf("%s", result.Message)
	}

	text := jsonValueText(value)
	if trim {
		text = strings.TrimSpace(text)
	}
	return text, nil
}

// jsonValueText 把 JSONPath 取到的值转成校验器需要的文本
//
// 整数型 float64 要还原成 "36" 而不是 "36.000000"，否则 LENGTH 之类的
// 数值校验会因为字符串形态不一致而误判
func jsonValueText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		if typed == math.Trunc(typed) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case json.Number:
		return typed.String()
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return fmt.Sprint(typed)
		}
		return string(encoded)
	}
}

// verifyResponseTime 验证响应时间（毫秒）
func (v *HTTPVerifier) verifyResponseTime(resp *Response) (bool, error) {
	expectedTime, ok := v.expectNumber()
	if !ok {
		return v.typeMismatch(resp, "响应时间验证需要数值类型的 expect 值（毫秒）")
	}

	operator := v.config.Operator
	if operator == "" {
		operator = validator.OpLessThanOrEqual // 默认检查响应时间不超过期望值
	}

	// 使用客户端记录的实际耗时，并保留不足一毫秒的精度
	actualTime := float64(resp.Duration) / float64(time.Millisecond)

	compareResult := validator.CompareNumbers(actualTime, expectedTime, operator)
	compareResult.Message = fmt.Sprintf("响应时间 %s", compareResult.Message)
	return v.record(resp, compareResult)
}

// verifyResponseSize 验证响应大小（字节）
func (v *HTTPVerifier) verifyResponseSize(resp *Response) (bool, error) {
	expectedSize, ok := v.expectNumber()
	if !ok {
		return v.typeMismatch(resp, "响应大小验证需要数值类型的 expect 值（字节）")
	}

	operator := v.config.Operator
	if operator == "" {
		operator = validator.OpEqual
	}

	actualSize := float64(len(resp.Body))
	compareResult := validator.CompareNumbers(actualSize, expectedSize, operator)
	compareResult.Message = fmt.Sprintf("响应大小 %s", compareResult.Message)
	return v.record(resp, compareResult)
}

// ===== 数据格式验证 =====

// verifyEmail 验证 Email 格式
func (v *HTTPVerifier) verifyEmail(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}
	valueToCheck, err := v.checkBody(resp, true)
	if err != nil {
		return false, err
	}
	return v.record(resp, validator.ValidateEmail(valueToCheck))
}

// verifyIP 验证 IP 地址格式
func (v *HTTPVerifier) verifyIP(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}
	valueToCheck, err := v.checkBody(resp, true)
	if err != nil {
		return false, err
	}
	// validator.ValidateIP 同时支持 IPv4 与 IPv6
	return v.record(resp, validator.ValidateIP(valueToCheck))
}

// verifyURL 验证 URL 格式
func (v *HTTPVerifier) verifyURL(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}
	valueToCheck, err := v.checkBody(resp, true)
	if err != nil {
		return false, err
	}
	// validator.ValidateHTTP 验证 HTTP/HTTPS URL
	return v.record(resp, validator.ValidateHTTP(valueToCheck))
}

// verifyUUID 验证 UUID 格式
func (v *HTTPVerifier) verifyUUID(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}
	valueToCheck, err := v.checkBody(resp, true)
	if err != nil {
		return false, err
	}
	return v.record(resp, validator.ValidateUUID(valueToCheck))
}

// verifyBase64 验证 Base64 编码
func (v *HTTPVerifier) verifyBase64(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}
	valueToCheck, err := v.checkBody(resp, true)
	if err != nil {
		return false, err
	}
	return v.record(resp, validator.ValidateBase64(valueToCheck))
}

// ===== 字符串验证 =====

// verifyLength 验证字符串长度
func (v *HTTPVerifier) verifyLength(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	expectedLen, ok := v.expectNumber()
	if !ok {
		return v.typeMismatch(resp, "长度验证需要数值类型的 expect 值")
	}

	valueToCheck, err := v.checkBody(resp, false)
	if err != nil {
		return false, err
	}

	operator := v.config.Operator
	if operator == "" {
		operator = validator.OpEqual
	}

	actualLen := float64(len(valueToCheck))
	compareResult := validator.CompareNumbers(actualLen, expectedLen, operator)
	compareResult.Message = fmt.Sprintf("字符串长度 %s", compareResult.Message)
	return v.record(resp, compareResult)
}

// verifyPrefix 验证字符串前缀
func (v *HTTPVerifier) verifyPrefix(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	prefix, ok := v.config.Expect.(string)
	if !ok {
		return v.typeMismatch(resp, "前缀验证需要字符串类型的 expect 值")
	}

	valueToCheck, err := v.checkBody(resp, false)
	if err != nil {
		return false, err
	}

	return v.record(resp, validator.ValidateString(valueToCheck, prefix, validator.OpHasPrefix))
}

// verifySuffix 验证字符串后缀
func (v *HTTPVerifier) verifySuffix(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	suffix, ok := v.config.Expect.(string)
	if !ok {
		return v.typeMismatch(resp, "后缀验证需要字符串类型的 expect 值")
	}

	valueToCheck, err := v.checkBody(resp, false)
	if err != nil {
		return false, err
	}

	return v.record(resp, validator.ValidateString(valueToCheck, suffix, validator.OpHasSuffix))
}

// verifyEmpty 验证字符串为空
func (v *HTTPVerifier) verifyEmpty(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	valueToCheck, err := v.checkBody(resp, false)
	if err != nil {
		return false, err
	}

	return v.record(resp, validator.ValidateString(valueToCheck, "", validator.OpEmpty))
}

// verifyNotEmpty 验证字符串非空
func (v *HTTPVerifier) verifyNotEmpty(resp *Response) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	valueToCheck, err := v.checkBody(resp, false)
	if err != nil {
		return false, err
	}

	return v.record(resp, validator.ValidateString(valueToCheck, "", validator.OpNotEmpty))
}
