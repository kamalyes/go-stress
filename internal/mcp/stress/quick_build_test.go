/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\mcp\stress\quick_build_test.go
 * @Description: 测试 quick_build.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func intPtr(v int) *int { return &v }

// TestQuickStepMapMinimal 只有 path 时补 GET 与默认 200 断言
func TestQuickStepMapMinimal(t *testing.T) {
	api, err := quickStepMap(&quickStep{Path: " /ping "}, "ping", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"name":   "ping",
		"method": "GET",
		"path":   "/ping",
		"verify": []map[string]any{{"type": "STATUS_CODE", "expect": 200}},
	}, api)
}

// TestQuickStepMapRequiresTarget 缺 path 与 url 报错
func TestQuickStepMapRequiresTarget(t *testing.T) {
	_, err := quickStepMap(&quickStep{Path: " ", URL: ""}, "s1", nil)
	assert.EqualError(t, err, "步骤 s1 需要 path 或 url")
}

// TestQuickStepMapContentType 结构化 body 或 JSON 文本自动补 Content-Type，已有时不覆盖
func TestQuickStepMapContentType(t *testing.T) {
	cases := []struct {
		name    string
		step    quickStep
		common  map[string]string
		want    map[string]string
		hasBody string
	}{
		{"结构化 body", quickStep{Body: map[string]any{"a": 1}}, nil,
			map[string]string{"Content-Type": "application/json"}, `{"a":1}`},
		{"JSON 文本", quickStep{Body: ` [1,2] `}, nil,
			map[string]string{"Content-Type": "application/json"}, ` [1,2] `},
		{"普通文本不补", quickStep{Body: "a=1"}, nil, nil, "a=1"},
		{"非法 JSON 文本不补", quickStep{Body: "{bad"}, nil, nil, "{bad"},
		{"公共头已有不补", quickStep{Body: map[string]any{}}, map[string]string{"content-type": "text/plain"}, nil, `{}`},
		{"步骤头已有保持", quickStep{Body: map[string]any{}, Headers: map[string]string{"CONTENT-TYPE": "x"}}, nil,
			map[string]string{"CONTENT-TYPE": "x"}, `{}`},
		{"显式 content_type", quickStep{Body: "a=1", ContentType: " application/x-www-form-urlencoded "}, nil,
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "a=1"},
		{"显式 content_type 不覆盖步骤头", quickStep{ContentType: "a/b", Headers: map[string]string{"content-type": "c/d"}}, nil,
			map[string]string{"content-type": "c/d"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.step.Path = "/x"
			api, err := quickStepMap(&tc.step, "s", tc.common)
			require.NoError(t, err)
			if tc.want == nil {
				assert.NotContains(t, api, "headers")
			} else {
				assert.Equal(t, tc.want, api["headers"])
			}
			if tc.hasBody == "" {
				assert.NotContains(t, api, "body")
			} else {
				assert.Equal(t, tc.hasBody, api["body"])
			}
		})
	}
}

// TestQuickStepMapDoesNotMutateHeaders 步骤头被复制，原 map 不变
func TestQuickStepMapDoesNotMutateHeaders(t *testing.T) {
	headers := map[string]string{"X-A": "1"}
	_, err := quickStepMap(&quickStep{Path: "/x", Body: map[string]any{}, Headers: headers}, "s", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"X-A": "1"}, headers)
}

// TestQuickStepMapOptionalFields 可选字段按值写入，空依赖被剔除
func TestQuickStepMapOptionalFields(t *testing.T) {
	step := quickStep{
		URL:        "http://h/x",
		Method:     " post ",
		DependsOn:  []string{" login ", " "},
		Weight:     3,
		Repeat:     2,
		Once:       true,
		Condition:  " {{.ok}} ",
		ThinkTime:  map[string]any{"min": "1s"},
		Extractors: []quickExtractor{{Name: "token", JSONPath: "$.t"}},
	}
	api, err := quickStepMap(&step, "s", nil)
	require.NoError(t, err)
	assert.Equal(t, "POST", api["method"])
	assert.Equal(t, "http://h/x", api["url"])
	assert.NotContains(t, api, "path")
	assert.Equal(t, []string{"login"}, api["depends_on"])
	assert.Equal(t, 3, api["weight"])
	assert.Equal(t, 2, api["repeat"])
	assert.Equal(t, true, api["once"])
	assert.Equal(t, "{{.ok}}", api["condition"])
	assert.Equal(t, map[string]any{"min": "1s"}, api["think_time"])
	assert.Equal(t, []map[string]any{{"name": "token", "type": "jsonpath", "jsonpath": "$.t"}}, api["extractors"])

	// 依赖全为空白时不写 depends_on
	api, err = quickStepMap(&quickStep{Path: "/x", DependsOn: []string{" "}}, "s", nil)
	require.NoError(t, err)
	assert.NotContains(t, api, "depends_on")
}

