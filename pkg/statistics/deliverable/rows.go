/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\rows.go
 * @Description: 交付报告的表格行与格式化工具
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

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

// kvPair 报告键值行
type kvPair struct {
	Label string
	Value string
}

// modeDisplay 运行模式可读文案
func modeDisplay(report *statistics.Report, s reportStrings) string {
	mode := string(report.RunMode)
	if report.Execution != nil && strings.TrimSpace(report.Execution.Mode) != "" {
		mode = report.Execution.Mode
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "master":
		return s.ModeMaster
	case "cli", "file", "standalone", "":
		return s.ModeStandalone
	default:
		return mode
	}
}

// reportVerdict 报告闸门结论：文案与状态
func reportVerdict(report *statistics.Report, s reportStrings) (string, string) {
	if report == nil {
		return s.VerdictSkipped, "skipped"
	}
	// 熔断中止优先：压测没跑完，任何达标结论都不成立
	if report.Aborted != nil {
		return s.VerdictAborted, "fail"
	}
	if report.Goal != nil && report.Goal.Status == statistics.GoalStatusUnmet {
		return s.VerdictFail, "fail"
	}
	// 发压不足时达标结论不可信：延迟是在没压到目标速率的情况下测的
	if report.Pacing != nil && report.Pacing.Insufficient {
		return s.VerdictPacing, "fail"
	}
	// 压测机过载同理：延迟里混着压测机自身的排队
	if report.Generator != nil && report.Generator.Overloaded {
		return s.VerdictGenerator, "fail"
	}
	if report.Goal != nil && report.Goal.Status == statistics.GoalStatusMet {
		return s.VerdictPass, "pass"
	}
	return s.VerdictSkipped, "skipped"
}

// apdexRows Apdex 一行（报告带直方图时才有）
func apdexRows(report *statistics.Report, s reportStrings) []kvPair {
	if report == nil || report.Apdex == nil {
		return nil
	}
	a := report.Apdex
	return []kvPair{{
		Label: "Apdex",
		Value: fmt.Sprintf(s.ApdexDetail, a.Score, a.TMs, a.Satisfied, a.Tolerating, a.Frustrated),
	}}
}

// formatExecTime 执行时间格式化
func formatExecTime(value time.Time) string {
	if value.IsZero() {
		return "-"
	}
	return value.Format("2006-01-02 15:04:05")
}

// formatExecDuration 时长格式化，零值输出占位符
func formatExecDuration(value time.Duration) string {
	if value <= 0 {
		return "-"
	}
	return value.String()
}

// formatNodes 节点列表展示，过长时截断
func formatNodes(nodes []string, s reportStrings) string {
	if len(nodes) == 0 {
		return "-"
	}
	limit := len(nodes)
	if limit > 12 {
		limit = 12
	}
	text := strings.Join(nodes[:limit], ", ")
	if len(nodes) > limit {
		text = fmt.Sprintf(s.NodesMore, text, len(nodes))
	}
	return text
}

// executionRows 执行环境与 Master / Worker 配置行
func executionRows(report *statistics.Report, s reportStrings) []kvPair {
	rows := []kvPair{
		{Label: s.ModeLabel, Value: modeDisplay(report, s)},
	}
	exec := report.Execution
	if exec == nil {
		workers := report.Concurrency
		rows = append(rows,
			kvPair{Label: s.WorkersLabel, Value: fmt.Sprintf("%d", workers)},
			kvPair{Label: s.NodesLabel, Value: "1"},
			kvPair{Label: s.TargetLabel, Value: fallbackText(report.Protocol, "-")},
		)
		return rows
	}
	if exec.BinaryVersion != "" {
		rows = append(rows, kvPair{Label: s.BinaryVersion, Value: exec.BinaryVersion})
	}
	workers := exec.WorkerCount
	if workers == 0 {
		workers = report.Concurrency
	}
	rows = append(rows, kvPair{Label: s.WorkersLabel, Value: fmt.Sprintf("%d", workers)})
	if exec.NodeCount > 0 {
		rows = append(rows, kvPair{Label: s.NodesLabel, Value: fmt.Sprintf("%d", exec.NodeCount)})
	}
	if exec.WorkersPerNode > 0 {
		rows = append(rows, kvPair{Label: s.WorkersPerNode, Value: fmt.Sprintf("%d", exec.WorkersPerNode)})
	}
	if len(exec.Nodes) > 0 {
		rows = append(rows, kvPair{Label: s.NodesListLabel, Value: formatNodes(exec.Nodes, s)})
	}
	if exec.Target != "" || report.Protocol != "" {
		rows = append(rows, kvPair{Label: s.TargetLabel, Value: fallbackText(exec.Target, "-")})
	}
	if report.Protocol != "" {
		rows = append(rows, kvPair{Label: s.ProtocolLabel, Value: report.Protocol})
	}
	if exec.APICount > 0 {
		rows = append(rows, kvPair{Label: s.APICountLabel, Value: fmt.Sprintf("%d", exec.APICount)})
	}
	if exec.RampUp > 0 {
		rows = append(rows, kvPair{Label: s.RampUpLabel, Value: formatExecDuration(exec.RampUp)})
	}
	if exec.Timeout > 0 {
		rows = append(rows, kvPair{Label: s.TimeoutLabel, Value: formatExecDuration(exec.Timeout)})
	}
	if !exec.StartedAt.IsZero() {
		rows = append(rows, kvPair{Label: s.StartedLabel, Value: formatExecTime(exec.StartedAt)})
	}
	if !exec.CompletedAt.IsZero() {
		rows = append(rows, kvPair{Label: s.CompletedLabel, Value: formatExecTime(exec.CompletedAt)})
	}
	// 分布式 Master 配置项
	if exec.MasterHTTPPort > 0 || exec.MasterGRPCPort > 0 || exec.WorkersPerSlave > 0 || exec.MinSlaveCount > 0 || exec.MasterVersion != "" || exec.WorkerID > 0 {
		if exec.MasterVersion != "" {
			rows = append(rows, kvPair{Label: s.MasterVersion, Value: exec.MasterVersion})
		}
		if exec.MasterHTTPPort > 0 || exec.MasterGRPCPort > 0 {
			rows = append(rows, kvPair{Label: s.MasterListen, Value: fmt.Sprintf("HTTP :%d / gRPC :%d", exec.MasterHTTPPort, exec.MasterGRPCPort)})
		}
		if exec.WorkersPerSlave > 0 {
			rows = append(rows, kvPair{Label: s.WorkersPerSlave, Value: fmt.Sprintf("%d", exec.WorkersPerSlave)})
		}
		if exec.MinSlaveCount > 0 {
			rows = append(rows, kvPair{Label: s.MinSlaveLabel, Value: fmt.Sprintf("%d", exec.MinSlaveCount)})
		}
		if exec.WorkerID > 0 {
			rows = append(rows, kvPair{Label: "Worker ID", Value: fmt.Sprintf("%d", exec.WorkerID)})
		}
		if exec.HeartbeatInterval > 0 || exec.HeartbeatTimeout > 0 {
			rows = append(rows, kvPair{Label: s.HeartbeatLabel, Value: fmt.Sprintf("%s / %s",
				formatExecDuration(exec.HeartbeatInterval), formatExecDuration(exec.HeartbeatTimeout))})
		}
		if exec.MaxFailures > 0 {
			rows = append(rows, kvPair{Label: s.MaxFailuresLabel, Value: fmt.Sprintf("%d", exec.MaxFailures)})
		}
	}
	return rows
}

