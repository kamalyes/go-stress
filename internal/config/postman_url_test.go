/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\postman_url_test.go
 * @Description: 测试 postman_url.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// newPostmanTestContext 带集合变量的转换上下文
func newPostmanTestContext(collection map[string]string) *postmanContext {
	return &postmanContext{variables: map[string]any{}, collectionVar: collection}
}

func TestPostmanAPIName(t *testing.T) {
	req := &postmanRequest{Method: "post", URL: postmanURL{Raw: "https://a.test/login"}}
	assert.Equal(t, "自定义", postmanAPIName(postmanEntry{name: "登录", request: req, info: PostmanRequestInfo{Name: "自定义"}}))
	assert.Equal(t, "登录", postmanAPIName(postmanEntry{name: " 登录 ", request: req, info: PostmanRequestInfo{Name: "  "}}))
	assert.Equal(t, "POST https://a.test/login", postmanAPIName(postmanEntry{request: req}))
}

func TestPostmanAPITags(t *testing.T) {
	assert.Nil(t, postmanAPITags(postmanEntry{folder: " "}))
	assert.Equal(t, []string{"用户/登录"}, postmanAPITags(postmanEntry{folder: "用户/登录"}))
}

func TestBuildPostmanRawURL(t *testing.T) {
	cases := []struct {
		name string
		u    postmanURL
		want string
	}{
		{"已有 raw 原样返回", postmanURL{Raw: "{{host}}/x", Host: []string{"ignored"}}, "{{host}}/x"},
		{"完整拼装", postmanURL{
			Protocol: "https", Host: []string{"api", "test"}, Port: "8443", Path: []string{"v1", "users"},
			Query: []postmanKV{{Key: "a", Value: "1"}, {Key: "flag"}, {Key: "off", Value: "x", Disabled: true}, {Key: " ", Value: "y"}},
			Hash:  "top",
		}, "https://api.test:8443/v1/users?a=1&flag#top"},
		{"无协议", postmanURL{Host: []string{"{{host}}"}, Path: []string{"ping"}}, "{{host}}/ping"},
		{"path 自带斜杠", postmanURL{Host: []string{"h"}, Path: []string{"/x"}}, "h/x"},
		{"全空", postmanURL{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, buildPostmanRawURL(tc.u))
		})
	}
}

func TestPostmanURLAbsoluteOrigin(t *testing.T) {
	assert.Equal(t, "", postmanURLAbsoluteOrigin(nil))
	assert.Equal(t, "https://api.test:8443",
		postmanURLAbsoluteOrigin(&postmanRequest{URL: postmanURL{Raw: " https://api.test:8443/a?b=1 "}}))
	assert.Equal(t, "http://h.test",
		postmanURLAbsoluteOrigin(&postmanRequest{URL: postmanURL{Protocol: "http", Host: []string{"h", "test"}, Path: []string{"x"}}}))
	assert.Equal(t, "", postmanURLAbsoluteOrigin(&postmanRequest{URL: postmanURL{Raw: "{{baseUrl}}/x"}}))
	assert.Equal(t, "", postmanURLAbsoluteOrigin(&postmanRequest{URL: postmanURL{Raw: "http:///nohost"}}))
}

func TestPostmanBaseVarKeys(t *testing.T) {
	vars := map[string]string{"host": "h", "baseUrl": "b", "other": "o", "api_url": "a"}
	// 按候选顺序返回
	assert.Equal(t, []string{"baseUrl", "host", "api_url"}, postmanBaseVarKeys(vars))
	assert.Empty(t, postmanBaseVarKeys(map[string]string{"x": "1"}))
}

func TestFirstPostmanBaseVar(t *testing.T) {
	key, value := firstPostmanBaseVar(map[string]string{"baseUrl": "{{env}}", "host": " https://h.test "})
	assert.Equal(t, "host", key)
	assert.Equal(t, "https://h.test", value)

	key, value = firstPostmanBaseVar(map[string]string{"baseUrl": "localhost:8080"})
	assert.Equal(t, "", key)
	assert.Equal(t, "", value)
}

func TestStripPostmanBasePrefix(t *testing.T) {
	keys := []string{"baseUrl", "host"}
	cases := map[string]string{
		"{{baseUrl}}/users":   "/users",
		"{{ baseUrl }}/users": "/users",
		"{{baseUrl}}":         "/",
		"{{host}}users":       "/users",
		"{{host}}?q=1":        "?q=1",
		" {{other}}/x ":       "{{other}}/x",
		"https://a.test/x":    "https://a.test/x",
	}
	for raw, want := range cases {
		assert.Equal(t, want, stripPostmanBasePrefix(raw, keys), raw)
	}
}

