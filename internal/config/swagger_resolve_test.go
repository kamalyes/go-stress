/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\swagger_resolve_test.go
 * @Description: 测试 swagger_resolve.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// mustSwaggerTestDoc 解析 YAML 文档
func mustSwaggerTestDoc(t *testing.T, src string) *swaggerDocument {
	t.Helper()
	var doc swaggerDocument
	require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
	return &doc
}

const swaggerResolveTestDoc = `
openapi: 3.0.0
components:
  schemas:
    User:
      type: object
      properties:
        id: {type: integer}
        team: {$ref: '#/components/schemas/Team'}
    Team:
      type: object
      properties:
        name: {type: string, example: core}
    Node:
      type: object
      properties:
        child: {$ref: '#/components/schemas/Node'}
  parameters:
    PageSize:
      name: size
      in: query
      schema: {type: integer, default: 20, enum: [10, 20], example: 10}
  requestBodies:
    UserBody:
      content:
        application/json:
          schema: {$ref: '#/components/schemas/User'}
  securitySchemes:
    key: {type: apiKey, in: header, name: X-API-Key}
    bearer: {type: http, scheme: bearer}
parameters:
  Legacy: {name: legacy, in: header, type: string}
security:
  - bearer: []
`

func TestDecodeSwaggerOperation(t *testing.T) {
	var node yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`
operationId: getUser
summary: 查询
tags: [user]
parameters:
  - {name: id, in: path, required: true, type: string}
`), &node))
	op, err := decodeSwaggerOperation(*node.Content[0])
	require.NoError(t, err)
	assert.Equal(t, "getUser", op.OperationID)
	assert.Equal(t, []string{"user"}, op.Tags)
	require.Len(t, op.Parameters, 1)
	assert.Equal(t, swaggerParameter{Name: "id", In: "path", Required: true, Type: "string"}, op.Parameters[0])

	var bad yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`[1, 2]`), &bad))
	_, err = decodeSwaggerOperation(*bad.Content[0])
	assert.Error(t, err)
}

func TestResolveSwaggerOperation(t *testing.T) {
	doc := mustSwaggerTestDoc(t, swaggerResolveTestDoc)
	op := swaggerOperation{
		Parameters: []swaggerParameter{
			{Name: "id", In: "path", Type: "string"},
			{Ref: "#/components/parameters/PageSize"},
			{Name: "id", In: "path", Type: "integer"},
			{Name: " "},
		},
		RequestBody: swaggerRequestBody{Ref: "#/components/requestBodies/UserBody"},
	}
	pathParams := []swaggerParameter{{Name: "id", In: "path", Type: "number"}, {Name: "trace", In: "header", Type: "string"}}
	got := resolveSwaggerOperation(doc, op, pathParams)

	// 操作级优先、同名去重，路径级补充，最后追加文档级安全参数
	names := make([]string, 0, len(got.Parameters))
	for _, p := range got.Parameters {
		names = append(names, p.In+"|"+p.Name)
	}
	assert.Equal(t, []string{"path|id", "query|size", "header|trace", "header|Authorization"}, names)
	assert.Equal(t, "string", got.Parameters[0].Type)
	assert.Equal(t, "Bearer {{.token}}", got.Parameters[3].Example)
	require.Contains(t, got.RequestBody.Content, "application/json")
	assert.Equal(t, "object", got.RequestBody.Content["application/json"].Schema["type"])

	// 操作自带 security 时覆盖文档级
	op2 := swaggerOperation{Security: []map[string][]string{{"key": nil}}}
	got2 := resolveSwaggerOperation(doc, op2, nil)
	require.Len(t, got2.Parameters, 1)
	assert.Equal(t, swaggerParameter{Name: "X-API-Key", In: "header", VarName: "x_api_key", Example: "{{.x_api_key}}"}, got2.Parameters[0])
}

func TestSwaggerRefName(t *testing.T) {
	assert.Equal(t, "User", swaggerRefName("#/components/schemas/User"))
	assert.Equal(t, "Pet", swaggerRefName(" #/definitions/Pet "))
	assert.Equal(t, "Plain", swaggerRefName("Plain"))
	assert.Equal(t, "", swaggerRefName("#/a/"))
}

