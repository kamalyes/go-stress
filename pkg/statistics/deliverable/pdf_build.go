/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\pdf_build.go
 * @Description: 交付报告 PDF 版生成
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// cover 封面：深色页头、结论横幅、核心指标卡片与报告信息
func (d *pdfDoc) cover(report *statistics.Report, opts Options) {
	d.newPage()
	d.rect(0, 0, d.width, 252, &pdfNavy, nil)
	d.rect(0, 252, d.width, 5, &pdfAccent, nil)
	d.text(48, 62, 8.2, pdfCoverSub, "GO-STRESS  ·  PERFORMANCE TEST REPORT")
	d.text(48, 104, 27, pdfWhite, d.s.Title)
	d.text(48, 154, 11.5, pdfCoverSub, d.s.CoverSubtitle)
	d.text(48, 204, 8.5, pdfCoverSub, fmt.Sprintf("RunID  %s", fallbackText(report.RunID, "-")))
	d.text(340, 204, 8.5, pdfCoverSub, "Generated  "+time.Now().Format("2006-01-02 15:04"))

	d.y = 288
	verdict, status := reportVerdict(report, d.s)
	fg, bg := pdfMuted, pdfLightFill
	switch status {
	case "pass":
		fg, bg = pdfGreen, pdfGreenBg
	case "fail":
		fg, bg = pdfRed, pdfRedBg
	}
	bannerText := verdict
	if report.Goal != nil && report.Goal.Summary != "" {
		bannerText += "  ·  " + report.Goal.Summary
	}
	d.rect(d.marginX, d.y, d.contentWidth(), 40, &bg, nil)
	d.rect(d.marginX, d.y, 4, 40, &fg, nil)
	d.text(d.marginX+16, d.y+11, 12.5, fg, bannerText)
	d.y += 56

	workers := report.Concurrency
	if report.Execution != nil && report.Execution.WorkerCount > 0 {
		workers = report.Execution.WorkerCount
	}
	cards := []struct{ label, value string }{
		{d.s.TotalRequests, fmt.Sprintf("%d", report.TotalRequests)},
		{d.s.SuccessRate, fmt.Sprintf("%.2f%%", report.SuccessRate)},
		{d.s.QPS, fmt.Sprintf("%.2f", report.QPS)},
		{d.s.P95, report.P95Latency.String()},
		{d.s.FailedRequests, fmt.Sprintf("%d", report.FailedRequests)},
		{d.s.AvgLatency, report.AvgLatency.String()},
		{d.s.P99, report.P99Latency.String()},
		{d.s.WorkersLabel, fmt.Sprintf("%d", workers)},
	}
	const gap = 10.0
	cardW := (d.contentWidth() - 3*gap) / 4
	const cardH = 64.0
	for i, card := range cards {
		col := i % 4
		row := i / 4
		x := d.marginX + float64(col)*(cardW+gap)
		top := d.y + float64(row)*(cardH+gap)
		d.rect(x, top, cardW, cardH, &pdfWhite, &pdfLineColor)
		d.rect(x, top, cardW, 2.5, &pdfBlue, nil)
		d.text(x+10, top+12, 7.2, pdfMuted, card.label)
		valueSize := 14.0
		if pdfTextWidth(card.value, valueSize) > cardW-20 {
			valueSize = 10.5
		}
		d.text(x+10, top+30, valueSize, pdfNavy, card.value)
	}
	d.y += 2*(cardH+gap) + 14

	d.kvTable([]kvPair{
		{Label: d.s.Project, Value: fallbackText(opts.Project, "-")},
		{Label: d.s.Issuer, Value: fallbackText(opts.Issuer, "-")},
		{Label: d.s.Operator, Value: fallbackText(opts.Operator, "-")},
		{Label: d.s.GeneratedAt, Value: time.Now().Format("2006-01-02 15:04:05")},
		{Label: d.s.ModeLabel, Value: modeDisplay(report, d.s)},
	})
	d.newPage()
}

// finishFrames 为除封面外的页面绘制页眉页脚与页码
func (d *pdfDoc) finishFrames() {
	total := len(d.pages)
	for index, page := range d.pages {
		d.page = page
		if index == 0 {
			continue
		}
		d.line(d.marginX, 34, d.width-d.marginX, 34, pdfLineColor, 0.5)
		d.text(d.marginX, 20, 7.5, pdfMuted, d.s.Title)
		runID := fallbackText(d.report.RunID, "")
		right := fmt.Sprintf("%s · %s", d.s.PageFooter, runID)
		d.textRight(d.width-d.marginX, 20, 7.5, pdfMuted, right)
		d.line(d.marginX, d.height-36, d.width-d.marginX, d.height-36, pdfLineColor, 0.5)
		d.text(d.marginX, d.height-27, 7.5, pdfMuted, time.Now().Format("2006-01-02 15:04"))
		d.textRight(d.width-d.marginX, d.height-27, 7.5, pdfMuted, fmt.Sprintf("%d / %d", index+1, total))
	}
}

