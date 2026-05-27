/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable.go
 * @Description: 交付级报告导出：Markdown 与 docx（纯 Go 生成 OOXML，不引入外部运行时）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 报告语言
//
// [EN] Supported report languages.
const (
	ReportLangZhCN = "zh-CN"
	ReportLangZhTW = "zh-TW"
	ReportLangEn   = "en"
)

// 交付产物文件名
//
// [EN] Deliverable artifact names.
const (
	ArtifactMarkdown = "report.md"
	ArtifactDocx     = "report.docx"
)

// DeliverableOptions 交付级报告参数
//
// [EN] Options for deliverable reports.
type DeliverableOptions struct {
	Language string // zh-CN / zh-TW / en
	Project  string // 项目名 | [EN] project name
	Issuer   string // 出具方 | [EN] issuer
	Operator string // 执行人 | [EN] operator
	Logo     string // 预留字段：Logo 文本说明 | [EN] reserved logo label
}

// reportStrings 一份报告的语言文案
//
// [EN] Localized labels of one report.
type reportStrings struct {
	Title          string
	Project        string
	Issuer         string
	Operator       string
	GeneratedAt    string
	Summary        string
	GoalSection    string
	GoalMet        string
	GoalUnmet      string
	GoalSkipped    string
	Metric         string
	Condition      string
	Actual         string
	Verdict        string
	Passed         string
	Failed         string
	MetricsSection string
	TotalRequests  string
	SuccessRate    string
	FailedRequests string
	AvgLatency     string
	P95            string
	P99            string
	QPS            string
	Duration       string
	ErrorsSection  string
	Error          string
	Count          string
	Example        string
	Evidence       string
	ReproCommand   string
	Advice         string
	Appendix       string
	PageFooter     string
	UpdateTOC      string
	NoData         string
}

// stringsFor 取语言文案；未知语言回落到简体中文
//
// [EN] Returns labels for the given language, falling back to zh-CN.
func stringsFor(lang string) (string, reportStrings) {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "en", "en-us", "en-gb":
		return ReportLangEn, reportStrings{
			Title: "Load Test Report", Project: "Project", Issuer: "Issuer", Operator: "Operator",
			GeneratedAt: "Generated At", Summary: "Executive Summary",
			GoalSection: "Goal Gate", GoalMet: "Goal Met", GoalUnmet: "Goal Unmet", GoalSkipped: "Goal Skipped",
			Metric: "Metric", Condition: "Condition", Actual: "Actual", Verdict: "Verdict",
			Passed: "Passed", Failed: "Failed", MetricsSection: "Key Metrics",
			TotalRequests: "Total Requests", SuccessRate: "Success Rate", FailedRequests: "Failed Requests",
			AvgLatency: "Avg Latency", P95: "P95 Latency", P99: "P99 Latency", QPS: "QPS", Duration: "Duration",
			ErrorsSection: "Errors", Error: "Error", Count: "Count", Example: "Example",
			Evidence: "Failure Evidence", ReproCommand: "Reproduction Command",
			Advice: "Recommendations", Appendix: "Appendix", PageFooter: "Load Test Report",
			UpdateTOC: "Right-click to update table of contents", NoData: "No data",
		}
	case "zh-tw", "zh-hant", "zh-hk":
		return ReportLangZhTW, reportStrings{
			Title: "壓測交付報告", Project: "專案", Issuer: "出具方", Operator: "執行人員",
			GeneratedAt: "產生時間", Summary: "摘要結論",
			GoalSection: "目標閘門", GoalMet: "目標達成", GoalUnmet: "目標未達成", GoalSkipped: "未設定目標",
			Metric: "指標", Condition: "條件", Actual: "實際值", Verdict: "結論",
			Passed: "通過", Failed: "未通過", MetricsSection: "核心指標",
			TotalRequests: "總請求數", SuccessRate: "成功率", FailedRequests: "失敗請求數",
			AvgLatency: "平均耗時", P95: "P95 耗時", P99: "P99 耗時", QPS: "QPS", Duration: "測試時長",
			ErrorsSection: "錯誤統計", Error: "錯誤", Count: "次數", Example: "範例",
			Evidence: "失敗證據", ReproCommand: "重現命令",
			Advice: "修復建議", Appendix: "附錄", PageFooter: "壓測交付報告",
			UpdateTOC: "右鍵更新目錄", NoData: "無資料",
		}
	default:
		return ReportLangZhCN, reportStrings{
			Title: "压测交付报告", Project: "项目", Issuer: "出具方", Operator: "执行人",
			GeneratedAt: "生成时间", Summary: "摘要结论",
			GoalSection: "目标闸门", GoalMet: "目标达成", GoalUnmet: "目标未达成", GoalSkipped: "未配置目标",
			Metric: "指标", Condition: "条件", Actual: "实际值", Verdict: "结论",
			Passed: "通过", Failed: "未通过", MetricsSection: "核心指标",
			TotalRequests: "总请求数", SuccessRate: "成功率", FailedRequests: "失败请求数",
			AvgLatency: "平均耗时", P95: "P95 耗时", P99: "P99 耗时", QPS: "QPS", Duration: "测试时长",
			ErrorsSection: "错误统计", Error: "错误", Count: "次数", Example: "示例",
			Evidence: "失败证据", ReproCommand: "复现命令",
			Advice: "修复建议", Appendix: "附录", PageFooter: "压测交付报告",
			UpdateTOC: "右键更新目录", NoData: "暂无数据",
		}
	}
}

