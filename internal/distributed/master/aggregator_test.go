/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:00:00
 * @FilePath: \go-stress\distributed\master\aggregator_test.go
 * @Description: 聚合数据保留期清理测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDataAggregatorCleanup 过期任务聚合被回收，近期任务保留
//
// taskData 此前只增不减：Master 常驻、任务频繁创建时聚合 map 会一直变大
func TestDataAggregatorCleanup(t *testing.T) {
	aggregator := NewDataAggregator()
	aggregator.Add(&proto.SlaveStats{TaskId: "old-task", SlaveId: "s1", TotalRequests: 10})
	aggregator.Add(&proto.SlaveStats{TaskId: "new-task", SlaveId: "s1", TotalRequests: 20})

	// 把旧任务的时间往前挪，模拟早已结束的任务
	aggregator.mu.Lock()
	aggregator.taskData["old-task"].LastUpdate = time.Now().Add(-2 * time.Hour)
	aggregator.mu.Unlock()

	removed := aggregator.Cleanup(time.Now().Add(-time.Hour))
	assert.Equal(t, 1, removed)

	_, oldExists := aggregator.GetAggregation("old-task")
	_, newExists := aggregator.GetAggregation("new-task")
	assert.False(t, oldExists, "过期任务的聚合应被清理")
	assert.True(t, newExists, "近期任务的聚合必须保留")
}

// TestDataAggregatorCleanupSkipsZeroTime LastUpdate 为零值的聚合不参与回收
func TestDataAggregatorCleanupSkipsZeroTime(t *testing.T) {
	aggregator := NewDataAggregator()
	aggregator.Add(&proto.SlaveStats{TaskId: "task", SlaveId: "s1"})
	aggregator.mu.Lock()
	aggregator.taskData["task"].LastUpdate = time.Time{}
	aggregator.mu.Unlock()

	assert.Equal(t, 0, aggregator.Cleanup(time.Now()))
}

// TestAggregationSnapshotIsolated 聚合快照与内部状态互不影响
//
// 快照此前把内部 map 与 *SlaveStats 直接交出去，调用方（HTTP 响应序列化）
// 遍历它们的同时新的上报仍在写入，会触发 fatal 的并发 map 读写
// 这里验证「改了快照不会影响聚合表」与「后续上报不会改到已取出的快照」
func TestAggregationSnapshotIsolated(t *testing.T) {
	aggregator := NewDataAggregator()
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s1", TotalRequests: 10, SuccessRequests: 10,
		StatusCodes: map[int32]int64{200: 10},
		ErrorTypes:  map[string]int64{"boom": 1},
		ApiStats: []*proto.APIStatsData{{
			Name: "login", Requests: 10, Success: 10,
			StatusCodes: map[string]int64{"200": 10},
			Errors:      map[string]int64{"boom": 1},
		}},
	})

	first, ok := aggregator.GetAggregation("task")
	assert.True(t, ok)

	// 篡改快照，聚合表不应被写穿
	first.BySlave["s1"].TotalRequests = 999
	first.StatusCodes[200] = 999
	first.ErrorTypes["boom"] = 999
	first.ApiStats[0].StatusCodes["200"] = 999
	first.ApiStats[0].Errors["boom"] = 999

	second, ok := aggregator.GetAggregation("task")
	assert.True(t, ok)
	assert.EqualValues(t, 10, second.BySlave["s1"].TotalRequests, "快照修改不得写回聚合表")
	assert.EqualValues(t, 10, second.StatusCodes[200])
	assert.EqualValues(t, 1, second.ErrorTypes["boom"])
	assert.EqualValues(t, 10, second.ApiStats[0].StatusCodes["200"])
	assert.EqualValues(t, 1, second.ApiStats[0].Errors["boom"])

	// 后续上报不得改动已取出的快照
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s1", TotalRequests: 5, SuccessRequests: 5,
		StatusCodes: map[int32]int64{200: 5},
	})
	assert.EqualValues(t, 10, second.BySlave["s1"].TotalRequests, "新上报不得改写已取出的快照")
	assert.EqualValues(t, 10, second.StatusCodes[200])
}

