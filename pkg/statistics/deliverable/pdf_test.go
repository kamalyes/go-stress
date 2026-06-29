/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\pdf_test.go
 * @Description: 测试 deliverable_pdf.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestPDFDoc 标准 A4 版面的空文档
func newTestPDFDoc() *pdfDoc {
	_, s := stringsFor(LangZhCN)
	return &pdfDoc{
		width: pdfPageWidth, height: pdfPageHeight, marginX: pdfMarginX,
		marginTop: pdfMarginTop, marginBottom: pdfMarginBottom, s: s, report: &statistics.Report{},
	}
}

// TestPDFColorOperators 填充与描边颜色指令
func TestPDFColorOperators(t *testing.T) {
	c := pdfColor{1, 0.5, 0}
	assert.Equal(t, "1.000 0.500 0.000 rg", c.fill())
	assert.Equal(t, "1.000 0.500 0.000 RG", c.stroke())
}

// TestPDFHex 基本平面按 4 位十六进制，补充平面转代理对
func TestPDFHex(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"A", "0041"},
		{"中", "4E2D"},
		{"A中", "00414E2D"},
		{"😀", "D83DDE00"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, pdfHex(tt.in), tt.in)
	}
}

// TestPDFSafeText 缺字符号替换
func TestPDFSafeText(t *testing.T) {
	assert.Equal(t, "a | b-c-d-e->f - g", pdfSafeText("a·b–c—d•e→f - g"))
}

// TestPDFRuneAdvanceAndWidth 字符宽度估算
func TestPDFRuneAdvanceAndWidth(t *testing.T) {
	tests := []struct {
		r    rune
		want float64
	}{
		{'\t', 2}, {'中', 1}, {' ', 0.32}, {'i', 0.32}, {'|', 0.32}, {'a', 0.56}, {'W', 0.56},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, pdfRuneAdvance(tt.r), string(tt.r))
	}
	assert.InDelta(t, (1+0.56)*10, pdfTextWidth("中a", 10), 1e-9)
	// 替换后再计宽："→" 变 "->"
	assert.InDelta(t, 0.56*2*10, pdfTextWidth("→", 10), 1e-9)
}

// TestWrapPDFText 按宽折行、保留空段、超行截断加省略号
func TestWrapPDFText(t *testing.T) {
	// 每个汉字宽 10，最大宽 30 => 每行 3 字
	assert.Equal(t, []string{"一二三", "四五"}, wrapPDFText("一二三四五", 30, 10, 0))
	assert.Equal(t, []string{"ab", "", "c"}, wrapPDFText("ab\r\n\nc", 100, 10, 0))
	lines := wrapPDFText("一二三四五六七八九", 30, 10, 2)
	require.Len(t, lines, 2)
	assert.Equal(t, "一二三", lines[0])
	assert.True(t, strings.HasSuffix(lines[1], "…"))
	assert.LessOrEqual(t, pdfTextWidth(lines[1], 10), 30.0)
	// 单字宽于行宽也至少放一个字，不死循环
	assert.Equal(t, []string{"中", "文"}, wrapPDFText("中文", 5, 10, 0))
}

// TestFitPDFLine 放得下原样返回，放不下截断加省略号
func TestFitPDFLine(t *testing.T) {
	assert.Equal(t, "一二", fitPDFLine("一二", 20, 10))
	assert.Equal(t, "一…", fitPDFLine("一二三", 20, 10))
	assert.Equal(t, "…", fitPDFLine("一二三", 1, 10))
}

// TestNormalizeWeights 缺省与非正权重按 1 计，结果归一
func TestNormalizeWeights(t *testing.T) {
	assert.Equal(t, []float64{0.25, 0.25, 0.5}, normalizeWeights([]float64{1, 0, 2}, 3))
	assert.Equal(t, []float64{0.5, 0.5}, normalizeWeights(nil, 2))
	assert.Equal(t, []float64{1}, normalizeWeights([]float64{3, 9}, 1))
	assert.Empty(t, normalizeWeights(nil, 0))
}