// TestQuickStepMapStatusVerify 显式状态码断言不重复补；status_code=0 不补
func TestQuickStepMapStatusVerify(t *testing.T) {
	api, err := quickStepMap(&quickStep{Path: "/x", StatusCode: intPtr(201),
		Verify: []quickVerify{{JSONPath: "$.ok", Expect: true}}}, "s", nil)
	require.NoError(t, err)
	assert.Equal(t, []map[string]any{
		{"type": "STATUS_CODE", "expect": 201},
		{"type": "JSONPATH", "jsonpath": "$.ok", "expect": true},
	}, api["verify"], "默认状态码断言排在最前")

	api, err = quickStepMap(&quickStep{Path: "/x", Verify: []quickVerify{{Type: "status", Expect: 204}}}, "s", nil)
	require.NoError(t, err)
	assert.Equal(t, []map[string]any{{"type": "STATUS_CODE", "expect": 204}}, api["verify"])

	api, err = quickStepMap(&quickStep{Path: "/x", StatusCode: intPtr(0)}, "s", nil)
	require.NoError(t, err)
	assert.NotContains(t, api, "verify")
}

// TestQuickStepMapPropagatesErrors 提取器、断言与 body 错误带出步骤名
func TestQuickStepMapPropagatesErrors(t *testing.T) {
	_, err := quickStepMap(&quickStep{Path: "/x", Extractors: []quickExtractor{{}}}, "s", nil)
	assert.ErrorContains(t, err, "步骤 s 的第 1 个提取器缺少 name")

	_, err = quickStepMap(&quickStep{Path: "/x", Verify: []quickVerify{{}, {Type: "nope"}}}, "s", nil)
	assert.ErrorContains(t, err, `步骤 s 的第 2 条断言类型 "nope" 不支持`)

	_, err = quickStepMap(&quickStep{Path: "/x", Body: make(chan int)}, "s", nil)
	assert.ErrorContains(t, err, "步骤 s 的 body 无法序列化")
}

// TestQuickBodyText nil、字符串原样、其他序列化为 JSON
func TestQuickBodyText(t *testing.T) {
	text, structured, err := quickBodyText(nil)
	require.NoError(t, err)
	assert.Equal(t, "", text)
	assert.False(t, structured)

	text, structured, err = quickBodyText("raw")
	require.NoError(t, err)
	assert.Equal(t, "raw", text)
	assert.False(t, structured)

	text, structured, err = quickBodyText([]int{1, 2})
	require.NoError(t, err)
	assert.Equal(t, "[1,2]", text)
	assert.True(t, structured)

	_, _, err = quickBodyText(func() {})
	assert.Error(t, err)
}

// TestLooksLikeJSONObject 仅对象或数组且合法
func TestLooksLikeJSONObject(t *testing.T) {
	cases := map[string]bool{
		`{"a":1}`: true,
		` [1] `:   true,
		`{bad}`:   false,
		`"str"`:   false,
		`123`:     false,
		"":        false,
		"   ":     false,
	}
	for in, want := range cases {
		assert.Equal(t, want, looksLikeJSONObject(in), "in=%q", in)
	}
}

