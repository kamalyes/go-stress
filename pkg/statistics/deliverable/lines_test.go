/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\lines_test.go
 * @Description: 测试 deliverable_lines.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRecommendations 建议按可观测事实生成：超时、4xx、无异常
func TestRecommendations(t *testing.T) {
	_, s := stringsFor(LangZhCN)
	timeout := recommendations(&statistics.Report{
		Errors: map[string]uint64{"context deadline exceeded": 3},
	}, s)
	require.NotEmpty(t, timeout)
	assert.Contains(t, strings.Join(timeout, "\n"), "超时")

	client := recommendations(&statistics.Report{StatusCodes: map[int]uint64{401: 5}}, s)
	assert.Contains(t, strings.Join(client, "\n"), "4xx")

	healthy := recommendations(&statistics.Report{TotalRequests: 10, SuccessRequests: 10}, s)
	require.Len(t, healthy, 1)
	assert.Contains(t, healthy[0], "未发现")
	assert.Nil(t, recommendations(nil, s))
}

func TestBreakpointLineLanguages(t *testing.T) {
	// 第 20 秒、并发 210 时 P95 越线，此前最后健康窗口并发 200
	broke := &statistics.BreakpointResult{
		Broke:    true,
		Metric:   statistics.BreakpointMetricP95,
		At:       &statistics.BreakpointPoint{Sec: 20, VU: 210, QPS: 300, P95: 2000},
		LastGood: &statistics.BreakpointPoint{Sec: 19, VU: 200, QPS: 290, P95: 50},
		Stopped:  true,
	}
	_, cn := stringsFor(LangZhCN)
	_, en := stringsFor(LangEn)
	_, tw := stringsFor(LangZhTW)
	zh := breakpointLine(cn, broke)
	assert.Contains(t, zh, "第 20 秒、并发 210 时撑不住：P95 升到 2000ms")
	assert.Contains(t, zh, "此前最后健康负载：并发 200")
	assert.Contains(t, zh, "已自动停止")
	assert.Contains(t, breakpointLine(en, broke), "broke at second 20 with 210 VUs")

	held := &statistics.BreakpointResult{PeakGood: &statistics.BreakpointPoint{Sec: 29, VU: 300, QPS: 390, P95: 50}}
	assert.Contains(t, breakpointLine(tw, held), "壓到結束也沒有撐不住")
	assert.Empty(t, breakpointLine(cn, nil))
}

// TestKneeLine 交付文档的拐点一句话覆盖三种情况
func TestKneeLine(t *testing.T) {
	_, s := stringsFor(LangZhCN)
	assert.Equal(t, "第 8 秒 P95 从 13ms 升到 153ms，拐点前稳定承载约 1760.00 QPS",
		kneeLine(s, &statistics.KneeResult{Found: true, AtSec: 8, Reason: "latency", BaselineP95: 12.86, P95: 152.6, QPS: 1760}))
	assert.Equal(t, "第 6 秒错误率升到 12.00%，拐点前稳定承载约 500.00 QPS",
		kneeLine(s, &statistics.KneeResult{Found: true, AtSec: 6, Reason: "errors", ErrRate: 12, QPS: 500}))
	assert.Contains(t, kneeLine(s, &statistics.KneeResult{BaselineP95: 30, PeakQPS: 500}), "全程未出现")
}

// TestNetworkLine 限速、时延与出口 IP 各自出现；都没配时为空
func TestNetworkLine(t *testing.T) {
	_, cn := stringsFor(LangZhCN)
	_, en := stringsFor(LangEn)
	_, tw := stringsFor(LangZhTW)

	n := &statistics.NetworkInfo{Profile: "3g", DownloadKbps: 1600, UploadKbps: 768, LatencyMs: 300, SourceIPs: 2}
	assert.Equal(t, "3G · 每条连接下行 1.6 Mbps / 上行 768 kbps，往返另加 300ms；延迟含模拟部分，不只是服务端耗时；配置出口 IP 2 个，按连接轮流", networkLine(cn, n))
	assert.Contains(t, networkLine(en, n), "down 1.6 Mbps / up 768 kbps per connection")
	assert.Contains(t, networkLine(tw, n), "按連線輪流")

	assert.Equal(t, "每条连接下行 不限 / 上行 不限，往返另加 50ms；延迟含模拟部分，不只是服务端耗时", networkLine(cn, &statistics.NetworkInfo{LatencyMs: 50}))
	assert.Equal(t, "配置出口 IP 3 个，按连接轮流", networkLine(cn, &statistics.NetworkInfo{SourceIPs: 3}))
	assert.Empty(t, networkLine(cn, nil))
}

