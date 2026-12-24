/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-01 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-01 00:00:00
 * @FilePath: \go-stress\internal\distributed\master\series_test.go
 * @Description: 分布式任务秒级时序测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"testing"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// window 构造一个上报窗口：n 个请求、其中 failed 个失败，全部耗时 lat
func window(n, failed int64, lat time.Duration) *proto.SlaveStats {
	hist := statistics.NewLatencyHistogram()
	for i := int64(0); i < n; i++ {
		hist.Record(lat)
	}
	ms := float64(lat) / float64(time.Millisecond)
	return &proto.SlaveStats{
		SlaveId: "s1", TaskId: "t1",
		TotalRequests: n, SuccessRequests: n - failed, FailedRequests: failed,
		AvgLatency: ms, P50Latency: ms, P95Latency: ms, P99Latency: ms,
		Qps: float64(n), LatencyBuckets: hist.Snapshot(),
	}
}

func TestTaskSeriesKeepsEveryRequestAndFillsGaps(t *testing.T) {
	s := &taskSeries{}
	s.add(100, window(10, 0, 100*time.Millisecond))
	s.add(100, window(5, 1, 100*time.Millisecond)) // 同一秒两个节点
	// 第 101 秒没有任何上报
	s.add(102, window(20, 0, 400*time.Millisecond))

	ts := s.snapshot()
	require.NotNil(t, ts)
	require.Len(t, ts.Points, 3, "空秒补零点，横轴连续")

	var sum uint64
	for _, p := range ts.Points {
		sum += p.Req
	}
	assert.EqualValues(t, 35, sum, "Σreq 等于全部上报的请求数")

	assert.EqualValues(t, 100, ts.Points[0].T)
	assert.EqualValues(t, 15, ts.Points[0].Req)
	assert.EqualValues(t, 1, ts.Points[0].Err)
	assert.InDelta(t, 15.0, ts.Points[0].Qps, 1e-9, "每秒点的 qps 等于当秒请求数")
	assert.EqualValues(t, 101, ts.Points[1].T)
	assert.Zero(t, ts.Points[1].Req)
	assert.Zero(t, ts.Points[1].Avg)
	assert.InDelta(t, 400.0, ts.Points[2].Avg, 1e-6)
}

// TestTaskSeriesLatencyIsPerSecond 每秒延迟来自当秒分布，而不是整场累计值
func TestTaskSeriesLatencyIsPerSecond(t *testing.T) {
	s := &taskSeries{}
	s.add(10, window(100, 0, 50*time.Millisecond))
	for sec := int64(11); sec <= 15; sec++ {
		s.add(sec, window(100, 0, 2*time.Second))
	}

	ts := s.snapshot()
	require.NotNil(t, ts)
	first, last := ts.Points[0], ts.Points[len(ts.Points)-1]
	assert.Less(t, first.P95, 100.0)
	assert.Greater(t, last.P95, 1000.0)
	// 落定（释放直方图）后的秒与仍开放的秒算出的百分位一致
	assert.InDelta(t, ts.Points[1].P95, last.P95, 1e-6)
	assert.Nil(t, s.buckets[1].hist, "开放窗口之外的秒已落定")
	assert.NotNil(t, s.buckets[len(s.buckets)-1].hist)
}

// TestTaskSeriesStopsAtLastReport 最后一次上报之后没有点：不再拿终值补平线
func TestTaskSeriesStopsAtLastReport(t *testing.T) {
	s := &taskSeries{}
	s.add(1, window(1, 0, time.Millisecond))
	s.add(2, window(1, 0, time.Millisecond))
	ts := s.snapshot()
	require.NotNil(t, ts)
	assert.EqualValues(t, 2, ts.Points[len(ts.Points)-1].T)
}

func TestTaskSeriesDownsamples(t *testing.T) {
	s := &taskSeries{}
	total := seriesMaxPoints*2 + 1
	for i := 0; i < total; i++ {
		s.add(int64(i), window(3, 0, time.Millisecond))
	}
	ts := s.snapshot()
	require.NotNil(t, ts)
	assert.EqualValues(t, 3, ts.IntervalSec)
	assert.LessOrEqual(t, len(ts.Points), seriesMaxPoints)
	var sum uint64
	for _, p := range ts.Points {
		sum += p.Req
	}
	assert.EqualValues(t, total*3, sum, "降采样不丢请求数")
	assert.InDelta(t, 3.0, ts.Points[0].Qps, 1e-9, "合并区间的 qps 按区间秒数折算")
}

func TestTaskSeriesIgnoresEmptyWindows(t *testing.T) {
	s := &taskSeries{}
	s.add(5, &proto.SlaveStats{})
	s.add(5, nil)
	assert.Nil(t, s.snapshot())
	assert.Empty(t, s.buckets)
}

// TestAggregatorSeriesAndLoadWindow 聚合器入口同时记录任务与节点时序，
// 施压起点前推一个上报窗口，速率分母不再少算第一秒
func TestAggregatorSeriesAndLoadWindow(t *testing.T) {
	da := NewDataAggregator()
	before := time.Now()
	da.Add(window(10, 0, time.Millisecond))

	da.mu.RLock()
	start := da.taskData["t1"].StartTime
	da.mu.RUnlock()
	assert.WithinDuration(t, before.Add(-reportWindow), start, 200*time.Millisecond)

	// 单个点画不成线
	assert.Nil(t, da.GetTimeSeries("t1", ""))
	assert.Nil(t, da.GetTimeSeries("missing", ""))
	assert.Nil(t, da.GetTimeSeries("t1", "nobody"))

	// 手工补一个下一秒的桶，验证任务与节点两个视图都可取
	da.mu.Lock()
	agg := da.taskData["t1"]
	next := agg.Series.first + 1
	agg.Series.add(next, window(4, 0, time.Millisecond))
	agg.SlaveSeries["s1"].add(next, window(4, 0, time.Millisecond))
	da.mu.Unlock()

	require.NotNil(t, da.GetTimeSeries("t1", ""))
	require.NotNil(t, da.GetTimeSeries("t1", "s1"))
	assert.EqualValues(t, 4, da.GetTimeSeries("t1", "s1").Points[1].Req)
}