// TestQuickExtractorMap 字段裁剪与类型归一
func TestQuickExtractorMap(t *testing.T) {
	out, err := quickExtractorMap(&quickExtractor{
		Name: " id ", Type: "Regex", Source: " HEADER ", Regex: "id=(\\d+)", LeftBoundary: "[", RightBoundary: "]",
		MatchNumber: 2, Header: " X-Id ", Expression: "a+b", Selector: " .c ", Attribute: " href ", Default: "0",
		Transforms: []map[string]any{{"type": "trim"}},
	}, "s", 1)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"name": "id", "type": "regex", "source": "header", "regex": "id=(\\d+)",
		"left_boundary": "[", "right_boundary": "]", "match_number": 2, "header": "X-Id",
		"expression": "a+b", "selector": ".c", "attribute": "href", "default": "0",
		"transforms": []map[string]any{{"type": "trim"}},
	}, out)

	_, err = quickExtractorMap(&quickExtractor{Name: "  "}, "login", 3)
	assert.EqualError(t, err, "步骤 login 的第 3 个提取器缺少 name（提取结果要写进哪个变量）")
}

// TestQuickVerifyMap 类型推断、默认期望值与可选字段
func TestQuickVerifyMap(t *testing.T) {
	cases := []struct {
		name string
		in   quickVerify
		want map[string]any
	}{
		{"空类型无 jsonpath 视为状态码", quickVerify{}, map[string]any{"type": "STATUS_CODE", "expect": 200}},
		{"空类型有 jsonpath", quickVerify{JSONPath: " $.a "}, map[string]any{"type": "JSONPATH", "jsonpath": "$.a"}},
		{"别名与操作符归一", quickVerify{Type: "json-path", JSONPath: "$.n", Operator: "gte", Expect: 3},
			map[string]any{"type": "JSONPATH", "jsonpath": "$.n", "operator": ">=", "expect": 3}},
		{"布尔与描述", quickVerify{Type: "contains", Expect: "ok", Regex: true, Description: " d ", ContinueOnFailure: true, Custom: " c "},
			map[string]any{"type": "CONTAINS", "expect": "ok", "regex": true, "description": "d", "continue_on_failure": true, "custom": "c"}},
		{"状态码显式期望", quickVerify{Type: "code", Expect: 302}, map[string]any{"type": "STATUS_CODE", "expect": 302}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := quickVerifyMap(&tc.in, 200, "s", 1)
			require.NoError(t, err)
			assert.Equal(t, tc.want, out)
		})
	}

	_, err := quickVerifyMap(&quickVerify{Type: "magic"}, 200, "s", 4)
	assert.ErrorContains(t, err, `步骤 s 的第 4 条断言类型 "magic" 不支持`)
	assert.ErrorContains(t, err, "STATUS_CODE")
}

// TestIsRegisteredVerifyType 按注册表判断，大小写敏感
func TestIsRegisteredVerifyType(t *testing.T) {
	assert.True(t, isRegisteredVerifyType("STATUS_CODE"))
	assert.True(t, isRegisteredVerifyType("JSONPATH"))
	assert.False(t, isRegisteredVerifyType("status_code"))
	assert.False(t, isRegisteredVerifyType(""))
}

// TestValidateQuickCSV 路径必填、sharing 取值、rotate_rows 非负
func TestValidateQuickCSV(t *testing.T) {
	cases := []struct {
		name string
		in   quickCSV
		want string
	}{
		{"合法", quickCSV{Path: "a.csv", Sharing: " Worker "}, ""},
		{"sharing 空合法", quickCSV{Path: "a.csv"}, ""},
		{"缺路径", quickCSV{Path: " "}, "csv.path 不能为空"},
		{"sharing 非法", quickCSV{Path: "a.csv", Sharing: "node"}, `csv.sharing 只能是 all 或 worker，收到 "node"`},
		{"rotate_rows 负数", quickCSV{Path: "a.csv", RotateRows: -1}, "csv.rotate_rows 不能为负数: -1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateQuickCSV(&tc.in)
			if tc.want == "" {
				assert.NoError(t, err)
			} else {
				assert.EqualError(t, err, tc.want)
			}
		})
	}
}