// LoadReportFile 从 report.json 读取报告
//
// [EN] Loads a report from report.json.
func LoadReportFile(path string) (*Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取报告失败: %w", err)
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("解析报告失败: %w", err)
	}
	return &report, nil
}

// goalStatusLabel 目标状态文案
//
// [EN] Localized goal status label.
func goalStatusLabel(goal *GoalResult, s reportStrings) string {
	if goal == nil {
		return s.GoalSkipped
	}
	switch goal.Status {
	case GoalStatusMet:
		return s.GoalMet
	case GoalStatusUnmet:
		return s.GoalUnmet
	default:
		return s.GoalSkipped
	}
}

// recommendations 由报告数据推导修复建议
//
// 建议来自可观测事实（未达标项、5xx、4xx、超时），不是泛泛而谈的模板话术
//
// [EN] Derives recommendations from observable facts: unmet criteria, 5xx/4xx and timeouts.
func recommendations(report *Report) []string {
	if report == nil {
		return nil
	}
	out := make([]string, 0, 4)
	if report.Goal != nil && report.Goal.Status == GoalStatusUnmet {
		for _, item := range report.Goal.Criteria {
			if !item.Passed {
				out = append(out, fmt.Sprintf("未达标项 %s %s（实际 %.2f）：优先排查该指标对应的瓶颈并回归验证",
					item.Metric, item.Condition, item.Actual))
			}
		}
	}
	serverErrors := uint64(0)
	clientErrors := uint64(0)
	for code, count := range report.StatusCodes {
		switch {
		case code >= 500:
			serverErrors += count
		case code >= 400:
			clientErrors += count
		}
	}
	if serverErrors > 0 {
		out = append(out, fmt.Sprintf("存在 %d 个 5xx 响应：检查服务端错误日志、资源水位与依赖超时", serverErrors))
	}
	if clientErrors > 0 {
		out = append(out, fmt.Sprintf("存在 %d 个 4xx 响应：核对用例参数、鉴权令牌与业务前置数据", clientErrors))
	}
	if len(report.Errors) > 0 {
		for msg, count := range report.Errors {
			lower := strings.ToLower(msg)
			if strings.Contains(lower, "timeout") || strings.Contains(msg, "超时") || strings.Contains(lower, "deadline") {
				out = append(out, fmt.Sprintf("出现 %d 次超时（%s）：检查连接池、超时配置与下游延迟", count, truncateRunes(msg, 60)))
				break
			}
		}
	}
	if len(out) == 0 {
		out = append(out, "本次压测未发现需要处理的异常，可保持当前配置并持续观测")
	}
	return out
}

