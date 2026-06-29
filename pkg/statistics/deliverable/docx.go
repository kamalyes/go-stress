/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\docx.go
 * @Description: 交付报告 Word 版生成
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// docxBuilder 最小可用的 OOXML 文档构建器
//
// 只依赖 archive/zip 与字符串模板：不引入第三方文档库，保持 CGO_ENABLED=0 可构建
//
// [EN] Minimal OOXML builder using only archive/zip and string templates.
type docxBuilder struct {
	body    strings.Builder
	strings reportStrings
	title   string
}

// addParagraph 追加普通段落（支持换行）
//
// [EN] Appends a normal paragraph, splitting on newlines.
func (d *docxBuilder) addParagraph(text string) {
	d.body.WriteString("<w:p>")
	for index, line := range strings.Split(text, "\n") {
		if index > 0 {
			d.body.WriteString("<w:r><w:br/></w:r>")
		}
		d.body.WriteString(`<w:r><w:t xml:space="preserve">` + statistics.XMLEscape(line) + `</w:t></w:r>`)
	}
	d.body.WriteString("</w:p>")
}

// addStyled 追加带样式的段落
//
// [EN] Appends a paragraph with a style id.
func (d *docxBuilder) addStyled(style, text string) {
	d.body.WriteString(`<w:p><w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>` +
		`<w:r><w:t xml:space="preserve">` + statistics.XMLEscape(text) + `</w:t></w:r></w:p>`)
}

// addPageBreak 追加分页符
//
// [EN] Appends a page break.
func (d *docxBuilder) addPageBreak() {
	d.body.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
}

// addTOC 追加目录域（Word 打开后右键更新即可生成页码）
//
// [EN] Appends a TOC field; Word updates page numbers on demand.
func (d *docxBuilder) addTOC() {
	d.body.WriteString(`<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r>` +
		`<w:r><w:instrText xml:space="preserve">TOC \o "1-3" \h \z \u</w:instrText></w:r>` +
		`<w:r><w:fldChar w:fldCharType="separate"/></w:r>` +
		`<w:r><w:t xml:space="preserve">` + statistics.XMLEscape(d.strings.UpdateTOC) + `</w:t></w:r>` +
		`<w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`)
}

// addTable 追加表格：第一行为表头，带底色与边框
//
// [EN] Appends a table whose first row is a shaded header.
func (d *docxBuilder) addTable(rows [][]string) {
	d.addTableStyled(rows, true, "")
}

// addMetaTable 追加键值信息表：首列浅色底
//
// [EN] Appends a key/value metadata table with a shaded label column.
func (d *docxBuilder) addMetaTable(rows [][]string) {
	d.addTableStyled(rows, false, "F1F5F9")
}