func TestTrendLine(t *testing.T) {
	_, cn := stringsFor(LangZhCN)
	worse := &statistics.RunTrend{BaselineRuns: 5, Findings: []statistics.RunTrendFinding{
		{Metric: statistics.RunMetricP95, Baseline: 50, Current: 72, ChangePct: 44, Worse: true},
		{Metric: statistics.RunMetricQPS, Baseline: 1000, Current: 1200, ChangePct: 20},
	}}
	assert.Equal(t, "与同配置近 5 次运行的中位数相比退化：P95 50ms → 72ms（+44%）", trendLine(cn, worse), "有退化时不写改善")
	better := &statistics.RunTrend{BaselineRuns: 3, Findings: []statistics.RunTrendFinding{{Metric: statistics.RunMetricQPS, Baseline: 1000, Current: 1200, ChangePct: 20}}}
	assert.Equal(t, "与同配置近 3 次运行的中位数相比改善：QPS 1000 → 1200（+20%）", trendLine(cn, better))
	assert.Equal(t, "与同配置近 4 次运行的中位数相比没有明显变化", trendLine(cn, &statistics.RunTrend{BaselineRuns: 4}))
	assert.Empty(t, trendLine(cn, &statistics.RunTrend{BaselineRuns: 2}))
	assert.Empty(t, trendLine(cn, nil))
	for _, lang := range []string{LangZhTW, LangEn} {
		_, s := stringsFor(lang)
		assert.Contains(t, trendLine(s, worse), "72ms", lang)
	}
}

func TestScenarioLine(t *testing.T) {
	_, cn := stringsFor(LangZhCN)
	list := []statistics.ScenarioResult{
		{Name: "浏览", QPS: 150, Requests: 9000, ErrPct: 0.5, TargetQPS: 200, Achieved: 75},
		{Name: "下单", QPS: 22.5, Requests: 900, Staged: true},
	}
	assert.Equal(t, "浏览 150.0 QPS、9000 个请求、错误率 0.50%（目标 200.0，达成 75%）；下单 22.5 QPS、900 个请求、错误率 0.00%；未压到目标速率：浏览",
		scenarioLine(cn, list))
	assert.Empty(t, scenarioLine(cn, nil))
}

func TestSlowLine(t *testing.T) {
	samples := []statistics.SlowSample{{API: "order", DurationMs: 2345, TraceID: "abc"}, {API: "order", DurationMs: 900}}
	v := &statistics.SlowVerdict{Phase: statistics.SlowPhaseWait, PhaseCount: 8, Total: 10, API: "order", APICount: 7}
	_, cn := stringsFor(LangZhCN)
	assert.Equal(t, "最慢一条 2.35s（order，追踪 ID abc）；8/10 条主要耗在等待首字节（服务端处理）；7/10 条来自接口 order", slowLine(cn, samples, v))
	_, tw := stringsFor(LangZhTW)
	assert.Contains(t, slowLine(tw, samples, v), "8/10 條主要耗在等待首位元組")
	_, en := stringsFor(LangEn)
	assert.Contains(t, slowLine(en, samples, v), "8 of 10 spent most time in waiting for the first byte")
	assert.Equal(t, "最慢一条 900ms（order）", slowLine(cn, samples[1:], nil))
	assert.Empty(t, slowLine(cn, nil, nil))
}

func TestTargetLine(t *testing.T) {
	_, s := stringsFor(LangZhCN)
	corr := 0.93
	assert.Equal(t, "「CPU」与延迟同涨同落（相关度 0.93），优先排查",
		targetLine(s, &statistics.TargetMetricsResult{Suspect: "CPU", Series: []statistics.TargetMetricSeries{{Name: "CPU", CorrP95: &corr}}}))
	assert.Equal(t, s.TargetNone, targetLine(s, &statistics.TargetMetricsResult{Series: []statistics.TargetMetricSeries{{Name: "CPU"}}}))
	assert.Empty(t, targetLine(s, &statistics.TargetMetricsResult{Series: []statistics.TargetMetricSeries{{Name: "CPU", Error: "x"}}}))
	assert.Empty(t, targetLine(s, nil))
}
