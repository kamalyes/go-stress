/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\docx_test.go
 * @Description: 测试 deliverable_docx.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// docxParts 解压 docx，返回部件名顺序与内容
func docxParts(t *testing.T, data []byte) ([]string, map[string]string) {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	names := make([]string, 0, len(reader.File))
	files := make(map[string]string, len(reader.File))
	for _, f := range reader.File {
		rc, err := f.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		names = append(names, f.Name)
		files[f.Name] = string(content)
	}
	return names, files
}

// TestDocxBuilderParagraphAndStyled 段落按换行拆 run 并转义，带样式段落写入 pStyle
func TestDocxBuilderParagraphAndStyled(t *testing.T) {
	d := &docxBuilder{}
	d.addParagraph("a<b\nc&d")
	assert.Equal(t, `<w:p><w:r><w:t xml:space="preserve">a&lt;b</w:t></w:r><w:r><w:br/></w:r>`+
		`<w:r><w:t xml:space="preserve">c&amp;d</w:t></w:r></w:p>`, d.body.String())

	d.body.Reset()
	d.addStyled("Heading1", "x>y")
	assert.Equal(t, `<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t xml:space="preserve">x&gt;y</w:t></w:r></w:p>`, d.body.String())

	d.body.Reset()
	d.addPageBreak()
	assert.Equal(t, `<w:p><w:r><w:br w:type="page"/></w:r></w:p>`, d.body.String())
}

// TestDocxBuilderTOC 目录域带提示文案
func TestDocxBuilderTOC(t *testing.T) {
	_, s := stringsFor(LangEn)
	d := &docxBuilder{strings: s}
	d.addTOC()
	out := d.body.String()
	assert.Contains(t, out, `<w:fldChar w:fldCharType="begin"/>`)
	assert.Contains(t, out, `TOC \o "1-3" \h \z \u`)
	assert.Contains(t, out, s.UpdateTOC)
	assert.Contains(t, out, `<w:fldChar w:fldCharType="end"/>`)
}

// TestDocxBuilderTables 表头底色、键值表列宽、短行补空单元、空表不输出
func TestDocxBuilderTables(t *testing.T) {
	d := &docxBuilder{}
	d.addTable(nil)
	assert.Empty(t, d.body.String())

	d.addTable([][]string{{"h1", "h2", "h3"}, {"v1"}})
	out := d.body.String()
	assert.Equal(t, 3, strings.Count(out, `<w:gridCol w:w="3000"/>`))
	assert.Equal(t, 1, strings.Count(out, "<w:tblHeader/>"))
	assert.Equal(t, 3, strings.Count(out, `w:fill="DCE6F1"`))
	assert.Equal(t, 6, strings.Count(out, "<w:tc>"), "短行按最大列数补齐")
	assert.True(t, strings.HasSuffix(out, "</w:tbl><w:p/>"))

	d.body.Reset()
	d.addMetaTable([][]string{{"k", "v&"}})
	out = d.body.String()
	assert.Contains(t, out, `<w:gridCol w:w="2600"/><w:gridCol w:w="6400"/>`)
	assert.Contains(t, out, `w:fill="F1F5F9"`)
	assert.NotContains(t, out, "<w:tblHeader/>")
	assert.Contains(t, out, "v&amp;")

	d.body.Reset()
	d.addTableStyled([][]string{{}}, false, "")
	assert.Contains(t, d.body.String(), `<w:gridCol w:w="9000"/>`, "空行至少一列")
}

// TestDocxBuilderBanner 横幅按状态取色
func TestDocxBuilderBanner(t *testing.T) {
	tests := []struct {
		status, fill, color string
	}{
		{"pass", "DCFCE7", "166534"},
		{"fail", "FEE2E2", "991B1B"},
		{"skipped", "F1F5F9", "334155"},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			d := &docxBuilder{}
			d.addBanner("结论 <x>", tt.status)
			out := d.body.String()
			assert.Contains(t, out, `w:fill="`+tt.fill+`"`)
			assert.Contains(t, out, `<w:color w:val="`+tt.color+`"/>`)
			assert.Contains(t, out, "结论 &lt;x&gt;")
		})
	}
}

