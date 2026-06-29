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
	"fmt"
	"sort"
	"strings"
	"time"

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
	if ahead := r.takeTypeAhead(); ahead != "" {
		editor.paste(ahead)
	}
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
		if editor.searching && editor.searchKey(event) {
			editor.draw()
			continue
		}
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
		case keyShiftTab:
			editor.notice = r.cycleApprovalMode()
		case keyCtrlO:
			// 输出全文要正常换行：临时退出 raw 模式打印，再回来重画输入区
			editor.finish(false)
			_ = term.Restore(fd, state)
			r.printLastTool()
			if _, err := term.MakeRaw(fd); err != nil {
				return "", false
			}
			fmt.Fprint(r.out, "\n")
		case keyCtrlR:
			editor.searchStep()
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

	// searching Ctrl+R 历史搜索中：query 是关键词，matchIdx 是命中的历史下标（-1 表示没有命中）
	searching bool
	query     []rune
	matchIdx  int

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