// TestAggregationNumericSemantics 验证多窗口、多 Slave 聚合后的各项数值口径
// 均值按请求数加权、极值取极值、百分位取较大者、QPS 按累计请求数除以总耗时
// [EN] TestAggregationNumericSemantics verifies numeric semantics after merging multiple
// windows and slaves: weighted average, extremes, conservative percentiles and total QPS
func TestAggregationNumericSemantics(t *testing.T) {
	aggregator := NewDataAggregator()
	base := time.Now()

	// s1 两个窗口，验证窗口间合并
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s1",
		TotalRequests: 100, SuccessRequests: 90, FailedRequests: 10,
		AvgLatency: 10, MinLatency: 5, MaxLatency: 100,
		P50Latency: 5, P90Latency: 20, P95Latency: 30, P99Latency: 40,
		StatusCodes: map[int32]int64{200: 90, 500: 10},
	})
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s1",
		TotalRequests: 100, SuccessRequests: 80, FailedRequests: 20,
		AvgLatency: 30, MinLatency: 2, MaxLatency: 200,
		P50Latency: 15, P90Latency: 40, P95Latency: 60, P99Latency: 80,
		StatusCodes: map[int32]int64{200: 80, 500: 20},
	})
	// s2 一个窗口
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s2",
		TotalRequests: 200, SuccessRequests: 150, FailedRequests: 50,
		AvgLatency: 50, MinLatency: 1, MaxLatency: 900,
		P50Latency: 20, P90Latency: 80, P95Latency: 100, P99Latency: 150,
		StatusCodes: map[int32]int64{200: 150, 404: 50},
	})

	// 固定聚合时间窗口为 10 秒，保证 QPS 可精确断言
	aggregator.mu.Lock()
	aggregator.taskData["task"].StartTime = base
	aggregator.taskData["task"].LastUpdate = base.Add(10 * time.Second)
	aggregator.mu.Unlock()

	got, ok := aggregator.GetAggregation("task")
	assert.True(t, ok)
	assert.EqualValues(t, 400, got.TotalRequests)
	assert.EqualValues(t, 320, got.SuccessRequests)
	assert.EqualValues(t, 80, got.FailedRequests)
	assert.InDelta(t, 80.0, got.SuccessRate, 0)
	assert.Equal(t, int32(2), got.TotalAgents)

	// (10*100 + 30*100 + 50*200) / 400 = 35
	assert.InDelta(t, 35.0, got.AvgLatency, 0, "平均延迟按请求数加权")
	assert.InDelta(t, 1.0, got.MinLatency, 0, "最小延迟取所有窗口最小值")
	assert.InDelta(t, 900.0, got.MaxLatency, 0, "最大延迟取所有窗口最大值")
	assert.InDelta(t, 20.0, got.P50Latency, 0, "P50 取各窗口较大值")
	assert.InDelta(t, 80.0, got.P90Latency, 0, "P90 取各窗口较大值")
	assert.InDelta(t, 100.0, got.P95Latency, 0, "P95 取各窗口较大值")
	assert.InDelta(t, 150.0, got.P99Latency, 0, "P99 取各窗口较大值")
	assert.InDelta(t, 40.0, got.TotalQps, 0, "总 QPS = 总请求数 / 总耗时 = 400 / 10s")
	assert.InDelta(t, 20.0, got.BySlave["s1"].Qps, 0, "s1 QPS = 200 / 10s")
	assert.InDelta(t, 20.0, got.BySlave["s2"].Qps, 0, "s2 QPS = 200 / 10s")
	assert.Equal(t, map[int32]int64{200: 320, 500: 30, 404: 50}, got.StatusCodes)
}

