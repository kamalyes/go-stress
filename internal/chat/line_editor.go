/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\chat\line_editor.go
 * @Description: 交互终端行编辑：多行输入、括号粘贴、斜杠联想、跨会话历史与 Emacs 编辑键
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	"golang.org/x/term"
)

// maxSuggestions 联想词最多展示条数：太多会挤占终端，常用命令排前面即可
const maxSuggestions = 8

// slashSuggestion 一条斜杠联想词：本地命令、别名或技能
type slashSuggestion struct {
	Name  string // 不带前导 /
	Usage string // 展示用法，如 /model [名]
	Help  string // 一句话说明
	Kind  string // 命令 / 别名 / 技能
}

// slashQuery 判断输入是否处于斜杠命令状态：以 / 开头且还没输入空格
//
// 与 Web 斜杠面板一致：一旦开始写正文（出现空格）就收起联想词，
// 避免输入「/ 路径」这类普通正文被误判成命令
func slashQuery(line string) (string, bool) {
	if !strings.HasPrefix(line, "/") {
		return "", false
	}
	body := line[1:]
	if strings.ContainsAny(body, " \t") {
		return "", false
	}
	return body, true
}

// slashSuggestions 按当前输入生成联想词：命令表 + 技能，前缀命中优先
func (r *repl) slashSuggestions(query string) []slashSuggestion {
	primary := make([]slashSuggestion, 0, len(commandTable)+8)
	aliases := make([]slashSuggestion, 0, 8)
	for _, entry := range commandTable {
		primary = append(primary, slashSuggestion{
			Name:  strings.TrimPrefix(entry.Name, "/"),
			Usage: entry.Usage,
			Help:  entry.Help,
			Kind:  "命令",
		})
		for _, alias := range entry.Aliases {
			aliases = append(aliases, slashSuggestion{
				Name:  strings.TrimPrefix(alias, "/"),
				Usage: alias,
				Help:  entry.Help,
				Kind:  "别名",
			})
		}
	}
	if r.service != nil {
		for _, item := range r.service.ListSkills() {
			help := item.Title
			if item.Description != "" {
				help = item.Title + " · " + item.Description
			}
			primary = append(primary, slashSuggestion{
				Name:  item.Name,
				Usage: "/" + item.Name,
				Help:  help,
				Kind:  "技能",
			})
		}
	}

	keyword := strings.ToLower(strings.TrimSpace(query))
	if keyword == "" {
		if len(primary) > maxSuggestions {
			primary = primary[:maxSuggestions]
		}
		return primary
	}

	candidates := append(primary, aliases...)
	matched := make([]slashSuggestion, 0, len(candidates))
	for _, item := range candidates {
		if strings.Contains(strings.ToLower(item.Name), keyword) ||
			strings.Contains(strings.ToLower(item.Help), keyword) {
			matched = append(matched, item)
		}
	}
	// 前缀命中的排前面，同组按名称稳定排序，输入 /mo 时 /model 一定在 /models 前
	sort.SliceStable(matched, func(i, j int) bool {
		leftPrefix := strings.HasPrefix(strings.ToLower(matched[i].Name), keyword)
		rightPrefix := strings.HasPrefix(strings.ToLower(matched[j].Name), keyword)
		if leftPrefix != rightPrefix {
			return leftPrefix
		}
		return matched[i].Name < matched[j].Name
	})
	if len(matched) > maxSuggestions {
		matched = matched[:maxSuggestions]
	}
	return matched
}

// lineEditorEnabled 当前会话是否启用 raw 行编辑器
func (r *repl) lineEditorEnabled() bool {
	return r.interactive && r.keys != nil && r.inFile != nil
}

// promptString 交互输入提示符
func (r *repl) promptString() string {
	return r.theme.accentBold("❯") + " "
}