// BuildMarkdownReport 生成交付级 Markdown 报告
//
// [EN] Builds a deliverable Markdown report.
func BuildMarkdownReport(report *Report, opts DeliverableOptions) string {
	lang, s := stringsFor(opts.Language)
	_ = lang
	if report == nil {
		report = &Report{}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", s.Title)
	fmt.Fprintf(&b, "| %s | %s |\n|---|---|\n", s.Project, fallbackText(opts.Project, "-"))
	fmt.Fprintf(&b, "| %s | %s |\n", s.Issuer, fallbackText(opts.Issuer, "-"))
	fmt.Fprintf(&b, "| %s | %s |\n", s.Operator, fallbackText(opts.Operator, "-"))
	fmt.Fprintf(&b, "| %s | %s |\n\n", s.GeneratedAt, time.Now().Format("2006-01-02 15:04:05"))

	// 摘要结论
	fmt.Fprintf(&b, "## %s\n\n", s.Summary)
	goalText := goalStatusLabel(report.Goal, s)
	if report.Goal != nil && report.Goal.Summary != "" {
		goalText += "：" + report.Goal.Summary
	}
	fmt.Fprintf(&b, "- %s：%s\n", s.GoalSection, goalText)
	fmt.Fprintf(&b, "- %s：%d\n", s.TotalRequests, report.TotalRequests)
	fmt.Fprintf(&b, "- %s：%.2f%%\n", s.SuccessRate, report.SuccessRate)
	fmt.Fprintf(&b, "- %s：%.2f\n", s.QPS, report.QPS)
	fmt.Fprintf(&b, "- %s：%s\n\n", s.P95, report.P95Latency)

	// 结论速览：人话版结论，先给判断与数字，再给归因与动作
	if narrative := HumanizeReport(report); narrative != nil && narrative.Headline != "" {
		b.WriteString("## 结论速览\n\n")
		fmt.Fprintf(&b, "- %s\n", narrative.Headline)
		for _, item := range narrative.Findings {
			fmt.Fprintf(&b, "- 发现：%s\n", item)
		}
		for _, item := range narrative.Attribution {
			fmt.Fprintf(&b, "- 归因：%s\n", item)
		}
		for _, item := range narrative.Actions {
			fmt.Fprintf(&b, "- 建议：%s\n", item)
		}
		b.WriteString("\n")
	}

	// 目标闸门
	if report.Goal != nil && len(report.Goal.Criteria) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.GoalSection)
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n|---|---|---|---|\n", s.Metric, s.Condition, s.Actual, s.Verdict)
		for _, item := range report.Goal.Criteria {
			verdict := s.Passed
			if !item.Passed {
				verdict = s.Failed
			}
			fmt.Fprintf(&b, "| %s | %s | %.2f | %s |\n", item.Metric, item.Condition, item.Actual, verdict)
		}
		b.WriteString("\n")
	}

	// 核心指标
	fmt.Fprintf(&b, "## %s\n\n", s.MetricsSection)
	fmt.Fprintf(&b, "| %s | %s |\n|---|---|\n", s.Metric, s.Actual)
	fmt.Fprintf(&b, "| %s | %d |\n", s.TotalRequests, report.TotalRequests)
	fmt.Fprintf(&b, "| %s | %d |\n", s.FailedRequests, report.FailedRequests)
	fmt.Fprintf(&b, "| %s | %.2f%% |\n", s.SuccessRate, report.SuccessRate)
	fmt.Fprintf(&b, "| %s | %s |\n", s.AvgLatency, report.AvgLatency)
	fmt.Fprintf(&b, "| %s | %s |\n", s.P95, report.P95Latency)
	fmt.Fprintf(&b, "| %s | %s |\n", s.P99, report.P99Latency)
	fmt.Fprintf(&b, "| %s | %.2f |\n", s.QPS, report.QPS)
	fmt.Fprintf(&b, "| %s | %s |\n\n", s.Duration, report.TotalTime)

	// 错误统计
	if len(report.ErrorGroups) > 0 || len(report.Errors) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.ErrorsSection)
		fmt.Fprintf(&b, "| %s | %s | %s |\n|---|---|---|\n", s.Error, s.Count, s.Example)
		if len(report.ErrorGroups) > 0 {
			for _, group := range report.ErrorGroups {
				fmt.Fprintf(&b, "| %s | %d | %s |\n", escapeMarkdown(group.Pattern), group.Count, escapeMarkdown(truncateRunes(group.Example, 80)))
			}
		} else {
			for msg, count := range report.Errors {
				fmt.Fprintf(&b, "| %s | %d | - |\n", escapeMarkdown(truncateRunes(msg, 80)), count)
			}
		}
		b.WriteString("\n")
	}

	// 失败证据
	if len(report.FailureSamples) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.Evidence)
		limit := len(report.FailureSamples)
		if limit > 5 {
			limit = 5
		}
		for index := 0; index < limit; index++ {
			sample := report.FailureSamples[index]
			fmt.Fprintf(&b, "### #%d %s %s\n\n", index+1, sample.Method, sample.URL)
			fmt.Fprintf(&b, "- 状态码：%d；耗时：%s；trace_id：%s\n", sample.StatusCode, sample.Duration, fallbackText(sample.TraceID, "-"))
			if sample.ErrorMsg != "" {
				fmt.Fprintf(&b, "- 错误：%s\n", escapeMarkdown(sample.ErrorMsg))
			}
			if failed := FailedVerifications(sample); len(failed) > 0 {
				fmt.Fprintf(&b, "- 断言未通过：%s\n", escapeMarkdown(failed[0].Message))
			}
			if sample.Curl != "" {
				fmt.Fprintf(&b, "- %s：\n\n```bash\n%s\n```\n\n", s.ReproCommand, sample.Curl)
			}
		}
	}

	// 修复建议
	fmt.Fprintf(&b, "## %s\n\n", s.Advice)
	for _, item := range recommendations(report) {
		fmt.Fprintf(&b, "- %s\n", item)
	}
	b.WriteString("\n")

	// 附录
	fmt.Fprintf(&b, "## %s\n\n", s.Appendix)
	fmt.Fprintf(&b, "- RunID：%s\n", fallbackText(report.RunID, "-"))
	fmt.Fprintf(&b, "- 协议：%s；并发：%d\n", fallbackText(report.Protocol, "-"), report.Concurrency)
	return b.String()
}

