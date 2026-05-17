/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:20:00
 * @FilePath: \go-stress\assistant\about_format_test.go
 * @Description: 身份说明排版测试：结构化结果要变成可读中文，而不是原始 JSON
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFormatAboutContentRendersReadableText(t *testing.T) {
	raw := `{
		"name": "go-stress",
		"tagline": "用一份 YAML 描述压测",
		"summary": "go-stress 是一个用 Go 写的分布式压测工具",
		"version": "v1.0.0",
		"author": {"name": "kamalyes", "role": "作者", "repo": "https://github.com/kamalyes/go-stress", "license": "Apache-2.0"},
		"highlights": ["单二进制", "配置即用例"],
		"architecture": {"master": "调度", "slave": "执行"},
		"protocols": ["http", "grpc"],
		"limits": ["试跑只在本机"],
		"faq": [{"q": "谁开发的？", "a": "kamalyes"}]
	}`

	text := formatAboutContent(raw)

	assert.Contains(t, text, "**go-stress**")
	assert.Contains(t, text, "作者：kamalyes")
	assert.Contains(t, text, "https://github.com/kamalyes/go-stress")
	assert.Contains(t, text, "## 亮点")
	assert.Contains(t, text, "## 能力清单")
	assert.Contains(t, text, "## 常见问题")
	assert.Contains(t, text, "## 已知限制")
	// 不应该再出现原始字段写法
	assert.NotContains(t, strings.TrimSpace(text), `"author"`)
	assert.False(t, strings.HasPrefix(strings.TrimSpace(text), "{"))
}

func TestFormatAboutContentFallsBackOnBadJSON(t *testing.T) {
	text := formatAboutContent("不是 JSON")
	assert.Contains(t, text, "不是 JSON")
}
