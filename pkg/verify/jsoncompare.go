/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:00:00
 * @FilePath: \go-stress\verify\jsoncompare.go
 * @Description: JSON 结构对比断言——按 $.path 定位差异
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package verify

import (
	"encoding/json"
	"fmt"
	"strings"
)

// maxJSONDiffs 失败消息里最多列出的差异条数
//
// 结构完全对不上时（比如把错误响应当成功断言的响应体来比）差异可能有几十上百条，
// 全塞进报告会把终端表格和 HTML 详情都撑爆，只留前若干条并给出总数
const maxJSONDiffs = 5

// jsonPreviewBytes 结果里回显的 JSON 预览上限
const jsonPreviewBytes = 256

// compareJSON 递归比较两个 JSON 值的结构差异，差异按 $.path 定位
//
// strict 为 true 时键集合与数组长度都必须一致（json_equal）；
// 为 false 时只要求 expected 里出现的字段在 actual 中存在且相等，多出的字段忽略
// （json_subset），用于「只校验关键字段、允许服务端扩展」的场景
//
// [EN] Recursively compares two JSON values and reports diffs by $.path. With strict set, key sets and array lengths
// must match (json_equal); otherwise only fields present in expected must match, and extras are ignored (json_subset).
func compareJSON(expected, actual any, strict bool, path string, diffs *[]string) {
	switch exp := expected.(type) {
	case map[string]any:
		act, ok := actual.(map[string]any)
		if !ok {
			appendDiff(diffs, path, "类型不一致：期望 object，实际 %s", jsonKind(actual))
			return
		}
		for key, expValue := range exp {
			actValue, exists := act[key]
			childPath := path + "." + key
			if !exists {
				appendDiff(diffs, childPath, "在实际结果中不存在")
				continue
			}
			compareJSON(expValue, actValue, strict, childPath, diffs)
		}
		if strict {
			for key := range act {
				if _, exists := exp[key]; !exists {
					appendDiff(diffs, path+"."+key, "在预期结果中不存在（实际结果多出）")
				}
			}
		}

	case []any:
		act, ok := actual.([]any)
		if !ok {
			appendDiff(diffs, path, "类型不一致：期望 array，实际 %s", jsonKind(actual))
			return
		}
		if strict && len(act) != len(exp) {
			appendDiff(diffs, path, "数组长度不一致：期望 %d，实际 %d", len(exp), len(act))
		}
		for i := range exp {
			itemPath := fmt.Sprintf("%s[%d]", path, i)
			if i >= len(act) {
				appendDiff(diffs, itemPath, "在实际结果中不存在")
				continue
			}
			compareJSON(exp[i], act[i], strict, itemPath, diffs)
		}

	default:
		if !jsonValueEqual(expected, actual) {
			appendDiff(diffs, path, "数据不一致：期望 %s，实际 %s", previewValue(expected), previewValue(actual))
		}
	}
}

// appendDiff 追加一条差异
func appendDiff(diffs *[]string, path, format string, args ...any) {
	if path == "" {
		path = "$"
	}
	*diffs = append(*diffs, fmt.Sprintf("%s %s", path, fmt.Sprintf(format, args...)))
}

// jsonKind 返回 JSON 值的类型名，用于「期望 object、实际 array」这类提示
func jsonKind(v any) string {
	switch v.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case float64:
		return "number"
	case bool:
		return "bool"
	case nil:
		return "null"
	default:
		return fmt.Sprintf("%T", v)
	}
}

// jsonValueEqual 比较两个标量值
//
// 数字统一按 float64 比较：YAML 配置里的 1 是 int，而 JSON 响应里的 1 解出来是
// float64，直接 reflect.DeepEqual 会判成「不相等」，那是最容易误报的一种差异
func jsonValueEqual(expected, actual any) bool {
	if expNum, ok := toFloat64(expected); ok {
		actNum, ok := toFloat64(actual)
		return ok && expNum == actNum
	}
	return fmt.Sprintf("%v", expected) == fmt.Sprintf("%v", actual) &&
		jsonKind(expected) == jsonKind(actual)
}

