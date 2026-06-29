/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\pkg\statistics\compare.go
 * @Description: 报告 A/B 与多轮趋势对比：指标差异、成功率置信区间、显著性提示与趋势判断
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"fmt"
	"math"
	"strings"
)

// RunLabel 一次运行在对比中的标签：版本与环境用于多版本、多环境对比
//
// [EN] Labels a run for multi-version / multi-environment comparisons.
type RunLabel struct {
	RunID       string
	Label       string
	Version     string
	Environment string
}

// RunMetricSummary 单次运行的可比指标摘要
type RunMetricSummary struct {
	RunID            string  `json:"run_id"`
	Label            string  `json:"label,omitempty"`
	Version          string  `json:"version,omitempty"`
	Environment      string  `json:"environment,omitempty"`
	TotalRequests    uint64  `json:"total_requests"`
	FailedRequests   uint64  `json:"failed_requests"`
	SuccessRate      float64 `json:"success_rate"`
	SuccessRateLower float64 `json:"success_rate_lower"`
	SuccessRateUpper float64 `json:"success_rate_upper"`
	QPS              float64 `json:"qps"`
	AvgLatencyMS     float64 `json:"avg_latency_ms"`
	P95LatencyMS     float64 `json:"p95_latency_ms"`
	P99LatencyMS     float64 `json:"p99_latency_ms"`
}

// MetricComparison 单个指标的对比结果
type MetricComparison struct {
	Name         string  `json:"name"`
	Unit         string  `json:"unit"`
	Base         float64 `json:"base"`
	Candidate    float64 `json:"candidate"`
	Delta        float64 `json:"delta"`
	DeltaPercent float64 `json:"delta_percent"`
	Direction    string  `json:"direction"` // better / worse / unchanged
	Significant  bool    `json:"significant"`
	Note         string  `json:"note,omitempty"`
}

// PairComparison 基线与候选两次运行的对比
type PairComparison struct {
	BaseRunID       string             `json:"base_run_id"`
	CandidateRunID  string             `json:"candidate_run_id"`
	Metrics         []MetricComparison `json:"metrics"`
	Significant     bool               `json:"significant"`
	Hints           []string           `json:"hints,omitempty"`
	SuccessRateDiff float64            `json:"success_rate_diff"`
}

// MultiComparison 多轮对比结果
type MultiComparison struct {
	Runs    []RunMetricSummary `json:"runs"`
	Pairs   []PairComparison   `json:"pairs"`
	Trend   string             `json:"trend"` // improving / regressing / stable / insufficient
	Summary string             `json:"summary"`
}

// CompareRuns 对多次运行做 A/B 与多轮趋势对比
//
// 第一次运行作为基线，其余运行逐个与基线比较；成功率用 Wilson 区间与双比例 z 检验判断显著性
//
// [EN] Compares runs pairwise against the first baseline and derives an overall trend.
func CompareRuns(runs []*Report, labels []RunLabel) *MultiComparison {
	result := &MultiComparison{Runs: make([]RunMetricSummary, 0, len(runs)), Pairs: make([]PairComparison, 0)}
	valid := make([]*Report, 0, len(runs))
	for index, report := range runs {
		if report == nil {
			continue
		}
		var label RunLabel
		if index < len(labels) {
			label = labels[index]
		}
		valid = append(valid, report)
		result.Runs = append(result.Runs, summarizeRun(report, label))
	}
	if len(result.Runs) < 2 {
		result.Trend = "insufficient"
		result.Summary = "至少需要两次运行才能做对比"
		return result
	}

	baseReport := valid[0]
	baseSummary := result.Runs[0]
	for i := 1; i < len(valid); i++ {
		pair := comparePair(baseReport, valid[i], baseSummary, result.Runs[i])
		result.Pairs = append(result.Pairs, pair)
	}
	result.Trend = deriveTrend(result.Runs)
	result.Summary = buildCompareSummary(result)
	return result
}

// summarizeRun 从报告提取指标摘要并计算成功率 Wilson 置信区间
func summarizeRun(report *Report, label RunLabel) RunMetricSummary {
	summary := RunMetricSummary{
		RunID:          label.RunID,
		Label:          label.Label,
		Version:        label.Version,
		Environment:    label.Environment,
		TotalRequests:  report.TotalRequests,
		FailedRequests: report.FailedRequests,
		SuccessRate:    report.SuccessRate,
		QPS:            report.QPS,
		AvgLatencyMS:   float64(report.AvgLatency) / float64(timeMillisecond),
		P95LatencyMS:   float64(report.P95Latency) / float64(timeMillisecond),
		P99LatencyMS:   float64(report.P99Latency) / float64(timeMillisecond),
	}
	lower, upper := wilsonInterval(report.SuccessRate, report.TotalRequests)
	summary.SuccessRateLower = lower
	summary.SuccessRateUpper = upper
	return summary
}