// addTableStyled 追加表格实现
//
// [EN] Shared table renderer with header shading and cell padding.
func (d *docxBuilder) addTableStyled(rows [][]string, header bool, firstColFill string) {
	if len(rows) == 0 {
		return
	}
	columns := 0
	for _, row := range rows {
		if len(row) > columns {
			columns = len(row)
		}
	}
	if columns == 0 {
		columns = 1
	}
	colWidths := make([]int, columns)
	if columns == 2 && !header && firstColFill != "" {
		// 键值表：标签列窄、内容列宽
		colWidths[0], colWidths[1] = 2600, 6400
	} else {
		colWidth := 9000 / columns
		for i := range colWidths {
			colWidths[i] = colWidth
		}
	}
	d.body.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="9000" w:type="dxa"/>` +
		`<w:tblBorders><w:top w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:left w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:bottom w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:right w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:insideH w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:insideV w:val="single" w:sz="4" w:color="CBD5E1"/></w:tblBorders>` +
		`<w:tblLayout w:type="fixed"/>` +
		`<w:tblCellMar><w:top w:w="90" w:type="dxa"/><w:left w:w="120" w:type="dxa"/>` +
		`<w:bottom w:w="90" w:type="dxa"/><w:right w:w="120" w:type="dxa"/></w:tblCellMar></w:tblPr>`)
	d.body.WriteString("<w:tblGrid>")
	for i := 0; i < columns; i++ {
		d.body.WriteString(`<w:gridCol w:w="` + fmt.Sprintf("%d", colWidths[i]) + `"/>`)
	}
	d.body.WriteString("</w:tblGrid>")
	for rowIndex, row := range rows {
		isHeader := header && rowIndex == 0
		d.body.WriteString("<w:tr>")
		if isHeader {
			d.body.WriteString("<w:trPr><w:tblHeader/><w:cantSplit/></w:trPr>")
		}
		for col := 0; col < columns; col++ {
			cell := ""
			if col < len(row) {
				cell = row[col]
			}
			fill := ""
			if isHeader {
				fill = "DCE6F1"
			} else if col == 0 && firstColFill != "" {
				fill = firstColFill
			}
			d.body.WriteString(`<w:tc><w:tcPr><w:tcW w:w="` + fmt.Sprintf("%d", colWidths[col]) + `" w:type="dxa"/>`)
			if fill != "" {
				d.body.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + fill + `"/>`)
			}
			d.body.WriteString("</w:tcPr><w:p><w:pPr><w:spacing w:before=\"30\" w:after=\"30\"/></w:pPr>")
			if isHeader {
				d.body.WriteString(`<w:r><w:rPr><w:b/><w:color w:val="16324F"/><w:sz w:val="19"/></w:rPr><w:t xml:space="preserve">` + statistics.XMLEscape(cell) + `</w:t></w:r>`)
			} else if col == 0 && firstColFill != "" {
				d.body.WriteString(`<w:r><w:rPr><w:b/><w:color w:val="334155"/><w:sz w:val="19"/></w:rPr><w:t xml:space="preserve">` + statistics.XMLEscape(cell) + `</w:t></w:r>`)
			} else {
				d.body.WriteString(`<w:r><w:rPr><w:sz w:val="19"/></w:rPr><w:t xml:space="preserve">` + statistics.XMLEscape(cell) + `</w:t></w:r>`)
			}
			d.body.WriteString("</w:p></w:tc>")
		}
		d.body.WriteString("</w:tr>")
	}
	d.body.WriteString("</w:tbl>")
	// 表格后补一个空段落，避免两张表粘连
	d.body.WriteString("<w:p/>")
}

