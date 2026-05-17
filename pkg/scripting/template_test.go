/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\template_test.go
 * @Description: 模板函数桥测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package scripting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTemplateFuncListAligned 函数清单必须与模板注册表一致（排除 var）
func TestTemplateFuncListAligned(t *testing.T) {
	list := TemplateFuncList()
	names := make(map[string]bool, len(list))
	for _, fn := range list {
		names[fn.Name] = true
	}

	assert.Len(t, list, 79, "模板函数应为 79 个（80 个减去 var）")
	assert.False(t, names["var"], "脚本用 vars 表，不暴露模板的 var 函数")
	for _, want := range []string{
		"randomInt", "randomString", "timestamp", "dateFormat",
		"upper", "split", "join", "sha256", "base64", "ternary",
		"localIP", "hostname", "toInt", "pow",
	} {
		assert.True(t, names[want], "缺少模板函数 %s", want)
	}
}

func findTemplateFunc(t *testing.T, name string) TemplateFunc {
	t.Helper()
	for _, fn := range TemplateFuncList() {
		if fn.Name == name {
			return fn
		}
	}
	t.Fatalf("找不到模板函数 %s", name)
	return TemplateFunc{}
}

// TestTemplateFuncInvoke 参数按目标类型转换，时间参数支持 RFC3339 字符串
func TestTemplateFuncInvoke(t *testing.T) {
	randomInt := findTemplateFunc(t, "randomInt")
	results, err := randomInt.Invoke([]any{1, 10})
	require.NoError(t, err)
	require.Len(t, results, 1)
	value := results[0].(int)
	assert.GreaterOrEqual(t, value, 1)
	assert.LessOrEqual(t, value, 10)

	dateFormat := findTemplateFunc(t, "dateFormat")
	results, err = dateFormat.Invoke([]any{"2026-05-06T10:30:00Z", "2006-01-02"})
	require.NoError(t, err)
	assert.Equal(t, "2026-05-06", results[0])

	// 参数个数不符必须报错，而不是 panic
	_, err = randomInt.Invoke([]any{1})
	require.Error(t, err)
}
