/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 16:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 16:00:00
 * @FilePath: \go-stress\internal\chat\repl_render.go
 * @Description: 流式回答渲染：段落、Markdown 与代码高亮
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/kamalyes/go-stress/internal/assistant"
)

// streamRenderer 把流式文本按行渲染：有颜色时交给 glamour 渲染 Markdown，
// 无颜色时退到轻量缩进输出（管道日志里不能出现转义序列）
type streamRenderer struct {
	out    io.Writer
	color  bool
	theme  theme
	inCode bool
	// codeLang 当前代码块语言，用于决定是否做键名高亮（仅无颜色路径）
	codeLang string
	partial  string
	// md Markdown 渲染器；nil 表示走轻量路径
	md *markdownRenderer
	// mdBuf 待渲染的 Markdown 片段：按段落/代码块整块交给 glamour，
	// 因为它不支持增量渲染，逐 token 调用会重复输出
	mdBuf []string
	// inReasoning 上一条输出是推理片段时，正文开始前补一个空行，
	// 免得灰色推理与正式回答黏在一起
	inReasoning bool
	mu          sync.Mutex
}

func newStreamRenderer(out io.Writer, color bool) *streamRenderer {
	renderer := &streamRenderer{out: out, color: color, theme: newTheme(color)}
	if !color {
		return renderer
	}
	if md, err := newMarkdownRenderer(terminalWidth(out), renderer.theme.truecolor); err == nil {
		renderer.md = md
	}
	return renderer
}

// reasoning 渲染推理片段：整行灰色斜体，与正文区分
func (r *streamRenderer) reasoning(delta string) {
	if delta == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inReasoning = true
	// 推理是草稿：模型常在每句之间留空行，这里把连续空行压掉，
	// 灰色的思考块才不会占掉大半屏
	text := delta
	for strings.Contains(text, "\n\n") {
		text = strings.ReplaceAll(text, "\n\n", "\n")
	}
	fmt.Fprintf(r.out, "%s", r.theme.italic(r.theme.dim(strings.ReplaceAll(text, "\n", "\n  "))))
}

func (r *streamRenderer) write(delta string) {
	if delta == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	// 推理片段之后的正文另起一段：两者视觉上同属「模型输出」，
	// 但混在一起会让读者分不清哪句是结论
	if r.inReasoning {
		r.inReasoning = false
		// 一个换行只够结束推理行，再补一个才是空行
		fmt.Fprint(r.out, "\n\n")
	}

	r.partial += delta
	for {
		index := strings.IndexByte(r.partial, '\n')
		if index < 0 {
			return
		}
		line := r.partial[:index]
		r.partial = r.partial[index+1:]
		r.line(line)
	}
}

func (r *streamRenderer) line(line string) {
	if r.md != nil {
		r.markdownLine(line)
		return
	}

	trimmed := strings.TrimSpace(line)

	if strings.HasPrefix(trimmed, "```") {
		r.inCode = !r.inCode
		if r.inCode {
			language := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
			if language == "" {
				language = "code"
			}
			r.codeLang = strings.ToLower(language)
			fmt.Fprintf(r.out, "%s\n", r.theme.accentBold("  ┌─ "+language))
			return
		}
		r.codeLang = ""
		fmt.Fprintf(r.out, "%s\n", r.theme.accentBold("  └─"))
		return
	}

	if r.inCode {
		fmt.Fprintf(r.out, "%s%s\n", r.theme.dim("  │ "), r.highlightCode(line))
		return
	}
	if trimmed == "" {
		fmt.Fprintln(r.out)
		return
	}
	fmt.Fprintf(r.out, "  %s\n", line)
}

// closeParagraph 收尾最后一行（可能没有换行），并保证与后续输出隔开
func (r *streamRenderer) closeParagraph() {
	r.mu.Lock()
	defer r.mu.Unlock()

	// 推理片段是流式写的、没有收尾换行；若下一条是工具行，必须先断行，
	// 否则会出现「推理…  ⏺ stress_capabilities」粘在同一行
	if r.inReasoning {
		r.inReasoning = false
		fmt.Fprint(r.out, "\n")
		if len(r.mdBuf) == 0 && r.partial == "" && !r.inCode {
			return
		}
	}
	if r.md != nil {
		if r.partial != "" {
			r.markdownLine(r.partial)
			r.partial = ""
		}
		r.inCode = false
		r.flushMarkdown()
		return
	}
	if r.partial != "" {
		if r.inCode {
			fmt.Fprintf(r.out, "%s%s", r.theme.dim("  │ "), r.highlightCode(r.partial))
		} else {
			fmt.Fprintf(r.out, "  %s", r.partial)
		}
		r.partial = ""
	}
	if r.inCode {
		r.inCode = false
		fmt.Fprintf(r.out, "\n%s\n", r.theme.accent("  └─"))
		return
	}
	fmt.Fprintln(r.out)
}

// markdownLine 累积一行 Markdown，凑够一个完整段落或代码块再整体渲染
//
// glamour 只支持整段渲染，逐 token 调用会把已经输出的内容重复一遍；
// 因此按「空行 / 代码围栏 / 标题 / 超长段落」切块
func (r *streamRenderer) markdownLine(line string) {
	trimmed := strings.TrimSpace(line)

	if strings.HasPrefix(trimmed, "```") {
		if !r.inCode {
			r.flushMarkdown()
			r.inCode = true
			r.mdBuf = append(r.mdBuf, line)
			return
		}
		r.mdBuf = append(r.mdBuf, line)
		r.inCode = false
		r.flushMarkdownCode()
		return
	}

	if r.inCode {
		r.mdBuf = append(r.mdBuf, line)
		// 超长代码块先渲染一段，避免整块内容长时间不出现
		if len(r.mdBuf) >= 60 {
			r.flushMarkdownCode()
		}
		return
	}

	if trimmed == "" {
		r.flushMarkdown()
		return
	}

	r.mdBuf = append(r.mdBuf, line)
	// 标题单独成块；长段落也先渲染，不然首屏要等很久
	if strings.HasPrefix(trimmed, "#") || len(r.mdBuf) >= 24 {
		r.flushMarkdown()
	}
}