// TestAggregationHistogramPercentiles 验证跨节点直方图合并后百分位按真实分布计算
// 快照里的 BySlave 不携带直方图桶，避免 API 响应膨胀
// [EN] TestAggregationHistogramPercentiles verifies percentiles come from the merged
// cross-slave histogram and snapshot slaves no longer carry histogram buckets
func TestAggregationHistogramPercentiles(t *testing.T) {
	makeHist := func(d time.Duration, n int) []uint64 {
		h := statistics.NewLatencyHistogram()
		for i := 0; i < n; i++ {
			h.Record(d)
		}
		return h.Snapshot()
	}

	aggregator := NewDataAggregator()
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s1", TotalRequests: 100, SuccessRequests: 100,
		AvgLatency: 10, MinLatency: 10, MaxLatency: 10,
		P50Latency: 10, P90Latency: 10, P95Latency: 10, P99Latency: 10,
		LatencyBuckets: makeHist(10*time.Millisecond, 100),
	})
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s2", TotalRequests: 100, SuccessRequests: 100,
		AvgLatency: 100, MinLatency: 100, MaxLatency: 100,
		P50Latency: 100, P90Latency: 100, P95Latency: 100, P99Latency: 100,
		LatencyBuckets: makeHist(100*time.Millisecond, 100),
	})

	got, ok := aggregator.GetAggregation("task")
	assert.True(t, ok)
	assert.EqualValues(t, 200, got.TotalRequests)
	assert.InDelta(t, 55.0, got.AvgLatency, 1e-9)
	assert.InDelta(t, 10.0, got.P50Latency, 0.5, "跨节点合并后 P50 应接近真实 10ms，而不是两节点较大值 100ms")
	assert.InDelta(t, 100.0, got.P90Latency, 1.0)
	assert.InDelta(t, 100.0, got.P95Latency, 1.0)
	assert.InDelta(t, 100.0, got.P99Latency, 1.0)
	assert.Empty(t, got.BySlave["s1"].LatencyBuckets, "快照不应携带直方图桶")
	assert.Empty(t, got.BySlave["s2"].LatencyBuckets, "快照不应携带直方图桶")
}

// TestAggregationAPIHistogramPercentiles 验证接口级百分位跨节点按直方图合并计算
// 此前接口维度仍取各节点较大值，导致 API 汇总里的 P50/P95 与整体报告不一致
// [EN] TestAggregationAPIHistogramPercentiles verifies per-API percentiles are merged via
// histograms across slaves, keeping the API summary consistent with the overall report
func TestAggregationAPIHistogramPercentiles(t *testing.T) {
	makeSparse := func(d time.Duration, n int) *proto.SparseLatencyHistogram {
		h := statistics.NewLatencyHistogram()
		for i := 0; i < n; i++ {
			h.Record(d)
		}
		var indices []uint32
		var counts []uint64
		for i, c := range h.Snapshot() {
			if c > 0 {
				indices = append(indices, uint32(i))
				counts = append(counts, c)
			}
		}
		return &proto.SparseLatencyHistogram{Indices: indices, Counts: counts}
	}
	makeAPI := func(d float64, hist *proto.SparseLatencyHistogram) []*proto.APIStatsData {
		return []*proto.APIStatsData{{
			Name: "default", Requests: 100, Success: 100,
			AvgMs: d, MinMs: d, MaxMs: d, P50Ms: d, P90Ms: d, P95Ms: d, P99Ms: d,
			LatencyHistogram: hist,
		}}
	}

	aggregator := NewDataAggregator()
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s1", TotalRequests: 100, SuccessRequests: 100,
		ApiStats: makeAPI(10, makeSparse(10*time.Millisecond, 100)),
	})
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s2", TotalRequests: 100, SuccessRequests: 100,
		ApiStats: makeAPI(100, makeSparse(100*time.Millisecond, 100)),
	})

	got, ok := aggregator.GetAggregation("task")
	assert.True(t, ok)
	assert.Len(t, got.ApiStats, 1)
	assert.InDelta(t, 55.0, got.ApiStats[0].AvgMs, 1e-9)
	assert.InDelta(t, 10.0, got.ApiStats[0].P50Ms, 0.5, "接口 P50 应按合并直方图重算为 10ms")
	assert.InDelta(t, 100.0, got.ApiStats[0].P90Ms, 1.0)
	assert.InDelta(t, 100.0, got.ApiStats[0].P95Ms, 1.0)
	assert.InDelta(t, 100.0, got.ApiStats[0].P99Ms, 1.0)
}

