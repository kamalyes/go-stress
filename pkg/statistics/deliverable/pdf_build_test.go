/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\pdf_build_test.go
 * @Description: 测试 deliverable_pdf_build.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pdfStreamPattern 匹配内容流长度与正文
var pdfStreamPattern = regexp.MustCompile(`(?s)<< /Length (\d+) >>\nstream\n(.*?)\nendstream`)

// assertPDFStructure 校验 xref 偏移、startxref、页数与流长度，返回页数
func assertPDFStructure(t *testing.T, data []byte) int {
	t.Helper()
	require.True(t, bytes.HasPrefix(data, []byte("%PDF-1.4\n")))
	require.True(t, bytes.HasSuffix(data, []byte("%%EOF\n")))
	text := string(data)

	// startxref 指向 xref 表
	idx := strings.LastIndex(text, "startxref\n")
	require.Positive(t, idx)
	var xrefAt int
	_, err := fmt.Sscanf(text[idx+len("startxref\n"):], "%d", &xrefAt)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(text[xrefAt:], "xref\n"))

	// xref 条目逐个指向对应对象
	var count int
	_, err = fmt.Sscanf(text[xrefAt:], "xref\n0 %d\n", &count)
	require.NoError(t, err)
	entries := strings.Split(text[xrefAt:], "\n")[2:]
	assert.Equal(t, "0000000000 65535 f ", entries[0])
	for i := 1; i < count; i++ {
		off, err := strconv.Atoi(entries[i][:10])
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(text[off:], fmt.Sprintf("%d 0 obj\n", i)), "对象 %d 偏移错误", i)
	}
	assert.Contains(t, text, fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R /Info 6 0 R >>", count))

	// 每页 2 个对象，固定 6 个
	pages := (count - 1 - 6) / 2
	assert.Equal(t, pages, strings.Count(text, "/Type /Page /Parent 2 0 R"))
	assert.Contains(t, text, fmt.Sprintf("/Count %d >>", pages))

	// 流长度与正文一致
	matches := pdfStreamPattern.FindAllStringSubmatch(text, -1)
	assert.Len(t, matches, pages)
	for _, m := range matches {
		n, _ := strconv.Atoi(m[1])
		assert.Equal(t, n, len(m[2]))
	}
	return pages
}

// TestPDFDocRender 空文档与多页文档的对象表结构
func TestPDFDocRender(t *testing.T) {
	d := newTestPDFDoc()
	d.opts = Options{Operator: "op"}
	d.newPage()
	d.emit("0 0 m")
	d.newPage()
	data := d.render()
	assert.Equal(t, 2, assertPDFStructure(t, data))
	text := string(data)
	assert.Contains(t, text, "/Kids [7 0 R 9 0 R]")
	assert.Contains(t, text, "/Contents 8 0 R")
	assert.Contains(t, text, "/Contents 10 0 R")
	assert.Contains(t, text, "/Title <FEFF"+pdfHex(d.s.Title)+">")
	assert.Contains(t, text, "/Creator <FEFF"+pdfHex("op")+">")
	assert.Contains(t, text, "/MediaBox [0 0 595.28 841.89]")
}

// TestPDFDocCover 封面按结论取色，结束时开新页
func TestPDFDocCover(t *testing.T) {
	tests := []struct {
		name   string
		report *statistics.Report
		fg     pdfColor
	}{
		{"达标", &statistics.Report{Goal: &statistics.GoalResult{Status: statistics.GoalStatusMet, Summary: "ok"}}, pdfGreen},
		{"未达标", &statistics.Report{Goal: &statistics.GoalResult{Status: statistics.GoalStatusUnmet}}, pdfRed},
		{"无闸门", &statistics.Report{}, pdfMuted},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newTestPDFDoc()
			d.cover(tt.report, Options{Project: "项目甲"})
			require.Len(t, d.pages, 2)
			cover := d.pages[0].content.String()
			assert.Contains(t, cover, tt.fg.fill())
			assert.Contains(t, cover, pdfHex(d.s.Title))
			assert.Contains(t, cover, pdfHex("项目甲"))
			assert.Empty(t, d.pages[1].content.String())
		})
	}

	// Worker 卡片优先取执行信息
	d := newTestPDFDoc()
	d.cover(&statistics.Report{Concurrency: 3, Execution: &statistics.ExecutionInfo{WorkerCount: 77}, Goal: &statistics.GoalResult{Status: statistics.GoalStatusMet, Summary: "全过"}}, Options{})
	cover := d.pages[0].content.String()
	assert.Contains(t, cover, pdfHex("77"))
	assert.Contains(t, cover, pdfHex(d.s.VerdictPass+"   |   全过"))
}

