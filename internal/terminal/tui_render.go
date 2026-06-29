/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\terminal\tui_render.go
 * @Description: 终端面板的画面渲染与按键读取
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package terminal

import (
	"bufio"
	"fmt"
	"strings"
	"time"
)

// renderTUITabs 渲染顶部视图标签栏：当前视图反显
func renderTUITabs(active tuiView) string {
	parts := make([]string, 0, len(tuiViews))
	for i, view := range tuiViews {
		label := fmt.Sprintf("%d %s", i+1, tuiViewLabels[view])
		if view == active {
			parts = append(parts, "\x1b[7m "+label+" \x1b[0m")
		} else {
			parts = append(parts, " "+label+" ")
		}
	}
	return strings.Join(parts, " ")
}

// tuiFrame 一帧渲染所需的全部状态
type tuiFrame struct {
	Width       int
	Height      int
	View        tuiView
	URL         string
	Title       string
	Lines       []string
	Scroll      int
	ErrMsg      string
	CommandMode bool
	Command     string
	Message     string
	Updated     time.Time
}

// renderTUI 渲染整帧：顶部标签、内容区（可滚动）、底部提示与命令输入行
func renderTUI(frame tuiFrame) string {
	width, height := frame.Width, frame.Height
	if width < 40 {
		width = 40
	}
	if height < 12 {
		height = 12
	}
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[2J")
	header := fmt.Sprintf(" go-stress TUI · %s · 刷新 %s", frame.URL, frame.Updated.Format("15:04:05"))
	b.WriteString("\x1b[1;36m" + truncateRunes(header, width) + "\x1b[0m\r\n")
	b.WriteString(truncateRunes(renderTUITabs(frame.View), width) + "\r\n")
	b.WriteString(strings.Repeat("─", minInt(width, 120)) + "\r\n")

	contentRows := height - 7
	if contentRows < 3 {
		contentRows = 3
	}
	body := make([]string, 0, contentRows)
	if frame.ErrMsg != "" {
		body = append(body, "\x1b[31m"+truncateRunes("⚠ "+frame.ErrMsg, width)+"\x1b[0m")
	} else if len(frame.Lines) == 0 {
		body = append(body, "（暂无数据）")
	} else {
		start := frame.Scroll
		if start < 0 {
			start = 0
		}
		if start > len(frame.Lines)-1 {
			start = len(frame.Lines) - 1
		}
		lineRows := contentRows - 1
		if lineRows < 1 {
			lineRows = 1
		}
		end := start + lineRows
		if end > len(frame.Lines) {
			end = len(frame.Lines)
		}
		title := frame.Title
		if len(frame.Lines) > lineRows {
			title += fmt.Sprintf("  [%d-%d/%d]", start+1, end, len(frame.Lines))
		}
		body = append(body, truncateRunes(title, width))
		for i := start; i < end && len(body) < contentRows; i++ {
			body = append(body, truncateRunes(frame.Lines[i], width))
		}
	}
	for _, line := range body {
		b.WriteString(line + "\r\n")
	}
	for len(body) < contentRows {
		b.WriteString("\r\n")
		body = append(body, "")
	}

	b.WriteString(strings.Repeat("─", minInt(width, 120)) + "\r\n")
	footer := " / 命令 · ←→ 切换会话/视图 · ↑↓ 滚动 · r 刷新 · a 全部已读 · q 退出"
	b.WriteString("\x1b[2m" + truncateRunes(footer, width) + "\x1b[0m\r\n")
	status := " 按 / 打开命令，/help 查看全部"
	if frame.CommandMode {
		status = " > " + frame.Command + "█"
	} else if frame.Message != "" {
		status = " " + frame.Message
	}
	b.WriteString(truncateRunes(status, width))
	return b.String()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// clampScroll 限制滚动位置在有效行范围内
func clampScroll(scroll, total int) int {
	if total <= 0 || scroll < 0 {
		return 0
	}
	if scroll >= total {
		return total - 1
	}
	return scroll
}

// tuiKeyKind 解析后的按键类型
type tuiKeyKind int

const (
	tuiKeyRune tuiKeyKind = iota
	tuiKeyUp
	tuiKeyDown
	tuiKeyLeft
	tuiKeyRight
	tuiKeyEnter
	tuiKeyEsc
	tuiKeyBackspace
	tuiKeyCtrlC
)

type tuiKey struct {
	kind tuiKeyKind
	r    rune
}

// readTUIKeys 把原始字节流解析成按键事件，支持方向键等 ESC 序列
func readTUIKeys(reader *bufio.Reader, out chan<- tuiKey) {
	defer close(out)
	for {
		b, err := reader.ReadByte()
		if err != nil {
			return
		}
		switch b {
		case 3:
			out <- tuiKey{kind: tuiKeyCtrlC}
		case 13, 10:
			out <- tuiKey{kind: tuiKeyEnter}
		case 127, 8:
			out <- tuiKey{kind: tuiKeyBackspace}
		case 27:
			// 单独的 Esc 没有后续字节；方向键会紧跟 CSI/SS3 序列
			if reader.Buffered() == 0 {
				time.Sleep(10 * time.Millisecond)
			}
			if reader.Buffered() == 0 {
				out <- tuiKey{kind: tuiKeyEsc}
				continue
			}
			next, readErr := reader.ReadByte()
			if readErr != nil {
				return
			}
			if next != '[' && next != 'O' {
				_ = reader.UnreadByte()
				out <- tuiKey{kind: tuiKeyEsc}
				continue
			}
			final := next
			for reader.Buffered() > 0 {
				current, seqErr := reader.ReadByte()
				if seqErr != nil {
					break
				}
				final = current
				if current >= '@' && current <= '~' {
					break
				}
			}
			switch final {
			case 'A':
				out <- tuiKey{kind: tuiKeyUp}
			case 'B':
				out <- tuiKey{kind: tuiKeyDown}
			case 'C':
				out <- tuiKey{kind: tuiKeyRight}
			case 'D':
				out <- tuiKey{kind: tuiKeyLeft}
			}
		default:
			if b >= 32 {
				out <- tuiKey{kind: tuiKeyRune, r: rune(b)}
			}
		}
	}
}