// ExportDeliverable 导出交付级报告到目录，返回 Markdown 与 docx 路径
//
// [EN] Exports deliverable reports into dir and returns the Markdown and docx paths.
func ExportDeliverable(report *Report, dir string, opts DeliverableOptions) (string, string, error) {
	if report == nil {
		return "", "", fmt.Errorf("报告为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", fmt.Errorf("创建报告目录失败: %w", err)
	}
	mdPath := filepath.Join(dir, ArtifactMarkdown)
	if err := os.WriteFile(mdPath, []byte(BuildMarkdownReport(report, opts)), 0o644); err != nil {
		return "", "", fmt.Errorf("写入 Markdown 报告失败: %w", err)
	}
	docx, err := BuildDocxReport(report, opts)
	if err != nil {
		return "", "", err
	}
	docxPath := filepath.Join(dir, ArtifactDocx)
	if err := os.WriteFile(docxPath, docx, 0o644); err != nil {
		return "", "", fmt.Errorf("写入 docx 报告失败: %w", err)
	}
	return mdPath, docxPath, nil
}

// fallbackText 空值兜底
//
// [EN] Returns fallback when value is blank.
func fallbackText(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// escapeMarkdown 转义表格里的竖线与换行
//
// [EN] Escapes pipes and newlines for Markdown tables.
func escapeMarkdown(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\r", " ")
	return strings.ReplaceAll(value, "\n", " ")
}

// ============ docx（OOXML）生成 ============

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
		d.body.WriteString(`<w:r><w:t xml:space="preserve">` + xmlEscape(line) + `</w:t></w:r>`)
	}
	d.body.WriteString("</w:p>")
}

