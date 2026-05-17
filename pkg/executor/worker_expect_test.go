/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\executor\worker_expect_test.go
 * @Description: 断言期望值的模板解析测试：字符串与嵌套结构都要支持
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"testing"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
)

// TestResolveTemplateValueNested 期望值里的变量与函数，嵌套在对象/数组里也要解析
func TestResolveTemplateValueNested(t *testing.T) {
	resolver := config.NewVariableResolver()
	resolver.SetVariables(map[string]any{"tenant": "acme"})

	worker := &Worker{depContext: NewWorkerDependencyContext(), varResolver: resolver}
	worker.depContext.extractedVars["token"] = "t-1"

	in := map[string]any{
		"code":  0,
		"token": "{{.token}}",
		"who":   `{{.tenant}}-{{upper "x"}}`,
		"list":  []any{"{{.token}}", 12},
		"plain": "static",
	}

	out, ok := worker.resolveTemplateValue(in).(map[string]any)
	assert.True(t, ok)
	assert.Equal(t, "t-1", out["token"])
	assert.Equal(t, "acme-X", out["who"])
	assert.Equal(t, []any{"t-1", 12}, out["list"])
	assert.Equal(t, 0, out["code"], "数字保持原样")
	assert.Equal(t, "static", out["plain"])
}
