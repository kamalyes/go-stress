/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\swagger_sample_test.go
 * @Description: 测试 swagger_sample.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSwaggerParamVarName(t *testing.T) {
	assert.Equal(t, "token", swaggerParamVarName(swaggerParameter{Name: "Authorization", VarName: " token "}))
	assert.Equal(t, "X-Id", swaggerParamVarName(swaggerParameter{Name: "X-Id", VarName: "  "}))
}

func TestSwaggerHeaderValue(t *testing.T) {
	cases := []struct {
		name  string
		param swaggerParameter
		want  string
	}{
		{"示例优先", swaggerParameter{Example: "e", Default: "d", Enum: []any{"x"}}, "e"},
		{"默认值", swaggerParameter{Default: 3, Enum: []any{"x"}}, "3"},
		{"枚举首项", swaggerParameter{Enum: []any{"a", "b"}}, "a"},
		{"schema 示例", swaggerParameter{Schema: map[string]any{"example": "se", "default": "sd"}}, "se"},
		{"schema 默认值", swaggerParameter{Schema: map[string]any{"default": "sd"}}, "sd"},
		{"什么都没有", swaggerParameter{Schema: map[string]any{"type": "string"}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			used := map[string]any{}
			assert.Equal(t, tc.want, swaggerHeaderValue(tc.param, map[string]any{}, used))
			assert.Empty(t, used)
		})
	}

	// 模板变量登记到 used：有值取值，无值记空串，已登记的不覆盖
	values := map[string]any{"token": "abc"}
	used := map[string]any{"sid": "kept"}
	got := swaggerHeaderValue(swaggerParameter{Example: "Bearer {{.token}}; {{ .sid }}; {{.other}}"}, values, used)
	assert.Equal(t, "Bearer {{.token}}; {{ .sid }}; {{.other}}", got)
	assert.Equal(t, map[string]any{"token": "abc", "sid": "kept", "other": ""}, used)
}

func TestSetSwaggerContentType(t *testing.T) {
	setSwaggerContentType(nil, "application/json")

	headers := map[string]string{}
	setSwaggerContentType(headers, "")
	assert.Empty(t, headers)
	setSwaggerContentType(headers, "application/json")
	assert.Equal(t, map[string]string{"Content-Type": "application/json"}, headers)

	own := map[string]string{"content-type": "text/xml"}
	setSwaggerContentType(own, "application/json")
	assert.Equal(t, map[string]string{"content-type": "text/xml"}, own)
}

func TestPickSwaggerMedia(t *testing.T) {
	jsonMedia := swaggerMedia{Example: "j"}
	formMedia := swaggerMedia{Example: "f"}
	cases := []struct {
		name    string
		content map[string]swaggerMedia
		wantKey string
		want    swaggerMedia
	}{
		{"JSON 优先", map[string]swaggerMedia{"application/x-www-form-urlencoded": formMedia, "application/json": jsonMedia}, "application/json", jsonMedia},
		{"表单次之", map[string]swaggerMedia{"text/plain": {}, "application/x-www-form-urlencoded": formMedia}, "application/x-www-form-urlencoded", formMedia},
		{"带参数的媒体类型按前缀", map[string]swaggerMedia{"application/json; charset=utf-8": jsonMedia, "image/png": {}}, "application/json; charset=utf-8", jsonMedia},
		{"其余按字典序", map[string]swaggerMedia{"image/png": {Example: "p"}, "application/octet-stream": {Example: "o"}}, "application/octet-stream", swaggerMedia{Example: "o"}},
		{"空", nil, "", swaggerMedia{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key, media := pickSwaggerMedia(tc.content)
			assert.Equal(t, tc.wantKey, key)
			assert.Equal(t, tc.want, media)
		})
	}
}

func TestSwaggerFormBody(t *testing.T) {
	assert.Equal(t, "", swaggerFormBody(nil))
	assert.Equal(t, "", swaggerFormBody(map[string]any{"type": "object"}))
	got := swaggerFormBody(map[string]any{"properties": map[string]any{
		"name":  map[string]any{"type": "string", "example": "bob"},
		"age":   map[string]any{"type": "integer"},
		"admin": map[string]any{"type": "boolean"},
	}})
	// 按键排序拼接示例值
	assert.Equal(t, "admin=false&age=0&name=bob", got)
}

func TestSwaggerParamValue(t *testing.T) {
	values := map[string]any{"id": 7}
	assert.Equal(t, 7, swaggerParamValue(values, swaggerParameter{Name: "id", Example: 1}))

	got := swaggerParamValue(values, swaggerParameter{Name: "size", Default: 20})
	assert.Equal(t, 20, got)
	assert.Equal(t, 20, values["size"])
}

func TestIsEmptySwaggerValue(t *testing.T) {
	cases := []struct {
		v    any
		want bool
	}{
		{nil, true},
		{"", true},
		{"  ", true},
		{[]any{}, true},
		{map[string]any{}, true},
		{"x", false},
		{0, false},
		{false, false},
		{[]any{1}, false},
		{map[string]any{"a": 1}, false},
		{[]string{}, false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, isEmptySwaggerValue(tc.v), "%#v", tc.v)
	}
}