// render 组装 PDF 对象、交叉引用表与 trailer
func (d *pdfDoc) render() []byte {
	pageObjectID := func(index int) int { return 7 + index*2 }
	kids := make([]string, 0, len(d.pages))
	for i := range d.pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", pageObjectID(i)))
	}
	now := time.Now()
	creation := now.Format("D:20060102150405+08'00'")
	titleHex := "<FEFF" + pdfHex(d.s.Title) + ">"
	creatorHex := "<FEFF" + pdfHex(fallbackText(d.opts.Operator, "go-stress")) + ">"

	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(d.pages)),
		"<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UCS2-H /DescendantFonts [4 0 R] >>",
		"<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light " +
			"/CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 2 >> " +
			"/FontDescriptor 5 0 R /DW 1000 /W [1 95 500] >>",
		"<< /Type /FontDescriptor /FontName /STSong-Light /Flags 6 " +
			"/FontBBox [-25 -254 1000 880] /ItalicAngle 0 /Ascent 880 /Descent -120 /CapHeight 880 /StemV 80 >>",
		fmt.Sprintf("<< /Title %s /Creator %s /Producer (go-stress) /CreationDate (%s) >>", titleHex, creatorHex, creation),
	}
	for index, page := range d.pages {
		content := page.content.String()
		contentID := pageObjectID(index) + 1
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>",
				d.width, d.height, contentID),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		)
	}

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(objects)+1)
	for i, body := range objects {
		offsets[i+1] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xrefOffset := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for i := 1; i <= len(objects); i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 6 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset)
	return out.Bytes()
}

