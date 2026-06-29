/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\chat\line_editor_edit_test.go
 * @Description: 测试 line_editor_edit.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLineEditorHistoryMove(t *testing.T) {
	r := &repl{inputHistory: []string{"first", "second"}}
	editor := &lineEditor{r: r, historyIdx: -1, buffer: []rune("draft"), cursor: 5}

	editor.historyMove(-1)
	assert.Equal(t, "second", string(editor.buffer))
	assert.Equal(t, len("second"), editor.cursor)

	editor.historyMove(-1)
	assert.Equal(t, "first", string(editor.buffer))

	// 到顶后继续向上停在最早一条
	editor.historyMove(-1)
	assert.Equal(t, "first", string(editor.buffer))

	editor.historyMove(1)
	assert.Equal(t, "second", string(editor.buffer))

	// 越界向下回到草稿
	editor.historyMove(1)
	assert.Equal(t, "draft", string(editor.buffer))
	assert.Equal(t, -1, editor.historyIdx)
}

func TestLineEditorInsertAndActive(t *testing.T) {
	r := &repl{}
	editor := &lineEditor{r: r, historyIdx: -1}
	for _, char := range "/mo" {
		editor.insert(char)
	}
	editor.refresh()
	require.NotEmpty(t, editor.suggestions)
	assert.Equal(t, "model", editor.suggestions[0].Name)

	editor.moveActive(1)
	assert.Equal(t, 1, editor.active)
	editor.moveActive(-1)
	assert.Equal(t, 0, editor.active)
	// 越界循环到最后一条
	editor.moveActive(-1)
	assert.Equal(t, len(editor.suggestions)-1, editor.active)

	// 在光标中间插入字符
	editor.cursor = 0
	editor.insert('x')
	assert.Equal(t, "x/mo", string(editor.buffer))
	assert.Equal(t, 1, editor.cursor)
}

func TestLineEditorPasteFoldAndExpand(t *testing.T) {
	r := &repl{}
	editor := &lineEditor{r: r, historyIdx: -1}

	// 短粘贴原样插入，换行保留
	editor.paste("a\nb")
	assert.Equal(t, "a\nb", string(editor.buffer))

	// 长粘贴折叠成占位符，发送时展开
	long := strings.Repeat("line\n", 20) + "end"
	editor.reset()
	for _, char := range "看下这段日志：" {
		editor.insert(char)
	}
	editor.paste(long)
	assert.Equal(t, "看下这段日志：[粘贴 #1 · 21 行]", string(editor.buffer))
	assert.Equal(t, "看下这段日志："+long, editor.submitText())
}

func TestLineEditorWordAndLineOps(t *testing.T) {
	editor := &lineEditor{r: &repl{}, historyIdx: -1}
	editor.setBuffer("压测 http://a/b 并发 50\n第二行")
	editor.cursor = len([]rune("压测 http://a/b 并发 50"))

	editor.cursor = editor.wordStart()
	assert.Equal(t, len([]rune("压测 http://a/b 并发 ")), editor.cursor)

	editor.deleteRange(editor.wordStart(), editor.cursor)
	assert.Equal(t, "压测 http://a/b 50\n第二行", string(editor.buffer))

	// Ctrl+K 只删到本行行尾，不吃掉换行
	editor.cursor = len([]rune("压测"))
	editor.deleteRange(editor.cursor, editor.lineEnd())
	assert.Equal(t, "压测\n第二行", string(editor.buffer))

	// 上下移动保持显示列，到末行后返回 false 交给历史
	editor.cursor = 1
	require.True(t, editor.moveLine(1))
	assert.Equal(t, len([]rune("压测\n第")), editor.cursor)
	assert.False(t, editor.moveLine(1))
	require.True(t, editor.moveLine(-1))
	assert.Equal(t, 1, editor.cursor)
	assert.False(t, editor.moveLine(-1))
}

func TestLineEditorHistorySearch(t *testing.T) {
	r := &repl{inputHistory: []string{"压测 /login 并发 50", "看报告", "压测 /order 并发 20"}}
	editor := &lineEditor{r: r, historyIdx: -1}

	editor.searchStep()
	require.True(t, editor.searching)
	for _, char := range "压测" {
		require.True(t, editor.searchKey(keyEvent{Kind: keyRune, Rune: char}))
	}
	assert.Equal(t, 2, editor.matchIdx, "从最新一条往前找")
	text, cursor := editor.visible()
	assert.Equal(t, "压测 /order 并发 20", string(text))
	assert.Equal(t, len(text), cursor)

	// 再按 Ctrl+R 找更早的一条
	require.True(t, editor.searchKey(keyEvent{Kind: keyCtrlR}))
	assert.Equal(t, 0, editor.matchIdx)

	// 没有命中时 matchIdx 为 -1，输入区仍显示原内容
	require.True(t, editor.searchKey(keyEvent{Kind: keyRune, Rune: '#'}))
	assert.Equal(t, -1, editor.matchIdx)
	require.True(t, editor.searchKey(keyEvent{Kind: keyBackspace}))
	assert.Equal(t, 2, editor.matchIdx)

	// Enter 选用并交回普通回车（发送）
	assert.False(t, editor.searchKey(keyEvent{Kind: keyEnter}))
	assert.False(t, editor.searching)
	assert.Equal(t, "压测 /order 并发 20", string(editor.buffer))

	// Esc 取消不改动输入
	editor.setBuffer("草稿")
	editor.searchStep()
	editor.searchKey(keyEvent{Kind: keyRune, Rune: '看'})
	editor.searchKey(keyEvent{Kind: keyEsc})
	assert.False(t, editor.searching)
	assert.Equal(t, "草稿", string(editor.buffer))
}