// TestBuildDocxReportPackage 部件顺序、核心属性、横幅、错误映射与证据上限
func TestBuildDocxReportPackage(t *testing.T) {
	samples := make([]*types.RequestResult, 6)
	for i := range samples {
		samples[i] = &types.RequestResult{Method: "GET", URL: "http://h/x", StatusCode: 500, Duration: time.Second}
	}
	report := &statistics.Report{
		RunID: "run-docx", TotalRequests: 50, SuccessRate: 100,
		Goal:           &statistics.GoalResult{Status: statistics.GoalStatusMet, Summary: "全部达标"},
		Errors:         map[string]uint64{"conn reset": 4},
		FailureSamples: samples,
		Apdex:          &statistics.ApdexResult{TMs: 200, Score: 1, Satisfied: 50},
	}
	data, err := BuildDocx(report, Options{Language: LangZhTW})
	require.NoError(t, err)
	names, files := docxParts(t, data)
	assert.Equal(t, []string{
		"[Content_Types].xml", "_rels/.rels", "word/_rels/document.xml.rels",
		"word/document.xml", "word/styles.xml", "word/footer1.xml",
		"docProps/core.xml", "docProps/app.xml",
	}, names)

	_, s := stringsFor(LangZhTW)
	core := files["docProps/core.xml"]
	assert.Contains(t, core, "<dc:title>"+s.Title+"</dc:title>")
	assert.Contains(t, core, "<dc:creator>go-stress</dc:creator>")
	assert.Contains(t, files["word/footer1.xml"], s.PageFooter+" · ")
	assert.Contains(t, files["word/footer1.xml"], "NUMPAGES")

	doc := files["word/document.xml"]
	assert.Contains(t, doc, `w:fill="DCFCE7"`, "达标横幅为绿色")
	assert.Contains(t, doc, s.VerdictPass+" · "+s.GoalMet+"：全部达标")
	assert.Contains(t, doc, "conn reset")
	assert.Contains(t, doc, "Apdex")
	assert.Contains(t, doc, "1.00（T=200ms，50/0/0）")
	assert.Contains(t, doc, "run-docx")
	assert.Contains(t, doc, "#5 GET http://h/x")
	assert.NotContains(t, doc, "#6 GET")
	assert.Equal(t, 2, strings.Count(doc, `<w:br w:type="page"/>`))
	assert.Contains(t, doc, `<w:footerReference w:type="default" r:id="rId2"/>`)

	// 执行人写入 creator
	data, err = BuildDocx(&statistics.Report{}, Options{Operator: "张三&李四"})
	require.NoError(t, err)
	_, files = docxParts(t, data)
	assert.Contains(t, files["docProps/core.xml"], "<dc:creator>张三&amp;李四</dc:creator>")
}

// TestBuildDocxLocalizedNoSimplified 英文与繁体 docx 正文不混入简体：目录、证据、附录走文案表
func TestBuildDocxLocalizedNoSimplified(t *testing.T) {
	report := localizedFixtureReport()
	docText := func(lang string) string {
		data, err := BuildDocx(report, Options{Language: lang})
		require.NoError(t, err)
		_, files := docxParts(t, data)
		return files["word/document.xml"]
	}

	en := docText(LangEn)
	assertLocalizedText(t, LangEn, en)
	assert.Contains(t, en, ">Contents<")
	assert.Contains(t, en, "Status 502; duration 1s; trace_id t-1")
	assert.Contains(t, en, "Assertion failed: id mismatch")
	assert.Contains(t, en, "RunID: run-i18n; Protocol: http; Concurrency: 8")

	tw := docText(LangZhTW)
	assertLocalizedText(t, LangZhTW, tw)
	assert.Contains(t, tw, ">目錄<")
	assert.Contains(t, tw, "狀態碼：502；耗時：1s；trace_id：t-1")
	assert.Contains(t, tw, "斷言未通過：id mismatch")
	assert.Contains(t, tw, ">附錄<")
	assert.Contains(t, tw, "RunID：run-i18n；協定：http；併發：8")
	assert.NotContains(t, tw, "結論速覽")

	// 简体带结论速览，目录页标题不再拼接摘要
	cn := docText(LangZhCN)
	assert.Contains(t, cn, ">结论速览<")
	assert.Contains(t, cn, ">目录<")
	assert.NotContains(t, cn, " / 目录")
}
