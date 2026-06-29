/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\distributed\master\series_test.go
 * @Description: 分布式任务秒级时序测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"fmt"
	"testing"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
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

// TestSeriesEdgeQPS 首尾只压了一部分的秒按实际施压时长算 QPS，中间的整秒不变
func TestSeriesEdgeQPS(t *testing.T) {
	var s taskSeries
	base := int64(1_798_166_420)
	s.add(base, &proto.SlaveStats{TotalRequests: 50, FirstRequestMs: base*1000 + 500, LastRequestMs: base*1000 + 999})
	s.add(base+1, &proto.SlaveStats{TotalRequests: 100, FirstRequestMs: (base + 1) * 1000, LastRequestMs: (base+1)*1000 + 999})
	s.add(base+2, &proto.SlaveStats{TotalRequests: 40, FirstRequestMs: (base + 2) * 1000, LastRequestMs: (base+2)*1000 + 400})

	pts := s.snapshot().Points
	assert.InDelta(t, 100, pts[0].Qps, 0.01, "首秒只压了 0.5 秒")
	assert.InDelta(t, 100, pts[1].Qps, 0.01)
	assert.InDelta(t, 100, pts[2].Qps, 0.01, "末秒只压了 0.4 秒")
	assert.EqualValues(t, 40, pts[2].Req, "请求数本身不折算")
}

// TestTaskSeriesActiveWorkers 当秒并发按节点求和；同节点一秒两个窗口取较大值；降采样取峰值
func TestTaskSeriesActiveWorkers(t *testing.T) {
	s := &taskSeries{}
	win := func(slave string, vu uint64) *proto.SlaveStats {
		return &proto.SlaveStats{SlaveId: slave, TotalRequests: 10, ActiveWorkers: vu}
	}
	s.add(100, win("a", 5))
	s.add(100, win("b", 7))
	s.add(100, win("a", 6)) // 同节点提前刷新：取较大值
	s.add(101, win("a", 9))
	s.add(101, win("b", 9))
	s.add(105, win("a", 1)) // 推进到 105，前面的秒落定

	snap := s.snapshot()
	if snap == nil || len(snap.Points) < 2 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if got := snap.Points[0].Vu; got != 13 {
		t.Fatalf("第 100 秒并发 = %d, want 13", got)
	}
	if got := snap.Points[1].Vu; got != 18 {
		t.Fatalf("第 101 秒并发 = %d, want 18", got)
	}

	s.add(101, win("c", 50)) // 迟到落进已落定的秒：不再计入
	if got := s.snapshot().Points[1].Vu; got != 18 {
		t.Fatalf("迟到窗口改动了已落定的并发: %d", got)
	}
}

// TestTaskSeriesPerAPI 整个任务的视图按秒合并各节点的接口直方图；单节点视图不记
func TestTaskSeriesPerAPI(t *testing.T) {
	ms := func(v float64) uint32 {
		h := statistics.NewLatencyHistogram()
		h.Record(time.Duration(v * float64(time.Millisecond)))
		for i, n := range h.Snapshot() {
			if n > 0 {
				return uint32(i)
			}
		}
		return 0
	}
	api := func(name string, n int64, failed int64, avg float64, bucket uint32) *proto.APIStatsData {
		return &proto.APIStatsData{
			Name: name, Requests: n, Failed: failed, AvgMs: avg, P95Ms: avg,
			LatencyHistogram: &proto.SparseLatencyHistogram{Indices: []uint32{bucket}, Counts: []uint64{uint64(n)}},
		}
	}
	win := func(slave string, apis ...*proto.APIStatsData) *proto.SlaveStats {
		var total int64
		for _, a := range apis {
			total += a.Requests
		}
		return &proto.SlaveStats{SlaveId: slave, TotalRequests: total, ApiStats: apis}
	}
	task, slave := &taskSeries{trackAPIs: true}, &taskSeries{}
	for _, s := range []*taskSeries{task, slave} {
		s.add(100, win("a", api("login", 9, 0, 10, ms(10)), api("order", 1, 1, 300, ms(300))))
		s.add(100, win("b", api("order", 9, 0, 300, ms(300))))
		s.add(101, win("a", api("login", 5, 0, 12, ms(12))))
		s.add(105, win("a", api("login", 1, 0, 10, ms(10))))
	}
	assert.Nil(t, slave.snapshot().Points[0].Api, "单节点视图不记接口")

	pts := task.snapshot().Points
	first := pts[0].Api
	require.Len(t, first, 2)
	assert.Equal(t, "login", first[0].Name)
	assert.Equal(t, "order", first[1].Name)
	assert.EqualValues(t, 10, first[1].Req, "两个节点的同名接口相加")
	assert.EqualValues(t, 1, first[1].Err)
	assert.InDelta(t, 300, first[1].Avg, 0.01)
	assert.InDelta(t, 300, first[1].P95, 300*0.01, "落定后的 P95 来自合并直方图")
	require.Len(t, pts[1].Api, 1)
	assert.EqualValues(t, 5, pts[1].Api[0].Req)
}

// TestTaskSeriesNetBytes 各节点同一秒的收发字节相加，降采样时累加
func TestTaskSeriesNetBytes(t *testing.T) {
	s := &taskSeries{}
	s.add(100, &proto.SlaveStats{SlaveId: "a", TotalRequests: 1, RxBytes: 1000, TxBytes: 100})
	s.add(100, &proto.SlaveStats{SlaveId: "b", TotalRequests: 1, RxBytes: 3000, TxBytes: 300})
	s.add(101, &proto.SlaveStats{SlaveId: "a", TotalRequests: 1, RxBytes: 500, TxBytes: 50})
	pts := s.snapshot().Points
	require.Len(t, pts, 2)
	assert.EqualValues(t, 4000, pts[0].Rx)
	assert.EqualValues(t, 400, pts[0].Tx)
	assert.EqualValues(t, 500, pts[1].Rx)
}