// readLineInteractive 原始模式行编辑，手感对齐 Claude Code：
//   - Enter 发送；行尾 \ + Enter、Alt+Enter、Ctrl+J 换行；粘贴多行原样保留，大段粘贴折叠成占位符
//   - / 弹出联想词，↑↓ 选择，Tab 补全，Enter 直接执行选中项
//   - ↑↓ 在多行内移动、到边界后翻历史（跨会话保存）；Ctrl+A/E/U/K/W、Alt+←/→ 等 Emacs 编辑键
//   - Ctrl+C 先清空输入，空输入时连按两次才退出；空输入 Ctrl+D 退出
func (r *repl) readLineInteractive() (string, bool) {
	fd := int(r.inFile.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		// 拿不到 raw 模式时退回按行读取，功能不丢
		r.printf("\n%s ", r.theme.accentBold("❯"))
		return r.keys.readLine()
	}
	// 括号粘贴：粘贴内容的换行不会被当成回车
	fmt.Fprint(r.out, "\x1b[?2004h")
	defer func() {
		fmt.Fprint(r.out, "\x1b[?2004l")
		_ = term.Restore(fd, state)
	}()

	r.loadInputHistory()
	editor := &lineEditor{r: r, historyIdx: -1}
	fmt.Fprint(r.out, "\n")
	editor.refresh()
	editor.draw()

	for {
		event, ok := r.keys.readKey()
		if !ok {
			editor.finish(false)
			return "", false
		}
		if event.Kind != keyCtrlC {
			editor.exitArmed = time.Time{}
		}
		editor.notice = ""
		switch event.Kind {
		case keyCtrlC:
			if len(editor.buffer) > 0 {
				editor.reset()
				break
			}
			if !editor.exitArmed.IsZero() && time.Since(editor.exitArmed) < exitConfirmWindow {
				editor.finish(false)
				return "", false
			}
			editor.exitArmed = time.Now()
			editor.notice = "再按一次 Ctrl+C 退出"
		case keyCtrlD:
			if len(editor.buffer) == 0 {
				editor.finish(false)
				return "", false
			}
			editor.deleteForward()
		case keyEnter:
			if picked, ok := editor.pickedSuggestion(); ok {
				editor.setBuffer("/" + picked.Name)
			} else if editor.cursor > 0 && editor.buffer[editor.cursor-1] == '\\' {
				// 行尾反斜杠 + 回车：换行继续写，和 Claude Code 一致
				editor.buffer[editor.cursor-1] = '\n'
				editor.refresh()
				break
			}
			line := editor.submitText()
			editor.finish(true)
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				r.appendInputHistory(trimmed)
			}
			return line, true
		case keyNewline:
			editor.insert('\n')
			editor.refresh()
		case keyPaste:
			editor.paste(event.Text)
			editor.refresh()
		case keyEsc:
			if len(editor.suggestions) > 0 {
				editor.suggestions = nil
				editor.active = 0
			} else {
				editor.reset()
			}
		case keyBackspace:
			if editor.cursor > 0 {
				editor.deleteRange(editor.cursor-1, editor.cursor)
			}
		case keyDelete:
			editor.deleteForward()
		case keyWordBack:
			editor.deleteRange(editor.wordStart(), editor.cursor)
		case keyKillLeft:
			editor.deleteRange(editor.lineStart(), editor.cursor)
		case keyKillRight:
			editor.deleteRange(editor.cursor, editor.lineEnd())
		case keyLeft:
			if editor.cursor > 0 {
				editor.cursor--
			}
		case keyRight:
			if editor.cursor < len(editor.buffer) {
				editor.cursor++
			}
		case keyWordLeft:
			editor.cursor = editor.wordStart()
		case keyWordRight:
			editor.cursor = editor.wordEnd()
		case keyHome, keyLineStart:
			editor.cursor = editor.lineStart()
		case keyEnd, keyLineEnd:
			editor.cursor = editor.lineEnd()
		case keyCtrlL:
			fmt.Fprint(r.out, "\x1b[H\x1b[2J")
			editor.rows, editor.cursorRow = 0, 0
		case keyTab:
			if len(editor.suggestions) > 0 {
				picked := editor.suggestions[editor.active]
				editor.setBuffer("/" + picked.Name + " ")
			}
		case keyUp:
			switch {
			case len(editor.suggestions) > 0:
				editor.moveActive(-1)
			case !editor.moveLine(-1):
				editor.historyMove(-1)
			}
		case keyDown:
			switch {
			case len(editor.suggestions) > 0:
				editor.moveActive(1)
			case !editor.moveLine(1):
				editor.historyMove(1)
			}
		case keyRune:
			editor.insert(event.Rune)
			editor.refresh()
		default:
			continue
		}
		editor.draw()
	}
}

