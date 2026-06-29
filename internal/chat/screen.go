/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:10:00
 * @FilePath: \go-stress\chat\screen.go
 * @Description: 终端全屏底座：raw 模式、备用缓冲区、按键与鼠标解析（opencode 式标签栏靠它工作）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	"golang.org/x/term"
)

// escDelay 判定单独 Esc 的等待窗口
//
// 方向键是一个 ESC 开头的序列，真实按键时整串几乎同时到达；
// 等 35ms 还没有后续字节就当成用户按了 Esc，手感上察觉不到延迟
const escDelay = 35 * time.Millisecond

// keyKind 终端按键类型
type keyKind int

const (
	keyUnknown keyKind = iota
	keyRune
	keyUp
	keyDown
	keyLeft
	keyRight
	keyEnter
	keyEsc
	keyBackspace
	keyTab
	keyCtrlC
	keyHome
	keyEnd
	keyPageUp
	keyPageDown
	keyMouse
	// 以下是行编辑器用到的按键：多行输入、粘贴与 Emacs 风格编辑
	keyNewline   // Ctrl+J / Alt+Enter / Shift+Enter(kitty)：在光标处换行而不发送
	keyPaste     // 括号粘贴的完整文本，Text 字段携带内容
	keyDelete    // Delete / Ctrl+D（非空时）：删除光标后一个字符
	keyWordLeft  // Alt+← / Ctrl+← / Alt+B
	keyWordRight // Alt+→ / Ctrl+→ / Alt+F
	keyWordBack  // Ctrl+W / Alt+Backspace：删除光标前一个词
	keyLineStart // Ctrl+A
	keyLineEnd   // Ctrl+E
	keyKillLeft  // Ctrl+U：删到行首
	keyKillRight // Ctrl+K：删到行尾
	keyCtrlD
	keyCtrlL
	keyCtrlO    // 展开上一条工具结果
	keyCtrlR    // 搜索历史输入
	keyShiftTab // 切换审批模式
)

// maxPasteBytes 单次粘贴上限，防止误粘超大文件把内存吃满
const maxPasteBytes = 4 << 20

// mouseEvent 一次鼠标动作（SGR 扩展，1 基坐标）
type mouseEvent struct {
	X, Y  int
	Press bool
	// Wheel -1 上滚、1 下滚、0 表示不是滚轮
	Wheel int
}

// keyEvent 一个已解析的按键
type keyEvent struct {
	Kind  keyKind
	Rune  rune
	Mouse mouseEvent
	// Text 仅 keyPaste 使用：粘贴的完整文本
	Text string
}

// keyReader 终端输入的唯一消费者
//
// 行模式与 raw 模式共用同一个 reader：如果 raw 界面结束后还留着别的协程
// 卡在 Read 上，用户接下来的输入就会被悄悄吃掉，这里从根上避免
type keyReader struct {
	bytes chan byte
}

// newKeyReader 启动后台按字节读取；reader 为空时返回 nil
func newKeyReader(reader io.Reader) *keyReader {
	if reader == nil {
		return nil
	}
	stream := &keyReader{bytes: make(chan byte, 512)}
	go func() {
		buffer := make([]byte, 1024)
		for {
			n, err := reader.Read(buffer)
			for index := 0; index < n; index++ {
				stream.bytes <- buffer[index]
			}
			if err != nil {
				close(stream.bytes)
				return
			}
		}
	}()
	return stream
}

// readLine 行模式下读一行（终端 cooked 模式已经按行交付）
func (k *keyReader) readLine() (string, bool) {
	var builder strings.Builder
	for {
		char, ok := <-k.bytes
		if !ok {
			line := strings.TrimSpace(builder.String())
			return line, line != ""
		}
		switch char {
		case '\n':
			return strings.TrimSpace(builder.String()), true
		case '\r':
			continue
		}
		builder.WriteByte(char)
	}
}

// readKey raw 模式下读一个按键
func (k *keyReader) readKey() (keyEvent, bool) {
	first, ok := k.next(0)
	if !ok {
		return keyEvent{}, false
	}
	return k.decode(first), true
}

// pollKey 读一个按键，stop 关闭时立即返回 false；回复期间监听 Esc 用，停下后不会吞掉之后的输入
func (k *keyReader) pollKey(stop <-chan struct{}) (keyEvent, bool) {
	select {
	case <-stop:
		return keyEvent{}, false
	case first, ok := <-k.bytes:
		if !ok {
			return keyEvent{}, false
		}
		return k.decode(first), true
	}
}

