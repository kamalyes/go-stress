/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\pdf.go
 * @Description: PDF 绘制原语：页面、文字、表格
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// PDF 版面与配色常量
const (
	pdfPageWidth    = 595.28
	pdfPageHeight   = 841.89
	pdfMarginX      = 42.0
	pdfMarginTop    = 56.0
	pdfMarginBottom = 52.0
)

// pdfColor PDF 颜色（0-1 浮点）
type pdfColor struct {
	r, g, b float64
}

var (
	pdfNavy      = pdfColor{0.086, 0.196, 0.310}
	pdfBlue      = pdfColor{0.114, 0.306, 0.537}
	pdfAccent    = pdfColor{0.851, 0.620, 0.239}
	pdfInk       = pdfColor{0.122, 0.161, 0.212}
	pdfMuted     = pdfColor{0.392, 0.455, 0.545}
	pdfLineColor = pdfColor{0.804, 0.835, 0.875}
	pdfLightFill = pdfColor{0.945, 0.961, 0.980}
	pdfHeadFill  = pdfColor{0.863, 0.902, 0.945}
	pdfZebraFill = pdfColor{0.976, 0.980, 0.988}
	pdfWhite     = pdfColor{1, 1, 1}
	pdfCoverSub  = pdfColor{0.835, 0.882, 0.925}
	pdfGreen     = pdfColor{0.086, 0.396, 0.204}
	pdfGreenBg   = pdfColor{0.863, 0.988, 0.906}
	pdfRed       = pdfColor{0.600, 0.106, 0.106}
	pdfRedBg     = pdfColor{0.996, 0.886, 0.886}
)

func (c pdfColor) fill() string {
	return fmt.Sprintf("%.3f %.3f %.3f rg", c.r, c.g, c.b)
}

func (c pdfColor) stroke() string {
	return fmt.Sprintf("%.3f %.3f %.3f RG", c.r, c.g, c.b)
}

// pdfPage 单页内容流
type pdfPage struct {
	content strings.Builder
}

// pdfDoc PDF 文档构建器：以 top-down 坐标排版，输出时转换为 PDF 坐标
type pdfDoc struct {
	pages        []*pdfPage
	page         *pdfPage
	width        float64
	height       float64
	marginX      float64
	marginTop    float64
	marginBottom float64
	y            float64
	s            reportStrings
	report       *statistics.Report
	opts         Options
}

func (d *pdfDoc) contentWidth() float64 {
	return d.width - 2*d.marginX
}

func (d *pdfDoc) emit(format string, args ...any) {
	fmt.Fprintf(&d.page.content, format, args...)
	d.page.content.WriteByte('\n')
}

// newPage 新建页面并重置光标
func (d *pdfDoc) newPage() {
	page := &pdfPage{}
	d.pages = append(d.pages, page)
	d.page = page
	d.y = d.marginTop
}

// ensureSpace 剩余空间不足时自动换页
func (d *pdfDoc) ensureSpace(height float64) {
	if d.page == nil {
		d.newPage()
		return
	}
	if d.y+height > d.height-d.marginBottom {
		d.newPage()
	}
}

// rect 绘制矩形（可填充、可描边）
func (d *pdfDoc) rect(x, top, w, h float64, fill, stroke *pdfColor) {
	if w <= 0 || h <= 0 {
		return
	}
	y := d.height - top - h
	d.emit("q")
	if fill != nil {
		d.emit("%s", fill.fill())
		d.emit("%.2f %.2f %.2f %.2f re f", x, y, w, h)
	}
	if stroke != nil {
		d.emit("%s 0.6 w %.2f %.2f %.2f %.2f re S", stroke.stroke(), x, y, w, h)
	}
	d.emit("Q")
}

// line 绘制线段
func (d *pdfDoc) line(x1, top1, x2, top2 float64, color pdfColor, width float64) {
	y1 := d.height - top1
	y2 := d.height - top2
	d.emit("q %s %.2f w %.2f %.2f m %.2f %.2f l S Q", color.stroke(), width, x1, y1, x2, y2)
}

// pdfHex UTF-16BE 十六进制字符串，配合 UniGB-UCS2-H 编码输出中文
func pdfHex(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r > 0xFFFF {
			r -= 0x10000
			hi := 0xD800 + (r >> 10)
			lo := 0xDC00 + (r & 0x3FF)
			fmt.Fprintf(&b, "%04X%04X", hi, lo)
			continue
		}
		fmt.Fprintf(&b, "%04X", r)
	}
	return b.String()
}

