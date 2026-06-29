/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\pkg\statistics\run_trend.go
 * @Description: 跨运行趋势：同一份配置的历次运行连成趋势，本次与近几次的中位数比，标出退化与改善
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"math"
	"sort"
)

const (
	// runTrendMaxPoints 趋势里最多带的历次运行数（含本次）
	runTrendMaxPoints = 20
	// runTrendBaselineRuns 基线取本次之前最近几次的中位数：中位数不怕个别一次跑偏
	runTrendBaselineRuns = 5
	// RunTrendMinBaseline 至少要有这么多次历史才下退化结论，次数太少时只画趋势
	RunTrendMinBaseline = 3

	runTrendP95Pct   = 20.0 // P95 变化超过这个百分比
	runTrendP95MinMs = 5.0  // 且绝对差超过这么多毫秒（几毫秒的抖动不算）
	runTrendQPSPct   = 10.0 // QPS 变化超过这个百分比
	runTrendErrPts   = 1.0  // 错误率变化超过这么多个百分点
)

// 跨运行对比的指标
const (
	RunMetricP95 = "p95"
	RunMetricQPS = "qps"
	RunMetricErr = "err"
)

// RunTrendPoint 一次运行的结果摘要
type RunTrendPoint struct {
	RunID   string  `json:"run_id"`
	At      int64   `json:"at"` // 开始时刻（Unix 秒）
	QPS     float64 `json:"qps"`
	P95Ms   float64 `json:"p95_ms"`
	P99Ms   float64 `json:"p99_ms"`
	ErrPct  float64 `json:"err_pct"` // 失败率（%）
	Current bool    `json:"current,omitempty"`
}

// RunTrendFinding 一项明显的变化
type RunTrendFinding struct {
	Metric    string  `json:"metric"`
	Baseline  float64 `json:"baseline"` // 近几次的中位数
	Current   float64 `json:"current"`
	ChangePct float64 `json:"change_pct"` // 错误率为百分点差
	Worse     bool    `json:"worse"`
}

// RunTrend 本次运行放在同配置历次运行里看
type RunTrend struct {
	Points       []RunTrendPoint   `json:"points"`        // 时间先后，最后一个是本次
	BaselineRuns int               `json:"baseline_runs"` // 参与基线的历次运行数；不足 RunTrendMinBaseline 时不下结论
	Findings     []RunTrendFinding `json:"findings,omitempty"`
}

// Regressed 是否有退化项
func (t *RunTrend) Regressed() bool {
	if t == nil {
		return false
	}
	for _, f := range t.Findings {
		if f.Worse {
			return true
		}
	}
	return false
}

// BuildRunTrend 把本次与同配置的历次运行放在一起；没有历史时返回 nil
//
// history 顺序不限，函数内按开始时刻排序，只取本次之前的
func BuildRunTrend(history []RunTrendPoint, current RunTrendPoint) *RunTrend {
	prior := priorRuns(history, current)
	if len(prior) == 0 {
		return nil
	}
	current.Current = true
	keep := min(len(prior), runTrendMaxPoints-1)
	t := &RunTrend{Points: append(append([]RunTrendPoint(nil), prior[len(prior)-keep:]...), current)}
	base := prior[max(0, len(prior)-runTrendBaselineRuns):]
	t.BaselineRuns = len(base)
	if len(base) >= RunTrendMinBaseline {
		t.Findings = CompareToBaseline(base, current)
	}
	return t
}

// priorRuns 本次之前的历次运行，按开始时刻排序
func priorRuns(history []RunTrendPoint, current RunTrendPoint) []RunTrendPoint {
	out := make([]RunTrendPoint, 0, len(history))
	for _, p := range history {
		if p.RunID != current.RunID && (current.At == 0 || p.At <= current.At) {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out
}

// CompareToBaseline 本次与基线（若干次历史的中位数）比，返回明显变差或变好的指标
func CompareToBaseline(base []RunTrendPoint, cur RunTrendPoint) []RunTrendFinding {
	if len(base) == 0 {
		return nil
	}
	pick := func(f func(RunTrendPoint) float64) float64 {
		vs := make([]float64, len(base))
		for i, p := range base {
			vs[i] = f(p)
		}
		return median(vs)
	}
	var out []RunTrendFinding
	if b := pick(func(p RunTrendPoint) float64 { return p.P95Ms }); b > 0 {
		if pct := (cur.P95Ms - b) / b * 100; math.Abs(pct) >= runTrendP95Pct && math.Abs(cur.P95Ms-b) >= runTrendP95MinMs {
			out = append(out, RunTrendFinding{Metric: RunMetricP95, Baseline: b, Current: cur.P95Ms, ChangePct: pct, Worse: pct > 0})
		}
	}
	if b := pick(func(p RunTrendPoint) float64 { return p.QPS }); b > 0 {
		if pct := (cur.QPS - b) / b * 100; math.Abs(pct) >= runTrendQPSPct {
			out = append(out, RunTrendFinding{Metric: RunMetricQPS, Baseline: b, Current: cur.QPS, ChangePct: pct, Worse: pct < 0})
		}
	}
	b := pick(func(p RunTrendPoint) float64 { return p.ErrPct })
	if d := cur.ErrPct - b; math.Abs(d) >= runTrendErrPts {
		out = append(out, RunTrendFinding{Metric: RunMetricErr, Baseline: b, Current: cur.ErrPct, ChangePct: d, Worse: d > 0})
	}
	return out
}

// RunRegressions 按时间先后的一串同配置运行，逐次与它之前的基线比，返回每次退化的指标（下标与入参对齐）
//
// 用例执行历史里给每一行打标记用；与 BuildRunTrend 同一套口径
func RunRegressions(runs []RunTrendPoint) [][]string {
	out := make([][]string, len(runs))
	for i := range runs {
		base := runs[max(0, i-runTrendBaselineRuns):i]
		if len(base) < RunTrendMinBaseline {
			continue
		}
		for _, f := range CompareToBaseline(base, runs[i]) {
			if f.Worse {
				out[i] = append(out[i], f.Metric)
			}
		}
	}
	return out
}
