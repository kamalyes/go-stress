/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 16:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 16:30:00
 * @FilePath: \go-stress\internal\chat\repl_output_test.go
 * @Description: 测试 repl_output.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant"
	"github.com/stretchr/testify/assert"
)

// TestSpinnerRendersFramesAndClearsLine 等待动效按帧重绘，并在停止时清掉该行
func TestSpinnerRendersFramesAndClearsLine(t *testing.T) {
	var out bytes.Buffer
	var mu sync.Mutex
	r := &repl{out: &lockedWriter{mu: &mu, w: &out}, color: true, theme: newTheme(true), anim: true}

	r.spinStart(thinkingStages[0].label, "esc 中断")
	time.Sleep(3 * spinnerInterval) // 至少画过两帧
	r.spinStop()

	text := out.String()
	assert.Contains(t, text, "\r\x1b[2K", "每帧都要回到行首清行")
	// 扫光会逐字上色，先去掉转义序列再断言可见文本
	plain := plainANSI(text)
	assert.Contains(t, plain, "思考中")
	assert.Contains(t, plain, "esc 中断")
	assert.Contains(t, plain, "▁", "行尾心跳波形")
	// 停止后必须清掉动效行，否则后续正文会接在残影后面
	assert.True(t, strings.HasSuffix(text, "\r\x1b[2K"), "停止时应清掉动效行")

	// 真实输出前会把动效行清掉，不会出现「正文盖在动效上」
	out.Reset()
	r.spinStart("执行中", "esc 中断")
	time.Sleep(2 * spinnerInterval)
	r.printf("  结果行\n")
	r.spinStop()
	assert.Contains(t, out.String(), "结果行")
}

// plainANSI 去掉转义序列，便于断言可见文本
func plainANSI(text string) string {
	return ansiPattern.ReplaceAllString(text, "")
}

// TestPrintDetailResult 文件与命令类工具输出结构化明细
func TestPrintDetailResult(t *testing.T) {
	var out bytes.Buffer
	r := &repl{out: &out, color: false, theme: newTheme(false)}

	ok := r.printDetailResult(assistant.Event{
		Type: "tool_end",
		Name: "workspace_edit",
		Content: `{"ok":true,"path":"a.go","replacements":1,"lines_before":2,"lines_after":2,` +
			`"diff":"@@\n-old line\n+new line"}`,
	})
	assert.True(t, ok)
	assert.Contains(t, out.String(), "a.go")
	assert.Contains(t, out.String(), "-old line")
	assert.Contains(t, out.String(), "+new line")

	out.Reset()
	ok = r.printDetailResult(assistant.Event{
		Type:    "tool_end",
		Name:    "shell_run",
		Content: `{"ok":true,"command":"go test ./...","exit_code":0,"stdout":"ok  pkg","stderr":"","elapsed_ms":12}`,
	})
	assert.True(t, ok)
	assert.Contains(t, out.String(), "go test ./...")
	assert.Contains(t, out.String(), "退出码 0")
	assert.Contains(t, out.String(), "ok  pkg")

	// 普通工具不接管，交给通用摘要
	assert.False(t, r.printDetailResult(assistant.Event{Type: "tool_end", Name: "stress_run", Content: "{}"}))
}

// TestFormatToolArgs 文件类工具只显示关键字段，其它工具放宽到 240 字
func TestFormatToolArgs(t *testing.T) {
	assert.Equal(t, "cases/login.yaml",
		formatToolArgs("workspace_write", `{"path":"cases/login.yaml","content":"a: 1"}`))
	assert.Equal(t, "go test ./...",
		formatToolArgs("shell_run", `{"command":"go test ./..."}`))
	assert.Empty(t, formatToolArgs("stress_capabilities", `{}`))
	assert.LessOrEqual(t, len([]rune(formatToolArgs("stress_run", `{"config":"`+strings.Repeat("x", 400)+`"}`))), 241)
}
