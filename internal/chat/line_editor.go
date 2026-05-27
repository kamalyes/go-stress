/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\chat\line_editor.go
 * @Description: 交互终端行编辑：斜杠命令联想词、Tab 补全、历史召回与光标移动
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"fmt"
	"sort"
	"strings"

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

// readLineInteractive 原始模式行编辑：实时联想词、Tab 补全、↑↓ 历史、←→ 移动光标
func (r *repl) readLineInteractive() (string, bool) {
	fd := int(r.inFile.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		// 拿不到 raw 模式时退回按行读取，功能不丢
		r.printf("\n%s ", r.theme.accentBold("❯"))
		return r.keys.readLine()
	}
	defer func() { _ = term.Restore(fd, state) }()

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
		switch event.Kind {
		case keyCtrlC:
			editor.finish(false)
			return "", false
		case keyEnter:
			line := string(editor.buffer)
			editor.finish(true)
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				r.appendInputHistory(trimmed)
			}
			return line, true
		case keyEsc:
			if len(editor.suggestions) > 0 {
				editor.suggestions = nil
				editor.active = 0
			} else {
				editor.buffer = nil
				editor.cursor = 0
				editor.historyIdx = -1
				editor.refresh()
			}
			editor.draw()
		case keyBackspace:
			if editor.cursor > 0 {
				editor.buffer = append(editor.buffer[:editor.cursor-1], editor.buffer[editor.cursor:]...)
				editor.cursor--
				editor.historyIdx = -1
				editor.refresh()
				editor.draw()
			}
		case keyLeft:
			if editor.cursor > 0 {
				editor.cursor--
				editor.draw()
			}
		case keyRight:
			if editor.cursor < len(editor.buffer) {
				editor.cursor++
				editor.draw()
			}
		case keyHome:
			editor.cursor = 0
			editor.draw()
		case keyEnd:
			editor.cursor = len(editor.buffer)
			editor.draw()
		case keyTab:
			if len(editor.suggestions) > 0 {
				picked := editor.suggestions[editor.active]
				editor.buffer = []rune("/" + picked.Name + " ")
				editor.cursor = len(editor.buffer)
				editor.historyIdx = -1
				editor.refresh()
				editor.draw()
			}
		case keyUp:
			if len(editor.suggestions) > 0 {
				editor.moveActive(-1)
			} else {
				editor.historyMove(-1)
			}
			editor.draw()
		case keyDown:
			if len(editor.suggestions) > 0 {
				editor.moveActive(1)
			} else {
				editor.historyMove(1)
			}
			editor.draw()
		case keyRune:
			editor.insert(event.Rune)
			editor.refresh()
			editor.draw()
		}
	}
}

// lineEditor 一次输入行的编辑状态
type lineEditor struct {
	r           *repl
	buffer      []rune
	cursor      int
	suggestions []slashSuggestion
	active      int
	// rendered 当前在输入行下方画了几行联想词，用于清掉旧内容
	rendered   int
	historyIdx int
	draft      []rune
}

// refresh 按当前输入重算联想词
func (e *lineEditor) refresh() {
	e.active = 0
	query, ok := slashQuery(string(e.buffer))
	if !ok {
		e.suggestions = nil
		return
	}
	e.suggestions = e.r.slashSuggestions(query)
}

// insert 在光标处插入字符
func (e *lineEditor) insert(char rune) {
	e.buffer = append(e.buffer, 0)
	copy(e.buffer[e.cursor+1:], e.buffer[e.cursor:])
	e.buffer[e.cursor] = char
	e.cursor++
	e.historyIdx = -1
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
func (e *lineEditor) suggestionLines() []string {
	if len(e.suggestions) == 0 {
		return nil
	}
	width := terminalWidth(e.r.out)
	if width <= 0 {
		width = 80
	}
	helpWidth := width - 2 - 16 - 8
	if helpWidth < 10 {
		helpWidth = 10
	}
	lines := make([]string, 0, len(e.suggestions))
	for index, item := range e.suggestions {
		line := "  " + padWidth("/"+item.Name, 16) + " " +
			padWidth("["+item.Kind+"]", 6) + " " + clipWidth(item.Help, helpWidth)
		switch {
		case index == e.active && e.r.color:
			line = "\x1b[7m" + line + "\x1b[0m"
		case index == e.active:
			line = "> " + line[2:]
		default:
			line = e.r.dim(line)
		}
		lines = append(lines, line)
	}
	return lines
}

// draw 重绘输入行与下方联想词，并把光标放回输入行对应列
func (e *lineEditor) draw() {
	fmt.Fprint(e.r.out, "\r\x1b[2K"+e.r.promptString()+string(e.buffer))
	lines := e.suggestionLines()
	for _, line := range lines {
		fmt.Fprint(e.r.out, "\r\n\x1b[2K"+line)
	}
	if len(lines) > 0 || e.rendered > 0 {
		fmt.Fprint(e.r.out, "\x1b[J")
	}
	if len(lines) > 0 {
		fmt.Fprintf(e.r.out, "\x1b[%dA", len(lines))
	}
	fmt.Fprint(e.r.out, "\r")
	col := textWidth("❯ ") + textWidth(string(e.buffer[:e.cursor]))
	if col > 0 {
		fmt.Fprintf(e.r.out, "\x1b[%dC", col)
	}
	e.rendered = len(lines)
}

// finish 收尾：echo=true 保留输入行并换行，false 清掉输入行与联想词
func (e *lineEditor) finish(echo bool) {
	if !echo {
		fmt.Fprint(e.r.out, "\r\x1b[2K")
		if e.rendered > 0 {
			fmt.Fprint(e.r.out, "\x1b[J")
		}
		e.rendered = 0
		return
	}
	fmt.Fprint(e.r.out, "\r\x1b[2K"+e.r.promptString()+string(e.buffer))
	if e.rendered > 0 {
		fmt.Fprint(e.r.out, "\x1b[J")
	}
	fmt.Fprint(e.r.out, "\r\n")
	e.rendered = 0
}

// appendInputHistory 记录历史输入供 ↑↓ 召回，连续重复只留一条
func (r *repl) appendInputHistory(line string) {
	if count := len(r.inputHistory); count > 0 && r.inputHistory[count-1] == line {
		return
	}
	r.inputHistory = append(r.inputHistory, line)
	if len(r.inputHistory) > 200 {
		r.inputHistory = r.inputHistory[len(r.inputHistory)-200:]
	}
}
