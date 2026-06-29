/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\chat\line_editor_render.go
 * @Description: 行编辑器的布局绘制与输入历史文件
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mattn/go-runewidth"
)

// layout 把 buffer 按终端宽度折行：返回每行文本与光标所在 (行, 列)
//
// 每行最多 width-1 列：写满整行时部分终端会把光标挂在行尾待换行状态，后续定位会错一行
func (e *lineEditor) layout(width int) ([]string, int, int) {
	const prefixWidth = 2 // "❯ " 或续行缩进
	limit := width - 1 - prefixWidth
	if limit < 8 {
		limit = 8
	}
	rows := []string{""}
	widths := []int{0}
	curRow, curCol := 0, 0
	text, cursor := e.visible()
	for i, char := range text {
		if i == cursor {
			curRow, curCol = len(rows)-1, widths[len(widths)-1]
		}
		if char == '\n' {
			rows = append(rows, "")
			widths = append(widths, 0)
			continue
		}
		w := runewidth.RuneWidth(char)
		last := len(rows) - 1
		if widths[last]+w > limit {
			rows = append(rows, "")
			widths = append(widths, 0)
			last++
			if i == cursor {
				curRow, curCol = last, 0
			}
		}
		rows[last] += string(char)
		widths[last] += w
	}
	if cursor >= len(text) {
		curRow, curCol = len(rows)-1, widths[len(widths)-1]
		if curCol >= limit {
			rows = append(rows, "")
			curRow, curCol = len(rows)-1, 0
		}
	}
	return rows, curRow, prefixWidth + curCol
}

// draw 原地重绘输入区（多行 + 联想词/页脚），并把光标放回编辑位置
func (e *lineEditor) draw() {
	e.render(true)
}

func (e *lineEditor) render(withPanel bool) {
	width := terminalWidth(e.r.out)
	if width <= 0 {
		width = 80
	}
	rows, curRow, curCol := e.layout(width)

	var b strings.Builder
	// 回到上次输入区的第一行再整体清屏重画
	if e.cursorRow > 0 {
		fmt.Fprintf(&b, "\x1b[%dA", e.cursorRow)
	}
	b.WriteString("\r\x1b[J")
	for i, row := range rows {
		if i > 0 {
			b.WriteString("\r\n")
			b.WriteString("  ")
		} else {
			b.WriteString(e.r.promptString())
		}
		b.WriteString(e.highlight(row))
	}
	panel := 0
	if withPanel {
		lines := e.suggestionLines(width)
		if len(lines) == 0 {
			lines = []string{e.footerLine(width)}
		}
		for _, line := range lines {
			b.WriteString("\r\n")
			b.WriteString(line)
		}
		panel = len(lines)
	}
	// 光标从最后一行移回编辑位置
	if up := len(rows) - 1 - curRow + panel; up > 0 {
		fmt.Fprintf(&b, "\x1b[%dA", up)
	}
	b.WriteString("\r")
	if curCol > 0 {
		fmt.Fprintf(&b, "\x1b[%dC", curCol)
	}
	fmt.Fprint(e.r.out, b.String())
	e.rows = len(rows) + panel
	e.cursorRow = curRow
}

// highlight 输入里的斜杠命令与粘贴占位符高亮
func (e *lineEditor) highlight(row string) string {
	if !e.r.color {
		return row
	}
	for _, item := range e.pastes {
		row = strings.ReplaceAll(row, item.label, e.r.theme.accent(item.label))
	}
	return row
}

// finish 收尾：echo=true 保留输入内容并换行，false 清掉整个输入区
func (e *lineEditor) finish(echo bool) {
	if !echo {
		if e.cursorRow > 0 {
			fmt.Fprintf(e.r.out, "\x1b[%dA", e.cursorRow)
		}
		fmt.Fprint(e.r.out, "\r\x1b[J")
		e.rows, e.cursorRow = 0, 0
		return
	}
	e.suggestions = nil
	e.cursor = len(e.buffer)
	e.render(false)
	fmt.Fprint(e.r.out, "\r\n")
	e.rows, e.cursorRow = 0, 0
}

func containsRune(buffer []rune, target rune) bool {
	for _, char := range buffer {
		if char == target {
			return true
		}
	}
	return false
}

// historyPath 输入历史文件路径；与模型配置同目录
func historyPath() string {
	if path := strings.TrimSpace(os.Getenv("GO_STRESS_CHAT_HISTORY")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".go-stress", historyFileName)
}

// loadInputHistory 首次进入行编辑器时读入跨会话历史（每行一条 JSON 字符串，支持多行输入）
func (r *repl) loadInputHistory() {
	if r.historyLoaded {
		return
	}
	r.historyLoaded = true
	path := historyPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var loaded []string
	for _, line := range strings.Split(string(data), "\n") {
		var entry string
		if json.Unmarshal([]byte(line), &entry) == nil && entry != "" {
			loaded = append(loaded, entry)
		}
	}
	if len(loaded) > maxInputHistory {
		loaded = loaded[len(loaded)-maxInputHistory:]
	}
	r.inputHistory = append(loaded, r.inputHistory...)
}

// appendInputHistory 记录历史输入供 ↑↓ 召回，连续重复只留一条；交互终端下同时追加到历史文件
func (r *repl) appendInputHistory(line string) {
	if count := len(r.inputHistory); count > 0 && r.inputHistory[count-1] == line {
		return
	}
	r.inputHistory = append(r.inputHistory, line)
	if len(r.inputHistory) > maxInputHistory {
		r.inputHistory = r.inputHistory[len(r.inputHistory)-maxInputHistory:]
	}
	if !r.historyLoaded {
		return
	}
	path := historyPath()
	if path == "" {
		return
	}
	encoded, err := json.Marshal(line)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = file.Write(append(encoded, '\n'))
	_ = file.Close()
	r.compactHistoryFile(path)
}

// compactHistoryFile 文件超过上限两倍时截断到最近 maxInputHistory 条，避免无限增长
func (r *repl) compactHistoryFile(path string) {
	info, err := os.Stat(path)
	if err != nil || info.Size() < 256<<10 {
		return
	}
	lines := make([]string, 0, len(r.inputHistory))
	for _, entry := range r.inputHistory {
		if encoded, err := json.Marshal(entry); err == nil {
			lines = append(lines, string(encoded))
		}
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}
