/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\infra\metrics\registry_test.go
 * @Description: 测试 registry.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package metrics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewHistogram 桶数量为有限边界数 + 1
func TestNewHistogram(t *testing.T) {
	h := newHistogram()
	assert.Len(t, h.Buckets, len(LatencyBuckets)+1)
	assert.Zero(t, h.Count)
	assert.Zero(t, h.Sum)
}

// TestHistogramObserve 累计桶：值落入自身及所有更大边界的桶
func TestHistogramObserve(t *testing.T) {
	h := newHistogram()
	h.observe(0.05) // 恰在边界上计入该桶
	h.observe(0.3)
	h.observe(20)
	assert.Equal(t, []int64{1, 1, 1, 2, 2, 2, 2, 2, 3}, h.Buckets)
	assert.EqualValues(t, 3, h.Count)
	assert.InDelta(t, 20.35, h.Sum, 1e-9)

	// nil 安全
	var nilHist *Histogram
	assert.NotPanics(t, func() { nilHist.observe(1) })

	// 桶长度异常时重建
	broken := &Histogram{Buckets: []int64{9}}
	broken.observe(1)
	assert.Equal(t, []int64{0, 0, 0, 0, 1, 1, 1, 1, 1}, broken.Buckets)
}

// TestHistogramQuantileEdges 分位数的边界分支
func TestHistogramQuantileEdges(t *testing.T) {
	one := newHistogram()
	one.observe(0.02)

	var nilHist *Histogram
	assert.Zero(t, nilHist.Quantile(0.5))
	assert.Zero(t, one.Quantile(0), "q<=0 返回 0")
	assert.Zero(t, one.Quantile(-1))
	assert.InDelta(t, one.Quantile(1), one.Quantile(5), 1e-12, "q>1 截断为 1")
	assert.InDelta(t, 0.05, one.Quantile(1), 1e-12)

	// 桶长度异常返回 0
	assert.Zero(t, (&Histogram{Count: 3, Buckets: []int64{3}}).Quantile(0.5))
	// 计数与桶不一致时命中桶为空，返回上界
	assert.InDelta(t, 10.0, (&Histogram{Count: 2, Buckets: make([]int64, len(LatencyBuckets)+1)}).Quantile(0.5), 1e-12)
}

// TestHistogramSnapshot nil 返回空桶；非 nil 拷贝桶，互不影响
func TestHistogramSnapshot(t *testing.T) {
	var nilHist *Histogram
	empty := nilHist.snapshot()
	assert.Len(t, empty.Buckets, len(LatencyBuckets)+1)
	assert.Zero(t, empty.Count)

	h := newHistogram()
	h.observe(0.02)
	snap := h.snapshot()
	snap.Buckets[0] = 99
	assert.EqualValues(t, 1, h.Buckets[0], "快照应深拷贝桶")
	assert.EqualValues(t, 1, snap.Count)
	assert.InDelta(t, 0.025, snap.P50, 1e-12)
	assert.InDelta(t, 0.0475, snap.P95, 1e-12)
}

// TestDefaultRegistry 返回同一个进程级实例
func TestDefaultRegistry(t *testing.T) {
	require.NotNil(t, DefaultRegistry())
	assert.Same(t, DefaultRegistry(), DefaultRegistry())
}

// TestRuntimeSnapshotWindow 默认注册表快照：窗口规范化且已启动采样
func TestRuntimeSnapshotWindow(t *testing.T) {
	snap := RuntimeSnapshot()
	require.NotNil(t, snap)
	assert.Equal(t, int(DefaultTrendWindow/time.Second), snap.TrendWindowSeconds)
	assert.NotEmpty(t, snap.Trend, "首次读取会立即采样一个点")

	assert.Equal(t, int(MaxTrendWindow/time.Second), RuntimeSnapshotWindow(3*time.Hour).TrendWindowSeconds)
	assert.Equal(t, 300, RuntimeSnapshotWindow(5*time.Minute).TrendWindowSeconds)
}

// TestNewRegistryEmpty 新注册表快照为空，元数据齐全
func TestNewRegistryEmpty(t *testing.T) {
	snap := NewRegistry().Snapshot()
	assert.Empty(t, snap.MCPTools)
	assert.Empty(t, snap.Models)
	assert.Empty(t, snap.Tools)
	assert.Empty(t, snap.Approvals)
	assert.Empty(t, snap.Knowledge)
	assert.Empty(t, snap.HTTP)
	assert.Empty(t, snap.Trend)
	assert.Equal(t, TrendAreas, snap.TrendAreas)
	assert.Equal(t, 10, snap.TrendIntervalSeconds)
}