// BuildPDF 生成专业排版的 PDF 交付报告
//
// [EN] Builds a professionally laid out PDF deliverable report.
func BuildPDF(report *statistics.Report, opts Options) ([]byte, error) {
	if report == nil {
		return nil, fmt.Errorf("报告为空")
	}
	lang, s := stringsFor(opts.Language)
	d := &pdfDoc{
		width:        pdfPageWidth,
		height:       pdfPageHeight,
		marginX:      pdfMarginX,
		marginTop:    pdfMarginTop,
		marginBottom: pdfMarginBottom,
		s:            s,
		report:       report,
		opts:         opts,
	}
	d.cover(report, opts)

	// 摘要结论
	d.heading(s.Summary)
	verdict, _ := reportVerdict(report, s)
	goalText := goalStatusLabel(report.Goal, s)
	if report.Goal != nil && report.Goal.Summary != "" {
		goalText += s.Colon + report.Goal.Summary
	}
	d.paragraph(s.GoalSection+s.Colon+goalText, "")
	d.bullets([]string{
		fmt.Sprintf(s.TotalWithRate, s.TotalRequests, report.TotalRequests, s.SuccessRate, report.SuccessRate),
		fmt.Sprintf("%s%s%.2f  ·  %s%s%s  ·  %s%s%s  ·  %s%s%s", s.QPS, s.Colon, report.QPS, s.P95, s.Colon, report.P95Latency,
			s.P99, s.Colon, report.P99Latency, s.Duration, s.Colon, report.TotalTime),
		s.Verdict + s.Colon + verdict,
	})
	if narrative := narrativeFor(lang, report); narrative != nil {
		d.subheading(s.NarrativeSection)
		d.paragraph(narrative.Headline, "")
		items := make([]string, 0, len(narrative.Findings)+len(narrative.Attribution)+len(narrative.Actions))
		for _, item := range narrative.Findings {
			items = append(items, s.NarrativeFinding+s.Colon+item)
		}
		for _, item := range narrative.Attribution {
			items = append(items, s.NarrativeCause+s.Colon+item)
		}
		for _, item := range narrative.Actions {
			items = append(items, s.NarrativeAction+s.Colon+item)
		}
		if len(items) > 0 {
			d.bullets(items)
		}
	}

	// 执行环境与配置
	d.heading(s.ExecutionSection)
	d.kvTable(executionRows(report, s))

	// 目标闸门
	if report.Goal != nil && len(report.Goal.Criteria) > 0 {
		d.heading(s.GoalSection)
		rows := make([][]string, 0, len(report.Goal.Criteria))
		for _, item := range report.Goal.Criteria {
			verdictText := s.Passed
			if !item.Passed {
				verdictText = s.Failed
			}
			rows = append(rows, []string{item.Metric, item.Condition, fmt.Sprintf("%.2f", item.Actual), verdictText})
		}
		d.table([]string{s.Metric, s.Condition, s.Actual, s.Verdict}, rows, []float64{0.36, 0.28, 0.16, 0.20}, true, false, 8.6)
	}

	// 核心指标
	d.heading(s.MetricsSection)
	d.kvTable(append([]kvPair{
		{Label: s.TotalRequests, Value: fmt.Sprintf("%d", report.TotalRequests)},
		{Label: s.FailedRequests, Value: fmt.Sprintf("%d", report.FailedRequests)},
		{Label: s.SuccessRate, Value: fmt.Sprintf("%.2f%%", report.SuccessRate)},
		{Label: s.AvgLatency, Value: report.AvgLatency.String()},
		{Label: s.P95, Value: report.P95Latency.String()},
		{Label: s.P99, Value: report.P99Latency.String()},
		{Label: s.QPS, Value: fmt.Sprintf("%.2f", report.QPS)},
		{Label: s.Duration, Value: report.TotalTime.String()},
	}, apdexRows(report, s)...))

	// 延迟分布
	d.heading(s.LatencySection)
	d.kvTable(latencyRows(report, s))

	// 接口统计明细
	if len(report.APIStats) > 0 {
		d.heading(s.APISection)
		d.table(apiStatHeaders(s), apiStatRows(report, s, 50),
			[]float64{0.27, 0.08, 0.10, 0.08, 0.10, 0.09, 0.10, 0.09, 0.09}, true, false, 7.2)
	}

	// 状态码分布
	if rows := statusCodeRows(report, s); len(rows) > 0 {
		d.heading(s.StatusSection)
		d.table([]string{s.StatusCodeLabel, s.Count, s.ShareLabel}, rows, []float64{0.4, 0.3, 0.3}, true, false, 8.6)
	}

	// 错误统计
	if len(report.ErrorGroups) > 0 || len(report.Errors) > 0 {
		d.heading(s.ErrorsSection)
		rows := make([][]string, 0, 16)
		if len(report.ErrorGroups) > 0 {
			for _, group := range report.ErrorGroups {
				rows = append(rows, []string{group.Pattern, fmt.Sprintf("%d", group.Count), statistics.TruncateRunes(group.Example, 80)})
				if len(rows) >= 20 {
					break
				}
			}
		} else {
			keys := make([]string, 0, len(report.Errors))
			for msg := range report.Errors {
				keys = append(keys, msg)
			}
			sort.SliceStable(keys, func(i, j int) bool { return report.Errors[keys[i]] > report.Errors[keys[j]] })
			for _, msg := range keys {
				rows = append(rows, []string{statistics.TruncateRunes(msg, 80), fmt.Sprintf("%d", report.Errors[msg]), "-"})
				if len(rows) >= 20 {
					break
				}
			}
		}
		d.table([]string{s.Error, s.Count, s.Example}, rows, []float64{0.5, 0.14, 0.36}, true, false, 8.2)
	}

	// 失败证据
	if len(report.FailureSamples) > 0 {
		d.heading(s.Evidence)
		limit := len(report.FailureSamples)
		if limit > 3 {
			limit = 3
		}
		for index := 0; index < limit; index++ {
			sample := report.FailureSamples[index]
			d.subheading(fmt.Sprintf("#%d  %s %s", index+1, sample.Method, sample.URL))
			d.paragraph(fmt.Sprintf(s.EvidenceLine,
				sample.StatusCode, sample.Duration, fallbackText(sample.TraceID, "-")), "")
			if sample.ErrorMsg != "" {
				d.paragraph(s.Error+s.Colon+sample.ErrorMsg, "")
			}
			if failed := statistics.FailedVerifications(sample); len(failed) > 0 {
				d.paragraph(s.AssertFailed+s.Colon+failed[0].Message, "")
			}
			if sample.Curl != "" {
				d.paragraph(s.ReproCommand+strings.TrimSpace(s.Colon), "muted")
				for _, line := range wrapPDFText(sample.Curl, d.contentWidth()-12, 7.4, 5) {
					d.ensureSpace(13)
					d.rect(d.marginX, d.y-1, d.contentWidth(), 11.5, &pdfLightFill, nil)
					d.text(d.marginX+6, d.y, 7.4, pdfInk, line)
					d.y += 12
				}
				d.y += 4
			}
		}
	}

	// 修复建议
	d.heading(s.Advice)
	d.bullets(recommendations(report, s))

	// 附录
	d.heading(s.Appendix)
	appendix := []string{
		"RunID" + s.Colon + fallbackText(report.RunID, "-"),
		fmt.Sprintf("%s%s%s%s%s%s%d%s%s%s%d", s.ProtocolLabel, s.Colon, fallbackText(report.Protocol, "-"), s.FieldSep,
			s.ConcurrencyLabel, s.Colon, report.Concurrency, s.FieldSep, s.SkippedRequests, s.Colon, report.SkippedRequests),
		s.GeneratedAt + s.Colon + time.Now().Format("2006-01-02 15:04:05") + s.FieldSep + s.GeneratorTool + s.Colon + "go-stress",
	}
	d.bullets(appendix)

	d.finishFrames()
	return d.render(), nil
}
