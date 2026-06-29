/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 18:12:05
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 18:31:50
 * @FilePath: \go-stress\internal\distributed\common\slave_stats_merge_test.go
 * @Description: 测试 slave_stats_merge.go
 *
 * Copyright (c) 2026 by kamalyes 501893067@qq.com, All Rights Reserved.
 */
package common

import (
	"testing"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRecomputeAPIQPSGuardsZero 耗时为 0 或负数时不改动，避免除零造出 Inf
func TestRecomputeAPIQPSGuardsZero(t *testing.T) {
	for _, sec := range []float64{0, -1} {
		stats := []*pb.APIStatsData{{Name: "api", Requests: 10, Qps: 3}}
		RecomputeAPIQPS(stats, sec)
		assert.InDelta(t, 3.0, stats[0].Qps, 1e-9)
	}
}

// TestMergeSlaveStatsAccumulates 按 Slave 累加而非覆盖
//
// 回归用：聚合器原先是 agg.SlaveStats[id] = stats 直接覆盖，于是分布式面板
// 带着 ?slave_id= 打开实时报告时，页面把最近一秒的几十次请求当成了总数
func TestMergeSlaveStatsAccumulates(t *testing.T) {
	dst := CloneSlaveStats(&pb.SlaveStats{
		SlaveId: "s1", TotalRequests: 100, SuccessRequests: 90, FailedRequests: 10,
		AvgLatency: 10, MinLatency: 2, MaxLatency: 30, P95Latency: 25, P99Latency: 30,
		StatusCodes: map[int32]int64{200: 90, 500: 10},
		ErrorTypes:  map[string]int64{"boom": 10},
		ApiStats:    []*pb.APIStatsData{{Name: "login", Requests: 100, Success: 90, Failed: 10}},
	})

	MergeSlaveStats(dst, &pb.SlaveStats{
		SlaveId: "s1", TotalRequests: 50, SuccessRequests: 50,
		AvgLatency: 40, MinLatency: 1, MaxLatency: 20, P95Latency: 18, P99Latency: 20,
		StatusCodes: map[int32]int64{200: 50},
		ApiStats:    []*pb.APIStatsData{{Name: "login", Requests: 50, Success: 50}},
	})

	assert.EqualValues(t, 150, dst.TotalRequests)
	assert.EqualValues(t, 140, dst.SuccessRequests)
	assert.EqualValues(t, 10, dst.FailedRequests)
	// (100*10 + 50*40) / 150 = 20
	assert.InDelta(t, 20.0, dst.AvgLatency, 1e-9)
	assert.InDelta(t, 1.0, dst.MinLatency, 1e-9, "Min 取极小")
	assert.InDelta(t, 30.0, dst.MaxLatency, 1e-9, "Max 取极大")
	assert.InDelta(t, 25.0, dst.P95Latency, 1e-9, "百分位取较大者")
	assert.Equal(t, map[int32]int64{200: 140, 500: 10}, dst.StatusCodes)
	assert.Equal(t, map[string]int64{"boom": 10}, dst.ErrorTypes)
	assert.InDelta(t, 140.0/150*100, dst.SuccessRate, 1e-9)

	require.Len(t, dst.ApiStats, 1)
	assert.EqualValues(t, 150, dst.ApiStats[0].Requests, "per-API 也要跟着累加")
}

// TestCloneSlaveStatsDeepCopies 累计表接管首个窗口时必须深拷贝
func TestCloneSlaveStatsDeepCopies(t *testing.T) {
	src := &pb.SlaveStats{
		SlaveId: "s1", TotalRequests: 10,
		StatusCodes: map[int32]int64{200: 10},
		ErrorTypes:  map[string]int64{"e": 1},
		ApiStats:    []*pb.APIStatsData{{Name: "a", Requests: 10}},
	}
	cp := CloneSlaveStats(src)
	MergeSlaveStats(cp, &pb.SlaveStats{
		TotalRequests: 5,
		StatusCodes:   map[int32]int64{200: 5},
		ApiStats:      []*pb.APIStatsData{{Name: "a", Requests: 5}},
	})

	assert.EqualValues(t, 15, cp.TotalRequests)
	assert.EqualValues(t, 10, src.TotalRequests, "来源不该被改写")
	assert.Equal(t, map[int32]int64{200: 10}, src.StatusCodes, "来源 map 不该被改写")
	assert.EqualValues(t, 10, src.ApiStats[0].Requests, "来源 APIStats 不该被改写")

	assert.Nil(t, CloneSlaveStats(nil))
}

// TestMergeSlaveStatsHistogramPercentiles 跨窗口合并直方图后应按全量分布重算百分位
// 回归用：此前百分位取各窗口较大值，一个 100ms 的抖动窗口会让累计 P50 永久变成 100ms
// [EN] TestMergeSlaveStatsHistogramPercentiles verifies percentiles are recomputed from the
// merged histogram; previously one 100ms jitter window permanently inflated cumulative P50
func TestMergeSlaveStatsHistogramPercentiles(t *testing.T) {
	makeHist := func(d time.Duration, n int) []uint64 {
		h := statistics.NewLatencyHistogram()
		for i := 0; i < n; i++ {
			h.Record(d)
		}
		return h.Snapshot()
	}

	dst := CloneSlaveStats(&pb.SlaveStats{
		SlaveId: "s1", TotalRequests: 100, SuccessRequests: 100,
		AvgLatency: 10, MinLatency: 10, MaxLatency: 10,
		P50Latency: 10, P90Latency: 10, P95Latency: 10, P99Latency: 10,
		LatencyBuckets: makeHist(10*time.Millisecond, 100),
	})
	MergeSlaveStats(dst, &pb.SlaveStats{
		SlaveId: "s1", TotalRequests: 100, SuccessRequests: 100,
		AvgLatency: 100, MinLatency: 100, MaxLatency: 100,
		P50Latency: 100, P90Latency: 100, P95Latency: 100, P99Latency: 100,
		LatencyBuckets: makeHist(100*time.Millisecond, 100),
	})

	assert.EqualValues(t, 200, dst.TotalRequests)
	assert.InDelta(t, 55.0, dst.AvgLatency, 1e-9)
	assert.InDelta(t, 10.0, dst.MinLatency, 1e-9)
	assert.InDelta(t, 100.0, dst.MaxLatency, 1e-9)
	assert.InDelta(t, 10.0, dst.P50Latency, 0.5, "合并后 200 个样本的中位数仍是 10ms，而非取较大值 100ms")
	assert.InDelta(t, 100.0, dst.P95Latency, 1.0)
	assert.InDelta(t, 100.0, dst.P99Latency, 1.0)

	var total uint64
	for _, c := range dst.LatencyBuckets {
		total += c
	}
	assert.EqualValues(t, 200, total, "直方图桶计数应累加")
}

// TestMergeSlaveStatsNilSafe nil 入参不应 panic
func TestMergeSlaveStatsNilSafe(t *testing.T) {
	assert.NotPanics(t, func() {
		MergeSlaveStats(nil, &pb.SlaveStats{TotalRequests: 1})
		MergeSlaveStats(&pb.SlaveStats{}, nil)
		MergeSlaveStats(nil, nil)
	})
}
