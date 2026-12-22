/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-23 00:00:00
 * @FilePath: \go-stress\internal\config\custom_functions_test.go
 * @Description: 自定义模板函数测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const customFunctionConfigYAML = `
protocol: http
url: http://example.com/healthz
method: GET
variables:
  greeting: '{{makePath 7}}'
functions:
  makePath:
    params: [id]
    template: '/users/{{.id}}'
    description: 拼用户路径
  requestId:
    template: '{{randomUUID}}'
  prefixId:
    template: 'req-{{requestId}}'
  sign:
    params: [secret, data]
    template: '{{hmacSHA256Base64 .secret .data}}'
`

// TestCustomFunctionsInTemplate 自定义函数在模板、变量与函数体里都能直接使用
func TestCustomFunctionsInTemplate(t *testing.T) {
	cfg, err := NewLoader().LoadFromBytes([]byte(customFunctionConfigYAML), "yaml")
	require.NoError(t, err)
	require.NotNil(t, cfg.VarResolver)

	resolved, err := cfg.VarResolver.Resolve("{{makePath 42}}")
	require.NoError(t, err)
	assert.Equal(t, "/users/42", resolved)

	// 函数体可以调用其他自定义函数
	resolved, err = cfg.VarResolver.Resolve("{{prefixId}}")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(resolved, "req-"), "期望 req- 前缀，实际 %q", resolved)
	assert.Greater(t, len(resolved), len("req-"))

	// 函数体可以调用内置函数
	resolved, err = cfg.VarResolver.Resolve(`{{sign "k" "v"}}`)
	require.NoError(t, err)
	assert.Equal(t, HMACSHA256Base64("k", "v"), resolved)

	// 变量值里也能调用自定义函数
	greeting, ok := cfg.VarResolver.StaticVariables()["greeting"]
	require.True(t, ok)
	assert.Equal(t, "/users/7", greeting)

	// 变量名补全与函数助手能拿到自定义函数说明
	docs := cfg.VarResolver.CustomFunctionDocs()
	require.Len(t, docs, 4)
	names := make([]string, 0, len(docs))
	for _, doc := range docs {
		names = append(names, doc.Name)
	}
	assert.Equal(t, []string{"makePath", "prefixId", "requestId", "sign"}, names)
	assert.Equal(t, []string{"secret", "data"}, docs[3].Params)
	assert.Equal(t, "拼用户路径", docs[0].Description)
}

// TestCustomFunctionsValidation 非法定义在加载配置阶段就报错
func TestCustomFunctionsValidation(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name: "非法函数名",
			yaml: `
protocol: http
url: http://example.com
functions:
  "1bad":
    template: 'x'
`,
			wantErr: "不合法",
		},
		{
			name: "与内置函数重名",
			yaml: `
protocol: http
url: http://example.com
functions:
  randomInt:
    template: 'x'
`,
			wantErr: "重名",
		},
		{
			name: "缺少函数体",
			yaml: `
protocol: http
url: http://example.com
functions:
  empty:
    params: [a]
`,
			wantErr: "缺少 template",
		},
		{
			name: "模板语法错误",
			yaml: `
protocol: http
url: http://example.com
functions:
  broken:
    template: '{{randomInt 1'
`,
			wantErr: "解析失败",
		},
		{
			name: "调用了不存在的函数",
			yaml: `
protocol: http
url: http://example.com
functions:
  unknown:
    template: '{{notAFunction 1}}'
`,
			wantErr: "解析失败",
		},
		{
			name: "参数名非法",
			yaml: `
protocol: http
url: http://example.com
functions:
  badParam:
    params: ["1bad"]
    template: '{{.x}}'
`,
			wantErr: "参数名",
		},
		{
			name: "参数名保留字段",
			yaml: `
protocol: http
url: http://example.com
functions:
  reservedParam:
    params: [Env]
    template: '{{.Env}}'
`,
			wantErr: "系统保留字段",
		},
		{
			name: "参数重复",
			yaml: `
protocol: http
url: http://example.com
functions:
  dupParam:
    params: [a, a]
    template: '{{.a}}'
`,
			wantErr: "重复",
		},
		{
			name: "循环调用",
			yaml: `
protocol: http
url: http://example.com
functions:
  a:
    template: '{{b}}'
  b:
    template: '{{a}}'
`,
			wantErr: "循环调用",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewLoader().LoadFromBytes([]byte(tc.yaml), "yaml")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

// TestCustomFunctionArgCount 参数个数不对时给出可读报错
func TestCustomFunctionArgCount(t *testing.T) {
	cfg, err := NewLoader().LoadFromBytes([]byte(customFunctionConfigYAML), "yaml")
	require.NoError(t, err)

	_, err = cfg.VarResolver.Resolve(`{{makePath}}`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "需要 1 个参数")
}

// TestLoaderDoesNotLeakCustomFunctions 同一 Loader 连续加载，自定义函数不能残留
func TestLoaderDoesNotLeakCustomFunctions(t *testing.T) {
	loader := NewLoader()
	_, err := loader.LoadFromBytes([]byte(customFunctionConfigYAML), "yaml")
	require.NoError(t, err)

	cfg, err := loader.LoadFromBytes([]byte(`
protocol: http
url: http://example.com
`), "yaml")
	require.NoError(t, err)

	_, err = cfg.VarResolver.Resolve("{{makePath 1}}")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "makePath")
}