// pickNonEmpty 返回第一个非空字符串
func pickNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// latencyRows 延迟分布行
func latencyRows(report *statistics.Report, s reportStrings) []kvPair {
	return []kvPair{
		{Label: s.MinLatency, Value: report.MinLatency.String()},
		{Label: s.P50Label, Value: report.P50Latency.String()},
		{Label: s.P90Label, Value: report.P90Latency.String()},
		{Label: s.P95, Value: report.P95Latency.String()},
		{Label: s.P99, Value: report.P99Latency.String()},
		{Label: s.MaxLatency, Value: report.MaxLatency.String()},
		{Label: s.AvgLatency, Value: report.AvgLatency.String()},
	}
}

// apiStatHeaders 接口统计表头
func apiStatHeaders(s reportStrings) []string {
	return []string{s.APIName, s.MethodLabel, s.RequestsLabel, s.FailedRequests, s.SuccessRate, s.QPS, s.AvgLatency, s.P95, s.P99}
}

// apiStatRows 接口统计行，最多保留前 limit 条
func apiStatRows(report *statistics.Report, s reportStrings, limit int) [][]string {
	if report == nil || len(report.APIStats) == 0 {
		return nil
	}
	stats := append([]statistics.APIStat(nil), report.APIStats...)
	sort.SliceStable(stats, func(i, j int) bool { return stats[i].Requests > stats[j].Requests })
	if limit > 0 && len(stats) > limit {
		stats = stats[:limit]
	}
	rows := make([][]string, 0, len(stats))
	for _, item := range stats {
		name := pickNonEmpty(item.Name, item.URL, "-")
		rows = append(rows, []string{
			name,
			fallbackText(item.Method, "-"),
			fmt.Sprintf("%d", item.Requests),
			fmt.Sprintf("%d", item.Failed),
			fmt.Sprintf("%.2f%%", item.SuccessRate),
			fmt.Sprintf("%.2f", item.QPS),
			fmt.Sprintf("%.2f ms", item.AvgMs),
			fmt.Sprintf("%.2f ms", item.P95Ms),
			fmt.Sprintf("%.2f ms", item.P99Ms),
		})
	}
	return rows
}

// statusCodeRows 状态码分布行，按码值升序
func statusCodeRows(report *statistics.Report, s reportStrings) [][]string {
	if report == nil || len(report.StatusCodes) == 0 {
		return nil
	}
	codes := make([]int, 0, len(report.StatusCodes))
	for code := range report.StatusCodes {
		codes = append(codes, code)
	}
	sort.Ints(codes)
	rows := make([][]string, 0, len(codes))
	for _, code := range codes {
		count := report.StatusCodes[code]
		share := 0.0
		if report.TotalRequests > 0 {
			share = float64(count) * 100 / float64(report.TotalRequests)
		}
		rows = append(rows, []string{fmt.Sprintf("%d", code), fmt.Sprintf("%d", count), fmt.Sprintf("%.2f%%", share)})
	}
	return rows
}

// narrativeFor 结论速览的叙述
//
// HumanizeReport 只产出简体中文叙述，繁体与英文报告不输出该节，避免混入简体；
// 这两种语言的摘要章节已逐项给出本地化结论
func narrativeFor(lang string, report *statistics.Report) *statistics.Narrative {
	if lang != LangZhCN {
		return nil
	}
	n := statistics.HumanizeReport(report)
	if n == nil || n.Headline == "" {
		return nil
	}
	return n
}
