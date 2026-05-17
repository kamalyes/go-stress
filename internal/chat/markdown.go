/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\chat\markdown.go
 * @Description: 用 glamour + chroma 渲染模型返回的 Markdown（标题/列表/表格/高亮代码）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/ansi"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/x/term"
	"github.com/muesli/termenv"
)

const (
	// markdownMaxWidth 渲染宽带上限：终端再宽也不该拉成一行长文
	markdownMaxWidth = 96
	// markdownMinWidth 低于此宽度就不再折行，交给终端自己处理
	markdownMinWidth = 40
)

// markdownRenderer 包住 glamour 的渲染器
type markdownRenderer struct {
	renderer *glamour.TermRenderer
}

// newMarkdownRenderer 构造渲染器；width 为终端列数，0 表示未知
func newMarkdownRenderer(width int, truecolor bool) (*markdownRenderer, error) {
	if width <= 0 {
		width = 80
	}
	width -= 4 // 两侧各留两格缩进
	if width < markdownMinWidth {
		width = markdownMinWidth
	}
	if width > markdownMaxWidth {
		width = markdownMaxWidth
	}

	// 强制色深：glamour 默认探测的是 stdout，而这里可能写往别的 fd
	profile := termenv.ANSI256
	if truecolor {
		profile = termenv.TrueColor
	}

	renderer, err := glamour.NewTermRenderer(
		glamour.WithStyles(chatMarkdownStyle()),
		glamour.WithWordWrap(width),
		glamour.WithColorProfile(profile),
	)
	if err != nil {
		return nil, err
	}
	return &markdownRenderer{renderer: renderer}, nil
}

// render 渲染一段 Markdown；失败时退回原文，宁可难看也不能吞内容
func (m *markdownRenderer) render(source string) string {
	if m == nil || strings.TrimSpace(source) == "" {
		return ""
	}
	rendered, err := m.renderer.Render(source)
	if err != nil {
		return source
	}
	return rendered
}

// terminalWidth 取终端列数；拿不到时返回 0（调用方回落到默认宽度）
func terminalWidth(out io.Writer) int {
	file, ok := out.(*os.File)
	if !ok {
		return 0
	}
	width, _, err := term.GetSize(file.Fd())
	if err != nil || width <= 0 {
		return 0
	}
	return width
}

// chatMarkdownStyle 基于 glamour 的暗色样式，换成与 REPL 一致的珊瑚橙色板
//
// 默认的 H1 是黄底黑字、代码块是中性灰底，跟界面对不上；
// 这里把标题压成「橙 → 粉 → 紫」三级，代码块去掉底色，避免浅色终端刺眼
func chatMarkdownStyle() ansi.StyleConfig {
	orange := "#D97757"
	peach := "#F2A28A"
	pink := "#E38FB6"
	purple := "#A78BFA"
	soft := "#D6DAE2"
	faint := "#8A8F98"
	enabled := true
	zero := uint(0)

	style := styles.DarkStyleConfig

	style.Document = ansi.StyleBlock{
		StylePrimitive: ansi.StylePrimitive{Color: &soft},
		Margin:         &zero,
	}
	style.Paragraph = ansi.StyleBlock{
		StylePrimitive: ansi.StylePrimitive{Color: &soft},
	}
	style.Heading = ansi.StyleBlock{
		StylePrimitive: ansi.StylePrimitive{Color: &orange, Bold: &enabled, BlockSuffix: "\n"},
	}
	style.H1 = ansi.StyleBlock{StylePrimitive: ansi.StylePrimitive{Color: &orange, Bold: &enabled}}
	style.H2 = ansi.StyleBlock{StylePrimitive: ansi.StylePrimitive{Color: &pink, Bold: &enabled}}
	style.H3 = ansi.StyleBlock{StylePrimitive: ansi.StylePrimitive{Color: &purple, Bold: &enabled}}
	style.H4 = ansi.StyleBlock{StylePrimitive: ansi.StylePrimitive{Color: &soft, Bold: &enabled}}
	style.H5 = style.H4
	style.H6 = style.H4

	style.Strong = ansi.StylePrimitive{Bold: &enabled}
	style.Emph = ansi.StylePrimitive{Italic: &enabled, Color: &soft}
	style.Code = ansi.StyleBlock{StylePrimitive: ansi.StylePrimitive{Color: &peach}}
	style.Link = ansi.StylePrimitive{Color: &orange, Underline: &enabled}
	style.LinkText = ansi.StylePrimitive{Color: &orange}
	style.HorizontalRule = ansi.StylePrimitive{Color: &faint}
	style.Item = ansi.StylePrimitive{BlockPrefix: "• "}

	style.CodeBlock = ansi.StyleCodeBlock{
		StyleBlock: ansi.StyleBlock{
			StylePrimitive: ansi.StylePrimitive{Color: &soft},
			Margin:         &zero,
		},
		Chroma: chatChroma(orange, peach, pink, purple, soft, faint),
	}
	return style
}

// chatChroma 在 glamour 默认色板基础上换成同一套主色
//
// 只替换指针字段：结构体是浅拷贝，指向的字符串仍是全局默认值，
// 这样不会把 glamour 的包级样式改脏
func chatChroma(orange, peach, pink, purple, soft, faint string) *ansi.Chroma {
	source := styles.DarkStyleConfig.CodeBlock.Chroma
	if source == nil {
		return nil
	}
	palette := *source

	palette.Text = ansi.StylePrimitive{Color: &soft}
	palette.Comment = ansi.StylePrimitive{Color: &faint}
	palette.Keyword = ansi.StylePrimitive{Color: &purple}
	palette.KeywordReserved = ansi.StylePrimitive{Color: &pink}
	palette.KeywordType = ansi.StylePrimitive{Color: &pink}
	palette.Name = ansi.StylePrimitive{Color: &soft}
	palette.NameTag = ansi.StylePrimitive{Color: &pink}
	palette.NameAttribute = ansi.StylePrimitive{Color: &peach}
	palette.NameConstant = ansi.StylePrimitive{Color: &orange}
	palette.NameFunction = ansi.StylePrimitive{Color: &peach}
	palette.LiteralString = ansi.StylePrimitive{Color: &peach}
	palette.LiteralNumber = ansi.StylePrimitive{Color: &orange}
	palette.Operator = ansi.StylePrimitive{Color: &faint}
	palette.Punctuation = ansi.StylePrimitive{Color: &faint}
	// 暖色底纹：代码块靠背景撑成一张卡片，和正文拉开层次
	codeBackground := "#2B2422"
	palette.Background = ansi.StylePrimitive{BackgroundColor: &codeBackground}

	return &palette
}
