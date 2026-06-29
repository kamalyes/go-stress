/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\chat\line_editor_edit.go
 * @Description: 行编辑器的光标移动、增删、历史与搜索
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

func (e *lineEditor) setBuffer(text string) {
	e.buffer = []rune(text)
	e.cursor = len(e.buffer)
	e.historyIdx = -1
	e.refresh()
}

func (e *lineEditor) reset() {
	e.buffer = nil
	e.cursor = 0
	e.historyIdx = -1
	e.pastes = nil
	e.refresh()
}

// insert 在光标处插入字符
func (e *lineEditor) insert(char rune) {
	e.buffer = append(e.buffer, 0)
	copy(e.buffer[e.cursor+1:], e.buffer[e.cursor:])
	e.buffer[e.cursor] = char
	e.cursor++
	e.historyIdx = -1
}

func (e *lineEditor) insertText(text string) {
	runes := []rune(text)
	tail := append([]rune(nil), e.buffer[e.cursor:]...)
	e.buffer = append(append(e.buffer[:e.cursor], runes...), tail...)
	e.cursor += len(runes)
	e.historyIdx = -1
}

// paste 插入粘贴内容：制表符展开成空格；大段内容折叠为 [粘贴 #n · m 行]，发送时还原
func (e *lineEditor) paste(text string) {
	text = strings.ReplaceAll(text, "\t", "    ")
	lines := strings.Count(text, "\n") + 1
	if lines <= pasteFoldLines && utf8.RuneCountInString(text) <= pasteFoldRunes {
		e.insertText(text)
		return
	}
	label := fmt.Sprintf("[粘贴 #%d · %d 行]", len(e.pastes)+1, lines)
	e.pastes = append(e.pastes, foldedPaste{label: label, text: text})
	e.insertText(label)
}

// submitText 发送内容：展开折叠的粘贴
func (e *lineEditor) submitText() string {
	text := string(e.buffer)
	for _, item := range e.pastes {
		text = strings.Replace(text, item.label, item.text, 1)
	}
	return text
}

func (e *lineEditor) deleteRange(from, to int) {
	if from < 0 {
		from = 0
	}
	if to > len(e.buffer) {
		to = len(e.buffer)
	}
	if from >= to {
		return
	}
	e.buffer = append(e.buffer[:from], e.buffer[to:]...)
	e.cursor = from
	e.historyIdx = -1
	e.refresh()
}

func (e *lineEditor) deleteForward() {
	e.deleteRange(e.cursor, e.cursor+1)
}

// lineStart / lineEnd 光标所在逻辑行的首尾
func (e *lineEditor) lineStart() int {
	i := e.cursor
	for i > 0 && e.buffer[i-1] != '\n' {
		i--
	}
	return i
}

func (e *lineEditor) lineEnd() int {
	i := e.cursor
	for i < len(e.buffer) && e.buffer[i] != '\n' {
		i++
	}
	return i
}