// TestPDFDocPageAndSpace 新页重置光标，空间不足自动换页
func TestPDFDocPageAndSpace(t *testing.T) {
	d := newTestPDFDoc()
	assert.InDelta(t, pdfPageWidth-2*pdfMarginX, d.contentWidth(), 1e-9)
	d.ensureSpace(10)
	require.Len(t, d.pages, 1)
	assert.Equal(t, pdfMarginTop, d.y)

	d.y = pdfPageHeight - pdfMarginBottom - 5
	d.ensureSpace(4)
	assert.Len(t, d.pages, 1)
	d.ensureSpace(6)
	assert.Len(t, d.pages, 2)
	assert.Equal(t, pdfMarginTop, d.y)
}

// TestPDFDocDrawPrimitives 矩形、线段、文本的坐标翻转与指令输出
func TestPDFDocDrawPrimitives(t *testing.T) {
	d := newTestPDFDoc()
	d.height = 100
	d.newPage()
	d.rect(0, 0, 0, 10, &pdfWhite, nil)
	assert.Empty(t, d.page.content.String(), "零宽不绘制")

	d.rect(10, 20, 30, 40, &pdfWhite, &pdfNavy)
	out := d.page.content.String()
	assert.Contains(t, out, "q\n1.000 1.000 1.000 rg\n10.00 40.00 30.00 40.00 re f\n")
	assert.Contains(t, out, "RG 0.6 w 10.00 40.00 30.00 40.00 re S\nQ\n")

	d.page.content.Reset()
	d.line(0, 10, 50, 10, pdfInk, 0.5)
	assert.Contains(t, d.page.content.String(), "0.50 w 0.00 90.00 m 50.00 90.00 l S Q")

	d.page.content.Reset()
	d.text(5, 0, 10, pdfInk, "")
	assert.Empty(t, d.page.content.String())
	d.text(5, 0, 10, pdfInk, "A·")
	assert.Contains(t, d.page.content.String(), "BT /F1 10.00 Tf")
	assert.Contains(t, d.page.content.String(), "1 0 0 1 5.00 91.80 Tm <"+pdfHex("A | ")+"> Tj ET")

	d.page.content.Reset()
	d.textRight(100, 0, 10, pdfInk, "中")
	assert.Contains(t, d.page.content.String(), "1 0 0 1 90.00 ")
}

// TestPDFDocTextBlocks 标题、段落、项目符号推进光标
func TestPDFDocTextBlocks(t *testing.T) {
	d := newTestPDFDoc()
	d.newPage()
	d.heading("标题")
	assert.InDelta(t, pdfMarginTop+38, d.y, 1e-9)
	before := d.y
	d.heading("第二个")
	assert.InDelta(t, before+10+38, d.y, 1e-9)

	before = d.y
	d.subheading("子标题")
	assert.InDelta(t, before+17, d.y, 1e-9)

	before = d.y
	d.paragraph("一行\n两行", "muted")
	assert.InDelta(t, before+2*14.5+4, d.y, 1e-9)
	assert.Contains(t, d.page.content.String(), pdfMuted.fill())

	before = d.y
	d.bullets([]string{"甲", "乙"})
	assert.InDelta(t, before+2*14.5+4, d.y, 1e-9)
}

// TestPDFDocTable 空表不画，跨页时重复表头
func TestPDFDocTable(t *testing.T) {
	d := newTestPDFDoc()
	d.newPage()
	d.table(nil, nil, nil, true, false, 8)
	assert.Empty(t, d.page.content.String())
	d.table([]string{}, [][]string{{}}, nil, true, false, 8)
	assert.Empty(t, d.page.content.String(), "零列不画")

	rows := make([][]string, 120)
	for i := range rows {
		rows[i] = []string{"k", "v"}
	}
	d.table([]string{"表头甲", "表头乙"}, rows, []float64{1, 1}, true, false, 8)
	require.Greater(t, len(d.pages), 1)
	for _, p := range d.pages {
		assert.Contains(t, p.content.String(), pdfHex("表头甲"), "每页都有表头")
	}

	d2 := newTestPDFDoc()
	d2.newPage()
	d2.kvTable(nil)
	assert.Empty(t, d2.page.content.String())
	d2.kvTable([]kvPair{{Label: "键", Value: "值"}})
	out := d2.page.content.String()
	assert.Contains(t, out, pdfHex("键"))
	assert.Contains(t, out, pdfLightFill.fill(), "键列浅色底")
}