// flushMarkdown 渲染普通段落，并统一缩进两格对齐工具行
func (r *streamRenderer) flushMarkdown() {
	r.flushMarkdownBlock(false)
}

// flushMarkdownCode 渲染完整代码块：保留 glamour 的背景填充，像一张卡片
func (r *streamRenderer) flushMarkdownCode() {
	r.flushMarkdownBlock(true)
}

func (r *streamRenderer) flushMarkdownBlock(code bool) {
	if len(r.mdBuf) == 0 {
		return
	}
	source := strings.Join(r.mdBuf, "\n")
	r.mdBuf = r.mdBuf[:0]

	rendered := strings.Trim(r.md.render(source), "\n")
	if rendered == "" {
		return
	}
	for _, line := range strings.Split(rendered, "\n") {
		if code {
			// 代码块靠背景色撑成整块，空行也要保留背景填充
			fmt.Fprintf(r.out, "  %s\n", line)
			continue
		}
		// glamour 会按渲染宽度补齐行尾，普通段落要削掉，否则复制会带一堆空格
		line = trimBlankANSI(line)
		if line == "" {
			fmt.Fprintln(r.out)
			continue
		}
		fmt.Fprintf(r.out, "  %s\n", line)
	}
	// 段落之间留一个空行，和工具行、下一步输出隔开；
	// 纯正文段落之间只留一个换行——模型爱把每句话单独成段，
	// 每段后面都空一行，一屏只能看到几行字，读起来很累
	if !denseBlock(source) || code {
		fmt.Fprintln(r.out)
	}
}

// denseBlock 判断这个块是否属于「纯正文」：没有标题、列表与代码
//
// 这类块在流式输出里往往只有一两行，块间再空行会把回答拉得很长
func denseBlock(source string) bool {
	for _, line := range strings.Split(source, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "- ") ||
			strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "• ") ||
			strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, ">") {
			return false
		}
		if index := strings.IndexByte(trimmed, '.'); index > 0 {
			if _, err := strconv.Atoi(trimmed[:index]); err == nil {
				return false
			}
		}
	}
	return true
}

// trimBlankANSI 削掉行尾空白与不可见的转义序列
//
// glamour 会按渲染宽度在行尾补白，且补白前后都夹着颜色码，
// 只 TrimRight(" ") 削不干净；必须连尾部 SGR 一起剥掉再补回 reset
func trimBlankANSI(line string) string {
	for {
		trimmed := strings.TrimRight(line, " ")
		if index := ansiSuffixIndex(trimmed); index >= 0 {
			line = trimmed[:index]
			continue
		}
		if trimmed == line {
			break
		}
		line = trimmed
	}
	if line == "" {
		return ""
	}
	return line + ansiReset
}

// ansiSuffixIndex 返回行尾 SGR 序列的起始下标；没有则 -1
func ansiSuffixIndex(line string) int {
	if !strings.HasSuffix(line, "m") {
		return -1
	}
	index := strings.LastIndex(line, "\x1b[")
	if index < 0 {
		return -1
	}
	for _, char := range line[index+2 : len(line)-1] {
		if (char < '0' || char > '9') && char != ';' && char != ':' {
			return -1
		}
	}
	return index
}

// highlightCode 给 YAML/JSON 的键名上色，让代码块一眼能看出结构
//
// 只处理「缩进 + 键: 值」这种最常见形态；其余语法原样用灰度输出——
// 宁可少上色，也不要把缩进和引号弄乱，毕竟这段文本会被直接复制去执行
func (r *streamRenderer) highlightCode(line string) string {
	if !r.theme.enabled {
		return line
	}
	switch r.codeLang {
	case "yaml", "yml", "json", "jsonc":
	default:
		return r.theme.dim(line)
	}

	indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	rest := strings.TrimLeft(line, " \t")
	dash := ""
	if strings.HasPrefix(rest, "- ") {
		dash = "- "
		rest = strings.TrimSpace(rest[2:])
	}
	colon := strings.IndexByte(rest, ':')
	if colon <= 0 {
		return r.theme.dim(line)
	}
	key := rest[:colon]
	if strings.ContainsAny(key, " \t#") {
		return r.theme.dim(line)
	}
	return r.theme.dim(indent+dash) + r.theme.accent(key+":") + r.theme.dim(rest[colon+1:])
}

// footerLine 结束摘要：数字提亮、量词压暗，tokens 单独用强调色
func footerLine(t theme, event assistant.Event) string {
	segments := []string{
		t.strong(strconv.Itoa(event.Steps)) + t.dim(" 步"),
		t.strong(strconv.Itoa(event.ToolCalls)) + t.dim(" 次工具"),
	}
	if event.Usage != nil && event.Usage.TotalTokens > 0 {
		segments = append(segments, t.accent(thousands(event.Usage.TotalTokens))+t.dim(" tokens"))
	}
	return strings.Join(segments, t.dim(" · "))
}

// thousands 给 token 数加千分位：四位数一眼才能读出量级
func thousands(value int) string {
	text := strconv.Itoa(value)
	prefix := ""
	if strings.HasPrefix(text, "-") {
		prefix, text = "-", text[1:]
	}
	var builder strings.Builder
	for index, char := range text {
		if index > 0 && (len(text)-index)%3 == 0 {
			builder.WriteByte(',')
		}
		builder.WriteRune(char)
	}
	return prefix + builder.String()
}
