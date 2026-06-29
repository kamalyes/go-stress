/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\markdown.go
 * @Description: 交付报告 Markdown 版生成
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-toolbox/pkg/units"
)

// BuildMarkdown 生成交付级 Markdown 报告
//
// [EN] Builds a deliverable Markdown report.
func BuildMarkdown(report *statistics.Report, opts Options) string {
	lang, s := stringsFor(opts.Language)
	if report == nil {
		report = &statistics.Report{}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", s.Title)
	fmt.Fprintf(&b, "| %s | %s |\n|---|---|\n", s.Project, escapeMarkdown(fallbackText(opts.Project, "-")))
	fmt.Fprintf(&b, "| %s | %s |\n", s.Issuer, escapeMarkdown(fallbackText(opts.Issuer, "-")))
	fmt.Fprintf(&b, "| %s | %s |\n", s.Operator, escapeMarkdown(fallbackText(opts.Operator, "-")))
	fmt.Fprintf(&b, "| %s | %s |\n\n", s.GeneratedAt, time.Now().Format("2006-01-02 15:04:05"))

	// 执行环境与配置：说明本轮压测的 Worker 拓扑与 Master 配置
	fmt.Fprintf(&b, "## %s\n\n", s.ExecutionSection)
	fmt.Fprintf(&b, "| %s | %s |\n|---|---|\n", s.Metric, s.Actual)
	for _, row := range executionRows(report, s) {
		fmt.Fprintf(&b, "| %s | %s |\n", escapeMarkdown(row.Label), escapeMarkdown(row.Value))
	}
	b.WriteString("\n")

	// 摘要结论
	fmt.Fprintf(&b, "## %s\n\n", s.Summary)
	goalText := goalStatusLabel(report.Goal, s)
	if report.Goal != nil && report.Goal.Summary != "" {
		goalText += s.Colon + report.Goal.Summary
	}
	fmt.Fprintf(&b, "- %s%s%s\n", s.GoalSection, s.Colon, escapeMarkdown(goalText))
	if report.Aborted != nil {
		fmt.Fprintf(&b, "- %s%s%s\n", s.VerdictAborted, s.Colon, escapeMarkdown(report.Aborted.Reason))
	}
	if p := report.Pacing; p != nil && p.Insufficient {
		detail := fmt.Sprintf(s.PacingDetail, p.Dropped-p.WarmDropped, p.SteadyLateRate)
		if p.Scaled > 0 {
			detail += fmt.Sprintf(s.PacingScaled, p.Scaled)
		}
		fmt.Fprintf(&b, "- %s%s%s\n", s.VerdictPacing, s.Colon, detail)
	}
	if line := rendezvousLine(s, report.Rendezvous); line != "" {
		fmt.Fprintf(&b, "- %s%s%s\n", s.RendezvousLabel, s.Colon, line)
	}
	if line := cacheLine(s, report.Cache); line != "" {
		fmt.Fprintf(&b, "- %s%s%s\n", s.CacheLabel, s.Colon, line)
	}
	if report.Execution != nil {
		if line := networkLine(s, report.Execution.Network); line != "" {
			fmt.Fprintf(&b, "- %s%s%s\n", s.NetworkLabel, s.Colon, line)
		}
	}
	if p := report.Pacing; p != nil && p.Omission {
		fmt.Fprintf(&b, "- %s%s%s\n", s.OmissionLabel, s.Colon,
			fmt.Sprintf(s.OmissionDetail, p.IntendedP99Ms, statistics.DurationMillis(report.P99Latency), p.HiddenP99Ms))
	}
	if g := report.Generator; g != nil && g.Overloaded {
		fmt.Fprintf(&b, "- %s%s%s\n", s.VerdictGenerator, s.Colon, fmt.Sprintf(s.GeneratorDetail, g.CPUAvg, g.CPUMax, g.HotRate, g.MemMax))
	}
	if k := report.Knee; k != nil {
		fmt.Fprintf(&b, "- %s%s%s\n", s.KneeLabel, s.Colon, kneeLine(s, k))
	}
	if line := targetLine(s, report.TargetMetrics); line != "" {
		fmt.Fprintf(&b, "- %s%s%s\n", s.ServerMetrics, s.Colon, line)
	}
	if t := report.Transactions; t != nil {
		fmt.Fprintf(&b, "- %s%s%s\n", s.TxnLabel, s.Colon, fmt.Sprintf(s.TxnDetail,
			t.Steps, t.Total, t.SuccessRate, t.TPS, t.AvgMs, t.P95Ms, t.P99Ms))
	}
	if sum, failed := statistics.SummarizeChecks(report.APIStats); sum != nil {
		line := fmt.Sprintf(s.ChecksDetail, sum.Rules, sum.Total, sum.PassRate)
		if len(failed) > 0 {
			line += fmt.Sprintf(s.ChecksWorst, failed[0].API, statistics.CheckLabel(failed[0].CheckKey), failed[0].Fail)
		}
		fmt.Fprintf(&b, "- %s%s%s\n", s.ChecksLabel, s.Colon, line)
	}
	if c := report.Capacity; c != nil {
		var line string
		switch {
		case c.Retrograde:
			line = fmt.Sprintf(s.CapRetrograde, c.PeakVU, c.PeakQPS, c.MaxVU)
		case c.Extrapolated:
			line = fmt.Sprintf(s.CapExtrapolated, c.MaxVU, c.MaxQPS, c.PeakQPS)
		default:
			line = fmt.Sprintf(s.CapNearPeak, c.PeakVU, c.PeakQPS)
		}
		fmt.Fprintf(&b, "- %s%s%s"+s.CapFit+"\n", s.CapLabel, s.Colon, line, c.R2)
	}
	if line := driftLine(s, report.Drift); line != "" {
		fmt.Fprintf(&b, "- %s%s%s\n", s.DriftLabel, s.Colon, line)
	}
	if line := errTimeLine(s, report.ErrorTimeline); line != "" {
		fmt.Fprintf(&b, "- %s%s%s\n", s.ErrTimeLabel, s.Colon, line)
	}
	if line := scenarioLine(s, report.Scenarios); line != "" {
		fmt.Fprintf(&b, "- %s%s%s\n", s.ScnLabel, s.Colon, line)
	}
	if line := breakpointLine(s, report.Breakpoint); line != "" {
		fmt.Fprintf(&b, "- %s%s%s\n", s.BpLabel, s.Colon, line)
	}
	if line := trendLine(s, report.RunTrend); line != "" {
		fmt.Fprintf(&b, "- %s%s%s\n", s.TrendLabel, s.Colon, line)
	}
	if line := slowLine(s, report.SlowSamples, report.SlowVerdict); line != "" {
		fmt.Fprintf(&b, "- %s%s%s\n", s.SlowLabel, s.Colon, line)
	}
	if bad := statistics.NodeIssuesOf(report.NodeStats); len(bad) > 0 {
		parts := make([]string, 0, len(bad))
		for _, n := range bad {
			issues := make([]string, 0, len(n.Issues))
			for _, i := range n.Issues {
				issues = append(issues, s.NodeIssues[i])
			}
			parts = append(parts, fmt.Sprintf(s.NodesDetail, n.ID, strings.Join(issues, s.CodesSep)))
		}
		fmt.Fprintf(&b, "- %s%s%s\n", s.NodeIssueLabel, s.Colon, strings.Join(parts, s.NodesSep))
	}
	if bm := report.Bimodal; bm != nil {
		fmt.Fprintf(&b, "- %s%s%s\n", s.BimodalLabel, s.Colon, fmt.Sprintf(s.BimodalDetail,
			bm.LowShare, statistics.BimodalRange(bm.LowFromMs, bm.LowToMs), bm.HighShare, statistics.BimodalRange(bm.HighFromMs, bm.HighToMs)))
	}
	if onsets := statistics.CodeOnsets(report.Timeseries); len(onsets) > 0 {
		parts := make([]string, 0, min(len(onsets), 5))
		for _, o := range onsets[:min(len(onsets), 5)] {
			parts = append(parts, fmt.Sprintf(s.CodesDetail, o.Code, o.AtSec, o.Total, o.PeakPerSec))
		}
		fmt.Fprintf(&b, "- %s%s%s\n", s.CodesLabel, s.Colon, strings.Join(parts, s.CodesSep))
	}
	if n := report.Net; n != nil {
		fmt.Fprintf(&b, "- %s%s%s\n", s.NetLabel, s.Colon, fmt.Sprintf(s.NetDetail,
			units.BytesSize(float64(n.RxBytes)), n.PeakRxBps*8/1e6, units.BytesSize(float64(n.TxBytes)), n.PeakTxBps*8/1e6))
	}
	fmt.Fprintf(&b, "- %s%s%d\n", s.TotalRequests, s.Colon, report.TotalRequests)
	fmt.Fprintf(&b, "- %s%s%.2f%%\n", s.SuccessRate, s.Colon, report.SuccessRate)
	fmt.Fprintf(&b, "- %s%s%.2f\n", s.QPS, s.Colon, report.QPS)
	fmt.Fprintf(&b, "- %s%s%s\n\n", s.P95, s.Colon, report.P95Latency)

	// 结论速览：人话版结论，先给判断与数字，再给归因与动作
	if narrative := narrativeFor(lang, report); narrative != nil {
		fmt.Fprintf(&b, "## %s\n\n", s.NarrativeSection)
		fmt.Fprintf(&b, "- %s\n", escapeMarkdown(narrative.Headline))
		for _, item := range narrative.Findings {
			fmt.Fprintf(&b, "- %s%s%s\n", s.NarrativeFinding, s.Colon, escapeMarkdown(item))
		}
		for _, item := range narrative.Attribution {
			fmt.Fprintf(&b, "- %s%s%s\n", s.NarrativeCause, s.Colon, escapeMarkdown(item))
		}
		for _, item := range narrative.Actions {
			fmt.Fprintf(&b, "- %s%s%s\n", s.NarrativeAction, s.Colon, escapeMarkdown(item))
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
			fmt.Fprintf(&b, "| %s | %s | %.2f | %s |\n", escapeMarkdown(item.Metric), escapeMarkdown(item.Condition), item.Actual, verdict)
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
	for _, row := range apdexRows(report, s) {
		fmt.Fprintf(&b, "| %s | %s |\n", row.Label, escapeMarkdown(row.Value))
	}
	fmt.Fprintf(&b, "| %s | %.2f |\n", s.QPS, report.QPS)
	fmt.Fprintf(&b, "| %s | %s |\n\n", s.Duration, report.TotalTime)

	// 延迟分布
	fmt.Fprintf(&b, "## %s\n\n", s.LatencySection)
	fmt.Fprintf(&b, "| %s | %s |\n|---|---|\n", s.Metric, s.Actual)
	for _, row := range latencyRows(report, s) {
		fmt.Fprintf(&b, "| %s | %s |\n", row.Label, row.Value)
	}
	b.WriteString("\n")

	// 接口统计明细
	if len(report.APIStats) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.APISection)
		headers := apiStatHeaders(s)
		fmt.Fprintf(&b, "| %s |\n", strings.Join(headers, " | "))
		fmt.Fprintf(&b, "|%s\n", strings.Repeat("---|", len(headers)))
		for _, row := range apiStatRows(report, s, 50) {
			escaped := make([]string, len(row))
			for i, cell := range row {
				escaped[i] = escapeMarkdown(cell)
			}
			fmt.Fprintf(&b, "| %s |\n", strings.Join(escaped, " | "))
		}
		b.WriteString("\n")
	}

	// 状态码分布
	if rows := statusCodeRows(report, s); len(rows) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.StatusSection)
		fmt.Fprintf(&b, "| %s | %s | %s |\n|---|---|---|\n", s.StatusCodeLabel, s.Count, s.ShareLabel)
		for _, row := range rows {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", row[0], row[1], row[2])
		}
		b.WriteString("\n")
	}

	// 错误统计
	if len(report.ErrorGroups) > 0 || len(report.Errors) > 0 {
		fmt.Fprintf(&b, "## %s\n\n", s.ErrorsSection)
		fmt.Fprintf(&b, "| %s | %s | %s |\n|---|---|---|\n", s.Error, s.Count, s.Example)
		if len(report.ErrorGroups) > 0 {
			for _, group := range report.ErrorGroups {
				fmt.Fprintf(&b, "| %s | %d | %s |\n", escapeMarkdown(group.Pattern), group.Count, escapeMarkdown(statistics.TruncateRunes(group.Example, 80)))
			}
		} else {
			for msg, count := range report.Errors {
				fmt.Fprintf(&b, "| %s | %d | - |\n", escapeMarkdown(statistics.TruncateRunes(msg, 80)), count)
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
			fmt.Fprintf(&b, "- "+s.EvidenceLine+"\n", sample.StatusCode, sample.Duration, escapeMarkdown(fallbackText(sample.TraceID, "-")))
			if sample.ErrorMsg != "" {
				fmt.Fprintf(&b, "- %s%s%s\n", s.Error, s.Colon, escapeMarkdown(sample.ErrorMsg))
			}
			if failed := statistics.FailedVerifications(sample); len(failed) > 0 {
				fmt.Fprintf(&b, "- %s%s%s\n", s.AssertFailed, s.Colon, escapeMarkdown(failed[0].Message))
			}
			if sample.Curl != "" {
				fmt.Fprintf(&b, "- %s%s\n\n```bash\n%s\n```\n\n", s.ReproCommand, strings.TrimSpace(s.Colon), sample.Curl)
			}
		}
	}

	// 修复建议
	fmt.Fprintf(&b, "## %s\n\n", s.Advice)
	for _, item := range recommendations(report, s) {
		fmt.Fprintf(&b, "- %s\n", escapeMarkdown(item))
	}
	b.WriteString("\n")

	// 附录
	fmt.Fprintf(&b, "## %s\n\n", s.Appendix)
	fmt.Fprintf(&b, "- RunID%s%s\n", s.Colon, escapeMarkdown(fallbackText(report.RunID, "-")))
	fmt.Fprintf(&b, "- %s%s%s%s%s%s%d\n", s.ProtocolLabel, s.Colon, fallbackText(report.Protocol, "-"), s.FieldSep, s.ConcurrencyLabel, s.Colon, report.Concurrency)
	fmt.Fprintf(&b, "- %s%s%d%s%s%s%s\n", s.SkippedRequests, s.Colon, report.SkippedRequests, s.FieldSep, s.GeneratedAt, s.Colon, time.Now().Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&b, "- %s%s%s\n", s.ModeLabel, s.Colon, modeDisplay(report, s))
	return b.String()
}