// addStyled 追加带样式的段落
//
// [EN] Appends a paragraph with a style id.
func (d *docxBuilder) addStyled(style, text string) {
	d.body.WriteString(`<w:p><w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>` +
		`<w:r><w:t xml:space="preserve">` + xmlEscape(text) + `</w:t></w:r></w:p>`)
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
		`<w:r><w:t xml:space="preserve">` + xmlEscape(d.strings.UpdateTOC) + `</w:t></w:r>` +
		`<w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`)
}

// addTable 追加表格：第一行为表头
//
// [EN] Appends a table whose first row is the header.
func (d *docxBuilder) addTable(rows [][]string) {
	if len(rows) == 0 {
		return
	}
	d.body.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="0" w:type="auto"/>` +
		`<w:tblBorders><w:top w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:left w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:bottom w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:right w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:insideH w:val="single" w:sz="4" w:color="CBD5E1"/>` +
		`<w:insideV w:val="single" w:sz="4" w:color="CBD5E1"/></w:tblBorders></w:tblPr>`)
	columns := len(rows[0])
	if columns == 0 {
		columns = 1
	}
	d.body.WriteString("<w:tblGrid>")
	for i := 0; i < columns; i++ {
		d.body.WriteString(`<w:gridCol w:w="` + fmt.Sprintf("%d", 9000/columns) + `"/>`)
	}
	d.body.WriteString("</w:tblGrid>")
	for rowIndex, row := range rows {
		d.body.WriteString("<w:tr>")
		for col := 0; col < columns; col++ {
			cell := ""
			if col < len(row) {
				cell = row[col]
			}
			d.body.WriteString(`<w:tc><w:tcPr><w:tcW w:w="` + fmt.Sprintf("%d", 9000/columns) + `" w:type="dxa"/></w:tcPr><w:p>`)
			if rowIndex == 0 {
				d.body.WriteString(`<w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve">` + xmlEscape(cell) + `</w:t></w:r>`)
			} else {
				d.body.WriteString(`<w:r><w:t xml:space="preserve">` + xmlEscape(cell) + `</w:t></w:r>`)
			}
			d.body.WriteString("</w:p></w:tc>")
		}
		d.body.WriteString("</w:tr>")
	}
	d.body.WriteString("</w:tbl>")
	// 表格后补一个空段落，避免两张表粘连
	d.body.WriteString("<w:p/>")
}

