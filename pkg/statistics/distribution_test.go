/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-24 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-24 00:00:00
 * @FilePath: \go-stress\statistics\distribution_test.go
 * @Description: 延迟分布与 Apdex 测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func histOf(samples map[time.Duration]int) []uint64 {
	h := NewLatencyHistogram()
	for d, n := range samples {
		for i := 0; i < n; i++ {
			h.Record(d)
		}
	}
	return h.Snapshot()
}

// TestBuildLatencyDistribution 计数守恒、首尾空档裁掉、中间空档保留、档位单调
func TestBuildLatencyDistribution(t *testing.T) {
	assert.Nil(t, BuildLatencyDistribution(nil))
	assert.Nil(t, BuildLatencyDistribution(make([]uint64, histBuckets)))

	snap := histOf(map[time.Duration]int{
		15 * time.Millisecond:  30, // (10,20]
		25 * time.Millisecond:  20, // (20,30]
		400 * time.Millisecond: 5,  // (300,500]
	})
	bins := BuildLatencyDistribution(snap)
	require.NotEmpty(t, bins)

	var total uint64
	for i, b := range bins {
		total += b.Count
		if i > 0 {
			assert.Greater(t, b.LeMs, bins[i-1].LeMs, "档位上界必须递增")
		}
	}
	assert.EqualValues(t, 55, total, "分档后总数必须守恒")
	assert.Equal(t, 20.0, bins[0].LeMs, "首档从第一个非空档开始")
	assert.EqualValues(t, 30, bins[0].Count)
	assert.Equal(t, 500.0, bins[len(bins)-1].LeMs, "末档到最后一个非空档为止")
	assert.EqualValues(t, 5, bins[len(bins)-1].Count)

	var zeros int
	for _, b := range bins {
		if b.Count == 0 {
			zeros++
		}
	}
	assert.Positive(t, zeros, "中间空档保留，横轴才是连续的")
}

// TestComputeApdex 三段划分与得分；失败按最保守口径计入不满意
func TestComputeApdex(t *testing.T) {
	snap := histOf(map[time.Duration]int{
		100 * time.Millisecond:  60, // ≤T
		1000 * time.Millisecond: 30, // ≤4T
		3000 * time.Millisecond: 10, // >4T
	})

	a := ComputeApdex(snap, 0, 500*time.Millisecond)
	require.NotNil(t, a)
	assert.EqualValues(t, 60, a.Satisfied)
	assert.EqualValues(t, 30, a.Tolerating)
	assert.EqualValues(t, 10, a.Frustrated)
	assert.InDelta(t, 0.75, a.Score, 1e-9) // (60 + 30/2) / 100
	assert.Equal(t, 500.0, a.TMs)

	// 失败先从满意里扣：70 个失败扣光 60 个满意，再从可容忍扣 10 个
	f := ComputeApdex(snap, 70, 500*time.Millisecond)
	assert.EqualValues(t, 0, f.Satisfied)
	assert.EqualValues(t, 20, f.Tolerating)
	assert.EqualValues(t, 80, f.Frustrated)
	assert.InDelta(t, 0.10, f.Score, 1e-9)

	// 失败数超过总数时封顶，不会出现负数
	all := ComputeApdex(snap, 1000, 500*time.Millisecond)
	assert.EqualValues(t, 100, all.Frustrated)
	assert.Zero(t, all.Score)

	// T 为 0 取默认值；没有样本返回 nil
	assert.Equal(t, float64(DefaultApdexT/time.Millisecond), ComputeApdex(snap, 0, 0).TMs)
	assert.Nil(t, ComputeApdex(make([]uint64, histBuckets), 0, 0))
}

// TestApdexThreshold apdex 可以作为达标线：没有 Apdex 结果时判不通过而不是误判通过
func TestApdexThreshold(t *testing.T) {
	r := &Report{TotalRequests: 100}
	res := EvaluateThresholds(map[string][]string{"apdex": {"score>0.9"}}, r)
	require.Len(t, res, 1)
	assert.False(t, res[0].Passed)

	r.ApplyDistribution(histOf(map[time.Duration]int{100 * time.Millisecond: 100}), 0, nil)
	require.NotNil(t, r.Apdex)
	require.NotEmpty(t, r.LatencyDistribution)
	res = EvaluateThresholds(map[string][]string{"apdex": {"score>0.9"}}, r)
	assert.True(t, res[0].Passed)
	assert.InDelta(t, 1.0, res[0].Actual, 1e-9)
}