// pdfGlyphReplacer 替换标准中文字体里易缺字的符号
var pdfGlyphReplacer = strings.NewReplacer(
	"·", " | ",
	"•", "-",
	"–", "-",
	"—", "-",
	"→", "->",
)

// pdfSafeText 输出前替换缺字字符
func pdfSafeText(text string) string {
	return pdfGlyphReplacer.Replace(text)
}

// pdfRuneAdvance 单字符宽度估算（单位 em）
func pdfRuneAdvance(r rune) float64 {
	switch {
	case r == '\t':
		return 2
	case r >= 0x2E80:
		return 1
	case r == ' ':
		return 0.32
	case strings.ContainsRune("ilI.,:;'|!()[]{}/\\", r):
		return 0.32
	default:
		return 0.56
	}
}

func pdfTextWidth(text string, size float64) float64 {
	width := 0.0
	for _, r := range pdfSafeText(text) {
		width += pdfRuneAdvance(r) * size
	}
	return width
}

// wrapPDFText 按宽度折行（中英文混排按字符宽度估算）
func wrapPDFText(text string, maxWidth, size float64, maxLines int) []string {
	text = pdfSafeText(strings.ReplaceAll(text, "\r", ""))
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		if para == "" {
			lines = append(lines, "")
			continue
		}
		var cur strings.Builder
		curWidth := 0.0
		for _, r := range para {
			advance := pdfRuneAdvance(r) * size
			if curWidth+advance > maxWidth && cur.Len() > 0 {
				lines = append(lines, cur.String())
				cur.Reset()
				curWidth = 0
			}
			cur.WriteRune(r)
			curWidth += advance
		}
		lines = append(lines, cur.String())
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = fitPDFLine(lines[maxLines-1]+"…", maxWidth, size)
	}
	return lines
}

// fitPDFLine 截断单行并追加省略号
func fitPDFLine(line string, maxWidth, size float64) string {
	ellipsis := "…"
	if pdfTextWidth(line, size) <= maxWidth {
		return line
	}
	runes := []rune(line)
	for len(runes) > 0 {
		runes = runes[:len(runes)-1]
		candidate := string(runes) + ellipsis
		if pdfTextWidth(candidate, size) <= maxWidth {
			return candidate
		}
	}
	return ellipsis
}

// text 在指定位置绘制文本（top 为文字顶部）
func (d *pdfDoc) text(x, top, size float64, color pdfColor, text string) {
	if text == "" {
		return
	}
	text = pdfSafeText(text)
	baseline := d.height - (top + size*0.82)
	d.emit("BT /F1 %.2f Tf %s 1 0 0 1 %.2f %.2f Tm <%s> Tj ET", size, color.fill(), x, baseline, pdfHex(text))
}

func (d *pdfDoc) textRight(xRight, top, size float64, color pdfColor, text string) {
	d.text(xRight-pdfTextWidth(text, size), top, size, color, text)
}

// heading 一级标题：左侧色条 + 下划线
func (d *pdfDoc) heading(text string) {
	if d.y > d.marginTop {
		d.y += 10
	}
	// 预留标题 + 表头 + 首行的空间，避免标题孤立在页尾
	d.ensureSpace(96)
	d.rect(d.marginX, d.y+2, 4, 16, &pdfNavy, nil)
	d.text(d.marginX+12, d.y, 14.5, pdfNavy, text)
	d.line(d.marginX, d.y+26, d.width-d.marginX, d.y+26, pdfLineColor, 0.7)
	d.y += 38
}

// subheading 二级标题
func (d *pdfDoc) subheading(text string) {
	d.ensureSpace(26)
	d.text(d.marginX, d.y, 10.2, pdfBlue, text)
	d.y += 17
}

// paragraph 正文段落，自动折行与分页
func (d *pdfDoc) paragraph(text, colorName string) {
	color := pdfInk
	if colorName == "muted" {
		color = pdfMuted
	}
	for _, line := range wrapPDFText(text, d.contentWidth(), 9.5, 0) {
		d.ensureSpace(14)
		d.text(d.marginX, d.y, 9.5, color, line)
		d.y += 14.5
	}
	d.y += 4
}