// addBanner 追加结论横幅：通过/未通过用不同底色
//
// [EN] Appends a verdict banner with status-specific fill color.
func (d *docxBuilder) addBanner(text, status string) {
	fill, color := "F1F5F9", "334155"
	switch status {
	case "pass":
		fill, color = "DCFCE7", "166534"
	case "fail":
		fill, color = "FEE2E2", "991B1B"
	}
	d.body.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="9000" w:type="dxa"/>` +
		`<w:tblBorders><w:top w:val="single" w:sz="4" w:color="` + color + `"/>` +
		`<w:left w:val="single" w:sz="4" w:color="` + color + `"/>` +
		`<w:bottom w:val="single" w:sz="4" w:color="` + color + `"/>` +
		`<w:right w:val="single" w:sz="4" w:color="` + color + `"/></w:tblBorders>` +
		`<w:tblLayout w:type="fixed"/>` +
		`<w:tblCellMar><w:top w:w="160" w:type="dxa"/><w:left w:w="200" w:type="dxa"/>` +
		`<w:bottom w:w="160" w:type="dxa"/><w:right w:w="200" w:type="dxa"/></w:tblCellMar></w:tblPr>` +
		`<w:tblGrid><w:gridCol w:w="9000"/></w:tblGrid><w:tr><w:tc><w:tcPr><w:tcW w:w="9000" w:type="dxa"/>` +
		`<w:shd w:val="clear" w:color="auto" w:fill="` + fill + `"/></w:tcPr><w:p>` +
		`<w:pPr><w:spacing w:before="40" w:after="40"/></w:pPr>` +
		`<w:r><w:rPr><w:b/><w:color w:val="` + color + `"/><w:sz w:val="22"/></w:rPr>` +
		`<w:t xml:space="preserve">` + statistics.XMLEscape(text) + `</w:t></w:r></w:p></w:tc></w:tr></w:tbl><w:p/>`)
}

// BuildDocx 生成 docx 报告字节
//
// 结构：封面 → 目录 → 摘要 → 目标闸门 → 核心指标 → 错误统计 → 失败证据 → 修复建议 → 附录；
// 页脚带页码域
//
// [EN] Builds the docx bytes: cover, TOC, summary, goal, metrics, errors, evidence, advice, appendix.
func BuildDocx(report *statistics.Report, opts Options) ([]byte, error) {
	if report == nil {
		return nil, fmt.Errorf("报告为空")
	}
	lang, s := stringsFor(opts.Language)
	title := s.Title
	d := &docxBuilder{strings: s, title: title}

	// 封面
	d.addStyled("Title", title)
	d.addStyled("Subtitle", s.CoverSubtitle)
	d.addParagraph("")
	verdictText, verdictStatus := reportVerdict(report, s)
	goalText := goalStatusLabel(report.Goal, s)
	if report.Goal != nil && report.Goal.Summary != "" {
		goalText += s.Colon + report.Goal.Summary
	}
	d.addBanner(verdictText+" · "+goalText, verdictStatus)
	d.addMetaTable([][]string{
		{s.Project, fallbackText(opts.Project, "-")},
		{s.Issuer, fallbackText(opts.Issuer, "-")},
		{s.Operator, fallbackText(opts.Operator, "-")},
		{s.GeneratedAt, time.Now().Format("2006-01-02 15:04:05")},
		{"RunID", fallbackText(report.RunID, "-")},
		{s.ModeLabel, modeDisplay(report, s)},
	})
	d.addPageBreak()
	d.addStyled("Heading1", s.TOCHeading)
	d.addTOC()
	d.addPageBreak()

	// 摘要结论
	d.addStyled("Heading1", s.Summary)
	d.addParagraph(s.GoalSection + s.Colon + goalText)
	d.addParagraph(fmt.Sprintf("%s%s%d    %s%s%.2f%%    %s%s%.2f    %s%s%s",
		s.TotalRequests, s.Colon, report.TotalRequests, s.SuccessRate, s.Colon, report.SuccessRate,
		s.QPS, s.Colon, report.QPS, s.P95, s.Colon, report.P95Latency))
	if narrative := narrativeFor(lang, report); narrative != nil {
		d.addStyled("Heading2", s.NarrativeSection)
		d.addParagraph(narrative.Headline)
		for _, item := range narrative.Findings {
			d.addParagraph("• " + s.NarrativeFinding + s.Colon + item)
		}
		for _, item := range narrative.Attribution {
			d.addParagraph("• " + s.NarrativeCause + s.Colon + item)
		}
		for _, item := range narrative.Actions {
			d.addParagraph("• " + s.NarrativeAction + s.Colon + item)
		}
	}

	// 执行环境与配置
	d.addStyled("Heading1", s.ExecutionSection)
	execRows := make([][]string, 0)
	for _, row := range executionRows(report, s) {
		execRows = append(execRows, []string{row.Label, row.Value})
	}
	d.addMetaTable(execRows)

	// 目标闸门
	if report.Goal != nil && len(report.Goal.Criteria) > 0 {
		d.addStyled("Heading1", s.GoalSection)
		rows := [][]string{{s.Metric, s.Condition, s.Actual, s.Verdict}}
		for _, item := range report.Goal.Criteria {
			verdict := s.Passed
			if !item.Passed {
				verdict = s.Failed
			}
			rows = append(rows, []string{item.Metric, item.Condition, fmt.Sprintf("%.2f", item.Actual), verdict})
		}
		d.addTable(rows)
	}

	// 核心指标
	d.addStyled("Heading1", s.MetricsSection)
	metricRows := [][]string{
		{s.Metric, s.Actual},
		{s.TotalRequests, fmt.Sprintf("%d", report.TotalRequests)},
		{s.FailedRequests, fmt.Sprintf("%d", report.FailedRequests)},
		{s.SuccessRate, fmt.Sprintf("%.2f%%", report.SuccessRate)},
		{s.AvgLatency, report.AvgLatency.String()},
		{s.P95, report.P95Latency.String()},
		{s.P99, report.P99Latency.String()},
		{s.QPS, fmt.Sprintf("%.2f", report.QPS)},
		{s.Duration, report.TotalTime.String()},
	}
	for _, row := range apdexRows(report, s) {
		metricRows = append(metricRows, []string{row.Label, row.Value})
	}
	d.addTable(metricRows)

	// 延迟分布
	d.addStyled("Heading1", s.LatencySection)
	latRows := make([][]string, 0)
	for _, row := range latencyRows(report, s) {
		latRows = append(latRows, []string{row.Label, row.Value})
	}
	d.addMetaTable(latRows)

	// 接口统计明细
	if len(report.APIStats) > 0 {
		d.addStyled("Heading1", s.APISection)
		rows := [][]string{apiStatHeaders(s)}
		rows = append(rows, apiStatRows(report, s, 50)...)
		d.addTable(rows)
	}

	// 状态码分布
	if rows := statusCodeRows(report, s); len(rows) > 0 {
		d.addStyled("Heading1", s.StatusSection)
		table := [][]string{{s.StatusCodeLabel, s.Count, s.ShareLabel}}
		table = append(table, rows...)
		d.addTable(table)
	}

	// 错误统计
	if len(report.ErrorGroups) > 0 || len(report.Errors) > 0 {
		d.addStyled("Heading1", s.ErrorsSection)
		rows := [][]string{{s.Error, s.Count, s.Example}}
		if len(report.ErrorGroups) > 0 {
			for _, group := range report.ErrorGroups {
				rows = append(rows, []string{group.Pattern, fmt.Sprintf("%d", group.Count), statistics.TruncateRunes(group.Example, 80)})
			}
		} else {
			for msg, count := range report.Errors {
				rows = append(rows, []string{statistics.TruncateRunes(msg, 80), fmt.Sprintf("%d", count), "-"})
			}
		}
		d.addTable(rows)
	}

	// 失败证据
	if len(report.FailureSamples) > 0 {
		d.addStyled("Heading1", s.Evidence)
		limit := len(report.FailureSamples)
		if limit > 5 {
			limit = 5
		}
		for index := 0; index < limit; index++ {
			sample := report.FailureSamples[index]
			d.addStyled("Heading2", fmt.Sprintf("#%d %s %s", index+1, sample.Method, sample.URL))
			d.addParagraph(fmt.Sprintf(s.EvidenceLine,
				sample.StatusCode, sample.Duration, fallbackText(sample.TraceID, "-")))
			if sample.ErrorMsg != "" {
				d.addParagraph(s.Error + s.Colon + sample.ErrorMsg)
			}
			if failed := statistics.FailedVerifications(sample); len(failed) > 0 {
				d.addParagraph(s.AssertFailed + s.Colon + failed[0].Message)
			}
			if sample.Curl != "" {
				d.addParagraph(s.ReproCommand + strings.TrimSpace(s.Colon))
				d.addParagraph(sample.Curl)
			}
		}
	}

	// 修复建议
	d.addStyled("Heading1", s.Advice)
	for _, item := range recommendations(report, s) {
		d.addParagraph("• " + item)
	}

	// 附录
	d.addStyled("Heading1", s.Appendix)
	d.addParagraph(fmt.Sprintf("RunID%s%s%s%s%s%s%s%s%s%d",
		s.Colon, fallbackText(report.RunID, "-"), s.FieldSep,
		s.ProtocolLabel, s.Colon, fallbackText(report.Protocol, "-"), s.FieldSep,
		s.ConcurrencyLabel, s.Colon, report.Concurrency))

	documentXML := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" ` +
		`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><w:body>` +
		d.body.String() +
		`<w:sectPr><w:footerReference w:type="default" r:id="rId2"/>` +
		`<w:pgSz w:w="11906" w:h="16838"/>` +
		`<w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr>` +
		`</w:body></w:document>`

	files := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
			`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
			`<Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>` +
			`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>` +
			`<Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>` +
			`</Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>` +
			`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/>` +
			`</Relationships>`,
		"word/_rels/document.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/>` +
			`</Relationships>`,
		"word/document.xml": documentXML,
		"word/styles.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
			`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Microsoft YaHei"/><w:color w:val="1F2937"/><w:sz w:val="21"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="100" w:line="276" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
			`<w:style w:type="paragraph" w:styleId="Normal" w:default="1"><w:name w:val="Normal"/></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:pPr><w:jc w:val="center"/><w:spacing w:before="1800" w:after="180"/></w:pPr><w:rPr><w:b/><w:color w:val="16324F"/><w:sz w:val="56"/></w:rPr></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Subtitle"><w:name w:val="Subtitle"/><w:pPr><w:jc w:val="center"/><w:spacing w:after="480"/></w:pPr><w:rPr><w:color w:val="64748B"/><w:sz w:val="24"/></w:rPr></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:pPr><w:spacing w:before="420" w:after="180"/><w:pBdr><w:bottom w:val="single" w:sz="8" w:space="4" w:color="16324F"/></w:pBdr><w:outlineLvl w:val="0"/></w:pPr><w:rPr><w:b/><w:color w:val="16324F"/><w:sz w:val="30"/></w:rPr></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:pPr><w:spacing w:before="260" w:after="120"/><w:outlineLvl w:val="1"/></w:pPr><w:rPr><w:b/><w:color w:val="1D4E89"/><w:sz w:val="24"/></w:rPr></w:style>` +
			`</w:styles>`,
		"word/footer1.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
			`<w:p><w:pPr><w:jc w:val="center"/></w:pPr>` +
			`<w:r><w:rPr><w:color w:val="64748B"/></w:rPr><w:t xml:space="preserve">` + statistics.XMLEscape(s.PageFooter) + ` · </w:t></w:r>` +
			`<w:r><w:fldChar w:fldCharType="begin"/></w:r>` +
			`<w:r><w:instrText xml:space="preserve">PAGE</w:instrText></w:r>` +
			`<w:r><w:fldChar w:fldCharType="end"/></w:r>` +
			`<w:r><w:rPr><w:color w:val="64748B"/></w:rPr><w:t xml:space="preserve"> / </w:t></w:r>` +
			`<w:r><w:fldChar w:fldCharType="begin"/></w:r>` +
			`<w:r><w:instrText xml:space="preserve">NUMPAGES</w:instrText></w:r>` +
			`<w:r><w:fldChar w:fldCharType="end"/></w:r></w:p></w:ftr>`,
		"docProps/core.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" ` +
			`xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" ` +
			`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
			`<dc:title>` + statistics.XMLEscape(title) + `</dc:title>` +
			`<dc:creator>` + statistics.XMLEscape(fallbackText(opts.Operator, "go-stress")) + `</dc:creator>` +
			`</cp:coreProperties>`,
		"docProps/app.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties">` +
			`<Application>go-stress</Application></Properties>`,
	}

	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	order := []string{
		"[Content_Types].xml", "_rels/.rels", "word/_rels/document.xml.rels",
		"word/document.xml", "word/styles.xml", "word/footer1.xml",
		"docProps/core.xml", "docProps/app.xml",
	}
	for _, name := range order {
		writer, err := archive.Create(name)
		if err != nil {
			return nil, fmt.Errorf("写入 docx 失败: %w", err)
		}
		if _, err := writer.Write([]byte(files[name])); err != nil {
			return nil, fmt.Errorf("写入 docx 内容失败: %w", err)
		}
	}
	if err := archive.Close(); err != nil {
		return nil, fmt.Errorf("打包 docx 失败: %w", err)
	}
	return buf.Bytes(), nil
}