// decode 从首字节开始解析一个按键，多字节序列按需继续读
func (k *keyReader) decode(first byte) keyEvent {
	switch first {
	case 0x03:
		return keyEvent{Kind: keyCtrlC}
	case '\r':
		return keyEvent{Kind: keyEnter}
	case '\n':
		// raw 模式下回车发 \r，单独的 \n 来自 Ctrl+J：约定为换行
		return keyEvent{Kind: keyNewline}
	case 0x7f, 0x08:
		return keyEvent{Kind: keyBackspace}
	case '\t':
		return keyEvent{Kind: keyTab}
	case 0x01:
		return keyEvent{Kind: keyLineStart}
	case 0x05:
		return keyEvent{Kind: keyLineEnd}
	case 0x15:
		return keyEvent{Kind: keyKillLeft}
	case 0x0b:
		return keyEvent{Kind: keyKillRight}
	case 0x17:
		return keyEvent{Kind: keyWordBack}
	case 0x04:
		return keyEvent{Kind: keyCtrlD}
	case 0x0c:
		return keyEvent{Kind: keyCtrlL}
	case 0x0f:
		return keyEvent{Kind: keyCtrlO}
	case 0x12:
		return keyEvent{Kind: keyCtrlR}
	case 0x1b:
		next, hasNext := k.next(escDelay)
		if !hasNext {
			return keyEvent{Kind: keyEsc}
		}
		switch next {
		case '[', 'O':
			return k.readSequence()
		case '\r', '\n':
			return keyEvent{Kind: keyNewline}
		case 'b', 'B':
			return keyEvent{Kind: keyWordLeft}
		case 'f', 'F':
			return keyEvent{Kind: keyWordRight}
		case 0x7f, 0x08:
			return keyEvent{Kind: keyWordBack}
		}
		// Alt+其它键：按 Esc 处理，终端界面里不需要单独区分
		return keyEvent{Kind: keyEsc}
	}

	if first < 0x20 {
		return keyEvent{Kind: keyUnknown}
	}
	if first < utf8.RuneSelf {
		return keyEvent{Kind: keyRune, Rune: rune(first)}
	}
	return k.readRune(first)
}

// readRune 补全 UTF-8 多字节字符
func (k *keyReader) readRune(first byte) keyEvent {
	width := 2
	if first&0xf0 == 0xe0 {
		width = 3
	} else if first&0xf8 == 0xf0 {
		width = 4
	}
	buf := make([]byte, 0, width)
	buf = append(buf, first)
	for len(buf) < width {
		next, ok := k.next(escDelay)
		if !ok {
			break
		}
		buf = append(buf, next)
	}
	char, _ := utf8.DecodeRune(buf)
	return keyEvent{Kind: keyRune, Rune: char}
}

// readSequence 解析 CSI / SS3 序列
func (k *keyReader) readSequence() keyEvent {
	var params strings.Builder
	for {
		next, ok := k.next(escDelay)
		if !ok {
			return keyEvent{Kind: keyEsc}
		}
		if next >= 0x40 && next <= 0x7e {
			if next == '~' && params.String() == "200" {
				return k.readPaste()
			}
			return decodeCSI(params.String(), next)
		}
		// 参数串不会很长，兜底防止异常终端把界面卡死
		if params.Len() < 32 {
			params.WriteByte(next)
		}
	}
}

// decodeCSI 把参数串 + 终止符翻译成按键
func decodeCSI(params string, final byte) keyEvent {
	// 带修饰键的方向键：1;3 是 Alt，1;5 是 Ctrl，1;9 是 iTerm 的 Option
	if params == "1;3" || params == "1;5" || params == "1;9" {
		switch final {
		case 'D':
			return keyEvent{Kind: keyWordLeft}
		case 'C':
			return keyEvent{Kind: keyWordRight}
		}
	}
	switch final {
	case 'A':
		return keyEvent{Kind: keyUp}
	case 'B':
		return keyEvent{Kind: keyDown}
	case 'C':
		return keyEvent{Kind: keyRight}
	case 'D':
		return keyEvent{Kind: keyLeft}
	case 'H':
		return keyEvent{Kind: keyHome}
	case 'F':
		return keyEvent{Kind: keyEnd}
	case 'Z':
		return keyEvent{Kind: keyShiftTab}
	case 'u':
		// kitty 键盘协议：13;2u 是 Shift+Enter
		if params == "13;2" {
			return keyEvent{Kind: keyNewline}
		}
		return keyEvent{Kind: keyUnknown}
	case '~':
		switch params {
		case "1", "7":
			return keyEvent{Kind: keyHome}
		case "4", "8":
			return keyEvent{Kind: keyEnd}
		case "3":
			return keyEvent{Kind: keyDelete}
		case "5":
			return keyEvent{Kind: keyPageUp}
		case "6":
			return keyEvent{Kind: keyPageDown}
		case "13;2", "27;2;13":
			// xterm modifyOtherKeys 下的 Shift+Enter
			return keyEvent{Kind: keyNewline}
		}
		return keyEvent{Kind: keyUnknown}
	case 'M', 'm':
		if !strings.HasPrefix(params, "<") {
			return keyEvent{Kind: keyUnknown}
		}
		return keyEvent{Kind: keyMouse, Mouse: parseSGRMouse(params, final == 'm')}
	}
	return keyEvent{Kind: keyUnknown}
}