// toFloat64 尝试把数值类型转成 float64
func toFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

// previewValue 把标量值转成可读文本
func previewValue(v any) string {
	if v == nil {
		return "null"
	}
	return fmt.Sprintf("%v", v)
}

// normalizeExpectJSON 把配置里的 expect 归一化成通用 JSON 值
//
// 两种写法都支持：
//   - 字符串：直接按 JSON 解析（YAML 里写成 expect: '{"code":0}'）
//   - 结构化值：经一次 Marshal/Unmarshal 归一化（map[string]any、int 等都能落成
//     JSON 的通用类型，数字统一成 float64）
func normalizeExpectJSON(expect any) (any, error) {
	if expect == nil {
		return nil, fmt.Errorf("expect 不能为空")
	}

	if raw, ok := expect.(string); ok {
		var out any
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			return nil, fmt.Errorf("expect 不是合法 JSON: %w", err)
		}
		return out, nil
	}

	raw, err := json.Marshal(expect)
	if err != nil {
		return nil, fmt.Errorf("expect 无法序列化为 JSON: %w", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("expect 无法解析为 JSON: %w", err)
	}
	return out, nil
}

// previewJSON 生成紧凑 JSON 预览，超长截断并标注原长度
func previewJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "[无法序列化]"
	}
	if len(raw) <= jsonPreviewBytes {
		return string(raw)
	}
	return string(raw[:jsonPreviewBytes]) + fmt.Sprintf("…[共 %d 字节]", len(raw))
}

// formatJSONDiffs 把差异列表拼成一条消息
func formatJSONDiffs(diffs []string) string {
	shown := diffs
	if len(shown) > maxJSONDiffs {
		shown = shown[:maxJSONDiffs]
	}
	msg := strings.Join(shown, "；")
	if len(diffs) > maxJSONDiffs {
		msg += fmt.Sprintf("；……共 %d 处不一致", len(diffs))
	}
	return msg
}

// verifyJSONEqual 校验响应 JSON 与 expect 完全一致
func (v *HTTPVerifier) verifyJSONEqual(resp *Response) (bool, error) {
	return v.verifyJSONStructure(resp, true)
}

// verifyJSONSubset 校验响应 JSON 包含 expect 中声明的字段
func (v *HTTPVerifier) verifyJSONSubset(resp *Response) (bool, error) {
	return v.verifyJSONStructure(resp, false)
}

// verifyJSONStructure JSON_EQUAL / JSON_SUBSET 的共同实现
func (v *HTTPVerifier) verifyJSONStructure(resp *Response, strict bool) (bool, error) {
	if err := v.require2xx(resp); err != nil {
		return false, err
	}

	expected, err := normalizeExpectJSON(v.config.Expect)
	if err != nil {
		return v.recordResult(resp, VerificationResult{
			Type:    v.config.Type,
			Success: false,
			Message: err.Error(),
			Expect:  fmt.Sprintf("%v", v.config.Expect),
			Actual:  "无法解析 expect",
		})
	}

	var actual any
	if err := json.Unmarshal(resp.Body, &actual); err != nil {
		return v.recordResult(resp, VerificationResult{
			Type:    v.config.Type,
			Success: false,
			Message: fmt.Sprintf("响应不是合法 JSON: %v", err),
			Expect:  previewJSON(expected),
			Actual:  "响应体无法解析",
		})
	}

	var diffs []string
	compareJSON(expected, actual, strict, "$", &diffs)
	if len(diffs) > 0 {
		return v.recordResult(resp, VerificationResult{
			Type:    v.config.Type,
			Success: false,
			Message: formatJSONDiffs(diffs),
			Expect:  previewJSON(expected),
			Actual:  previewJSON(actual),
		})
	}

	return v.recordResult(resp, VerificationResult{
		Type:    v.config.Type,
		Success: true,
		Message: "JSON 结构验证通过",
		Expect:  previewJSON(expected),
		Actual:  previewJSON(actual),
	})
}
