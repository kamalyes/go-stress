/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @FileDesc: 配置参考与示例一致性测试：示例必须能被真实 Loader 解析
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 从示例文档里提取 ~~~yaml 代码块
func extractYAMLExamples(doc string) []string {
	var blocks []string
	rest := doc
	for {
		start := strings.Index(rest, "~~~yaml")
		if start < 0 {
			break
		}
		rest = rest[start+len("~~~yaml"):]
		end := strings.Index(rest, "~~~")
		if end < 0 {
			break
		}
		blocks = append(blocks, strings.TrimSpace(rest[:end]))
		rest = rest[end+len("~~~"):]
	}
	return blocks
}

// 示例配置必须与当前实现一致：能被真实 Loader 解析通过，避免文档与字段脱节
func TestConfigExamplesLoadable(t *testing.T) {
	blocks := extractYAMLExamples(configExamples)
	require.NotEmpty(t, blocks, "示例文档应包含 yaml 代码块")
	for i, block := range blocks {
		_, err := loadConfigText(block, "yaml")
		assert.NoError(t, err, "示例 %d 无法加载:\n%s", i+1, block)
	}
}

// stress_about 返回的最小可用示例也必须能直接通过 Loader
func TestAboutConfigExampleLoadable(t *testing.T) {
	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_about", nil)
	example, ok := out["config_example"].(map[string]any)
	require.True(t, ok, "stress_about 应返回 config_example")
	text := fmt.Sprint(example["yaml"])
	require.NotEmpty(t, text)
	_, err := loadConfigText(text, "yaml")
	assert.NoError(t, err)
}
