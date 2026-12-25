/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\pkg\statistics\run_trend_test.go
 * @Description: 跨运行趋势测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func trendRun(i int, qps, p95, errPct float64) RunTrendPoint {
	return RunTrendPoint{RunID: fmt.Sprintf("r%d", i), At: int64(1000 + i*60), QPS: qps, P95Ms: p95, P99Ms: p95 * 1.5, ErrPct: errPct}
}

func TestBuildRunTrendRegression(t *testing.T) {
	// 打乱顺序传入，含一个比本次晚的运行（不应计入）
	history := []RunTrendPoint{trendRun(3, 1010, 51, 0.1), trendRun(1, 990, 49, 0), trendRun(5, 1000, 50, 0.2), trendRun(2, 1005, 300, 0), trendRun(4, 995, 50, 0), trendRun(99, 10, 9999, 50)}
	cur := trendRun(6, 820, 72, 1.6)
	tr := BuildRunTrend(history, cur)
	require.NotNil(t, tr)
	require.Len(t, tr.Points, 6)
	assert.Equal(t, "r1", tr.Points[0].RunID, "按时间先后")
	assert.True(t, tr.Points[5].Current)
	assert.Equal(t, 5, tr.BaselineRuns)
	assert.True(t, tr.Regressed())

	by := map[string]RunTrendFinding{}
	for _, f := range tr.Findings {
		by[f.Metric] = f
	}
	require.Len(t, by, 3)
	assert.Equal(t, 50.0, by[RunMetricP95].Baseline, "中位数不受 r2 那次 300ms 的离群值影响")
	assert.InDelta(t, 44, by[RunMetricP95].ChangePct, 0.01)
	assert.InDelta(t, -18, by[RunMetricQPS].ChangePct, 0.01)
	assert.InDelta(t, 1.6, by[RunMetricErr].ChangePct, 0.01, "基线错误率中位数为 0")
	for _, f := range tr.Findings {
		assert.True(t, f.Worse)
	}
}

func TestBuildRunTrendThresholdsAndImprovement(t *testing.T) {
	base := []RunTrendPoint{trendRun(1, 1000, 10, 0), trendRun(2, 1000, 10, 0), trendRun(3, 1000, 10, 0)}
	// P95 +30% 但只多 3ms：抖动，不算
	assert.Empty(t, BuildRunTrend(base, trendRun(4, 950, 13, 0.5)).Findings)

	better := BuildRunTrend(base, trendRun(4, 1300, 10, 0))
	require.Len(t, better.Findings, 1)
	assert.Equal(t, RunMetricQPS, better.Findings[0].Metric)
	assert.False(t, better.Findings[0].Worse)
	assert.False(t, better.Regressed())
}

func TestBuildRunTrendTooFewRuns(t *testing.T) {
	assert.Nil(t, BuildRunTrend(nil, trendRun(1, 1, 1, 0)))
	tr := BuildRunTrend([]RunTrendPoint{trendRun(1, 1000, 10, 0), trendRun(2, 1000, 10, 0)}, trendRun(3, 100, 900, 50))
	require.NotNil(t, tr)
	assert.Len(t, tr.Points, 3, "只有两次历史时只画趋势")
	assert.Empty(t, tr.Findings)
	assert.Equal(t, 2, tr.BaselineRuns)
}

func TestBuildRunTrendCapsPoints(t *testing.T) {
	var history []RunTrendPoint
	for i := 0; i < 40; i++ {
		history = append(history, trendRun(i, 1000, 10, 0))
	}
	tr := BuildRunTrend(history, trendRun(50, 1000, 10, 0))
	assert.Len(t, tr.Points, runTrendMaxPoints)
	assert.Equal(t, "r21", tr.Points[0].RunID, "保留最近的")
}

func TestRunRegressions(t *testing.T) {
	runs := []RunTrendPoint{trendRun(1, 1000, 10, 0), trendRun(2, 1000, 10, 0), trendRun(3, 1000, 50, 0), trendRun(4, 1000, 10, 0), trendRun(5, 700, 10, 3)}
	got := RunRegressions(runs)
	require.Len(t, got, 5)
	assert.Nil(t, got[2], "前面不足 3 次不判断")
	assert.Nil(t, got[3])
	assert.Equal(t, []string{RunMetricQPS, RunMetricErr}, got[4])
}

func TestTrendLine(t *testing.T) {
	_, cn := stringsFor(ReportLangZhCN)
	worse := &RunTrend{BaselineRuns: 5, Findings: []RunTrendFinding{
		{Metric: RunMetricP95, Baseline: 50, Current: 72, ChangePct: 44, Worse: true},
		{Metric: RunMetricQPS, Baseline: 1000, Current: 1200, ChangePct: 20},
	}}
	assert.Equal(t, "与同配置近 5 次运行的中位数相比退化：P95 50ms → 72ms（+44%）", trendLine(cn, worse), "有退化时不写改善")
	better := &RunTrend{BaselineRuns: 3, Findings: []RunTrendFinding{{Metric: RunMetricQPS, Baseline: 1000, Current: 1200, ChangePct: 20}}}
	assert.Equal(t, "与同配置近 3 次运行的中位数相比改善：QPS 1000 → 1200（+20%）", trendLine(cn, better))
	assert.Equal(t, "与同配置近 4 次运行的中位数相比没有明显变化", trendLine(cn, &RunTrend{BaselineRuns: 4}))
	assert.Empty(t, trendLine(cn, &RunTrend{BaselineRuns: 2}))
	assert.Empty(t, trendLine(cn, nil))
	for _, lang := range []string{ReportLangZhTW, ReportLangEn} {
		_, s := stringsFor(lang)
		assert.Contains(t, trendLine(s, worse), "72ms", lang)
	}
}