// wordStart / wordEnd 按「空白分隔」找词边界；中文没有空格时整段视为一个词
func (e *lineEditor) wordStart() int {
	i := e.cursor
	for i > 0 && unicode.IsSpace(e.buffer[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(e.buffer[i-1]) {
		i--
	}
	return i
}

func (e *lineEditor) wordEnd() int {
	i := e.cursor
	for i < len(e.buffer) && unicode.IsSpace(e.buffer[i]) {
		i++
	}
	for i < len(e.buffer) && !unicode.IsSpace(e.buffer[i]) {
		i++
	}
	return i
}

// moveLine 多行输入里上下移动光标，尽量保持显示列；已在首/末行时返回 false 交给历史翻页
func (e *lineEditor) moveLine(delta int) bool {
	start := e.lineStart()
	col := textWidth(string(e.buffer[start:e.cursor]))
	var target int
	if delta < 0 {
		if start == 0 {
			return false
		}
		prevEnd := start - 1
		prevStart := prevEnd
		for prevStart > 0 && e.buffer[prevStart-1] != '\n' {
			prevStart--
		}
		target = columnIndex(e.buffer, prevStart, prevEnd, col)
	} else {
		end := e.lineEnd()
		if end >= len(e.buffer) {
			return false
		}
		nextStart := end + 1
		nextEnd := nextStart
		for nextEnd < len(e.buffer) && e.buffer[nextEnd] != '\n' {
			nextEnd++
		}
		target = columnIndex(e.buffer, nextStart, nextEnd, col)
	}
	e.cursor = target
	return true
}

// columnIndex 在 [start,end) 里找显示列不超过 col 的最右位置
func columnIndex(buffer []rune, start, end, col int) int {
	used := 0
	for i := start; i < end; i++ {
		w := runewidth.RuneWidth(buffer[i])
		if used+w > col {
			return i
		}
		used += w
	}
	return end
}

// moveActive 在联想词列表里上下移动
func (e *lineEditor) moveActive(delta int) {
	if len(e.suggestions) == 0 {
		return
	}
	e.active = (e.active + delta + len(e.suggestions)) % len(e.suggestions)
}

// historyMove 召回历史输入；delta<0 更早，delta>0 更新，越界回到当前草稿
func (e *lineEditor) historyMove(delta int) {
	history := e.r.inputHistory
	if len(history) == 0 {
		return
	}
	if e.historyIdx == -1 {
		if delta > 0 {
			return
		}
		e.draft = append([]rune(nil), e.buffer...)
		e.historyIdx = len(history) - 1
	} else {
		e.historyIdx += delta
	}
	if e.historyIdx < 0 {
		e.historyIdx = 0
	}
	if e.historyIdx >= len(history) {
		e.historyIdx = -1
		e.buffer = append([]rune(nil), e.draft...)
	} else {
		e.buffer = []rune(history[e.historyIdx])
	}
	e.cursor = len(e.buffer)
	e.refresh()
}

// suggestionLines 渲染联想词行：名称、类型与说明；当前项反显
func (e *lineEditor) suggestionLines(width int) []string {
	if len(e.suggestions) == 0 {
		return nil
	}
	helpWidth := width - 2 - 16 - 8
	if helpWidth < 10 {
		helpWidth = 10
	}
	lines := make([]string, 0, len(e.suggestions))
	for index, item := range e.suggestions {
		line := "  " + padWidth("/"+item.Name, 16) + " " +
			padWidth("["+item.Kind+"]", 6) + " " + clipWidth(item.Help, helpWidth)
		line = clipWidth(line, width-1)
		switch {
		case index == e.active && e.r.color:
			line = "\x1b[7m" + line + "\x1b[0m"
		case index == e.active:
			line = "> " + strings.TrimPrefix(line, "  ")
		default:
			line = e.r.dim(line)
		}
		lines = append(lines, line)
	}
	return lines
}

// footerLine 输入框下方：左边快捷键提示（有临时提示时显示临时提示），右边模型与审批模式
func (e *lineEditor) footerLine(width int) string {
	text := e.notice
	switch {
	case text != "":
	case e.searching:
		text = "搜索历史「" + string(e.query) + "」 · Ctrl+R 更早 · Enter 选用 · Esc 取消"
		if e.matchIdx < 0 && len(e.query) > 0 {
			text = "没有匹配「" + string(e.query) + "」的历史 · Esc 取消"
		}
	case len(e.suggestions) > 0:
		text = "↑↓ 选择 · Tab 补全 · Enter 执行 · Esc 关闭"
	case len(e.buffer) == 0:
		text = "Enter 发送 · \\+Enter 换行 · / 命令 · Ctrl+R 搜历史 · Shift+Tab 审批模式"
	default:
		text = "Enter 发送 · \\+Enter / Alt+Enter 换行 · Esc 清空"
		if len(e.pastes) > 0 {
			text += " · 粘贴内容发送时展开"
		}
	}
	right := e.r.statusRight()
	gap := width - 3 - textWidth(right) - 2
	left := clipWidth(text, gap)
	pad := gap - textWidth(left)
	if pad < 1 || right == "" {
		return e.r.dim("  " + clipWidth(text, width-3))
	}
	return e.r.dim("  "+left+strings.Repeat(" ", pad+2)) + e.r.theme.soft(right)
}

// visible 当前要画在输入区的文字与光标位置：搜索时显示命中的历史
func (e *lineEditor) visible() ([]rune, int) {
	if e.searching && e.matchIdx >= 0 {
		match := []rune(e.r.inputHistory[e.matchIdx])
		return match, len(match)
	}
	return e.buffer, e.cursor
}

// searchStep Ctrl+R：进入搜索，已在搜索中则找更早的一条
func (e *lineEditor) searchStep() {
	if !e.searching {
		e.searching = true
		e.query = nil
		e.matchIdx = -1
		e.suggestions = nil
		return
	}
	e.findMatch(e.matchIdx - 1)
}

// findMatch 从 from 往前找包含关键词的历史
func (e *lineEditor) findMatch(from int) {
	history := e.r.inputHistory
	if from >= len(history) {
		from = len(history) - 1
	}
	needle := strings.ToLower(string(e.query))
	for i := from; i >= 0; i-- {
		if strings.Contains(strings.ToLower(history[i]), needle) {
			e.matchIdx = i
			return
		}
	}
	if len(e.query) > 0 {
		e.matchIdx = -1
	}
}

// searchKey 搜索中的按键；返回 false 表示退出搜索、按键交回普通编辑处理
func (e *lineEditor) searchKey(event keyEvent) bool {
	switch event.Kind {
	case keyCtrlR:
		e.searchStep()
	case keyRune:
		e.query = append(e.query, event.Rune)
		e.findMatch(len(e.r.inputHistory) - 1)
	case keyBackspace:
		if n := len(e.query); n > 0 {
			e.query = e.query[:n-1]
			e.findMatch(len(e.r.inputHistory) - 1)
		}
	case keyEsc, keyCtrlC:
		e.searching = false
	default:
		// Enter 与方向键：选用命中的历史，退出搜索；Enter 接着按普通回车发送
		if e.matchIdx >= 0 {
			e.setBuffer(e.r.inputHistory[e.matchIdx])
		}
		e.searching = false
		return event.Kind != keyEnter && event.Kind != keyLeft && event.Kind != keyRight
	}
	return true
}
