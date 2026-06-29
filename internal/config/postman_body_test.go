/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\postman_body_test.go
 * @Description: 测试 postman_body.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyPostmanAuth(t *testing.T) {
	basicOK := "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:secret"))
	cases := []struct {
		name     string
		auth     *postmanAuth
		coll     map[string]string
		headers  map[string]string
		query    []string
		vars     map[string]any
		warnings int
	}{
		{"nil", nil, nil, map[string]string{}, nil, map[string]any{}, 0},
		{"noauth", &postmanAuth{Type: "noauth"}, nil, map[string]string{}, nil, map[string]any{}, 0},
		{"bearer 变量", &postmanAuth{Type: "Bearer", Params: map[string]string{"token": "{{token}}"}}, nil,
			map[string]string{"Authorization": "Bearer {{.token}}"}, nil, map[string]any{"token": ""}, 0},
		{"bearer 空 token", &postmanAuth{Type: "bearer", Params: map[string]string{"token": " "}}, nil,
			map[string]string{}, nil, map[string]any{}, 0},
		{"basic 静态", &postmanAuth{Type: "basic", Params: map[string]string{"username": "admin", "password": "secret"}}, nil,
			map[string]string{"Authorization": basicOK}, nil, map[string]any{}, 0},
		{"basic 集合变量有默认值", &postmanAuth{Type: "basic", Params: map[string]string{"user": "{{u}}", "pass": "secret"}},
			map[string]string{"u": "admin"}, map[string]string{"Authorization": basicOK}, nil, map[string]any{}, 0},
		{"basic 变量无默认值", &postmanAuth{Type: "basic", Params: map[string]string{"username": "{{u}}", "password": "p"}}, nil,
			map[string]string{"Authorization": "Basic {{.basic_auth}}"}, nil, map[string]any{"basic_auth": ""}, 1},
		{"apikey 请求头", &postmanAuth{Type: "apikey", Params: map[string]string{"key": "X-Key", "value": "{{k}}"}}, nil,
			map[string]string{"X-Key": "{{.k}}"}, nil, map[string]any{"k": ""}, 0},
		{"apikey 查询参数", &postmanAuth{Type: "apikey", Params: map[string]string{"name": "api_key", "value": "abc", "in": " Query "}}, nil,
			map[string]string{}, []string{"api_key=abc"}, map[string]any{}, 0},
		{"apikey 缺值", &postmanAuth{Type: "apikey", Params: map[string]string{"key": "X-Key"}}, nil,
			map[string]string{}, nil, map[string]any{}, 0},
		{"oauth2", &postmanAuth{Type: "oauth2", Params: map[string]string{"accessToken": "tk"}}, nil,
			map[string]string{"Authorization": "Bearer tk"}, nil, map[string]any{}, 0},
		{"不支持的类型", &postmanAuth{Type: "digest"}, nil, map[string]string{}, nil, map[string]any{}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &postmanContext{variables: map[string]any{}, collectionVar: tc.coll}
			headers := map[string]string{}
			var query []string
			applyPostmanAuth(tc.auth, ctx, headers, &query)
			assert.Equal(t, tc.headers, headers)
			assert.Equal(t, tc.query, query)
			assert.Equal(t, tc.vars, ctx.variables)
			assert.Len(t, ctx.warnings, tc.warnings)
		})
	}
}

func TestResolvePostmanDefault(t *testing.T) {
	vars := map[string]string{"u": "admin", "empty": ""}
	assert.Equal(t, "", resolvePostmanDefault("", vars))
	assert.Equal(t, "plain", resolvePostmanDefault("plain", vars))
	assert.Equal(t, "admin::{{missing}}", resolvePostmanDefault("{{ u }}:{{empty}}:{{missing}}", vars))
}