// timeMillisecond 一毫秒的纳秒数，避免引入 time 包别名冲突
const timeMillisecond = 1_000_000

// wilsonInterval 计算成功率的 Wilson 置信区间（95%），返回百分比
//
// [EN] Wilson score interval (95%) for a success rate expressed as a percentage.
func wilsonInterval(successRate float64, total uint64) (float64, float64) {
	if total == 0 {
		return 0, 0
	}
	const z = 1.96
	p := successRate / 100
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	n := float64(total)
	denominator := 1 + z*z/n
	center := (p + z*z/(2*n)) / denominator
	margin := z * math.Sqrt(p*(1-p)/n+z*z/(4*n*n)) / denominator
	lower := (center - margin) * 100
	upper := (center + margin) * 100
	if lower < 0 {
		lower = 0
	}
	if upper > 100 {
		upper = 100
	}
	return lower, upper
}

// comparePair 比较基线与候选
func comparePair(base, candidate *Report, baseSummary, candidateSummary RunMetricSummary) PairComparison {
	pair := PairComparison{
		BaseRunID:       baseSummary.RunID,
		CandidateRunID:  candidateSummary.RunID,
		SuccessRateDiff: candidateSummary.SuccessRate - baseSummary.SuccessRate,
	}
	successSig, z := twoProportionSignificant(
		base.SuccessRate, base.TotalRequests,
		candidate.SuccessRate, candidate.TotalRequests,
	)
	pair.Metrics = append(pair.Metrics,
		metricDiff("成功率", "%", baseSummary.SuccessRate, candidateSummary.SuccessRate, true, successSig,
			fmt.Sprintf("z=%.2f，95%% 置信区间 %.2f%%–%.2f%% vs %.2f%%–%.2f%%", z,
				baseSummary.SuccessRateLower, baseSummary.SuccessRateUpper,
				candidateSummary.SuccessRateLower, candidateSummary.SuccessRateUpper)),
		metricDiff("QPS", "", baseSummary.QPS, candidateSummary.QPS, true, false, ""),
		metricDiff("平均延迟", "ms", baseSummary.AvgLatencyMS, candidateSummary.AvgLatencyMS, false, false, ""),
		metricDiff("P95 延迟", "ms", baseSummary.P95LatencyMS, candidateSummary.P95LatencyMS, false, false, ""),
		metricDiff("P99 延迟", "ms", baseSummary.P99LatencyMS, candidateSummary.P99LatencyMS, false, false, ""),
	)
	if successSig {
		pair.Significant = true
		if pair.SuccessRateDiff < 0 {
			pair.Hints = append(pair.Hints, fmt.Sprintf("成功率显著下降 %.2f 个百分点，建议先定位失败原因", -pair.SuccessRateDiff))
		} else {
			pair.Hints = append(pair.Hints, fmt.Sprintf("成功率显著提升 %.2f 个百分点", pair.SuccessRateDiff))
		}
	}
	if baseSummary.P95LatencyMS > 0 {
		p95Delta := (candidateSummary.P95LatencyMS - baseSummary.P95LatencyMS) / baseSummary.P95LatencyMS * 100
		if math.Abs(p95Delta) >= 10 {
			pair.Significant = true
			if p95Delta > 0 {
				pair.Hints = append(pair.Hints, fmt.Sprintf("P95 延迟上升 %.1f%%，存在明显长尾退化", p95Delta))
			} else {
				pair.Hints = append(pair.Hints, fmt.Sprintf("P95 延迟下降 %.1f%%，长尾改善", -p95Delta))
			}
		}
	}
	return pair
}

// metricDiff 计算单指标差异与方向
func metricDiff(name, unit string, base, candidate float64, higherBetter, significant bool, note string) MetricComparison {
	diff := MetricComparison{
		Name:        name,
		Unit:        unit,
		Base:        base,
		Candidate:   candidate,
		Delta:       candidate - base,
		Significant: significant,
		Note:        note,
	}
	if base != 0 {
		diff.DeltaPercent = (candidate - base) / base * 100
	}
	switch {
	case math.Abs(diff.Delta) < 1e-9:
		diff.Direction = "unchanged"
	case (diff.Delta > 0) == higherBetter:
		diff.Direction = "better"
	default:
		diff.Direction = "worse"
	}
	return diff
}

