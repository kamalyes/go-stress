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
	"os"
	"path/filepath"
	"runtime"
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

func TestLineEditorLayoutWrapsByDisplayWidth(t *testing.T) {
	editor := &lineEditor{r: &repl{}, historyIdx: -1}
	// 宽 13：每行可用 13-1-2=10 列，中文占两列 → 每行 5 个字
	editor.setBuffer("一二三四五六七\nab")
	rows, row, col := editor.layout(13)
	assert.Equal(t, []string{"一二三四五", "六七", "ab"}, rows)
	assert.Equal(t, 2, row)
	assert.Equal(t, 2+2, col)

	// 光标在折行处：落到下一行行首
	editor.cursor = 5
	_, row, col = editor.layout(13)
	assert.Equal(t, 1, row)
	assert.Equal(t, 2, col)

	// 恰好写满一行且光标在末尾：另起一行，避免终端待换行状态导致错位
	editor.setBuffer("一二三四五")
	rows, row, col = editor.layout(13)
	assert.Len(t, rows, 2)
	assert.Equal(t, 1, row)
	assert.Equal(t, 2, col)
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

func TestInputHistoryPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	t.Setenv("GO_STRESS_CHAT_HISTORY", path)

	first := &repl{}
	first.loadInputHistory()
	first.appendInputHistory("压测 /ping")
	first.appendInputHistory("多行\n输入")
	first.appendInputHistory("多行\n输入") // 连续重复只记一次

	second := &repl{}
	second.loadInputHistory()
	assert.Equal(t, []string{"压测 /ping", "多行\n输入"}, second.inputHistory)

	info, err := os.Stat(path)
	require.NoError(t, err)
	// Windows 没有 Unix 权限位，Stat 恒为 0666，只在类 Unix 系统上校验仅属主可读写
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}

	// 没读过历史文件的会话（管道/测试）不落盘
	t.Setenv("GO_STRESS_CHAT_HISTORY", filepath.Join(t.TempDir(), "none.jsonl"))
	pipe := &repl{}
	pipe.appendInputHistory("x")
	_, err = os.Stat(historyPath())
	assert.True(t, os.IsNotExist(err))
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

func TestTypeAhead(t *testing.T) {
	r := &repl{}
	r.appendTypeAhead("再跑")
	r.appendTypeAhead("一次x")
	r.trimTypeAhead()
	assert.Equal(t, "再跑一次", r.takeTypeAhead())
	assert.Equal(t, "", r.takeTypeAhead(), "取走后清空")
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
