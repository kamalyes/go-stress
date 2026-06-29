/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\statistics\baseline.go
 * @Description: 报告基线对比（本次 vs 上一次的 report.json）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
)

// Baseline 基线报告中的可比较指标
//
// 只读取 report.json 里的汇总口径，不碰明细：
// 对比的目的是「这次是不是比上次差」，而不是回放上一轮的每一条请求
type Baseline struct {
	TotalRequests  uint64  `json:"total_requests"`
	FailedRequests uint64  `json:"failed_requests"`
	SuccessRate    float64 `json:"success_rate"`
	QPS            float64 `json:"qps"`
	AvgLatencyMs   float64 `json:"avg_latency"`
	P50LatencyMs   float64 `json:"p50_latency"`
	P90LatencyMs   float64 `json:"p90_latency"`
	P95LatencyMs   float64 `json:"p95_latency"`
	P99LatencyMs   float64 `json:"p99_latency"`
	TotalTimeMs    float64 `json:"total_time_ms"`
}

// BaselineMetric 单项指标的对比结果
type BaselineMetric struct {
	Name          string  `json:"name"`
	Unit          string  `json:"unit"`
	Baseline      float64 `json:"baseline"`
	Current       float64 `json:"current"`
	Delta         float64 `json:"delta"`
	DeltaPercent  float64 `json:"delta_percent"`
	LowerIsBetter bool    `json:"lower_is_better"`
	// Regressed 本次是否明确变差（变化小于容差时不算）
	Regressed bool `json:"regressed"`
}

// BaselineComparison 整份报告的对比结果
type BaselineComparison struct {
	// BaselinePath 基线文件路径，便于回查是哪一轮作为基准
	BaselinePath string `json:"baseline_path"`
	// BaselineRequests 基线请求数：与本次相差过大时，结论需要打折看
	BaselineRequests uint64 `json:"baseline_requests"`
	// CurrentRequests 本次请求数
	CurrentRequests uint64           `json:"current_requests"`
	Metrics         []BaselineMetric `json:"metrics"`
}

// baselineTolerancePercent 变化小于该百分比时视为持平
//
// 压测本身有噪声，1% 以内的抖动不足以支撑「变快/变慢」的结论；
// 不设容差的话每次对比都会出现一排红绿箭头，反而没人看
const baselineTolerancePercent = 1.0

// LoadBaseline 从 report.json 读取基线指标
func LoadBaseline(path string) (*Baseline, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取基线报告失败: %w", err)
	}

	var baseline Baseline
	if err := json.Unmarshal(data, &baseline); err != nil {
		return nil, fmt.Errorf("解析基线报告失败: %w（需要 go-stress 导出的 report.json）", err)
	}
	if baseline.TotalRequests == 0 && baseline.QPS == 0 {
		return nil, fmt.Errorf("基线报告缺少可比较指标（total_requests / qps 均为空）: %s", path)
	}
	return &baseline, nil
}

// CompareWithBaseline 读取基线并与本次报告对比
func CompareWithBaseline(report *Report, path string) (*BaselineComparison, error) {
	baseline, err := LoadBaseline(path)
	if err != nil {
		return nil, err
	}
	if report == nil {
		return nil, fmt.Errorf("本次报告为空，无法对比基线")
	}

	metrics := []BaselineMetric{
		newBaselineMetric("成功率", "%", baseline.SuccessRate, report.SuccessRate, false),
		newBaselineMetric("QPS", "req/s", baseline.QPS, report.QPS, false),
		newBaselineMetric("平均耗时", "ms", baseline.AvgLatencyMs, DurationMillis(report.AvgLatency), true),
		newBaselineMetric("P50", "ms", baseline.P50LatencyMs, DurationMillis(report.P50Latency), true),
		newBaselineMetric("P90", "ms", baseline.P90LatencyMs, DurationMillis(report.P90Latency), true),
		newBaselineMetric("P95", "ms", baseline.P95LatencyMs, DurationMillis(report.P95Latency), true),
		newBaselineMetric("P99", "ms", baseline.P99LatencyMs, DurationMillis(report.P99Latency), true),
	}

	return &BaselineComparison{
		BaselinePath:     path,
		BaselineRequests: baseline.TotalRequests,
		CurrentRequests:  report.TotalRequests,
		Metrics:          metrics,
	}, nil
}

// newBaselineMetric 计算单项对比
func newBaselineMetric(name, unit string, base, current float64, lowerIsBetter bool) BaselineMetric {
	delta := current - base
	percent := 0.0
	if base != 0 {
		percent = delta / base * 100
	}

	regressed := false
	if math.Abs(percent) >= baselineTolerancePercent {
		if lowerIsBetter {
			regressed = delta > 0
		} else {
			regressed = delta < 0
		}
	}

	return BaselineMetric{
		Name:          name,
		Unit:          unit,
		Baseline:      base,
		Current:       current,
		Delta:         delta,
		DeltaPercent:  percent,
		LowerIsBetter: lowerIsBetter,
		Regressed:     regressed,
	}
}

// PrintBaseline 打印基线对比表
func (r *Report) PrintBaseline() {
	if r == nil || r.Baseline == nil {
		return
	}

	table := [][]string{{"指标", "基线", "本次", "变化"}}
	for _, m := range r.Baseline.Metrics {
		table = append(table, []string{
			m.Name,
			formatBaselineValue(m, m.Baseline),
			formatBaselineValue(m, m.Current),
			formatBaselineDelta(m),
		})
	}
	r.logger.Info("🧭 基线对比（基准请求数 %d，本次 %d）",
		r.Baseline.BaselineRequests, r.Baseline.CurrentRequests)
	r.logger.ConsoleTable(table)
}

// formatBaselineValue 按单位格式化指标值
func formatBaselineValue(m BaselineMetric, v float64) string {
	switch m.Unit {
	case "%":
		return strconv.FormatFloat(v, 'f', 2, 64) + "%"
	case "ms":
		return strconv.FormatFloat(v, 'f', 2, 64) + "ms"
	default:
		return strconv.FormatFloat(v, 'f', 2, 64)
	}
}

// formatBaselineDelta 格式化变化幅度，并标出方向
func formatBaselineDelta(m BaselineMetric) string {
	if math.Abs(m.DeltaPercent) < baselineTolerancePercent {
		return "— 持平"
	}
	if m.Regressed {
		return fmt.Sprintf("%+.2f%% ⚠️  变差", m.DeltaPercent)
	}
	return fmt.Sprintf("%+.2f%% ✅ 改善", m.DeltaPercent)
}