func TestFirstWindowOf(t *testing.T) {
	// 缓冲区写满提前刷新：200 条 / 400 QPS = 0.5 秒
	assert.Equal(t, 500*time.Millisecond, firstWindowOf(&proto.SlaveStats{TotalRequests: 200, Qps: 400}))
	// 空闲后第一个窗口被拉长：上限取上报间隔
	assert.Equal(t, reportWindow, firstWindowOf(&proto.SlaveStats{TotalRequests: 10, Qps: 0.5}))
	assert.Equal(t, reportWindow, firstWindowOf(&proto.SlaveStats{}))
}

// TestLoadSecondsUsesRequestSpan 速率分母取各节点真实请求区间的并集，而不是上报到达时刻
func TestLoadSecondsUsesRequestSpan(t *testing.T) {
	da := NewDataAggregator()
	a := window(100, 0, time.Millisecond)
	a.FirstRequestMs, a.LastRequestMs = 10_000, 20_000
	b := window(200, 0, time.Millisecond)
	b.SlaveId = "s2"
	b.FirstRequestMs, b.LastRequestMs = 9_500, 39_500
	da.Add(a)
	da.Add(b)

	stats, ok := da.GetAggregation("t1")
	require.True(t, ok)
	// 区间 [9.5s, 39.5s] = 30 秒，300 个请求 → 10 QPS
	assert.InDelta(t, 10.0, stats.TotalQps, 1e-9)
	assert.InDelta(t, 100.0/30, stats.BySlave["s1"].Qps, 1e-9)
}

// TestLoadSecondsFallsBack 旧版 Slave 不带请求区间时退回按上报到达时刻估算
func TestLoadSecondsFallsBack(t *testing.T) {
	agg := &TaskAggregation{StartTime: time.Unix(100, 0), LastUpdate: time.Unix(130, 0)}
	assert.InDelta(t, 30.0, loadSeconds(agg), 1e-9)
	agg.FirstRequestMs, agg.LastRequestMs = 5_000, 5_000 // 区间无效
	assert.InDelta(t, 30.0, loadSeconds(agg), 1e-9)
}

// TestSeriesSecondOf 窗口按结束时刻往前半秒归属秒；没有结束时刻时按到达时刻
func TestSeriesSecondOf(t *testing.T) {
	// 对齐的窗口 [199, 200) 在 200.005 刷新 → 第 199 秒
	assert.EqualValues(t, 199, seriesSecondOf(&proto.SlaveStats{WindowEndMs: 200_005}, time.Unix(205, 0)))
	// 补报晚到也不改变归属
	assert.EqualValues(t, 199, seriesSecondOf(&proto.SlaveStats{WindowEndMs: 200_005}, time.Unix(900, 0)))
	assert.EqualValues(t, 199, seriesSecondOf(&proto.SlaveStats{}, time.UnixMilli(200_100)))
	// 任务结束时在 200.6 秒的收尾刷新：按最晚完成的请求归到第 200 秒，而不是前推到 199
	assert.EqualValues(t, 200, seriesSecondOf(&proto.SlaveStats{WindowEndMs: 200_600, LastRequestMs: 200_580}, time.Unix(201, 0)))
	// 没有请求区间的非对齐窗口按结束时刻所在的秒
	assert.EqualValues(t, 200, seriesSecondOf(&proto.SlaveStats{WindowEndMs: 200_600}, time.Unix(201, 0)))

	// 带窗口起止时按中点：完整窗口、恰在整秒后的收尾窗口、空闲后的首个长窗口
	arrived := time.Unix(300, 0)
	assert.EqualValues(t, 199, seriesSecondOf(&proto.SlaveStats{WindowStartMs: 199_005, WindowEndMs: 200_005}, arrived))
	assert.EqualValues(t, 200, seriesSecondOf(&proto.SlaveStats{WindowStartMs: 200_005, WindowEndMs: 200_050}, arrived))
	assert.EqualValues(t, 199, seriesSecondOf(&proto.SlaveStats{WindowStartMs: 100_000, WindowEndMs: 200_005}, arrived))
}

func TestWindowEndMsOf(t *testing.T) {
	assert.EqualValues(t, 1_700_000_000_000, windowEndMsOf(1_700_000_000), "旧版按秒发送")
	assert.EqualValues(t, 1_700_000_000_123, windowEndMsOf(1_700_000_000_123))
	assert.Zero(t, windowEndMsOf(0))
}

// TestTaskSeriesLateWindowKeepsPercentiles 迟到窗口落进已落定的秒：请求数照计，百分位不被冲掉
func TestTaskSeriesLateWindowKeepsPercentiles(t *testing.T) {
	s := &taskSeries{}
	s.add(10, window(100, 0, 2*time.Second))
	for sec := int64(11); sec <= 14; sec++ {
		s.add(sec, window(10, 0, time.Millisecond))
	}
	require.True(t, s.buckets[0].sealed)

	s.add(10, window(5, 1, time.Millisecond)) // 迟到
	ts := s.snapshot()
	require.NotNil(t, ts)
	assert.EqualValues(t, 105, ts.Points[0].Req)
	assert.EqualValues(t, 1, ts.Points[0].Err)
	assert.Greater(t, ts.Points[0].P95, 1000.0, "已落定的百分位不被迟到的快窗口冲掉")
}