// BuildDocxReport 生成 docx 报告字节
//
// 结构：封面 → 目录 → 摘要 → 目标闸门 → 核心指标 → 错误统计 → 失败证据 → 修复建议 → 附录；
// 页脚带页码域
//
// [EN] Builds the docx bytes: cover, TOC, summary, goal, metrics, errors, evidence, advice, appendix.
func BuildDocxReport(report *Report, opts DeliverableOptions) ([]byte, error) {
	if report == nil {
		return nil, fmt.Errorf("报告为空")
	}
	_, s := stringsFor(opts.Language)
	title := s.Title
	d := &docxBuilder{strings: s, title: title}

	// 封面
	d.addStyled("Title", title)
	d.addParagraph("")
	d.addTable([][]string{
		{s.Project, fallbackText(opts.Project, "-")},
		{s.Issuer, fallbackText(opts.Issuer, "-")},
		{s.Operator, fallbackText(opts.Operator, "-")},
		{s.GeneratedAt, time.Now().Format("2006-01-02 15:04:05")},
	})
	d.addPageBreak()
	d.addStyled("Heading1", s.Summary+" / 目录")
	d.addTOC()
	d.addPageBreak()

	// 摘要结论
	d.addStyled("Heading1", s.Summary)
	goalText := goalStatusLabel(report.Goal, s)
	if report.Goal != nil && report.Goal.Summary != "" {
		goalText += "：" + report.Goal.Summary
	}
	d.addParagraph(fmt.Sprintf("%s：%s", s.GoalSection, goalText))
	d.addParagraph(fmt.Sprintf("%s：%d    %s：%.2f%%    %s：%.2f    %s：%s",
		s.TotalRequests, report.TotalRequests, s.SuccessRate, report.SuccessRate,
		s.QPS, report.QPS, s.P95, report.P95Latency))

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
	d.addTable([][]string{
		{s.Metric, s.Actual},
		{s.TotalRequests, fmt.Sprintf("%d", report.TotalRequests)},
		{s.FailedRequests, fmt.Sprintf("%d", report.FailedRequests)},
		{s.SuccessRate, fmt.Sprintf("%.2f%%", report.SuccessRate)},
		{s.AvgLatency, report.AvgLatency.String()},
		{s.P95, report.P95Latency.String()},
		{s.P99, report.P99Latency.String()},
		{s.QPS, fmt.Sprintf("%.2f", report.QPS)},
		{s.Duration, report.TotalTime.String()},
	})

	// 错误统计
	if len(report.ErrorGroups) > 0 || len(report.Errors) > 0 {
		d.addStyled("Heading1", s.ErrorsSection)
		rows := [][]string{{s.Error, s.Count, s.Example}}
		if len(report.ErrorGroups) > 0 {
			for _, group := range report.ErrorGroups {
				rows = append(rows, []string{group.Pattern, fmt.Sprintf("%d", group.Count), truncateRunes(group.Example, 80)})
			}
		} else {
			for msg, count := range report.Errors {
				rows = append(rows, []string{truncateRunes(msg, 80), fmt.Sprintf("%d", count), "-"})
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
			d.addParagraph(fmt.Sprintf("状态码：%d；耗时：%s；trace_id：%s",
				sample.StatusCode, sample.Duration, fallbackText(sample.TraceID, "-")))
			if sample.ErrorMsg != "" {
				d.addParagraph("错误：" + sample.ErrorMsg)
			}
			if failed := FailedVerifications(sample); len(failed) > 0 {
				d.addParagraph("断言未通过：" + failed[0].Message)
			}
			if sample.Curl != "" {
				d.addParagraph(s.ReproCommand + "：")
				d.addParagraph(sample.Curl)
			}
		}
	}

	// 修复建议
	d.addStyled("Heading1", s.Advice)
	for _, item := range recommendations(report) {
		d.addParagraph("• " + item)
	}

	// 附录
	d.addStyled("Heading1", s.Appendix)
	d.addParagraph(fmt.Sprintf("RunID：%s；协议：%s；并发：%d",
		fallbackText(report.RunID, "-"), fallbackText(report.Protocol, "-"), report.Concurrency))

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
			`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Microsoft YaHei"/><w:sz w:val="21"/></w:rPr></w:rPrDefault></w:docDefaults>` +
			`<w:style w:type="paragraph" w:styleId="Normal" w:default="1"><w:name w:val="Normal"/></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:pPr><w:jc w:val="center"/><w:spacing w:before="2400" w:after="600"/></w:pPr><w:rPr><w:b/><w:sz w:val="56"/></w:rPr></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:pPr><w:spacing w:before="360" w:after="160"/><w:outlineLvl w:val="0"/></w:pPr><w:rPr><w:b/><w:sz w:val="32"/></w:rPr></w:style>` +
			`<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:pPr><w:spacing w:before="240" w:after="120"/><w:outlineLvl w:val="1"/></w:pPr><w:rPr><w:b/><w:sz w:val="26"/></w:rPr></w:style>` +
			`</w:styles>`,
		"word/footer1.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
			`<w:p><w:pPr><w:jc w:val="center"/></w:pPr>` +
			`<w:r><w:t xml:space="preserve">` + xmlEscape(s.PageFooter) + ` · </w:t></w:r>` +
			`<w:r><w:fldChar w:fldCharType="begin"/></w:r>` +
			`<w:r><w:instrText xml:space="preserve">PAGE</w:instrText></w:r>` +
			`<w:r><w:fldChar w:fldCharType="end"/></w:r></w:p></w:ftr>`,
		"docProps/core.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" ` +
			`xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" ` +
			`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
			`<dc:title>` + xmlEscape(title) + `</dc:title>` +
			`<dc:creator>` + xmlEscape(fallbackText(opts.Operator, "go-stress")) + `</dc:creator>` +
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
