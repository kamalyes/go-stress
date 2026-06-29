/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\postman_types_test.go
 * @Description: 测试 postman_types.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostmanTextUnmarshal(t *testing.T) {
	cases := map[string]postmanText{
		`"hello"`:               "hello",
		`null`:                  "",
		`{"content":"desc"}`:    "desc",
		`12`:                    "12",
		`true`:                  "true",
		`{"type":"text/plain"}`: "map[type:text/plain]",
	}
	for raw, want := range cases {
		var got postmanText
		require.NoError(t, json.Unmarshal([]byte(raw), &got), raw)
		assert.Equal(t, want, got, raw)
	}

	// 预置值也会被 null 清空
	got := postmanText("old")
	require.NoError(t, got.UnmarshalJSON([]byte("null")))
	assert.Equal(t, postmanText(""), got)
	assert.Error(t, got.UnmarshalJSON([]byte("{bad")))
}

func TestPostmanStringListUnmarshal(t *testing.T) {
	var l postmanStringList
	require.NoError(t, json.Unmarshal([]byte(`"one line"`), &l))
	assert.Equal(t, postmanStringList{"one line"}, l)

	require.NoError(t, json.Unmarshal([]byte(`["a", null, 3, true]`), &l))
	assert.Equal(t, postmanStringList{"a", "3", "true"}, l)

	assert.Error(t, json.Unmarshal([]byte(`{"a":1}`), &l))
}

func TestPostmanURLUnmarshal(t *testing.T) {
	var u postmanURL
	require.NoError(t, json.Unmarshal([]byte(`"https://a.test/x?q=1"`), &u))
	assert.Equal(t, postmanURL{Raw: "https://a.test/x?q=1"}, u)

	var obj postmanURL
	require.NoError(t, json.Unmarshal([]byte(`{
		"raw": "{{host}}/users/:id",
		"protocol": "https",
		"host": ["api", "test"],
		"port": "8443",
		"path": "users/:id",
		"query": [{"key": "q", "value": "1", "disabled": true}],
		"variable": [{"key": "id", "value": 7}],
		"hash": "top"
	}`), &obj))
	assert.Equal(t, "{{host}}/users/:id", obj.Raw)
	assert.Equal(t, "https", obj.Protocol)
	assert.Equal(t, []string{"api", "test"}, obj.Host)
	assert.Equal(t, "8443", obj.Port)
	// path 写成单个字符串也能接住
	assert.Equal(t, []string{"users/:id"}, obj.Path)
	require.Len(t, obj.Query, 1)
	assert.Equal(t, postmanKV{Key: "q", Value: "1", Disabled: true}, obj.Query[0])
	require.Len(t, obj.Variable, 1)
	assert.Equal(t, postmanText("7"), obj.Variable[0].Value)
	assert.Equal(t, "top", obj.Hash)

	assert.Error(t, json.Unmarshal([]byte(`[1]`), &obj))
}

func TestPostmanAuthUnmarshal(t *testing.T) {
	var a postmanAuth
	require.NoError(t, json.Unmarshal([]byte(`{
		"type": "apikey",
		"apikey": [
			{"key": "key", "value": "X-Key"},
			{"key": "value", "value": "{{k}}"},
			{"key": "in", "value": "header", "disabled": true},
			{"key": " ", "value": "blank"}
		],
		"legacy": "text"
	}`), &a))
	assert.Equal(t, "apikey", a.Type)
	assert.Equal(t, map[string]string{"key": "X-Key", "value": "{{k}}", "legacy": "text"}, a.Params)

	var empty postmanAuth
	require.NoError(t, empty.UnmarshalJSON([]byte("null")))
	assert.Nil(t, empty.Params)
	assert.Error(t, empty.UnmarshalJSON([]byte(`[1]`)))

	// 字段为 null 时指针保持 nil
	var req postmanRequest
	require.NoError(t, json.Unmarshal([]byte(`{"auth": null}`), &req))
	assert.Nil(t, req.Auth)
}

func TestPostmanCollectionDecode(t *testing.T) {
	var c postmanCollection
	require.NoError(t, json.Unmarshal([]byte(`{
		"info": {"name": "集合", "description": {"content": "说明"}, "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
		"item": [{"name": "目录", "item": [{"name": "登录", "request": {"method": "POST", "url": "{{baseUrl}}/login",
			"body": {"mode": "raw", "raw": "{}"}}}]}],
		"event": [{"listen": "test", "script": {"exec": "pm.response.to.have.status(200)", "type": "text/javascript"}}]
	}`), &c))
	assert.Equal(t, postmanText("集合"), c.Info.Name)
	assert.Equal(t, postmanText("说明"), c.Info.Description)
	require.Len(t, c.Item, 1)
	require.Len(t, c.Item[0].Item, 1)
	req := c.Item[0].Item[0].Request
	require.NotNil(t, req)
	assert.Equal(t, "{{baseUrl}}/login", req.URL.Raw)
	assert.Equal(t, postmanText("{}"), req.Body.Raw)
	require.Len(t, c.Event, 1)
	assert.Equal(t, postmanStringList{"pm.response.to.have.status(200)"}, c.Event[0].Script.Exec)
}

func TestPostmanPatterns(t *testing.T) {
	assert.Equal(t, [][]string{{"{{ host }}", "host"}, {"{{$guid}}", "$guid"}},
		postmanVarPattern.FindAllStringSubmatch("{{ host }}/{{$guid}}", -1))
	assert.Equal(t, "/users/{id}/posts/{pid}",
		postmanColonParam.ReplaceAllString("/users/:id/posts/:pid", "$1{$2}"))
	assert.Equal(t, []string{"{id}", "id"}, postmanBraceParam.FindStringSubmatch("/a/{id}"))
	assert.Equal(t, "{{uuid}}", postmanDynamicVars["$guid"])
	assert.Equal(t, "{{unix}}", postmanDynamicVars["$timestamp"])
}