// TestRegistryResetClearsAll Reset 清空健康状态与趋势；nil 安全
func TestRegistryResetClearsAll(t *testing.T) {
	var nilReg *Registry
	assert.NotPanics(t, nilReg.Reset)

	r := NewRegistry()
	r.SetMCPHealth(true, true, 3, "e")
	r.RecordMCPCall("a", time.Millisecond, nil)
	r.RecordModelCall("p", "m", "r", time.Millisecond, nil, 1, 1)
	r.RecordKnowledge("s", time.Millisecond, nil, 1)
	r.sampleTrend()
	r.Reset()

	snap := r.Snapshot()
	assert.Equal(t, MCPStats{}, snap.MCP)
	assert.Empty(t, snap.Models)
	assert.Empty(t, snap.Knowledge)
	assert.Empty(t, snap.Trend)
	// 重置后仍可继续记录
	r.RecordToolCall("t", time.Millisecond, nil)
	assert.Len(t, r.Snapshot().Tools, 1)
}

// TestStartTrendSamplerOnce 多次启动只采样一次；nil 安全
func TestStartTrendSamplerOnce(t *testing.T) {
	var nilReg *Registry
	assert.NotPanics(t, nilReg.startTrendSampler)
	assert.NotPanics(t, nilReg.sampleTrend)

	r := NewRegistry()
	r.startTrendSampler()
	r.startTrendSampler()
	assert.Len(t, r.Snapshot().Trend, 1)
}

// TestAreaP95Keys 分区键与 TrendAreas 一一对应
func TestAreaP95Keys(t *testing.T) {
	r := NewRegistry()
	r.RecordToolCall("t", 30*time.Millisecond, nil)
	values := r.areaP95()
	require.Len(t, values, len(TrendAreas))
	for _, area := range TrendAreas {
		assert.Contains(t, values, area.Key)
	}
	assert.InDelta(t, 0.0475, values["tool"], 1e-12)
	assert.Zero(t, values["http"])
}

// TestLatenciesOf 每个条目取出一个直方图
func TestLatenciesOf(t *testing.T) {
	h1, h2 := newHistogram(), newHistogram()
	m := map[string]*toolEntry{"a": {latency: h1}, "b": {latency: h2}}
	got := latenciesOf(m, func(e *toolEntry) *Histogram { return e.latency })
	assert.ElementsMatch(t, []*Histogram{h1, h2}, got)
	assert.Empty(t, latenciesOf(map[string]*toolEntry{}, func(e *toolEntry) *Histogram { return e.latency }))
}

// TestAggregateP95 合并桶后求分位，跳过 nil、空与异常直方图
func TestAggregateP95(t *testing.T) {
	assert.Zero(t, aggregateP95(nil))

	fast := newHistogram()
	for i := 0; i < 10; i++ {
		fast.observe(0.02)
	}
	broken := &Histogram{Count: 5, Buckets: []int64{5}}
	assert.InDelta(t, 0.0475, aggregateP95([]*Histogram{nil, newHistogram(), broken, fast}), 1e-12)

	// 10 个快样本 + 10 个 3 秒样本：P95 rank=19 落在 2.5~5 桶
	slow := newHistogram()
	for i := 0; i < 10; i++ {
		slow.observe(3)
	}
	assert.InDelta(t, 4.75, aggregateP95([]*Histogram{fast, slow}), 1e-9)
}

// TestSnapshotNilAndSorting nil 返回 nil；条目按标签排序，复合键拆分正确
func TestSnapshotNilAndSorting(t *testing.T) {
	var nilReg *Registry
	assert.Nil(t, nilReg.Snapshot())
	assert.Nil(t, nilReg.SnapshotWindow(time.Minute))

	r := NewRegistry()
	r.RecordMCPCall("zeta", time.Millisecond, nil)
	r.RecordMCPCall("alpha", time.Millisecond, nil)
	r.RecordHTTPRequest("GET", "/b", 200, time.Millisecond)
	r.RecordHTTPRequest("GET", "/a", 500, time.Millisecond)

	snap := r.Snapshot()
	require.Len(t, snap.MCPTools, 2)
	assert.Equal(t, "alpha", snap.MCPTools[0].Tool)
	assert.Equal(t, "zeta", snap.MCPTools[1].Tool)
	require.Len(t, snap.HTTP, 2)
	assert.Equal(t, HTTPStats{Method: "GET", Route: "/a", Status: "500", Calls: 1, Latency: snap.HTTP[0].Latency}, snap.HTTP[0])
	assert.Equal(t, "/b", snap.HTTP[1].Route)

	// 快照里的分区清单是副本，修改不污染全局
	snap.TrendAreas[0].Key = "changed"
	assert.Equal(t, "mcp", TrendAreas[0].Key)
}

// TestTrendWindowSeconds 窗口换算成秒
func TestTrendWindowSeconds(t *testing.T) {
	assert.Equal(t, []int{300, 900, 1800, 3600}, trendWindowSeconds())
}

// TestSortedKeys 返回升序键；空 map 返回空切片
func TestSortedKeys(t *testing.T) {
	assert.Equal(t, []string{"a", "b", "c"}, sortedKeys(map[string]int{"c": 1, "a": 2, "b": 3}))
	assert.Empty(t, sortedKeys(map[string]int{}))
	assert.Equal(t, []string{"x", "y"}, sortedKeysInt64(map[string]int64{"y": 1, "x": 2}))
}
