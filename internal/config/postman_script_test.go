/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\postman_script_test.go
 * @Description: 测试 postman_script.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// postmanTestEvent 构造一个脚本事件
func postmanTestEvent(listen string, lines ...string) postmanEvent {
	var e postmanEvent
	e.Listen = listen
	e.Script.Exec = lines
	return e
}

func TestExtractPostmanScript(t *testing.T) {
	entry := &postmanEntry{name: "查询", events: []postmanEvent{postmanTestEvent("Test",
		`pm.test("ok", function () {`,
		`  pm.response.to.have.status(200);`,
		`  pm.response.to.have.status(200);`,
		`  pm.expect(jsonData.data.id).to.eql(1);`,
		`  pm.expect(jsonData.data['name']).to.include("bob");`,
		`  pm.expect(pm.response.json().code).to.match(/^\d+$/);`,
		`  pm.expect(jsonData.x).to.eql(someVar);`,
		`  pm.expect(pm.response.text()).to.include('ok');`,
		`  pm.expect(pm.response.text()).to.match(/a\/b/i);`,
		`  pm.expect(pm.response.headers.get("Content-Type")).to.eql("application/json");`,
		`  pm.expect(pm.response.responseTime).to.be.below(500);`,
		`  pm.expect(pm.response.responseTime).to.be.at.least(10);`,
		`  pm.environment.set("token", jsonData.data.token);`,
		`  pm.collectionVariables.set("token", jsonData.other);`,
		`  pm.globals.set("rid", pm.response.headers.get("X-Request-Id"));`,
		`});`,
	)}}
	ctx := &postmanContext{variables: map[string]any{}}
	verify, extractors := extractPostmanScript(entry, ctx)

	assert.Equal(t, []VerifyConfig{
		{Type: VerifyTypeStatusCode, Operator: "=", Expect: 200, Description: "Postman 测试脚本状态码断言"},
		{Type: VerifyTypeJSONPath, JSONPath: "$.data.id", Operator: "=", Expect: float64(1), Description: "Postman 测试脚本 JSONPath 断言"},
		{Type: VerifyTypeJSONPath, JSONPath: `$.data["name"]`, Operator: "contains", Expect: "bob", Description: "Postman 测试脚本 JSONPath 断言"},
		{Type: VerifyTypeJSONPath, JSONPath: "$.code", Operator: "regex", Expect: `^\d+$`, Description: "Postman 测试脚本 JSONPath 断言"},
		{Type: VerifyTypeContains, Expect: "ok", Description: "Postman 测试脚本正文包含断言"},
		{Type: VerifyTypeRegex, Expect: "a/b", Description: "Postman 测试脚本正则断言"},
		{Type: VerifyType("HEADER"), JSONPath: "Content-Type", Operator: "=", Expect: "application/json", Description: "Postman 测试脚本响应头断言"},
		{Type: VerifyType("RESPONSE_TIME"), Operator: "<", Expect: 500, Description: "Postman 测试脚本响应耗时断言"},
		{Type: VerifyType("RESPONSE_TIME"), Operator: ">=", Expect: 10, Description: "Postman 测试脚本响应耗时断言"},
	}, verify)
	// 同名变量只取第一次
	assert.Equal(t, []ExtractorConfig{
		{Name: "token", Source: ExtractorSourceResponse, Type: ExtractorTypeJSONPath, JSONPath: "$.data.token"},
		{Name: "rid", Source: ExtractorSourceResponse, Type: ExtractorTypeHeader, Header: "X-Request-Id"},
	}, extractors)
	assert.Empty(t, ctx.warnings)
}

func TestExtractPostmanScriptWarnings(t *testing.T) {
	t.Run("无事件", func(t *testing.T) {
		v, e := extractPostmanScript(&postmanEntry{name: "x"}, &postmanContext{})
		assert.Nil(t, v)
		assert.Nil(t, e)
	})
	t.Run("空脚本与未识别脚本", func(t *testing.T) {
		ctx := &postmanContext{}
		entry := &postmanEntry{name: "登录", events: []postmanEvent{
			postmanTestEvent("test", "  "),
			postmanTestEvent("test", `pm.expect(pm.response.code).to.be.oneOf([200, 201]);`),
		}}
		v, e := extractPostmanScript(entry, ctx)
		assert.Nil(t, v)
		assert.Nil(t, e)
		require.Len(t, ctx.warnings, 1)
		assert.Contains(t, ctx.warnings[0], "请求 登录 的测试脚本部分内容未自动转换")
	})
	t.Run("前置脚本提示", func(t *testing.T) {
		ctx := &postmanContext{}
		entry := &postmanEntry{request: &postmanRequest{Method: "get", URL: postmanURL{Raw: "/p"}},
			events: []postmanEvent{postmanTestEvent("prerequest", `pm.variables.set("t", Date.now());`)}}
		v, e := extractPostmanScript(entry, ctx)
		assert.Nil(t, v)
		assert.Nil(t, e)
		assert.Equal(t, []string{"请求 GET /p 的 Pre-request 脚本未自动转换，请按需迁移到脚本钩子"}, ctx.warnings)
	})
}