// TestPDFDocFinishFrames 封面不加页眉页脚，其余页带页码
func TestPDFDocFinishFrames(t *testing.T) {
	d := newTestPDFDoc()
	d.report = &statistics.Report{RunID: "rid"}
	d.newPage()
	d.newPage()
	d.newPage()
	d.finishFrames()
	assert.Empty(t, d.pages[0].content.String())
	assert.Contains(t, d.pages[1].content.String(), pdfHex("2 / 3"))
	assert.Contains(t, d.pages[2].content.String(), pdfHex("3 / 3"))
	assert.Contains(t, d.pages[1].content.String(), pdfHex(d.s.PageFooter+"  |  rid"))
}

// TestBuildPDFReportStructure 完整报告结构合法，长明细自动分页，英文标题生效
func TestBuildPDFReportStructure(t *testing.T) {
	apis := make([]statistics.APIStat, 80)
	for i := range apis {
		apis[i] = statistics.APIStat{Name: fmt.Sprintf("api-%02d", i), Method: "GET", Requests: uint64(1000 - i)}
	}
	samples := make([]*types.RequestResult, 4)
	for i := range samples {
		samples[i] = &types.RequestResult{Method: "POST", URL: fmt.Sprintf("http://h/%d", i), StatusCode: 500, Curl: "curl http://h"}
	}
	report := &statistics.Report{
		RunID: "pdf-run", TotalRequests: 1000, TotalTime: 10 * time.Second,
		APIStats: apis, FailureSamples: samples,
		Errors:      map[string]uint64{"few": 1, "many": 9},
		StatusCodes: map[int]uint64{200: 990, 500: 10},
	}
	data, err := BuildPDF(report, Options{Language: LangEn, Operator: "ops"})
	require.NoError(t, err)
	pages := assertPDFStructure(t, data)
	assert.GreaterOrEqual(t, pages, 4)

	text := string(data)
	assert.Contains(t, text, pdfHex("Load Test Report"))
	assert.Contains(t, text, pdfHex("api-49"), "接口表最多 50 行")
	assert.NotContains(t, text, pdfHex("api-50"))
	assert.Contains(t, text, pdfHex("#3  POST http://h/2"))
	assert.NotContains(t, text, pdfHex("#4  POST"), "失败证据最多 3 条")
	// 错误映射按次数降序
	assert.Less(t, strings.Index(text, pdfHex("many")), strings.Index(text, pdfHex("few")))
	assert.Contains(t, text, pdfHex(fmt.Sprintf("%d / %d", pages, pages)))
}

// pdfTjPattern 匹配文字绘制指令里的 UTF-16BE 十六进制串
var pdfTjPattern = regexp.MustCompile(`<([0-9A-F]+)> Tj`)

// pdfTexts 取出 PDF 内容流里绘制的全部文字，每段一行
func pdfTexts(t *testing.T, data []byte) string {
	t.Helper()
	var b strings.Builder
	for _, m := range pdfTjPattern.FindAllStringSubmatch(string(data), -1) {
		raw, err := hex.DecodeString(m[1])
		require.NoError(t, err)
		units := make([]uint16, len(raw)/2)
		for i := range units {
			units[i] = uint16(raw[2*i])<<8 | uint16(raw[2*i+1])
		}
		b.WriteString(string(utf16.Decode(units)))
		b.WriteByte('\n')
	}
	return b.String()
}

// TestBuildPDFLocalizedNoSimplified 英文与繁体 PDF 文字不混入简体：结论速览、证据、附录走文案表
func TestBuildPDFLocalizedNoSimplified(t *testing.T) {
	report := localizedFixtureReport()
	pdfText := func(lang string) string {
		data, err := BuildPDF(report, Options{Language: lang})
		require.NoError(t, err)
		return pdfTexts(t, data)
	}

	en := pdfText(LangEn)
	assertLocalizedText(t, LangEn, en)
	assert.Contains(t, en, "Status 502; duration 1s; trace_id t-1")
	assert.Contains(t, en, "Assertion failed: id mismatch")
	assert.Contains(t, en, "Total Requests: 10 (Success Rate 70.00%)")
	assert.Contains(t, en, "Protocol: http; Concurrency: 8; Skipped requests: 1")
	assert.Contains(t, en, "Generated by: go-stress")

	tw := pdfText(LangZhTW)
	assertLocalizedText(t, LangZhTW, tw)
	assert.Contains(t, tw, "失敗證據")
	assert.Contains(t, tw, "狀態碼：502；耗時：1s；trace_id：t-1")
	assert.Contains(t, tw, "斷言未通過：id mismatch")
	assert.Contains(t, tw, "附錄")
	assert.Contains(t, tw, "協定：http；併發：8；跳過請求數：1")
	assert.Contains(t, tw, "產生工具：go-stress")
	assert.NotContains(t, tw, "結論速覽")

	cn := pdfText(LangZhCN)
	assert.Contains(t, cn, "结论速览")
	assert.Contains(t, cn, "归因：", "结论速览带上归因")
}
