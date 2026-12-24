/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-22 16:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-22 16:10:00
 * @FilePath: \go-stress\distributed\slave\stats_buffer_test.go
 * @Description: Slave 统计上报线格式转换测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"testing"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
)

// TestBuildStatsDataCopiesAllMetrics 验证统计上报时所有指标字段都完整透传
// 延迟维度缺失会让 Master 聚合与最终报告中的 min/max/p50/p90 恒为 0
// [EN] TestBuildStatsDataCopiesAllMetrics verifies every metric field is forwarded on report;
// dropping latency fields makes min/max/p50/p90 always zero in Master aggregation and reports
func TestBuildStatsDataCopiesAllMetrics(t *testing.T) {
	sb := &StatsBuffer{slaveID: "slave-1"}
	stats := &pb.SlaveStats{
		TaskId:          "task-1",
		TotalRequests:   100,
		SuccessRequests: 90,
		FailedRequests:  10,
		AvgLatency:      12.5,
		MinLatency:      1.2,
		MaxLatency:      999.9,
		P50Latency:      10.5,
		P90Latency:      50.5,
		P95Latency:      80.5,
		P99Latency:      95.5,
		Qps:             1234.5,
		StatusCodes:     map[int32]int64{200: 90, 500: 10},
		ErrorTypes:      map[string]int64{"timeout": 10},
		ApiStats:        []*pb.APIStatsData{{Name: "login", Requests: 100, Success: 90, Failed: 10}},
		LatencyBuckets:  []uint64{1, 2, 3},
	}

	got := sb.buildStatsData(stats)

	assert.Equal(t, "slave-1", got.SlaveId)
	assert.Equal(t, "task-1", got.TaskId)
	assert.Positive(t, got.Timestamp)
	assert.EqualValues(t, 100, got.TotalRequests)
	assert.EqualValues(t, 90, got.SuccessRequests)
	assert.EqualValues(t, 10, got.FailedRequests)
	assert.InDelta(t, 12.5, got.AvgLatency, 0)
	assert.InDelta(t, 1.2, got.MinLatency, 0, "min_latency 必须透传")
	assert.InDelta(t, 999.9, got.MaxLatency, 0, "max_latency 必须透传")
	assert.InDelta(t, 10.5, got.P50Latency, 0, "p50_latency 必须透传")
	assert.InDelta(t, 50.5, got.P90Latency, 0, "p90_latency 必须透传")
	assert.InDelta(t, 80.5, got.P95Latency, 0, "p95_latency 必须透传")
	assert.InDelta(t, 95.5, got.P99Latency, 0, "p99_latency 必须透传")
	assert.InDelta(t, 1234.5, got.Qps, 0)
	assert.Equal(t, map[string]int64{"200": 90, "500": 10}, got.StatusCodes)
	assert.Equal(t, map[string]int64{"timeout": 10}, got.ErrorTypes)
	assert.Len(t, got.ApiStats, 1)
	assert.Equal(t, "login", got.ApiStats[0].Name)
	assert.Equal(t, []uint64{1, 2, 3}, got.LatencyBuckets, "延迟直方图必须透传")
}

// TestAggregateBuildsLatencyHistogram 验证窗口聚合会按请求耗时填充直方图桶
// 桶总和必须等于窗口请求数，且由桶算出的中位数落在真实延迟上
// [EN] TestAggregateBuildsLatencyHistogram verifies window aggregation records durations into
// histogram buckets; bucket sum equals request count and the median matches real latency
// TestAggregateLatencySummaryConsistency 单窗口汇总的 min/max/avg 精确、百分位来自直方图
func TestAggregateLatencySummaryConsistency(t *testing.T) {
	sb := NewStatsBuffer("slave-summary", 10, nil)
	results := []*types.RequestResult{
		{Success: true, Duration: 5 * time.Millisecond},
		{Success: true, Duration: 10 * time.Millisecond},
		{Success: true, Duration: 15 * time.Millisecond},
		{Success: true, Duration: 20 * time.Millisecond},
	}
	stats := sb.aggregate(results, "task-1", 1.0)

	assert.InDelta(t, 5.0, stats.MinLatency, 1e-9)
	assert.InDelta(t, 20.0, stats.MaxLatency, 1e-9)
	assert.InDelta(t, 12.5, stats.AvgLatency, 1e-9)
	assert.Len(t, stats.LatencyBuckets, statistics.HistogramBucketCount)

	// 百分位允许直方图相对误差（≤0.78%），且必须落在样本范围内
	assert.InDelta(t, 10.0, stats.P50Latency, 0.5)
	assert.InDelta(t, 20.0, stats.P99Latency, 1.0)
	assert.GreaterOrEqual(t, stats.P50Latency, 5.0)
	assert.LessOrEqual(t, stats.P99Latency, 21.0)
}

func TestAggregateBuildsLatencyHistogram(t *testing.T) {
	sb := &StatsBuffer{slaveID: "slave-1"}
	results := make([]*types.RequestResult, 0, 100)
	for i := 0; i < 50; i++ {
		results = append(results, &types.RequestResult{Duration: 10 * time.Millisecond, Success: true, StatusCode: 200})
	}
	for i := 0; i < 50; i++ {
		results = append(results, &types.RequestResult{Duration: 100 * time.Millisecond, Success: true, StatusCode: 200})
	}

	stats := sb.aggregate(results, "task-1", 1.0)

	assert.Len(t, stats.LatencyBuckets, statistics.HistogramBucketCount)
	var total uint64
	for _, c := range stats.LatencyBuckets {
		total += c
	}
	assert.EqualValues(t, 100, total, "桶计数之和必须等于请求数")

	ps := statistics.HistogramPercentiles(stats.LatencyBuckets, 50, 95)
	assert.InDelta(t, 10.0, float64(ps[0])/float64(time.Millisecond), 0.5, "P50 应落在 10ms 附近")
	assert.InDelta(t, 100.0, float64(ps[1])/float64(time.Millisecond), 1.0, "P95 应落在 100ms 附近")
}

// TestAggregateRecordsRequestSpan 窗口带上最早请求开始与最晚请求完成，Master 据此求施压时长
func TestAggregateRecordsRequestSpan(t *testing.T) {
	sb := NewStatsBuffer("slave-span", 10, nil)
	base := time.UnixMilli(1_700_000_000_000)
	results := []*types.RequestResult{
		// 完成于 base+300ms、耗时 200ms → 开始于 base+100ms
		{Success: true, Timestamp: base.Add(300 * time.Millisecond), Duration: 200 * time.Millisecond},
		// 完成于 base+900ms、耗时 50ms
		{Success: true, Timestamp: base.Add(900 * time.Millisecond), Duration: 50 * time.Millisecond},
		// 没有时间戳的记录不参与
		{Success: false, Duration: time.Millisecond},
	}

	stats := sb.aggregate(results, "task-1", 1.0)
	assert.Equal(t, base.Add(100*time.Millisecond).UnixMilli(), stats.FirstRequestMs)
	assert.Equal(t, base.Add(900*time.Millisecond).UnixMilli(), stats.LastRequestMs)

	data := sb.buildStatsData(stats)
	assert.Equal(t, stats.FirstRequestMs, data.FirstRequestMs, "请求区间必须随上报透传")
	assert.Equal(t, stats.LastRequestMs, data.LastRequestMs)
}