func TestResolveSwaggerParameter(t *testing.T) {
	doc := mustSwaggerTestDoc(t, swaggerResolveTestDoc)

	t.Run("components 引用并提取 schema 信息", func(t *testing.T) {
		got := resolveSwaggerParameter(doc, swaggerParameter{Ref: "#/components/parameters/PageSize", Required: true})
		assert.Equal(t, "", got.Ref)
		assert.Equal(t, "size", got.Name)
		assert.Equal(t, "query", got.In)
		assert.True(t, got.Required)
		assert.Equal(t, "integer", got.Type)
		assert.Equal(t, 10, got.Example)
		assert.Equal(t, 20, got.Default)
		assert.Equal(t, []any{10, 20}, got.Enum)
	})
	t.Run("Swagger 2 顶层 parameters 引用", func(t *testing.T) {
		got := resolveSwaggerParameter(doc, swaggerParameter{Ref: "#/parameters/Legacy"})
		assert.Equal(t, swaggerParameter{Name: "legacy", In: "header", Type: "string"}, got)
	})
	t.Run("引用不存在只保留覆盖字段", func(t *testing.T) {
		got := resolveSwaggerParameter(doc, swaggerParameter{Ref: "#/components/parameters/Nope", Name: "x", In: "query"})
		assert.Equal(t, swaggerParameter{Name: "x", In: "query"}, got)
	})
	t.Run("已有字段不被 schema 覆盖", func(t *testing.T) {
		got := resolveSwaggerParameter(doc, swaggerParameter{Name: "u", In: "query", Example: "e",
			Schema: map[string]any{"$ref": "#/components/schemas/Team", "example": "s"}})
		assert.Equal(t, "object", got.Type)
		assert.Equal(t, "e", got.Example)
		assert.Contains(t, got.Schema, "properties")
		assert.NotContains(t, got.Schema, "$ref")
	})
	t.Run("显式类型不再读 schema", func(t *testing.T) {
		got := resolveSwaggerParameter(doc, swaggerParameter{Name: "n", Type: "string", Schema: map[string]any{"type": "integer", "example": 1}})
		assert.Equal(t, "string", got.Type)
		assert.Nil(t, got.Example)
	})
}

func TestMergeSwaggerParameter(t *testing.T) {
	base := swaggerParameter{Name: "a", In: "query", Type: "string", Default: "d", Example: "e", Enum: []any{"x"},
		Schema: map[string]any{"type": "string"}, VarName: "v"}
	assert.Equal(t, base, mergeSwaggerParameter(base, swaggerParameter{Name: " ", In: " ", Type: " ", VarName: " "}))

	got := mergeSwaggerParameter(base, swaggerParameter{Name: "b", In: "header", Required: true, Type: "integer",
		Default: 1, Example: 2, Enum: []any{3}, Schema: map[string]any{"type": "integer"}, VarName: "w"})
	assert.Equal(t, swaggerParameter{Name: "b", In: "header", Required: true, Type: "integer", Default: 1, Example: 2,
		Enum: []any{3}, Schema: map[string]any{"type": "integer"}, VarName: "w"}, got)
}

func TestResolveSwaggerRequestBody(t *testing.T) {
	doc := mustSwaggerTestDoc(t, swaggerResolveTestDoc)

	got := resolveSwaggerRequestBody(doc, swaggerRequestBody{Ref: "#/components/requestBodies/UserBody"})
	assert.Empty(t, got.Ref)
	schema := got.Content["application/json"].Schema
	team := schema["properties"].(map[string]any)["team"].(map[string]any)
	assert.Equal(t, "core", team["properties"].(map[string]any)["name"].(map[string]any)["example"])

	// 自带 content 时不被引用替换
	own := swaggerRequestBody{Ref: "#/components/requestBodies/UserBody",
		Content: map[string]swaggerMedia{"text/plain": {Example: "hi"}}}
	got = resolveSwaggerRequestBody(doc, own)
	assert.Equal(t, swaggerRequestBody{Content: map[string]swaggerMedia{"text/plain": {Example: "hi"}}}, got)

	assert.Equal(t, swaggerRequestBody{}, resolveSwaggerRequestBody(doc, swaggerRequestBody{Ref: "#/components/requestBodies/Nope"}))
}