// TestLatencyDistributionOpenTail 超出最大刻度的请求落进兜底档，报告仍能编码成 JSON
func TestLatencyDistributionOpenTail(t *testing.T) {
	snap := histOf(map[time.Duration]int{100 * time.Millisecond: 3, 20 * time.Minute: 2})
	bins := BuildLatencyDistribution(snap)
	require.NotEmpty(t, bins)
	tail := bins[len(bins)-1]
	assert.True(t, tail.Open)
	assert.EqualValues(t, 2, tail.Count)

	r := &Report{TotalRequests: 5}
	r.ApplyDistribution(snap, 0, nil)
	_, err := json.Marshal(r)
	assert.NoError(t, err, "+Inf 不能出现在 JSON 里")
}

// TestApdexCountsExact 精确计数：失败不论快慢都不满意，成功按 ≤T / ≤4T / 更慢归类；
// 有精确计数时优先于直方图估算
func TestApdexCountsExact(t *testing.T) {
	var c ApdexCounts
	T := 100 * time.Millisecond
	c.Record(true, 50*time.Millisecond, T)  // 满意
	c.Record(true, 100*time.Millisecond, T) // 满意（含边界）
	c.Record(true, 250*time.Millisecond, T) // 可容忍
	c.Record(true, 400*time.Millisecond, T) // 可容忍（含边界）
	c.Record(true, 401*time.Millisecond, T) // 不满意
	c.Record(false, 10*time.Millisecond, T) // 失败：不满意
	assert.Equal(t, ApdexCounts{Satisfied: 2, Tolerating: 2, Frustrated: 2}, c)
	assert.InDelta(t, 0.5, c.Result(T).Score, 1e-9) // (2 + 2/2) / 6

	var sum ApdexCounts
	sum.Add(c)
	sum.Add(c)
	assert.EqualValues(t, 12, sum.Total())
	assert.Nil(t, ApdexCounts{}.Result(T))

	// 直方图估算会把失败从满意里扣（偏低），精确计数优先
	snap := histOf(map[time.Duration]int{50 * time.Millisecond: 4, 3 * time.Second: 1})
	r := &Report{FailedRequests: 1}
	exact := ApdexCounts{Satisfied: 3, Frustrated: 2}
	r.ApplyDistribution(snap, T, &exact)
	assert.InDelta(t, 0.6, r.Apdex.Score, 1e-9)
	r.ApplyDistribution(snap, T, nil)
	assert.InDelta(t, 0.6, r.Apdex.Score, 1e-9, "这里失败恰好在最快档，估算与精确一致")
}

// TestCollectorApdexExact 单机收集器逐条归类：跳过的请求不计入，阈值可配置
func TestCollectorApdexExact(t *testing.T) {
	c := NewCollector(storage.NewMemoryStorage("test-node", logger.NewEmptyLogger()), logger.NewEmptyLogger())
	c.SetApdexThreshold(100 * time.Millisecond)
	c.Collect(&RequestResult{Success: true, Duration: 20 * time.Millisecond})
	c.Collect(&RequestResult{Success: true, Duration: 200 * time.Millisecond})
	c.Collect(&RequestResult{Success: false, Duration: 5 * time.Millisecond})
	c.Collect(&RequestResult{Skipped: true})
	assert.Equal(t, ApdexCounts{Satisfied: 1, Tolerating: 1, Frustrated: 1}, c.ApdexCounts())
}

// TestBuildSummaryZeroDuration 量出 0 时长（Windows 上极短的试跑）时 QPS 记 0，报告仍能序列化
func TestBuildSummaryZeroDuration(t *testing.T) {
	c := NewCollector(storage.NewMemoryStorage("test-node", logger.NewEmptyLogger()), logger.NewEmptyLogger())
	c.Collect(&RequestResult{Success: true, Duration: time.Millisecond})
	c.Collect(&RequestResult{Success: true, Duration: time.Millisecond})

	report := NewReportBuilder(c).BuildSummary(0)
	assert.Zero(t, report.QPS)
	_, err := json.Marshal(report)
	require.NoError(t, err)
}