func TestSetSwaggerVariable(t *testing.T) {
	cases := []struct {
		name  string
		param swaggerParameter
		want  any
	}{
		{"示例", swaggerParameter{Name: "a", Example: "e", Default: "d"}, "e"},
		{"默认值", swaggerParameter{Name: "a", Default: "d", Enum: []any{"x"}}, "d"},
		{"枚举", swaggerParameter{Name: "a", Enum: []any{"x", "y"}}, "x"},
		{"schema 示例", swaggerParameter{Name: "a", Schema: map[string]any{"example": 5, "enum": []any{1}}}, 5},
		{"schema 枚举", swaggerParameter{Name: "a", Schema: map[string]any{"enum": []any{"p", "q"}}}, "p"},
		{"schema 类型零值", swaggerParameter{Name: "a", Schema: map[string]any{"type": "boolean"}}, false},
		{"schema 空枚举取零值", swaggerParameter{Name: "a", Schema: map[string]any{"type": "integer", "enum": []any{}}}, 0},
		{"参数类型零值", swaggerParameter{Name: "a", Type: "array"}, []any{}},
		{"安全参数用变量名", swaggerParameter{Name: "Authorization", VarName: "token", Example: "Bearer x"}, "Bearer x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vars := map[string]any{}
			setSwaggerVariable(vars, tc.param)
			assert.Equal(t, map[string]any{swaggerParamVarName(tc.param): tc.want}, vars)
		})
	}

	vars := map[string]any{"a": "old"}
	setSwaggerVariable(vars, swaggerParameter{Name: "a", Example: "new"})
	assert.Equal(t, "old", vars["a"])
}

func TestSwaggerSampleBody(t *testing.T) {
	assert.Equal(t, "{}", swaggerSampleBody(nil, 0))
	got := swaggerSampleBody(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id":    map[string]any{"type": "integer"},
			"name":  map[string]any{"type": "string", "default": "n"},
			"tags":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"inner": map[string]any{"type": "object", "properties": map[string]any{"deep": map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string"}}}}},
		},
	}, 0)
	// 第三层起不再展开
	assert.JSONEq(t, `{"id":0,"name":"n","tags":[""],"inner":{"deep":{"x":null}}}`, got)
	// 无法序列化时回落为 {}
	assert.Equal(t, "{}", swaggerSampleBody(map[string]any{"example": func() {}}, 0))
}

func TestSwaggerSampleValue(t *testing.T) {
	assert.Nil(t, swaggerSampleValue(nil, 0))
	assert.Equal(t, "ex", swaggerSampleValue(map[string]any{"example": "ex", "default": "d"}, 5))
	assert.Equal(t, "d", swaggerSampleValue(map[string]any{"default": "d"}, 5))
	assert.Nil(t, swaggerSampleValue(map[string]any{"type": "string"}, 3))
	assert.Equal(t, map[string]any{}, swaggerSampleValue(map[string]any{"type": "object"}, 0))
	assert.Equal(t, []any{nil}, swaggerSampleValue(map[string]any{"type": "array"}, 0))
	assert.Equal(t, 0, swaggerSampleValue(map[string]any{"type": []any{"null", "number"}}, 0))
	assert.Equal(t, "", swaggerSampleValue(map[string]any{}, 0))
}

func TestSwaggerSchemaType(t *testing.T) {
	assert.Equal(t, "string", schemaType(map[string]any{"type": "string"}))
	assert.Equal(t, "integer", schemaType(map[string]any{"type": []any{"null", "integer"}}))
	assert.Equal(t, "", schemaType(map[string]any{"type": []any{"null"}}))
	assert.Equal(t, "", schemaType(map[string]any{"type": 1}))
	assert.Equal(t, "", schemaType(nil))
}

func TestSwaggerPrimitive(t *testing.T) {
	cases := map[string]any{
		"integer": 0, "number": 0, "boolean": false,
		"array": []any{}, "object": map[string]any{}, "string": "", "": "",
	}
	for in, want := range cases {
		assert.Equal(t, want, swaggerPrimitive(in), in)
	}
}

func TestSwaggerOperationName(t *testing.T) {
	assert.Equal(t, "getUser", swaggerOperationName("get", "/u", swaggerOperation{OperationID: "getUser", Summary: "s"}))
	assert.Equal(t, "查询用户", swaggerOperationName("get", "/u", swaggerOperation{Summary: "查询用户"}))
	assert.Equal(t, "DELETE /u/{id}", swaggerOperationName("delete", "/u/{id}", swaggerOperation{}))
}

func TestSwaggerOperationHasBody(t *testing.T) {
	assert.False(t, swaggerOperationHasBody(swaggerOperation{Parameters: []swaggerParameter{{In: "query"}}}))
	assert.True(t, swaggerOperationHasBody(swaggerOperation{Parameters: []swaggerParameter{{In: "body"}}}))
	assert.True(t, swaggerOperationHasBody(swaggerOperation{Parameters: []swaggerParameter{{In: "formData"}}}))
	assert.True(t, swaggerOperationHasBody(swaggerOperation{RequestBody: swaggerRequestBody{
		Content: map[string]swaggerMedia{"application/json": {}}}}))
}

// TestPickSwaggerMediaPrefixDeterministic 多个带参数的媒体类型按优先级确定选择
func TestPickSwaggerMediaPrefixDeterministic(t *testing.T) {
	content := map[string]swaggerMedia{
		"text/plain;charset=utf-8":       {Example: "t"},
		"application/json;charset=utf-8": {Example: "j"},
		"application/xml;charset=utf-8":  {Example: "x"},
		"image/png":                      {Example: "p"},
	}
	for i := 0; i < 200; i++ {
		key, media := pickSwaggerMedia(content)
		require.Equal(t, "application/json;charset=utf-8", key, "第 %d 次", i)
		require.Equal(t, "j", media.Example)
	}
	delete(content, "application/json;charset=utf-8")
	for i := 0; i < 200; i++ {
		key, _ := pickSwaggerMedia(content)
		require.Equal(t, "application/xml;charset=utf-8", key, "第 %d 次", i)
	}
}