func TestConvertPostmanTemplate(t *testing.T) {
	ctx := newPostmanTestContext(map[string]string{"host": "https://{{domain}}", "domain": "a.test"})
	assert.Equal(t, "", convertPostmanTemplate("", ctx))
	assert.Equal(t, "plain", convertPostmanTemplate("plain", ctx))

	got := convertPostmanTemplate("{{host}}/u/{{ uid }}?r={{$randomInt}}&x={{$custom}}&y={{.ready}}&z={{ }}", ctx)
	assert.Equal(t, "{{.host}}/u/{{.uid}}?r={{randomInt 0 1000}}&x={{.custom}}&y={{.ready}}&z={{ }}", got)
	// 集合变量登记默认值并递归转换，未知变量登记为空串
	assert.Equal(t, map[string]any{
		"host":   "https://{{.domain}}",
		"domain": "a.test",
		"uid":    "",
		"ready":  "",
	}, ctx.variables)
}

func TestEnsurePostmanVariable(t *testing.T) {
	ctx := newPostmanTestContext(nil)
	ctx.variables["kept"] = "v"
	ensurePostmanVariable(ctx, " new ")
	ensurePostmanVariable(ctx, "kept")
	ensurePostmanVariable(ctx, "  ")
	assert.Equal(t, map[string]any{"kept": "v", "new": ""}, ctx.variables)
}

func TestSetPostmanVariableDefault(t *testing.T) {
	ctx := newPostmanTestContext(nil)
	ctx.variables["filled"] = "keep"
	ctx.variables["blank"] = " "
	ctx.variables["nilv"] = nil
	setPostmanVariableDefault(ctx, "filled", "x")
	setPostmanVariableDefault(ctx, "blank", "b")
	setPostmanVariableDefault(ctx, "nilv", "n")
	setPostmanVariableDefault(ctx, " fresh ", "f")
	setPostmanVariableDefault(ctx, "", "ignored")
	assert.Equal(t, map[string]any{"filled": "keep", "blank": "b", "nilv": "n", "fresh": "f"}, ctx.variables)
}

func TestSplitPostmanQuery(t *testing.T) {
	assert.Nil(t, splitPostmanQuery(""))
	assert.Nil(t, splitPostmanQuery(" ? "))
	assert.Equal(t, []postmanQueryPair{
		{Key: "a", Value: "1"},
		{Key: "flag", Value: ""},
		{Key: "name", Value: "张 三"},
		{Key: "t", Value: "{{token}}"},
		{Key: "bad", Value: "%zz"},
		{Key: "eq", Value: "x=y"},
	}, splitPostmanQuery("?a=1&flag&&name=%E5%BC%A0+%E4%B8%89&t={{token}}&bad=%zz&eq=x=y"))
}

// TestConvertPostmanTemplateCyclicVars 集合变量自引用或成环时停止展开，不得栈溢出
func TestConvertPostmanTemplateCyclicVars(t *testing.T) {
	t.Run("自引用", func(t *testing.T) {
		ctx := newPostmanTestContext(map[string]string{"a": "{{a}}"})
		assert.Equal(t, "x/{{.a}}", convertPostmanTemplate("x/{{a}}", ctx))
		assert.Equal(t, "{{.a}}", ctx.variables["a"])
	})
	t.Run("两变量成环", func(t *testing.T) {
		ctx := newPostmanTestContext(map[string]string{"a": "{{b}}-1", "b": "{{a}}-2"})
		assert.Equal(t, "{{.a}}", convertPostmanTemplate("{{a}}", ctx))
		assert.Equal(t, "{{.b}}-1", ctx.variables["a"])
		assert.Equal(t, "{{.a}}-2", ctx.variables["b"])
	})
	t.Run("同一变量非环重复引用仍展开", func(t *testing.T) {
		ctx := newPostmanTestContext(map[string]string{"a": "{{c}}{{c}}", "c": "v"})
		assert.Equal(t, "{{.a}}", convertPostmanTemplate("{{a}}", ctx))
		assert.Equal(t, "{{.c}}{{.c}}", ctx.variables["a"])
		assert.Equal(t, "v", ctx.variables["c"])
	})
}

// TestPostmanURLAbsoluteOriginUpperScheme 大写 scheme 同样识别为绝对地址
func TestPostmanURLAbsoluteOriginUpperScheme(t *testing.T) {
	assert.Equal(t, "https://API.test",
		postmanURLAbsoluteOrigin(&postmanRequest{URL: postmanURL{Raw: "HTTPS://API.test/a"}}))
	assert.Equal(t, "http://h.test",
		postmanURLAbsoluteOrigin(&postmanRequest{URL: postmanURL{Raw: "Http://h.test"}}))
	key, value := firstPostmanBaseVar(map[string]string{"baseUrl": "HTTP://h.test"})
	assert.Equal(t, "baseUrl", key)
	assert.Equal(t, "HTTP://h.test", value)
}