const (
	// exitConfirmWindow 空输入时两次 Ctrl+C 的间隔上限
	exitConfirmWindow = 2 * time.Second
	// pasteFoldLines / pasteFoldRunes 超过任一阈值的粘贴折叠成占位符，避免一大段日志把输入框撑满
	pasteFoldLines = 8
	pasteFoldRunes = 800
	// historyFileName 输入历史文件，与 llm.json 同目录
	historyFileName = "chat_history.jsonl"
	// maxInputHistory 内存与文件里最多保留的历史条数
	maxInputHistory = 500
)

// lineEditor 一次输入的编辑状态；buffer 可以含换行
type lineEditor struct {
	r           *repl
	buffer      []rune
	cursor      int
	suggestions []slashSuggestion
	active      int
	historyIdx  int
	draft       []rune

	// pastes 折叠粘贴的占位符 → 原文，发送时展开
	pastes []foldedPaste
	// notice 页脚临时提示（如再按一次 Ctrl+C 退出），下一次按键后消失
	notice    string
	exitArmed time.Time

	// rows / cursorRow 上一次绘制占用的总行数与光标所在行，用于原地重绘
	rows      int
	cursorRow int
}

type foldedPaste struct {
	label string
	text  string
}

// refresh 按当前输入重算联想词；多行输入不弹联想
func (e *lineEditor) refresh() {
	e.active = 0
	if containsRune(e.buffer, '\n') {
		e.suggestions = nil
		return
	}
	query, ok := slashQuery(string(e.buffer))
	if !ok {
		e.suggestions = nil
		return
	}
	e.suggestions = e.r.slashSuggestions(query)
}

// pickedSuggestion 联想词打开且当前输入还不是完整命令时，回车执行选中项
func (e *lineEditor) pickedSuggestion() (slashSuggestion, bool) {
	if len(e.suggestions) == 0 {
		return slashSuggestion{}, false
	}
	picked := e.suggestions[e.active]
	if string(e.buffer) == "/"+picked.Name {
		return slashSuggestion{}, false
	}
	return picked, true
}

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

// footerLine 输入框下方的快捷键提示；有临时提示时显示临时提示
func (e *lineEditor) footerLine(width int) string {
	text := e.notice
	switch {
	case text != "":
	case len(e.suggestions) > 0:
		text = "↑↓ 选择 · Tab 补全 · Enter 执行 · Esc 关闭"
	case len(e.buffer) == 0:
		text = "Enter 发送 · \\+Enter 换行 · / 命令 · @图片 · ↑ 历史 · Ctrl+C 退出"
	default:
		text = "Enter 发送 · \\+Enter / Alt+Enter 换行 · Esc 清空"
		if len(e.pastes) > 0 {
			text += " · 粘贴内容发送时展开"
		}
	}
	return e.r.dim("  " + clipWidth(text, width-3))
}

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
	for i, char := range e.buffer {
		if i == e.cursor {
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
			if i == e.cursor {
				curRow, curCol = last, 0
			}
		}
		rows[last] += string(char)
		widths[last] += w
	}
	if e.cursor >= len(e.buffer) {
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