// twoProportionSignificant 双比例 z 检验：返回是否显著（|z|>=1.96）与 z 值
//
// [EN] Two-proportion z-test for success-rate differences.
func twoProportionSignificant(baseRate float64, baseTotal uint64, candRate float64, candTotal uint64) (bool, float64) {
	if baseTotal == 0 || candTotal == 0 {
		return false, 0
	}
	p1 := baseRate / 100
	p2 := candRate / 100
	n1 := float64(baseTotal)
	n2 := float64(candTotal)
	pooled := (p1*n1 + p2*n2) / (n1 + n2)
	if pooled <= 0 || pooled >= 1 {
		return false, 0
	}
	se := math.Sqrt(pooled * (1 - pooled) * (1/n1 + 1/n2))
	if se == 0 {
		return false, 0
	}
	z := (p2 - p1) / se
	return math.Abs(z) >= 1.96, z
}

// deriveTrend 根据首尾两次运行判断整体趋势
func deriveTrend(runs []RunMetricSummary) string {
	if len(runs) < 2 {
		return "insufficient"
	}
	first, last := runs[0], runs[len(runs)-1]
	if math.Abs(last.SuccessRate-first.SuccessRate) >= 0.5 {
		if last.SuccessRate > first.SuccessRate {
			return "improving"
		}
		return "regressing"
	}
	if first.P95LatencyMS > 0 {
		change := (last.P95LatencyMS - first.P95LatencyMS) / first.P95LatencyMS * 100
		if change <= -10 {
			return "improving"
		}
		if change >= 10 {
			return "regressing"
		}
	}
	return "stable"
}

// buildCompareSummary 生成一句结论
func buildCompareSummary(result *MultiComparison) string {
	trendText := map[string]string{
		"improving":  "整体趋势向好",
		"regressing": "整体趋势变差",
		"stable":     "整体表现平稳",
	}[result.Trend]
	if trendText == "" {
		trendText = "趋势数据不足"
	}
	base, last := result.Runs[0], result.Runs[len(result.Runs)-1]
	return fmt.Sprintf("%s：共 %d 轮，成功率 %.2f%% → %.2f%%，P95 %.0fms → %.0fms",
		trendText, len(result.Runs), base.SuccessRate, last.SuccessRate, base.P95LatencyMS, last.P95LatencyMS)
}

// RenderMarkdown 把多轮对比渲染为 Markdown 表格
//
// [EN] Renders the multi-run comparison as Markdown.
func (m *MultiComparison) RenderMarkdown() string {
	if m == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("## 多轮对比\n\n")
	if m.Summary != "" {
		b.WriteString(m.Summary + "\n\n")
	}
	b.WriteString("| 运行 | 版本 | 环境 | 成功率 | 95% 置信区间 | QPS | P95 | P99 |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|\n")
	for _, run := range m.Runs {
		b.WriteString(fmt.Sprintf("| %s | %s | %s | %.2f%% | %.2f%%–%.2f%% | %.1f | %.0fms | %.0fms |\n",
			firstNonEmpty(run.Label, run.RunID), run.Version, run.Environment,
			run.SuccessRate, run.SuccessRateLower, run.SuccessRateUpper,
			run.QPS, run.P95LatencyMS, run.P99LatencyMS))
	}
	for _, pair := range m.Pairs {
		b.WriteString(fmt.Sprintf("\n### %s → %s\n\n", pair.BaseRunID, pair.CandidateRunID))
		b.WriteString("| 指标 | 基线 | 候选 | 变化 | 方向 | 显著 |\n|---|---|---|---|---|---|\n")
		for _, metric := range pair.Metrics {
			direction := map[string]string{"better": "改善", "worse": "变差", "unchanged": "持平"}[metric.Direction]
			flag := "否"
			if metric.Significant {
				flag = "是"
			}
			unit := metric.Unit
			b.WriteString(fmt.Sprintf("| %s | %.2f%s | %.2f%s | %+.2f%% | %s | %s |\n",
				metric.Name, metric.Base, unit, metric.Candidate, unit, metric.DeltaPercent, direction, flag))
		}
		for _, hint := range pair.Hints {
			b.WriteString("\n- " + hint + "\n")
		}
	}
	return b.String()
}

// firstNonEmpty 返回第一个非空字符串
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
