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
	"strings"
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

func TestPickedSuggestionRunsOnEnter(t *testing.T) {
	editor := &lineEditor{r: &repl{}, historyIdx: -1}
	editor.setBuffer("/mo")
	picked, ok := editor.pickedSuggestion()
	require.True(t, ok)
	assert.Equal(t, "model", picked.Name)

	// 已经是完整命令时直接发送
	editor.setBuffer("/model")
	_, ok = editor.pickedSuggestion()
	assert.False(t, ok)

	// 多行输入不弹联想
	editor.setBuffer("/mo\nx")
	assert.Empty(t, editor.suggestions)
}

func TestReadKeyPasteAndShortcuts(t *testing.T) {
	input := "\x1b[200~第一行\r\n第二行\x1b[201~" + "\x01\x05\x15\x0b\x17\n" + "\x1b\r" + "\x1b[3~" + "\x1b[1;3D" + "\x1bf" + "\x1b[13;2u"
	keys := newKeyReader(strings.NewReader(input))
	want := []keyKind{keyPaste, keyLineStart, keyLineEnd, keyKillLeft, keyKillRight, keyWordBack, keyNewline,
		keyNewline, keyDelete, keyWordLeft, keyWordRight, keyNewline}
	for i, kind := range want {
		event, ok := keys.readKey()
		require.True(t, ok, "第 %d 个按键", i)
		assert.Equal(t, kind, event.Kind, "第 %d 个按键", i)
		if i == 0 {
			assert.Equal(t, "第一行\n第二行", event.Text)
		}
	}
}

func TestPollKeyStops(t *testing.T) {
	keys := &keyReader{bytes: make(chan byte, 4)}
	stop := make(chan struct{})
	close(stop)
	_, ok := keys.pollKey(stop)
	assert.False(t, ok, "停止后立即返回，不吞输入")

	keys.bytes <- 'a'
	event, ok := keys.pollKey(make(chan struct{}))
	require.True(t, ok)
	assert.Equal(t, keyRune, event.Kind)
	assert.Equal(t, 'a', event.Rune)
}
