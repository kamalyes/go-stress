/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\chat\line_editor_test.go
 * @Description: 行编辑单测：斜杠状态判定、联想词过滤排序与历史召回
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSlashQuery(t *testing.T) {
	query, ok := slashQuery("/mo")
	assert.True(t, ok)
	assert.Equal(t, "mo", query)

	query, ok = slashQuery("/")
	assert.True(t, ok)
	assert.Equal(t, "", query)

	if _, ok := slashQuery("/model deepseek"); ok {
		t.Fatal("输入空格后应退出斜杠联想状态")
	}
	if _, ok := slashQuery("普通文本"); ok {
		t.Fatal("非斜杠输入不应触发联想")
	}
}

func TestSlashSuggestions(t *testing.T) {
	r := &repl{}

	// 输入 / 时优先展示本地命令
	items := r.slashSuggestions("")
	require.NotEmpty(t, items)
	assert.Equal(t, "help", items[0].Name)
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.Name)
	}
	for _, want := range []string{"model", "agent", "plan", "task", "node", "notify"} {
		assert.Contains(t, names, want)
	}
	assert.LessOrEqual(t, len(items), maxSuggestions)

	// 前缀命中优先，/model 排在 /models 前
	matched := r.slashSuggestions("mod")
	require.GreaterOrEqual(t, len(matched), 2)
	assert.Equal(t, "model", matched[0].Name)
	assert.Equal(t, "models", matched[1].Name)
	assert.Equal(t, "/model [名]", matched[0].Usage)
	assert.Equal(t, "别名", matched[1].Kind)

	// 按说明也能搜到：模型相关命令应包含 /model
	byHelp := r.slashSuggestions("模型")
	require.NotEmpty(t, byHelp)
	found := false
	for _, item := range byHelp {
		if item.Name == "model" {
			found = true
			break
		}
	}
	assert.True(t, found, "按说明搜索应命中 /model")
}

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
