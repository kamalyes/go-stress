/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\mcp\stress\script_test.go
 * @Description: 脚本指南工具的数据组装测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"strconv"
	"testing"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFunctionCatalogDocCoversRegistry 文档里的函数必须与注册表一一对应
func TestFunctionCatalogDocCoversRegistry(t *testing.T) {
	doc := functionCatalogDoc()

	total := len(config.FunctionCatalog())
	assert.Contains(t, doc, "（"+strconv.Itoa(total)+" 个）")

	for _, name := range config.FunctionNames() {
		assert.Contains(t, doc, "- "+name, "缺少模板函数 %s", name)
	}
	// 脚本专用函数也要在清单里，否则模型写脚本时看不到
	for _, name := range []string{"log", "hmacSHA256", "jsonPath"} {
		assert.Contains(t, doc, "- "+name, "缺少脚本专用函数 %s", name)
	}
	// 分组标题用于快速定位
	assert.Contains(t, doc, "### 随机数据")
	assert.Contains(t, doc, "### 编码与加密")
}

// TestFilterFunctionDocs 按分组过滤只返回该组，未知分组返回空
func TestFilterFunctionDocs(t *testing.T) {
	docs := filterFunctionDocs("编码与加密")
	require.NotEmpty(t, docs)
	for _, doc := range docs {
		assert.Equal(t, config.FunctionGroupEncoding, doc.Group)
	}

	assert.Empty(t, filterFunctionDocs("不存在的分组"))
	assert.Len(t, filterFunctionDocs(""), len(config.FunctionCatalog()))
}

// TestFilterExamples 指定引擎只返回该引擎示例
func TestFilterExamples(t *testing.T) {
	only := filterExamples("js")
	require.Len(t, only, 1)
	assert.Contains(t, only, "js")
	assert.Contains(t, only["js"], "engine: js")

	assert.Len(t, filterExamples(""), len(scriptExamples))
}