// TestGetLatencyHistogram 跨节点合并累计直方图：同节点多窗口累加，节点间相加，返回副本
func TestGetLatencyHistogram(t *testing.T) {
	agg := NewDataAggregator()
	assert.Nil(t, agg.GetLatencyHistogram("none"))

	h := statistics.NewLatencyHistogram()
	h.Record(10 * time.Millisecond)
	one := h.Snapshot()

	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 1, LatencyBuckets: one})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 1, LatencyBuckets: one})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s2", TotalRequests: 1, LatencyBuckets: one})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "old", TotalRequests: 5}) // 旧版节点没有直方图

	merged := agg.GetLatencyHistogram("t")
	var total uint64
	for _, n := range merged {
		total += n
	}
	assert.EqualValues(t, 3, total)

	merged[0] += 100 // 改返回值不能影响聚合器内部状态
	again := agg.GetLatencyHistogram("t")
	assert.NotEqual(t, merged[0], again[0])

	agg.Add(&proto.SlaveStats{TaskId: "plain", SlaveId: "s1", TotalRequests: 1})
	assert.Nil(t, agg.GetLatencyHistogram("plain"), "没有任何直方图时返回 nil")
}

// TestGetApdexCounts 各节点计数累加；有节点没带计数（旧版）时返回 nil，不拿残缺数据冒充全部
func TestGetApdexCounts(t *testing.T) {
	agg := NewDataAggregator()
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 3, ApdexSatisfied: 2, ApdexFrustrated: 1})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 1, ApdexTolerating: 1})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s2", TotalRequests: 2, ApdexSatisfied: 2})
	got := agg.GetApdexCounts("t")
	assert.Equal(t, &statistics.ApdexCounts{Satisfied: 4, Tolerating: 1, Frustrated: 1}, got)

	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "old", TotalRequests: 5})
	assert.Nil(t, agg.GetApdexCounts("t"))
	assert.Nil(t, agg.GetApdexCounts("none"))
}

// TestGetPhaseSums 分阶段耗时跨窗口、跨节点相加；没有采样时返回 nil
func TestGetPhaseSums(t *testing.T) {
	agg := NewDataAggregator()
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 2, PhaseSums: &proto.HTTPPhaseSums{Count: 2, NewConns: 1, WaitNs: 40}})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 1, PhaseSums: &proto.HTTPPhaseSums{Count: 1, WaitNs: 10, ReceiveNs: 3}})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s2", TotalRequests: 1, PhaseSums: &proto.HTTPPhaseSums{Count: 1, NewConns: 1, ConnectNs: 7, WaitNs: 5}})
	assert.Equal(t, &statistics.PhaseSums{Count: 4, NewConns: 2, Connect: 7, Wait: 55, Receive: 3}, agg.GetPhaseSums("t"))

	agg.Add(&proto.SlaveStats{TaskId: "grpc", SlaveId: "s1", TotalRequests: 3})
	assert.Nil(t, agg.GetPhaseSums("grpc"))
	assert.Nil(t, agg.GetPhaseSums("none"))
}

// TestGetPacingSums 发压记账跨窗口、跨节点相加，最大晚到取各节点最大值
func TestGetPacingSums(t *testing.T) {
	agg := NewDataAggregator()
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 5, Pacing: &proto.PacingSums{Issued: 5, Late: 1, LagSumNs: 10, LagMaxNs: 10}})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 5, Pacing: &proto.PacingSums{Issued: 5, Dropped: 3, LagMaxNs: 4}})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s2", TotalRequests: 4, Pacing: &proto.PacingSums{Issued: 4, Late: 2, LagSumNs: 30, LagMaxNs: 25}})
	assert.Equal(t, &statistics.PacingSums{Issued: 14, Late: 3, Dropped: 3, LagSumNs: 40, LagMaxNs: 25}, agg.GetPacingSums("t"))

	agg.Add(&proto.SlaveStats{TaskId: "free", SlaveId: "s1", TotalRequests: 3})
	assert.Nil(t, agg.GetPacingSums("free"), "未定速的任务没有记账")
}