func TestBuildPostmanBody(t *testing.T) {
	cases := []struct {
		name     string
		body     *postmanBody
		want     string
		mode     string
		ctype    string
		warnings int
	}{
		{"nil", nil, "", "", "", 0},
		{"空模式", &postmanBody{}, "", "none", "", 0},
		{"none", &postmanBody{Mode: "none", Raw: "x"}, "", "none", "", 0},
		{"raw JSON 推断", &postmanBody{Mode: "raw", Raw: `{"id":"{{id}}"}`}, `{"id":"{{.id}}"}`, "raw", "application/json", 0},
		{"raw 按 options 语言", &postmanBody{Mode: "RAW", Raw: "<a/>", Options: map[string]any{"raw": map[string]any{"language": "text"}}},
			"<a/>", "raw", "text/plain", 0},
		{"raw 空白", &postmanBody{Mode: "raw", Raw: "  "}, "", "none", "", 0},
		{"urlencoded", &postmanBody{Mode: "urlencoded", URLEncoded: []postmanKV{
			{Key: "a", Value: "1"}, {Key: "b", Value: "{{v}}"}, {Key: "off", Value: "x", Disabled: true}, {Key: " ", Value: "y"},
		}}, "a=1&b={{.v}}", "urlencoded", "application/x-www-form-urlencoded", 0},
		{"urlencoded 全部跳过", &postmanBody{Mode: "urlencoded", URLEncoded: []postmanKV{{Key: "a", Disabled: true}}}, "", "none", "", 0},
		{"formdata 跳过文件", &postmanBody{Mode: "formdata", FormData: []postmanKV{
			{Key: "f", Type: "file"}, {Key: "n", Value: "{{name}}"},
		}}, "n={{.name}}", "formdata", "application/x-www-form-urlencoded", 2},
		{"formdata 只有文件", &postmanBody{Mode: "formdata", FormData: []postmanKV{{Key: "f", Type: "FILE"}}}, "", "none", "", 1},
		{"graphql", &postmanBody{Mode: "graphql", GraphQL: map[string]any{"query": "{ user(id: \"{{id}}\") }"}},
			`{"query":"{ user(id: \"{{.id}}\") }"}`, "graphql", "application/json", 0},
		{"graphql 空", &postmanBody{Mode: "graphql"}, "", "none", "", 0},
		{"file", &postmanBody{Mode: "file"}, "", "file", "", 1},
		{"未知模式按 raw 原文", &postmanBody{Mode: "binaryish", Raw: "data"}, "data", "binaryish", "", 0},
		{"未知模式空原文", &postmanBody{Mode: "binaryish"}, "", "none", "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &postmanContext{variables: map[string]any{}}
			headers := map[string]string{}
			body, mode, warnings := buildPostmanBody(tc.body, headers, ctx)
			assert.Equal(t, tc.want, body)
			assert.Equal(t, tc.mode, mode)
			assert.Equal(t, tc.ctype, headers["Content-Type"])
			assert.Len(t, warnings, tc.warnings)
		})
	}
}

func TestBuildPostmanBodyKeepsContentType(t *testing.T) {
	ctx := &postmanContext{variables: map[string]any{}}
	headers := map[string]string{"content-type": "application/vnd.api+json"}
	body, mode, _ := buildPostmanBody(&postmanBody{Mode: "raw", Raw: `{"a":1}`}, headers, ctx)
	assert.Equal(t, `{"a":1}`, body)
	assert.Equal(t, "raw", mode)
	assert.Equal(t, map[string]string{"content-type": "application/vnd.api+json"}, headers)
}

func TestBodyRawContentType(t *testing.T) {
	lang := func(l any) *postmanBody {
		return &postmanBody{Options: map[string]any{"raw": map[string]any{"language": l}}}
	}
	cases := []struct {
		name string
		body *postmanBody
		raw  string
		want string
	}{
		{"json", lang("JSON"), "x", "application/json"},
		{"xml", lang("xml"), "x", "application/xml"},
		{"text", lang("text"), "{}", "text/plain"},
		{"html", lang("html"), "x", "text/html"},
		{"javascript", lang("javascript"), "x", "application/javascript"},
		{"未知语言按内容推断", lang("graphql"), " [1]", "application/json"},
		{"语言不是字符串", lang(1), "<x/>", "application/xml"},
		{"无 options 纯文本", &postmanBody{}, "hello", "text/plain"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, bodyRawContentType(tc.body, tc.raw))
		})
	}
}

func TestSetPostmanContentType(t *testing.T) {
	headers := map[string]string{}
	setPostmanContentType(headers, "")
	assert.Empty(t, headers)
	setPostmanContentType(headers, "text/plain")
	assert.Equal(t, map[string]string{"Content-Type": "text/plain"}, headers)
	setPostmanContentType(headers, "application/json")
	assert.Equal(t, "text/plain", headers["Content-Type"])

	lower := map[string]string{"CONTENT-TYPE": "x"}
	setPostmanContentType(lower, "y")
	assert.Equal(t, map[string]string{"CONTENT-TYPE": "x"}, lower)
}

func TestConvertPostmanAny(t *testing.T) {
	ctx := &postmanContext{variables: map[string]any{}}
	got := convertPostmanAny(map[string]any{
		"q":    "{{a}}",
		"list": []any{"{{b}}", 1.5, map[string]any{"n": "{{$guid}}"}},
		"num":  2,
		"nil":  nil,
	}, ctx)
	require.IsType(t, map[string]any{}, got)
	assert.Equal(t, map[string]any{
		"q":    "{{.a}}",
		"list": []any{"{{.b}}", 1.5, map[string]any{"n": "{{uuid}}"}},
		"num":  2,
		"nil":  nil,
	}, got)
	assert.Equal(t, map[string]any{"a": "", "b": ""}, ctx.variables)
}