// bullets 项目符号列表
func (d *pdfDoc) bullets(items []string) {
	const indent = 14.0
	for _, item := range items {
		lines := wrapPDFText(item, d.contentWidth()-indent, 9.5, 0)
		for i, line := range lines {
			d.ensureSpace(14)
			if i == 0 {
				// 用矢量小方块代替项目符号，避免标准中文字体缺字
				d.rect(d.marginX+2, d.y+4.2, 3.2, 3.2, &pdfBlue, nil)
			}
			d.text(d.marginX+indent, d.y, 9.5, pdfInk, line)
			d.y += 14.5
		}
	}
	d.y += 4
}

// normalizeWeights 归一化列宽权重
func normalizeWeights(weights []float64, columns int) []float64 {
	out := make([]float64, columns)
	sum := 0.0
	for i := 0; i < columns; i++ {
		weight := 1.0
		if i < len(weights) && weights[i] > 0 {
			weight = weights[i]
		}
		out[i] = weight
		sum += weight
	}
	for i := range out {
		out[i] /= sum
	}
	return out
}

// table 通用表格：支持表头、斑马纹、首列底色与自动分页重复表头
func (d *pdfDoc) table(headers []string, rows [][]string, weights []float64, header bool, labelCol bool, fontSize float64) {
	if len(rows) == 0 && len(headers) == 0 {
		return
	}
	columns := len(headers)
	for _, row := range rows {
		if len(row) > columns {
			columns = len(row)
		}
	}
	if columns == 0 {
		return
	}
	ratio := normalizeWeights(weights, columns)
	widths := make([]float64, columns)
	for i, r := range ratio {
		widths[i] = d.contentWidth() * r
	}
	lineH := fontSize * 1.4
	padX, padY := 5.0, 4.5
	maxCellLines := 7
	wrapRow := func(row []string) ([][]string, float64) {
		cells := make([][]string, columns)
		maxLines := 1
		for c := 0; c < columns; c++ {
			value := ""
			if c < len(row) {
				value = row[c]
			}
			lines := wrapPDFText(value, widths[c]-2*padX, fontSize, maxCellLines)
			if len(lines) == 0 {
				lines = []string{""}
			}
			cells[c] = lines
			if len(lines) > maxLines {
				maxLines = len(lines)
			}
		}
		return cells, float64(maxLines)*lineH + 2*padY
	}
	drawRow := func(cells [][]string, height float64, fill *pdfColor, labelFill *pdfColor, textColor pdfColor) {
		d.rect(d.marginX, d.y, d.contentWidth(), height, fill, nil)
		if labelFill != nil {
			d.rect(d.marginX, d.y, widths[0], height, labelFill, nil)
		}
		x := d.marginX
		for c, lines := range cells {
			for li, line := range lines {
				d.text(x+padX, d.y+padY+float64(li)*lineH, fontSize, textColor, line)
			}
			x += widths[c]
		}
		d.line(d.marginX, d.y, d.marginX+d.contentWidth(), d.y, pdfLineColor, 0.5)
		d.line(d.marginX, d.y+height, d.marginX+d.contentWidth(), d.y+height, pdfLineColor, 0.5)
		x = d.marginX
		d.line(x, d.y, x, d.y+height, pdfLineColor, 0.5)
		for c := 0; c < columns; c++ {
			x += widths[c]
			d.line(x, d.y, x, d.y+height, pdfLineColor, 0.5)
		}
		d.y += height
	}
	var headCells [][]string
	headHeight := 0.0
	if header && len(headers) > 0 {
		headCells, headHeight = wrapRow(headers)
		d.ensureSpace(headHeight + lineH*2 + 2*padY)
		drawRow(headCells, headHeight, &pdfHeadFill, nil, pdfNavy)
	}
	d.ensureSpace(lineH + 2*padY)
	for index, row := range rows {
		cells, height := wrapRow(row)
		if d.y+height > d.height-d.marginBottom {
			d.newPage()
			if headCells != nil {
				drawRow(headCells, headHeight, &pdfHeadFill, nil, pdfNavy)
			}
		}
		fill := pdfWhite
		if index%2 == 1 {
			fill = pdfZebraFill
		}
		var labelFill *pdfColor
		if labelCol {
			labelFill = &pdfLightFill
		}
		drawRow(cells, height, &fill, labelFill, pdfInk)
	}
	d.y += 12
}

// kvTable 键值对表格
func (d *pdfDoc) kvTable(rows []kvPair) {
	if len(rows) == 0 {
		return
	}
	data := make([][]string, 0, len(rows))
	for _, row := range rows {
		data = append(data, []string{row.Label, row.Value})
	}
	d.table(nil, data, []float64{0.28, 0.72}, false, true, 8.8)
}