func TestResolveSwaggerSchema(t *testing.T) {
	doc := mustSwaggerTestDoc(t, swaggerResolveTestDoc)
	resolve := func(s map[string]any) map[string]any {
		return resolveSwaggerSchema(doc, s, 0, map[string]bool{})
	}

	assert.Nil(t, resolveSwaggerSchema(doc, nil, 0, map[string]bool{}))
	deep := map[string]any{"$ref": "#/components/schemas/User"}
	assert.Equal(t, deep, resolveSwaggerSchema(doc, deep, 9, map[string]bool{}), "超过深度原样返回")

	t.Run("引用合并同级字段", func(t *testing.T) {
		got := resolve(map[string]any{"$ref": "#/components/schemas/Team", "description": "团队"})
		assert.Equal(t, map[string]any{
			"type":        "object",
			"description": "团队",
			"properties":  map[string]any{"name": map[string]any{"type": "string", "example": "core"}},
		}, got)
	})
	t.Run("找不到引用退化为对象", func(t *testing.T) {
		assert.Equal(t, map[string]any{"type": "object"}, resolve(map[string]any{"$ref": "#/definitions/Pet"}))
	})
	t.Run("循环引用截断", func(t *testing.T) {
		got := resolve(map[string]any{"$ref": "#/components/schemas/Node"})
		child := got["properties"].(map[string]any)["child"]
		assert.Equal(t, map[string]any{"type": "object"}, child)
	})
	t.Run("数组 items 与非 map 属性", func(t *testing.T) {
		got := resolve(map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Team"}})
		assert.Equal(t, "object", got["items"].(map[string]any)["type"])
		raw := resolve(map[string]any{"properties": "bad", "items": "bad", "allOf": "bad"})
		assert.Equal(t, map[string]any{"properties": "bad", "items": "bad", "allOf": "bad"}, raw)
		props := resolve(map[string]any{"properties": map[string]any{"x": true}})
		assert.Equal(t, map[string]any{"properties": map[string]any{"x": true}}, props)
	})
	t.Run("allOf 合并", func(t *testing.T) {
		got := resolve(map[string]any{"allOf": []any{
			map[string]any{"$ref": "#/components/schemas/Team"},
			map[string]any{"properties": map[string]any{"size": map[string]any{"type": "integer"}}, "required": []any{"size"}},
			"skip",
		}})
		assert.Equal(t, "object", got["type"])
		assert.Equal(t, []any{"size"}, got["required"])
		props := got["properties"].(map[string]any)
		assert.Contains(t, props, "name")
		assert.Contains(t, props, "size")
	})
	t.Run("oneOf 取第一个", func(t *testing.T) {
		got := resolve(map[string]any{"oneOf": []any{map[string]any{"$ref": "#/components/schemas/Team"}, map[string]any{"type": "string"}}})
		assert.Equal(t, "object", got["type"])
		assert.Contains(t, got, "properties")
		empty := resolve(map[string]any{"anyOf": []any{}})
		assert.Equal(t, map[string]any{"anyOf": []any{}}, empty)
	})
}

func TestMergeSwaggerSchema(t *testing.T) {
	target := map[string]any{"type": "object", "properties": map[string]any{"a": 1}}
	mergeSwaggerSchema(target, nil)
	assert.Equal(t, map[string]any{"type": "object", "properties": map[string]any{"a": 1}}, target)

	mergeSwaggerSchema(target, map[string]any{
		"type":        []any{"null", "object"},
		"properties":  map[string]any{"b": 2},
		"required":    []any{"b"},
		"example":     "ex",
		"description": "忽略",
	})
	assert.Equal(t, map[string]any{
		"type":       "object",
		"properties": map[string]any{"a": 1, "b": 2},
		"required":   []any{"b"},
		"example":    "ex",
	}, target)

	// 目标没有 properties 时新建
	bare := map[string]any{}
	mergeSwaggerSchema(bare, map[string]any{"properties": map[string]any{"c": 3}})
	assert.Equal(t, map[string]any{"properties": map[string]any{"c": 3}}, bare)
}

func TestSwaggerSecurityParams(t *testing.T) {
	doc := mustSwaggerTestDoc(t, `
components:
  securitySchemes:
    q: {type: apiKey, in: query, name: api-key}
    h: {type: apiKey, in: header, name: X-Token}
    c: {type: apiKey, in: cookie, name: SID}
    basic: {type: http, scheme: Basic}
    bearer: {type: http, scheme: bearer}
    oauth: {type: oauth2}
    oidc: {type: openIdConnect}
    odd: {type: mutualTLS}
securityDefinitions:
  legacy: {type: apiKey, in: header, name: X-Legacy}
`)
	cases := []struct {
		name string
		sec  []map[string][]string
		want []swaggerParameter
	}{
		{"空", nil, nil},
		{"query", []map[string][]string{{"q": nil}}, []swaggerParameter{{Name: "api-key", In: "query", VarName: "api_key", Type: "string"}}},
		{"cookie", []map[string][]string{{"c": nil}}, []swaggerParameter{{Name: "Cookie", In: "header", VarName: "sid", Example: "SID={{.sid}}"}}},
		{"basic", []map[string][]string{{"basic": nil}}, []swaggerParameter{{Name: "Authorization", In: "header", VarName: "basic_auth", Example: "Basic {{.basic_auth}}"}}},
		{"oidc", []map[string][]string{{"oidc": nil}}, []swaggerParameter{{Name: "Authorization", In: "header", VarName: "token", Example: "Bearer {{.token}}"}}},
		{"Swagger 2 定义", []map[string][]string{{"legacy": nil}}, []swaggerParameter{{Name: "X-Legacy", In: "header", VarName: "x_legacy", Example: "{{.x_legacy}}"}}},
		{"同一要求内按名称排序", []map[string][]string{{"oauth": nil, "h": nil}}, []swaggerParameter{
			{Name: "X-Token", In: "header", VarName: "x_token", Example: "{{.x_token}}"},
			{Name: "Authorization", In: "header", VarName: "token", Example: "Bearer {{.token}}"},
		}},
		{"首个有产出的要求生效", []map[string][]string{{"missing": nil, "odd": nil}, {"bearer": nil}, {"q": nil}}, []swaggerParameter{
			{Name: "Authorization", In: "header", VarName: "token", Example: "Bearer {{.token}}"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := swaggerSecurityParams(doc, tc.sec)
			if tc.want == nil {
				assert.Empty(t, got)
				return
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestSanitizeSwaggerVarName(t *testing.T) {
	cases := map[string]string{
		"":          "api_key",
		"  ":        "api_key",
		"---":       "api_key",
		"X-API-Key": "x_api_key",
		" token ":   "token",
		"_a.b_":     "a_b",
		"Ключ1":     "1",
	}
	for in, want := range cases {
		assert.Equal(t, want, sanitizeSwaggerVarName(in), in)
	}
}

func TestSwaggerBaseURLResolve(t *testing.T) {
	cases := []struct {
		name   string
		doc    string
		over   string
		source string
		want   string
	}{
		{"显式覆盖", `host: ignored`, " https://o.test/ ", "", "https://o.test"},
		{"servers 模板变量", `servers: [{url: "https://{env}.test:{port}/v1/", variables: {env: {default: api}, port: {default: 8443}}}]`,
			"", "", "https://api.test:8443/v1"},
		{"servers 未定义变量去掉花括号", `servers: [{url: "https://{region}.test"}]`, "", "", "https://region.test"},
		{"servers 跳过空地址", `servers: [{url: ""}, {url: "http://b.test/"}]`, "", "", "http://b.test"},
		{"相对 server 拼文档源", `servers: [{url: "api/v2"}]`, "", "https://docs.test/swagger.json", "https://docs.test/api/v2"},
		{"相对 server 无文档源", `servers: [{url: "/api/"}]`, "", "", "/api"},
		{"Swagger 2 默认 https", "host: h.test\nbasePath: /v1/", "", "", "https://h.test/v1"},
		{"Swagger 2 指定 scheme", "host: h.test\nschemes: [http]", "", "", "http://h.test"},
		{"文档源兜底", "basePath: /base/", "", "http://docs.test:8080/x", "http://docs.test:8080/base"},
		{"全无留空", `info: {title: x}`, "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := swaggerBaseURL(mustSwaggerTestDoc(t, tc.doc), tc.over, tc.source)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestSwaggerSourceOrigin(t *testing.T) {
	assert.Equal(t, "https://a.test:8443", sourceOrigin(" https://a.test:8443/docs?x=1 "))
	assert.Equal(t, "", sourceOrigin("ftp://a.test"))
	assert.Equal(t, "", sourceOrigin("{\"openapi\":\"3.0.0\"}"))
	assert.Equal(t, "", sourceOrigin("http:///path"))
}

func TestSwaggerEnsureLeadingSlash(t *testing.T) {
	assert.Equal(t, "", ensureLeadingSlash(""))
	assert.Equal(t, "/a", ensureLeadingSlash("a"))
	assert.Equal(t, "/a", ensureLeadingSlash("/a"))
}

func TestLoadSwaggerSource(t *testing.T) {
	_, err := LoadSwaggerSource("  ", 0)
	assert.Error(t, err)

	data, err := LoadSwaggerSource(` {"openapi":"3.0.0"} `, 0)
	require.NoError(t, err)
	assert.Equal(t, `{"openapi":"3.0.0"}`, string(data))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			_, _ = w.Write([]byte("openapi: 3.0.0"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	data, err = LoadSwaggerSource(srv.URL+"/ok", time.Second)
	require.NoError(t, err)
	assert.Equal(t, "openapi: 3.0.0", string(data))

	_, err = LoadSwaggerSource(srv.URL+"/missing", 0)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "HTTP 404")
}

// TestResolveSwaggerSchemaCompositionKeepsSiblings 组合关键字与同级字段合并结果确定，同级字段优先
func TestResolveSwaggerSchemaCompositionKeepsSiblings(t *testing.T) {
	doc := mustSwaggerTestDoc(t, swaggerResolveTestDoc)
	schema := map[string]any{
		"description": "带组合的对象",
		"example":     map[string]any{"name": "x"},
		"properties":  map[string]any{"name": map[string]any{"type": "string", "example": "sibling"}},
		"allOf": []any{
			map[string]any{"$ref": "#/components/schemas/Team"},
			map[string]any{"properties": map[string]any{"size": map[string]any{"type": "integer"}}},
		},
		"oneOf": []any{map[string]any{"properties": map[string]any{"kind": map[string]any{"type": "string"}}}},
	}
	want := map[string]any{
		"type":        "object",
		"description": "带组合的对象",
		"example":     map[string]any{"name": "x"},
		"properties": map[string]any{
			"name": map[string]any{"type": "string", "example": "sibling"},
			"size": map[string]any{"type": "integer"},
			"kind": map[string]any{"type": "string"},
		},
	}
	for i := 0; i < 200; i++ {
		require.Equal(t, want, resolveSwaggerSchema(doc, schema, 0, map[string]bool{}), "第 %d 次", i)
	}

	oneOf := map[string]any{"description": "d", "oneOf": []any{map[string]any{"type": "string", "description": "branch", "format": "email"}}}
	for i := 0; i < 200; i++ {
		require.Equal(t, map[string]any{"type": "string", "description": "d", "format": "email"},
			resolveSwaggerSchema(doc, oneOf, 0, map[string]bool{}), "第 %d 次", i)
	}
}
