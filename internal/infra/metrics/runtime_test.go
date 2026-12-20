/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\metrics\runtime_test.go
 * @Description: 运行时指标单测：MCP、模型、工具、审批、知识检索与控制面 HTTP 渲染
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package metrics

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func TestRuntimeMetricsRender(t *testing.T) {
	registry := NewRegistry()
	registry.SetMCPHealth(true, true, 12, "")
	registry.RecordMCPCall("stress_run", 120*time.Millisecond, nil)
	registry.RecordMCPCall("stress_run", 80*time.Millisecond, errors.New("boom"))
	registry.RecordModelCall("api.example.com", "gpt-x", "main", 2*time.Second, nil, 100, 50)
	registry.RecordModelCall("api.example.com", "gpt-x", "main", 3*time.Second, errors.New("timeout"), 10, 0)
	registry.RecordToolCall("stress_run", 150*time.Millisecond, nil)
	registry.RecordToolCall("stress_run", 50*time.Millisecond, errors.New("bad args"))
	registry.RecordApproval("allow")
	registry.RecordApproval("timeout")
	registry.RecordKnowledge("search", 30*time.Millisecond, nil, 3)
	registry.RecordHTTPRequest("GET", "/api/v1/plans/:id", 200, 40*time.Millisecond)

	text := Render(Snapshot{Runtime: registry.Snapshot()})
	expects := []string{
		"go_stress_mcp_up 1",
		"go_stress_mcp_tools 12",
		`go_stress_mcp_tool_calls_total{tool="stress_run",status="ok"} 1`,
		`go_stress_mcp_tool_calls_total{tool="stress_run",status="error"} 1`,
		"go_stress_mcp_tool_call_duration_seconds_bucket{tool=\"stress_run\",le=\"0.1\"} 1",
		"go_stress_mcp_tool_call_duration_seconds_bucket{tool=\"stress_run\",le=\"+Inf\"} 2",
		"go_stress_mcp_tool_call_duration_seconds_sum{tool=\"stress_run\"} 0.200000",
		"go_stress_mcp_tool_call_duration_seconds_count{tool=\"stress_run\"} 2",
		`go_stress_llm_calls_total{provider="api.example.com",model="gpt-x",role="main",status="ok"} 1`,
		`go_stress_llm_calls_total{provider="api.example.com",model="gpt-x",role="main",status="error"} 1`,
		`go_stress_llm_tokens_total{provider="api.example.com",model="gpt-x",role="main",type="prompt"} 110`,
		`go_stress_llm_tokens_total{provider="api.example.com",model="gpt-x",role="main",type="completion"} 50`,
		`go_stress_assistant_tool_calls_total{tool="stress_run",status="ok"} 1`,
		`go_stress_assistant_tool_calls_total{tool="stress_run",status="error"} 1`,
		`go_stress_assistant_approvals_total{decision="allow"} 1`,
		`go_stress_assistant_approvals_total{decision="timeout"} 1`,
		`go_stress_knowledge_retrieval_total{operation="search",status="ok"} 1`,
		`go_stress_knowledge_retrieval_hits_total{operation="search"} 3`,
		`go_stress_control_http_requests_total{method="GET",route="/api/v1/plans/:id",status="200"} 1`,
		`go_stress_control_http_request_duration_seconds_count{method="GET",route="/api/v1/plans/:id",status="200"} 1`,
	}
	for _, expect := range expects {
		if !strings.Contains(text, expect) {
			t.Errorf("渲染结果缺少 %q\n%s", expect, text)
		}
	}
}

// TestHistogramQuantile 校验分位数与 Prometheus histogram_quantile 的桶内插值一致
func TestHistogramQuantile(t *testing.T) {
	empty := newHistogram()
	if got := empty.Quantile(0.95); got != 0 {
		t.Fatalf("无样本时分位数应为 0，实际 %v", got)
	}

	// 10 次 0.02 秒：全部落在 0.05 桶，rank 5 / 9.5 都按桶内比例插值
	fast := newHistogram()
	for i := 0; i < 10; i++ {
		fast.observe(0.02)
	}
	assertClose(t, "P50", fast.Quantile(0.5), 0.025)
	assertClose(t, "P95", fast.Quantile(0.95), 0.0475)

	// 0.08 与 0.12 各一次：P50 命中 0.1 桶上界，P95 在 0.1~0.25 桶内插值
	mixed := newHistogram()
	mixed.observe(0.08)
	mixed.observe(0.12)
	assertClose(t, "P50", mixed.Quantile(0.5), 0.1)
	assertClose(t, "P95", mixed.Quantile(0.95), 0.235)

	// 超出最后一个有限边界时只能回落到 10 秒
	slow := newHistogram()
	slow.observe(30)
	slow.observe(45)
	assertClose(t, "P50", slow.Quantile(0.5), 10)

	snapshot := mixed.snapshot()
	assertClose(t, "snapshot.P50", snapshot.P50, 0.1)
	assertClose(t, "snapshot.P95", snapshot.P95, 0.235)
}

// assertClose 浮点分位数比较：允许浮点误差
func assertClose(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("%s 期望 %v，实际 %v", name, want, got)
	}
}

