/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 16:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 16:30:00
 * @FilePath: \go-stress\internal\chat\repl_render_test.go
 * @Description: 测试 repl_render.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStreamRendererFramesCodeBlock(t *testing.T) {
	var out bytes.Buffer
	renderer := newStreamRenderer(&out, false)

	renderer.write("说明\n```yaml\nname: demo\n```\n结尾")
	renderer.closeParagraph()

	text := out.String()
	assert.Contains(t, text, "  说明")
	assert.Contains(t, text, "┌─ yaml")
	assert.Contains(t, text, "│ name: demo")
	assert.Contains(t, text, "└─")
	assert.Contains(t, text, "  结尾")
}

// TestStreamRendererReasoningThenText 推理片段与正文分段显示
func TestStreamRendererReasoningThenText(t *testing.T) {
	var out bytes.Buffer
	renderer := newStreamRenderer(&out, false)
	renderer.reasoning("先看配置…")
	renderer.write("结论：可以跑\n")
	renderer.closeParagraph()

	text := out.String()
	assert.Contains(t, text, "先看配置…")
	assert.Contains(t, text, "结论：可以跑")
	// 推理与正文之间要有一个空行，避免两种内容黏在一起
	assert.Contains(t, text, "先看配置…\n\n")
}