// TestGetPacingSumsIntendedHistogram 校正直方图跨窗口、跨节点按桶相加
func TestGetPacingSumsIntendedHistogram(t *testing.T) {
	agg := NewDataAggregator()
	hist := func(idx []uint32, counts []uint64) *proto.SparseLatencyHistogram {
		return &proto.SparseLatencyHistogram{Indices: idx, Counts: counts}
	}
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 3, Pacing: &proto.PacingSums{Issued: 3, Intended: hist([]uint32{1, 5}, []uint64{2, 1})}})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 2, Pacing: &proto.PacingSums{Issued: 2, Intended: hist([]uint32{5, 9}, []uint64{1, 1})}})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s2", TotalRequests: 4, Pacing: &proto.PacingSums{Issued: 4, Intended: hist([]uint32{0, 9}, []uint64{3, 1})}})

	sum := agg.GetPacingSums("t")
	require.NotNil(t, sum)
	assert.Equal(t, uint64(9), sum.Issued)
	require.Len(t, sum.Hist, statistics.HistogramBucketCount)
	assert.Equal(t, []uint64{3, 2, 0, 0, 0, 2, 0, 0, 0, 2}, sum.Hist[:10])
	var n uint64
	for _, v := range sum.Hist {
		n += v
	}
	assert.Equal(t, uint64(9), n, "每条请求恰好记一次")
}

// TestGetRendezvousSums 集合点记账跨窗口、跨节点按接口累加
func TestGetRendezvousSums(t *testing.T) {
	agg := NewDataAggregator()
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 10, Rendezvous: []*proto.RendezvousSums{{Api: "buy", Batches: 1, Full: 1, Arrivals: 10, GatherNs: 5, GatherMaxNs: 5}}})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 6, Rendezvous: []*proto.RendezvousSums{{Api: "buy", Batches: 1, TimedOut: 1, Arrivals: 6, GatherNs: 9, GatherMaxNs: 9}}})
	agg.Add(&proto.SlaveStats{TaskId: "t", SlaveId: "s2", TotalRequests: 10, Rendezvous: []*proto.RendezvousSums{{Api: "buy", Batches: 1, Full: 1, Arrivals: 10, GatherNs: 3, GatherMaxNs: 3}}})

	got := agg.GetRendezvousSums("t")
	require.Len(t, got, 1)
	assert.Equal(t, statistics.RendezvousSums{API: "buy", Batches: 3, Full: 2, TimedOut: 1, Arrivals: 26, GatherNs: 17, GatherMax: 9}, got[0])
	assert.Nil(t, agg.GetRendezvousSums("none"))
}

// TestCollectorEmitsCumulative Slave 每秒上报增量，投递回调拿到的是该节点的累计值
func TestCollectorEmitsCumulative(t *testing.T) {
	sc := NewStatsCollector(8, logger.NewEmptyLogger())
	var got []*proto.SlaveStats
	sc.onCumulative = func(st *proto.SlaveStats) { got = append(got, st) }
	now := time.Now().UnixMilli()
	for i := range 3 {
		sc.processStats(&proto.SlaveStats{
			TaskId: "task", SlaveId: "s1",
			TotalRequests: 100, SuccessRequests: 90, FailedRequests: 10,
			StatusCodes:    map[int32]int64{200: 90, 500: 10},
			FirstRequestMs: now + int64(i)*1000, LastRequestMs: now + int64(i+1)*1000,
		})
	}
	sc.processStats(&proto.SlaveStats{TaskId: "task", SlaveId: "s2", TotalRequests: 7, SuccessRequests: 7})

	require.Len(t, got, 4)
	last := got[2]
	assert.Equal(t, "s1", last.SlaveId)
	assert.Equal(t, int64(300), last.TotalRequests)
	assert.Equal(t, int64(270), last.SuccessRequests)
	assert.Equal(t, int64(30), last.StatusCodes[500])
	assert.InDelta(t, 100, last.Qps, 1e-9, "累计数 / 实际耗时 3 秒")
	assert.Nil(t, last.LatencyBuckets)
	assert.Equal(t, int64(7), got[3].TotalRequests, "节点之间互不叠加")
}
