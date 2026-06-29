/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\config\variable_resolve_test.go
 * @Description: 静态变量与启动期字段的模板展开测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSetVariablesExpandsTemplates 变量值里可以写函数，也可以引用其它变量
func TestSetVariablesExpandsTemplates(t *testing.T) {
	t.Setenv("DEMO_TOKEN", "s3cret")

	vars := map[string]any{
		"token": "{{env \"DEMO_TOKEN\"}}",
		"sign":  "{{upper .token}}",
		"limit": 42,
	}
	resolver := NewVariableResolver()
	resolver.SetVariables(vars)

	// 解析结果只留在 resolver 内部：配置对象还要序列化下发，展开后的密钥不能进 ConfigData
	assert.Equal(t, "{{env \"DEMO_TOKEN\"}}", vars["token"], "调用方的原始值不能被改写")

	out, err := resolver.Resolve("{{.sign}}")
	require.NoError(t, err)
	assert.Equal(t, "S3CRET", out)

	snapshot := resolver.StaticVariables()
	assert.Equal(t, "s3cret", snapshot["token"])
	assert.Equal(t, "S3CRET", snapshot["sign"])
	assert.Equal(t, 42, snapshot["limit"], "非字符串变量保持原样")
}

// TestSetVariablesStopsOnSelfReference 自引用不能把加载过程挂住
func TestSetVariablesStopsOnSelfReference(t *testing.T) {
	vars := map[string]any{"loop": "{{.loop}}"}

	assert.NotPanics(t, func() {
		resolver := NewVariableResolver()
		resolver.SetVariables(vars)
		out, err := resolver.Resolve("{{.loop}}")
		require.NoError(t, err)
		assert.Equal(t, "{{.loop}}", out, "解析不出结果时保留原文")
	})
}

// TestResolveTemplateMap gRPC metadata 这类启动期固定值也能写模板，且不改原 map
func TestResolveTemplateMap(t *testing.T) {
	t.Setenv("DEMO_REGION", "cn-shanghai")

	resolver := NewVariableResolver()
	metadata := map[string]string{
		"region": "{{env \"DEMO_REGION\"}}",
		"plain":  "static",
	}

	out := resolver.ResolveTemplateMap(metadata)
	assert.Equal(t, "cn-shanghai", out["region"])
	assert.Equal(t, "static", out["plain"])
	assert.Equal(t, "{{env \"DEMO_REGION\"}}", metadata["region"], "原 map 保持原样")
}