// TestTrendSamplerAggregatesP95 校验趋势点按分区合并直方图求 P95，并裁掉窗口外的旧点
func TestTrendSamplerAggregatesP95(t *testing.T) {
	registry := NewRegistry()
	registry.RecordMCPCall("stress_run", 120*time.Millisecond, nil)
	registry.RecordMCPCall("browser_open", 3*time.Second, nil)
	registry.RecordHTTPRequest("GET", "/api/v1/plans", 200, 40*time.Millisecond)
	registry.sampleTrend()

	snapshot := registry.Snapshot()
	if len(snapshot.Trend) != 1 {
		t.Fatalf("趋势应有一个采样点，实际 %d", len(snapshot.Trend))
	}
	if snapshot.TrendWindowSeconds != int(DefaultTrendWindow/time.Second) || snapshot.TrendIntervalSeconds != int(TrendInterval/time.Second) {
		t.Fatalf("窗口与采样间隔应随快照下发: %+v", snapshot)
	}
	if len(snapshot.TrendAreas) != len(TrendAreas) || snapshot.TrendAreas[0].Key != "mcp" {
		t.Fatalf("趋势分区清单应随快照下发: %+v", snapshot.TrendAreas)
	}
	if len(snapshot.TrendWindowOptions) != len(trendWindows) || snapshot.TrendWindowOptions[0] != 300 {
		t.Fatalf("可选窗口应随快照下发: %+v", snapshot.TrendWindowOptions)
	}
	point := snapshot.Trend[0]
	if point.Values["http"] <= 0 {
		t.Fatalf("控制面 P95 应有值: %+v", point)
	}
	if point.Values["model"] != 0 || point.Values["tool"] != 0 || point.Values["knowledge"] != 0 {
		t.Fatalf("没有调用记录的分区应为 0: %+v", point)
	}
	// 0.12s 与 3s 合并后 P95 落在 2.5~5 秒桶内：不是两个分位数的平均值
	if point.Values["mcp"] <= 2.5 {
		t.Fatalf("合并后 P95 应超过 2.5 秒，实际 %v", point.Values["mcp"])
	}

	// 采样环上限之外的旧点在下次采样时被裁掉：剩下环内的两个点
	registry.mu.Lock()
	registry.trend = append([]TrendPoint{{At: time.Now().Add(-2 * MaxTrendWindow)}}, registry.trend...)
	registry.mu.Unlock()
	registry.sampleTrend()
	if got := len(registry.Snapshot().Trend); got != 2 {
		t.Fatalf("环外采样应被裁掉，实际保留 %d", got)
	}
}

// TestSnapshotWindowFiltersTrend 校验按请求窗口裁剪趋势点，且窗口上下界被规范化
func TestSnapshotWindowFiltersTrend(t *testing.T) {
	registry := NewRegistry()
	oldPoint := TrendPoint{At: time.Now().Add(-20 * time.Minute), Values: map[string]float64{"http": 0.2}}
	middlePoint := TrendPoint{At: time.Now().Add(-8 * time.Minute), Values: map[string]float64{"http": 0.3}}
	latestPoint := TrendPoint{At: time.Now(), Values: map[string]float64{"http": 0.4}}
	registry.mu.Lock()
	registry.trend = []TrendPoint{oldPoint, middlePoint, latestPoint}
	registry.mu.Unlock()

	short := registry.SnapshotWindow(10 * time.Minute)
	if len(short.Trend) != 2 || short.Trend[0].At != middlePoint.At {
		t.Fatalf("10 分钟窗口应只剩 8 分钟前与当前两个点: %+v", short.Trend)
	}
	if short.TrendWindowSeconds != 600 {
		t.Fatalf("窗口秒数应回传 600，实际 %d", short.TrendWindowSeconds)
	}
	// 快照里的值表是独立副本，改快照不会污染采样环
	short.Trend[0].Values["http"] = 9
	if middlePoint.Values["http"] != 0.3 {
		t.Fatalf("快照应拷贝值表: %+v", middlePoint.Values)
	}

	wide := registry.SnapshotWindow(30 * time.Minute)
	if len(wide.Trend) != 3 {
		t.Fatalf("30 分钟窗口应保留全部三个点，实际 %d", len(wide.Trend))
	}

	// 非正窗口回落默认值，超过上限按上限截断
	if got := registry.SnapshotWindow(0).TrendWindowSeconds; got != int(DefaultTrendWindow/time.Second) {
		t.Fatalf("0 窗口应回落默认值，实际 %d", got)
	}
	if got := registry.SnapshotWindow(2 * time.Hour).TrendWindowSeconds; got != int(MaxTrendWindow/time.Second) {
		t.Fatalf("超上限窗口应被截断为 60 分钟，实际 %d", got)
	}
}

func TestRegistryResetAndMCPHealth(t *testing.T) {
	registry := NewRegistry()
	registry.SetMCPHealth(true, true, 1, "")
	registry.RecordMCPCall("browser_open", time.Millisecond, errors.New("down"))
	registry.RecordApproval("deny")
	snapshot := registry.Snapshot()
	if !snapshot.MCP.Healthy || snapshot.MCP.LastError != "down" {
		t.Fatalf("工具报错不应改变 MCP 健康状态，仅记录最近错误: %+v", snapshot.MCP)
	}
	if len(snapshot.MCPTools) != 1 || snapshot.MCPTools[0].Errors != 1 {
		t.Fatalf("MCP 工具统计不符: %+v", snapshot.MCPTools)
	}
	registry.Reset()
	empty := registry.Snapshot()
	if len(empty.MCPTools) != 0 || len(empty.Approvals) != 0 {
		t.Fatalf("重置后应清空统计: %+v", empty)
	}
}