// TestAggregatorTxn 各节点窗口的事务累加：计数相加、直方图合并
func TestAggregatorTxn(t *testing.T) {
	da := NewDataAggregator()
	h := statistics.NewLatencyHistogram()
	h.Record(100 * time.Millisecond)
	win := func(slave string, total, ok uint64) *proto.SlaveStats {
		return &proto.SlaveStats{SlaveId: slave, TaskId: "t", TotalRequests: 3, Txn: common.TxnSumsToProto(statistics.TxnSums{
			Total: total, Success: ok, Nanos: int64(total) * int64(100*time.Millisecond), Steps: 3, Hist: h.Snapshot(),
		})}
	}
	da.Add(win("a", 1, 1))
	da.Add(win("b", 1, 0))
	da.Add(&proto.SlaveStats{SlaveId: "a", TaskId: "t", TotalRequests: 1}) // 没有事务的窗口
	sums := da.GetTxnSums("t")
	require.NotNil(t, sums)
	r := sums.Result(1)
	assert.EqualValues(t, 2, r.Total)
	assert.EqualValues(t, 1, r.Success)
	assert.Equal(t, 3, r.Steps)
	assert.InDelta(t, 100, r.P95Ms, 1.5)
	assert.Nil(t, da.GetTxnSums("missing"))
}

// TestTaskSeriesStatusCodes 各节点同一秒的状态码相加，每个点的状态码合计等于当秒请求数
func TestTaskSeriesStatusCodes(t *testing.T) {
	s := &taskSeries{}
	w1 := window(10, 0, 10*time.Millisecond)
	w1.StatusCodes = map[int32]int64{200: 10}
	w2 := window(5, 2, 10*time.Millisecond)
	w2.StatusCodes = map[int32]int64{200: 3, 502: 2}
	w3 := window(4, 4, 10*time.Millisecond)
	w3.StatusCodes = map[int32]int64{502: 1, 429: 3}
	s.add(100, w1)
	s.add(100, w2)
	s.add(101, w3)

	ts := s.snapshot()
	require.Len(t, ts.Points, 2)
	assert.Equal(t, map[string]uint64{"200": 13, "502": 2}, ts.Points[0].Codes)
	assert.Equal(t, map[string]uint64{"502": 1, "429": 3}, ts.Points[1].Codes)
}

// TestTaskSeriesHeat 热力图各节点同一秒相加，每列合计等于当秒请求数
func TestTaskSeriesHeat(t *testing.T) {
	s := &taskSeries{}
	s.add(100, window(10, 0, 4*time.Millisecond))
	s.add(100, window(5, 0, 150*time.Millisecond))
	s.add(101, window(8, 0, 4*time.Millisecond))

	ts := s.snapshot()
	require.Len(t, ts.Points, 2)
	assert.NotEmpty(t, ts.HeatEdges)
	var sum uint64
	for _, n := range ts.Points[0].Heat {
		sum += n
	}
	assert.EqualValues(t, 15, sum)
	assert.Len(t, ts.Points[0].Heat, 2, "4ms 与 150ms 落在两档")
	assert.Len(t, ts.Points[1].Heat, 1)
}

// TestTaskSeriesErrs 各节点同一秒的错误按归一化模式相加；单节点视图不记
func TestTaskSeriesErrs(t *testing.T) {
	s := &taskSeries{trackAPIs: true}
	w1 := window(10, 3, 10*time.Millisecond)
	w1.ErrorTypes = map[string]int64{"dial tcp 10.0.0.1:80: i/o timeout": 3}
	w2 := window(10, 2, 10*time.Millisecond)
	w2.ErrorTypes = map[string]int64{"dial tcp 10.0.0.9:81: i/o timeout": 1, "HTTP 503": 1}
	s.add(100, w1)
	s.add(100, w2)
	s.add(101, window(5, 0, 10*time.Millisecond))

	ts := s.snapshot()
	require.Len(t, ts.Points, 2)
	assert.Equal(t, map[string]uint64{"dial tcp <n>.<n>:<n>: i/o timeout": 4, "HTTP 503": 1}, ts.Points[0].Errs)
	assert.Empty(t, ts.Points[1].Errs)

	node := &taskSeries{}
	node.add(100, w1)
	node.add(101, w2)
	assert.Empty(t, node.snapshot().Points[0].Errs, "单节点视图不记错误类型")
}

// TestAggregatorSlowSamples 各节点每个窗口只发新进榜的样本，Master 合并成全局最慢的 10 条
func TestAggregatorSlowSamples(t *testing.T) {
	da := NewDataAggregator()
	slaves := map[string]*statistics.SlowTop{"a": statistics.NewSlowTop(true), "b": statistics.NewSlowTop(true)}
	all := statistics.NewSlowTop(false)
	id := 0
	for w := 0; w < 10; w++ {
		for name, top := range slaves {
			for i := 0; i < 30; i++ {
				id++
				r := &types.RequestResult{ID: fmt.Sprintf("%s-%d", name, id), NodeID: name, Success: true, Duration: time.Duration((id*7919)%5000) * time.Millisecond}
				top.Offer(r)
				all.Offer(r)
			}
			da.Add(&proto.SlaveStats{SlaveId: name, TaskId: "t", TotalRequests: 30, SlowSamples: common.SlowSamplesToProto(top.Drain())})
		}
	}
	got := da.GetSlowSamples("t")
	require.Len(t, got, statistics.SlowSampleCapacity)
	assert.Equal(t, all.Snapshot(), got)
	assert.Nil(t, da.GetSlowSamples("missing"))
}