// readPaste 读取括号粘贴内容直到 \x1b[201~；中途输入断开或超出上限时返回已读到的部分
//
// 粘贴的换行必须原样保留：没有括号粘贴时每个换行都会被当成回车，一段多行文本会被拆成好几条消息发出去
func (k *keyReader) readPaste() keyEvent {
	const terminator = "\x1b[201~"
	buf := make([]byte, 0, 256)
	for {
		char, ok := k.next(time.Second)
		if !ok {
			break
		}
		if len(buf) < maxPasteBytes {
			buf = append(buf, char)
		}
		if char == '~' && len(buf) >= len(terminator) && string(buf[len(buf)-len(terminator):]) == terminator {
			buf = buf[:len(buf)-len(terminator)]
			break
		}
	}
	text := strings.ReplaceAll(string(buf), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return keyEvent{Kind: keyPaste, Text: strings.ToValidUTF8(text, "\uFFFD")}
}

// parseSGRMouse 解析 \x1b[<b;x;yM/m
func parseSGRMouse(params string, release bool) mouseEvent {
	fields := strings.Split(strings.TrimPrefix(params, "<"), ";")
	if len(fields) != 3 {
		return mouseEvent{}
	}
	button, _ := strconv.Atoi(fields[0])
	x, _ := strconv.Atoi(fields[1])
	y, _ := strconv.Atoi(fields[2])

	event := mouseEvent{X: x, Y: y, Press: !release}
	if button&64 != 0 {
		// 64 上滚、65 下滚；横向滚动不处理
		if button&1 == 0 {
			event.Wheel = -1
		} else {
			event.Wheel = 1
		}
	}
	return event
}

// next 读下一个字节；timeout>0 时超时返回 false
func (k *keyReader) next(timeout time.Duration) (byte, bool) {
	if timeout <= 0 {
		char, ok := <-k.bytes
		return char, ok
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case char, ok := <-k.bytes:
		return char, ok
	case <-timer.C:
		return 0, false
	}
}

// screen 全屏界面：进入备用缓冲区、隐藏光标、开启鼠标上报
type screen struct {
	out  *os.File
	fd   int
	size *term.State
}

// newScreen 切到 raw 模式并进入备用缓冲区（Enter alt screen and raw mode）
func newScreen(in, out *os.File) (*screen, error) {
	state, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return nil, err
	}
	s := &screen{out: out, fd: int(in.Fd()), size: state}
	// 备用缓冲区：退出后终端恢复到进入前的画面，不污染聊天记录
	// 1000/1006：上报按键与 SGR 坐标，标签栏才能真的用鼠标点
	fmt.Fprint(out, "\x1b[?1049h\x1b[?25l\x1b[?1000h\x1b[?1006h\x1b[2J\x1b[H")
	return s, nil
}

// close 恢复终端：关鼠标、显光标、退回主缓冲区
func (s *screen) close() {
	if s == nil {
		return
	}
	fmt.Fprint(s.out, "\x1b[?1000l\x1b[?1006l\x1b[?25h\x1b[?1049l")
	_ = term.Restore(s.fd, s.size)
}

// dimensions 终端宽高；拿不到时按 80x24 兜底
func (s *screen) dimensions() (int, int) {
	width, height, err := term.GetSize(int(s.out.Fd()))
	if err != nil || width <= 0 || height <= 0 {
		return 80, 24
	}
	if width < 40 {
		width = 40
	}
	if height < 12 {
		height = 12
	}
	return width, height
}

// draw 整屏重绘：逐行清尾，避免上一帧的残影
func (s *screen) draw(lines []string) {
	_, height := s.dimensions()
	var builder strings.Builder
	builder.WriteString("\x1b[H")
	for index := 0; index < height; index++ {
		if index < len(lines) {
			builder.WriteString(lines[index])
		}
		builder.WriteString("\x1b[K")
		if index < height-1 {
			builder.WriteString("\r\n")
		}
	}
	builder.WriteString("\x1b[J")
	fmt.Fprint(s.out, builder.String())
}

// textWidth 终端显示宽度：中文按两列算，否则标签栏的鼠标命中范围会偏
func textWidth(text string) int {
	return runewidth.StringWidth(text)
}

// clipWidth 按显示宽度截断并补省略号
func clipWidth(text string, max int) string {
	if max <= 0 {
		return ""
	}
	if runewidth.StringWidth(text) <= max {
		return text
	}
	if max == 1 {
		return "…"
	}
	var builder strings.Builder
	used := 0
	for _, char := range text {
		width := runewidth.RuneWidth(char)
		if used+width > max-1 {
			break
		}
		builder.WriteRune(char)
		used += width
	}
	return builder.String() + "…"
}

// padWidth 右侧补空格到固定宽度（按显示宽度对齐）
func padWidth(text string, width int) string {
	gap := width - textWidth(text)
	if gap <= 0 {
		return text
	}
	return text + strings.Repeat(" ", gap)
}
