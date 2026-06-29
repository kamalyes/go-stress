/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\pkg\scripting\function\function_test.go
 * @Description: 脚本自定义函数测试（js / lua / python / go）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package function

import (
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestScriptCustomFunctions 各语言自定义函数都能在模板里直接调用
func TestScriptCustomFunctions(t *testing.T) {
	yamlConfig := `
protocol: http
url: http://example.com
variables:
  prefix: p
functions:
  jsJoin:
    lang: js
    params: [a, b]
    code: "return vars.prefix + vars.a + ':' + vars.b"
  jsAssign:
    lang: js
    code: "vars.__result = 'assigned-' + vars.prefix"
  luaJoin:
    lang: lua
    params: [a, b]
    code: "return vars.prefix .. vars.a .. ':' .. vars.b"
  pyJoin:
    lang: python
    params: [a, b]
    # 每次调用都要冷启动解释器，Windows CI 上会超过默认的 1s
    timeout: 15s
    code: |
      vars["__result"] = vars["prefix"] + vars["a"] + ":" + vars["b"]
  goJoin:
    lang: go
    params: [a, b]
    code: |
      package script
      import rt "github.com/kamalyes/go-stress/pkg/scripting"
      func Request(c *rt.GoContext) error {
          c.Set("__result", c.Get("prefix")+c.Get("a")+":"+c.Get("b"))
          return nil
      }
`
	cfg, err := config.NewLoader().LoadFromBytes([]byte(yamlConfig), "yaml")
	require.NoError(t, err)

	cases := []struct {
		name string
		expr string
		want string
	}{
		{name: "js return", expr: `{{jsJoin "x" "y"}}`, want: "px:y"},
		{name: "js vars.__result", expr: "{{jsAssign}}", want: "assigned-p"},
		{name: "lua return", expr: `{{luaJoin "x" "y"}}`, want: "px:y"},
		{name: "python", expr: `{{pyJoin "x" "y"}}`, want: "px:y"},
		{name: "go", expr: `{{goJoin "x" "y"}}`, want: "px:y"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cfg.VarResolver.Resolve(tc.expr)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	// 调试入口按名字调用
	out, err := cfg.VarResolver.CallFunction("jsJoin", "1", "2")
	require.NoError(t, err)
	assert.Equal(t, "p1:2", out)
}

// TestScriptCustomFunctionErrors 脚本错误与返回值缺失给出可读提示
func TestScriptCustomFunctionErrors(t *testing.T) {
	t.Run("缺少返回值", func(t *testing.T) {
		cfg, err := config.NewLoader().LoadFromBytes([]byte(`
protocol: http
url: http://example.com
functions:
  noResult:
    lang: js
    code: "var x = 1"
`), "yaml")
		require.NoError(t, err)
		_, err = cfg.VarResolver.Resolve("{{noResult}}")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "__result")
	})

	t.Run("JS 运行时报错", func(t *testing.T) {
		cfg, err := config.NewLoader().LoadFromBytes([]byte(`
protocol: http
url: http://example.com
functions:
  boom:
    lang: js
    code: "throw new Error('boom')"
`), "yaml")
		require.NoError(t, err)
		_, err = cfg.VarResolver.Resolve("{{boom}}")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "boom")
	})

	t.Run("exec 缺少 command", func(t *testing.T) {
		_, err := config.NewLoader().LoadFromBytes([]byte(`
protocol: http
url: http://example.com
functions:
  ext:
    lang: exec
    code: "x"
`), "yaml")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "command")
	})

	t.Run("脚本缺少 code", func(t *testing.T) {
		_, err := config.NewLoader().LoadFromBytes([]byte(`
protocol: http
url: http://example.com
functions:
  empty:
    lang: python
`), "yaml")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "code")
	})

	t.Run("不支持的语言", func(t *testing.T) {
		_, err := config.NewLoader().LoadFromBytes([]byte(`
protocol: http
url: http://example.com
functions:
  rubyFn:
    lang: ruby
    code: "return 1"
`), "yaml")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "不支持")
	})

	t.Run("参数个数不对", func(t *testing.T) {
		cfg, err := config.NewLoader().LoadFromBytes([]byte(`
protocol: http
url: http://example.com
functions:
  addOne:
    lang: js
    params: [a]
    code: "return vars.a"
`), "yaml")
		require.NoError(t, err)
		_, err = cfg.VarResolver.Resolve("{{addOne}}")
		require.Error(t, err)
		assert.True(t, strings.Contains(err.Error(), "需要 1 个参数"))
	})
}