func TestPostmanSelectorToJSONPath(t *testing.T) {
	cases := map[string]string{
		"":             "",
		"  ":           "",
		".data.id":     "$.data.id",
		`.data['a b']`: `$.data["a b"]`,
		`.list["x"].y`: `$.list["x"].y`,
	}
	for in, want := range cases {
		assert.Equal(t, want, postmanSelectorToJSONPath(in), in)
	}
}

func TestPostmanExpectOperator(t *testing.T) {
	cases := map[string]string{
		"eql": "=", "equal": "=", "deep.equal": "=",
		"include": "contains", "contain": "contains",
		"above": ">", "below": "<", "at.least": ">=", "at.most": "<=",
		" match ": "regex", "oneOf": "",
	}
	for in, want := range cases {
		assert.Equal(t, want, postmanExpectOperator(in), in)
	}
}

func TestTrimPostmanRegexLiteral(t *testing.T) {
	cases := map[string]string{
		`/^\d+$/`:   `^\d+$`,
		` /a\/b/gi`: `a/b`,
		`"abc"`:     `abc`,
		`'x\\y'`:    `x\y`,
		`/`:         `/`,
	}
	for in, want := range cases {
		assert.Equal(t, want, trimPostmanRegexLiteral(in), in)
	}
}

func TestUnescapePostmanRegex(t *testing.T) {
	assert.Equal(t, `a/b\c`, unescapePostmanRegex(`a\/b\\c`))
	assert.Equal(t, `\d`, unescapePostmanRegex(`\d`))
}

func TestParsePostmanLiteral(t *testing.T) {
	cases := []struct {
		in   string
		want any
		ok   bool
	}{
		{"", nil, false},
		{`"a"`, "a", true},
		{`'it "q"'`, `it "q"`, true},
		{"12", float64(12), true},
		{"1.5", 1.5, true},
		{"true", true, true},
		{"null", nil, true},
		{`[1,"a"]`, []any{float64(1), "a"}, true},
		{"someVar", nil, false},
	}
	for _, tc := range cases {
		got, ok := parsePostmanLiteral(tc.in)
		assert.Equal(t, tc.ok, ok, tc.in)
		assert.Equal(t, tc.want, got, tc.in)
	}
}

func TestCollectTemplateVariables(t *testing.T) {
	candidates := map[string]any{"a": 1, "b": "x", "c": true}
	used := map[string]any{"b": "kept"}
	collectTemplateVariables("{{.a}}/{{ .b }}/{{.missing}}/{{plain}}", candidates, used)
	assert.Equal(t, map[string]any{"a": 1, "b": "kept"}, used)

	collectTemplateVariables("", candidates, used)
	collectTemplateVariables("no template", candidates, used)
	assert.Len(t, used, 2)
}

// TestExtractPostmanScriptHeaderOperator 响应头 include/contain 转包含，eql/equal 仍为相等
func TestExtractPostmanScriptHeaderOperator(t *testing.T) {
	entry := &postmanEntry{name: "头", events: []postmanEvent{postmanTestEvent("test",
		`pm.expect(pm.response.headers.get("Content-Type")).to.include("json");`,
		`pm.expect(pm.response.headers.get("X-A")).to.contain("v");`,
		`pm.expect(pm.response.headers.get("X-B")).to.equal("1");`,
		`pm.expect(pm.response.headers.get("X-C")).to.be.eql("2");`,
	)}}
	ctx := &postmanContext{variables: map[string]any{}}
	verify, _ := extractPostmanScript(entry, ctx)
	desc := "Postman 测试脚本响应头断言"
	assert.Equal(t, []VerifyConfig{
		{Type: VerifyType("HEADER"), JSONPath: "Content-Type", Operator: "contains", Expect: "json", Description: desc},
		{Type: VerifyType("HEADER"), JSONPath: "X-A", Operator: "contains", Expect: "v", Description: desc},
		{Type: VerifyType("HEADER"), JSONPath: "X-B", Operator: "=", Expect: "1", Description: desc},
		{Type: VerifyType("HEADER"), JSONPath: "X-C", Operator: "=", Expect: "2", Description: desc},
	}, verify)
	assert.Empty(t, ctx.warnings)
}

// TestExtractPostmanScriptJSONDataAssign 纯取数赋值行不再触发未转换提示
func TestExtractPostmanScriptJSONDataAssign(t *testing.T) {
	for _, decl := range []string{"var", "let", "const"} {
		t.Run(decl, func(t *testing.T) {
			entry := &postmanEntry{name: "取数", events: []postmanEvent{postmanTestEvent("test",
				decl+` jsonData = pm.response.json();`,
				`pm.expect(jsonData.code).to.eql(0);`,
			)}}
			ctx := &postmanContext{variables: map[string]any{}}
			verify, _ := extractPostmanScript(entry, ctx)
			require.Len(t, verify, 1)
			assert.Empty(t, ctx.warnings)
		})
	}
	t.Run("其余未识别写法仍提示", func(t *testing.T) {
		entry := &postmanEntry{name: "取数", events: []postmanEvent{postmanTestEvent("test",
			`var jsonData = pm.response.json();`,
			`pm.expect(jsonData.list).to.have.lengthOf(3);`,
		)}}
		ctx := &postmanContext{variables: map[string]any{}}
		extractPostmanScript(entry, ctx)
		require.Len(t, ctx.warnings, 1)
	})
}