// TestQuickCSVMap 只写有值的字段
func TestQuickCSVMap(t *testing.T) {
	assert.Equal(t, map[string]any{"path": "a.csv"}, quickCSVMap(&quickCSV{Path: " a.csv "}))

	recycle := false
	out := quickCSVMap(&quickCSV{Path: "a.csv", Variables: []string{"u", "p"}, Delimiter: ";", Sharing: " ALL ",
		Recycle: &recycle, BindRow: true, IgnoreFirstLine: true, RotateRows: 5})
	assert.Equal(t, map[string]any{
		"path": "a.csv", "variables": []string{"u", "p"}, "delimiter": ";", "sharing": "all",
		"recycle": false, "bind_row": true, "ignore_first_line": true, "rotate_rows": 5,
	}, out)
}

// TestNormalizeMethod 空串取 GET，其余大写
func TestNormalizeMethod(t *testing.T) {
	assert.Equal(t, "GET", normalizeMethod("  "))
	assert.Equal(t, "DELETE", normalizeMethod(" delete "))
}

// TestNormalizeVerifyType 别名归一
func TestNormalizeVerifyType(t *testing.T) {
	cases := map[string]string{
		"":              "",
		"status":        "STATUS_CODE",
		"Status Code":   "STATUS_CODE",
		"statuscode":    "STATUS_CODE",
		"json_path":     "JSONPATH",
		"json-equal":    "JSON_EQUAL",
		"jsonequal":     "JSON_EQUAL",
		"jsonsubset":    "JSON_SUBSET",
		"jsonschema":    "JSON_SCHEMA",
		"jsonvalid":     "JSON_VALID",
		"responsetime":  "RESPONSE_TIME",
		"response size": "RESPONSE_SIZE",
		"notempty":      "NOT_EMPTY",
		"regex":         "REGEX",
	}
	for in, want := range cases {
		assert.Equal(t, want, normalizeVerifyType(in), "in=%q", in)
	}
}

// TestNormalizeExtractorType 默认 jsonpath，expr 归为 expression
func TestNormalizeExtractorType(t *testing.T) {
	cases := map[string]string{
		"":           "jsonpath",
		"JSON":       "jsonpath",
		"json-path":  "jsonpath",
		"expr":       "expression",
		"Regex":      "regex",
		"left-right": "left_right",
	}
	for in, want := range cases {
		assert.Equal(t, want, normalizeExtractorType(in), "in=%q", in)
	}
}

// TestNormalizeOperator 别名归一，未知原样小写
func TestNormalizeOperator(t *testing.T) {
	cases := map[string]string{
		"":            "",
		"=":           "=",
		"EQ":          "=",
		"equals":      "=",
		"ne":          "!=",
		"not_equal":   "!=",
		"gt":          ">",
		"gte":         ">=",
		"lt":          "<",
		"lte":         "<=",
		"NotContains": "not_contains",
		"hasPrefix":   "has_prefix",
		"has_suffix":  "has_suffix",
		"notempty":    "not_empty",
		" Contains ":  "contains",
	}
	for in, want := range cases {
		assert.Equal(t, want, normalizeOperator(in), "in=%q", in)
	}
}

// TestHasHeader 大小写不敏感
func TestHasHeader(t *testing.T) {
	assert.True(t, hasHeader(map[string]string{"content-TYPE": "x"}, "Content-Type"))
	assert.False(t, hasHeader(map[string]string{"Accept": "x"}, "Content-Type"))
	assert.False(t, hasHeader(nil, "Content-Type"))
}

// TestSetIfNotEmpty 空串不写入，空白串写入
func TestSetIfNotEmpty(t *testing.T) {
	m := map[string]any{}
	setIfNotEmpty(m, "a", "")
	setIfNotEmpty(m, "b", " ")
	setIfNotEmpty(m, "c", "v")
	assert.Equal(t, map[string]any{"b": " ", "c": "v"}, m)
}

// TestQuickSuggestedPath 名称清洗与扩展名
func TestQuickSuggestedPath(t *testing.T) {
	cases := []struct {
		name, format, want string
	}{
		{"登录 压测/v2", "", "cases/登录-压测-v2.yaml"},
		{"  ", "json", "cases/case.json"},
		{"!!!", "JSON ", "cases/case.json"},
		{"order_create-1", "yaml", "cases/order_create-1.yaml"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, quickSuggestedPath(tc.name, tc.format), "name=%q", tc.name)
	}
}
