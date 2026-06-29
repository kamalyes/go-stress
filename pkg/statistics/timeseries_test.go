/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-20 09:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-20 09:00:00
 * @FilePath: \go-stress\statistics\timeseries_test.go
 * @Description: 时序聚合器单元测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestCollector 构造仅用于统计逻辑测试的收集器（无存储、无日志）
func newTestCollector() *Collector {
	return NewCollector(nil, nil)
}

func TestTimeSeriesRecorderTick(t *testing.T) {
	c := newTestCollector()
	rec := newTimeSeriesRecorder(c)
	base := time.Now()
	rec.lastAt = base

	// 模拟第一个窗口内产生的 10 个成功请求，每个 2ms
	for i := 0; i < 10; i++ {
		c.latency.Record(2 * time.Millisecond)
		c.totalRequests.Add(1)
		c.successRequests.Add(1)
	}
	c.totalDurationNanos.Add(int64(10 * 2 * time.Millisecond))

	rec.tick(base.Add(time.Second))

	data := rec.data()
	require.NotNil(t, data)
	require.Len(t, data.Points, 1)

	p := data.Points[0]
	assert.EqualValues(t, 10, p.Req)
	assert.EqualValues(t, 0, p.Err)
	assert.InDelta(t, 10.0, p.QPS, 1e-9)   // 10 请求 / 1 秒
	assert.InDelta(t, 2.0, p.Avg, 0.001)   // 平均 2ms
	assert.Greater(t, p.P50, 0.0)          // 百分位取桶上界，≥ 真实值
	assert.InDelta(t, p.P50, 2.0, 0.3)     // 全部 2ms 时 P50 落在 2ms 附近桶
	assert.GreaterOrEqual(t, p.P99, p.P50) // 百分位单调不减

	// 第二个窗口无新请求：产生一个全零点，且不污染基线
	rec.tick(base.Add(2 * time.Second))
	data = rec.data()
	require.Len(t, data.Points, 2)
	assert.EqualValues(t, 0, data.Points[1].Req)
	assert.EqualValues(t, 0, data.Points[1].QPS)

	// 第三个窗口再来 5 个请求：差分基线正确，只统计增量
	for i := 0; i < 5; i++ {
		c.latency.Record(3 * time.Millisecond)
		c.totalRequests.Add(1)
		c.successRequests.Add(1)
	}
	c.totalDurationNanos.Add(int64(5 * 3 * time.Millisecond))

	rec.tick(base.Add(3 * time.Second))
	data = rec.data()
	require.Len(t, data.Points, 3)
	assert.EqualValues(t, 5, data.Points[2].Req)
	assert.InDelta(t, 5.0, data.Points[2].QPS, 1e-9)
	assert.InDelta(t, 3.0, data.Points[2].Avg, 0.001)

	// 结束时补采的尾巴只有 0.4 秒：4 个请求应是 10 QPS，而不是按整秒算的 4
	for i := 0; i < 4; i++ {
		c.latency.Record(3 * time.Millisecond)
		c.totalRequests.Add(1)
	}
	c.totalDurationNanos.Add(int64(4 * 3 * time.Millisecond))
	rec.tick(base.Add(3*time.Second + 400*time.Millisecond))
	data = rec.data()
	require.Len(t, data.Points, 4)
	assert.InDelta(t, 10.0, data.Points[3].QPS, 1e-6)

	// 尾巴只有几毫秒：按 0.25 秒下限算，不会放大成天文数字
	c.latency.Record(3 * time.Millisecond)
	c.totalRequests.Add(1)
	c.totalDurationNanos.Add(int64(3 * time.Millisecond))
	rec.tick(base.Add(3*time.Second + 405*time.Millisecond))
	assert.InDelta(t, 4.0, rec.data().Points[4].QPS, 1e-6)
}

func TestMergeTimePoints(t *testing.T) {
	a := TimeSeriesPoint{Req: 10, QPS: 10, Avg: 2, P50: 1, P95: 3, P99: 5}
	b := TimeSeriesPoint{Req: 30, QPS: 30, Avg: 4, P50: 2, P95: 6, P99: 9}

	m := mergeTimePoints(a, b, 2)
	assert.EqualValues(t, 40, m.Req)
	assert.InDelta(t, 20.0, m.QPS, 1e-9) // 40 / 2 秒
	assert.InDelta(t, 3.5, m.Avg, 1e-9)  // 按请求数加权
	assert.InDelta(t, 2.0, m.P50, 1e-9)  // 百分位取较大值，不低报
	assert.InDelta(t, 6.0, m.P95, 1e-9)
	assert.InDelta(t, 9.0, m.P99, 1e-9)
}

func TestTimeSeriesRecorderDownsample(t *testing.T) {
	r := &timeSeriesRecorder{interval: 1}
	r.points = make([]TimeSeriesPoint, 5)
	for i := range r.points {
		r.points[i] = TimeSeriesPoint{Req: 1, QPS: 1, Avg: 1, P99: 1}
	}

	r.downsampleLocked()

	// 5 个点两两合并后剩 3 个（2 个合并点 + 1 个未配对的尾巴），窗口翻倍
	assert.Len(t, r.points, 3)
	assert.EqualValues(t, 2, r.interval)
	assert.EqualValues(t, 2, r.points[0].Req)
	assert.EqualValues(t, 1, r.points[2].Req) // 尾巴点原样保留
}

func TestTimeSeriesStopIsIdempotent(t *testing.T) {
	c := newTestCollector()
	rec := newTimeSeriesRecorder(c)

	rec.stop() // 未启动时 stop 不应 panic
	rec.stop() // 重复 stop 幂等
	assert.NotNil(t, rec)
}

func TestCollectorTimeSeriesWithoutStart(t *testing.T) {
	c := newTestCollector()

	// 未启动记录时，时序数据为 nil 而非空指针
	assert.Nil(t, c.TimeSeries())
	assert.NotPanics(t, func() { c.StopTimeSeries() })
}

func TestPercentilesFromSnapshotMatchesPercentiles(t *testing.T) {
	h := NewLatencyHistogram()
	for i := 0; i < 100; i++ {
		h.Record(time.Duration(i+1) * time.Millisecond)
	}

	snap := h.snapshotInto(nil)
	got := percentilesFromSnapshot(snap, 50, 90, 95, 99)
	want := h.Percentiles(50, 90, 95, 99)

	// 快照版算法与原方法在同一份直方图上结果一致
	for i := range got {
		assert.Equal(t, want[i], got[i])
	}

	// 快照缓冲可复用：再次写入不重新分配、结果一致
	snap2 := h.snapshotInto(snap)
	assert.Equal(t, cap(snap), cap(snap2))
	got2 := percentilesFromSnapshot(snap2, 50, 90, 95, 99)
	for i := range got2 {
		assert.Equal(t, want[i], got2[i])
	}
}

// TestTimeSeriesTailTickSkipsIdle 结束时没有新请求就不补零点；有新请求才补
func TestTimeSeriesTailTickSkipsIdle(t *testing.T) {
	c := newTestCollector()
	rec := newTimeSeriesRecorder(c)
	c.latency.Record(time.Millisecond)
	c.totalRequests.Add(1)
	rec.tick(time.Now())
	rec.tailTick(time.Now())
	require.Len(t, rec.data().Points, 1)

	c.latency.Record(time.Millisecond)
	c.totalRequests.Add(1)
	rec.tailTick(time.Now())
	require.Len(t, rec.data().Points, 2)
}

// TestTimeSeriesPerAPI 各接口按窗口差分：只算增量，单接口时不输出
func TestTimeSeriesPerAPI(t *testing.T) {
	c := newTestCollector()
	rec := newTimeSeriesRecorder(c)
	base := time.Now()
	hit := func(name string, d time.Duration, ok bool) {
		c.apiStats.record(name, &RequestResult{Duration: d, Success: ok})
		c.latency.Record(d)
		c.totalRequests.Add(1)
	}

	hit("login", 10*time.Millisecond, true)
	rec.tick(base.Add(time.Second))
	assert.Nil(t, rec.data().Points[0].API, "只有一个接口时不输出")

	for i := 0; i < 4; i++ {
		hit("login", 10*time.Millisecond, true)
		hit("order", 200*time.Millisecond, i > 0)
	}
	rec.tick(base.Add(2 * time.Second))

	pts := rec.data().Points
	require.Len(t, pts, 2)
	require.Len(t, pts[0].API, 1, "出现第二个接口后，之前的点保留单接口数据")
	api := pts[1].API
	require.Len(t, api, 2)
	assert.Equal(t, "login", api[0].Name, "按开始跟踪的先后排")
	assert.EqualValues(t, 4, api[0].Req, "login 只算本窗口的增量")
	assert.InDelta(t, 10, api[0].Avg, 0.01)
	assert.Equal(t, "order", api[1].Name)
	assert.EqualValues(t, 4, api[1].Req)
	assert.EqualValues(t, 1, api[1].Err)
	assert.InDelta(t, 200, api[1].P95, 200*0.01)

	m := mergeTimePoints(pts[0], pts[1], 2)
	require.Len(t, m.API, 2)
	assert.EqualValues(t, 5, m.API[0].Req)
	assert.InDelta(t, 10, m.API[0].Avg, 0.01)
}

// TestTimeSeriesNetBytes 收发字节按窗口差分；来源回退（换了来源）时不出负数
func TestTimeSeriesNetBytes(t *testing.T) {
	c := newTestCollector()
	var rx, tx uint64 = 1000, 500 // 压测开始前进程里已有的流量，不能算进来
	c.SetNetSource(func() (uint64, uint64) { return rx, tx })
	rec := newTimeSeriesRecorder(c)
	base := time.Now()

	rx, tx = 4000, 1500
	rec.tick(base.Add(time.Second))
	rx, tx = 4100, 1600
	rec.tick(base.Add(2 * time.Second))
	rx, tx = 10, 10 // 回退
	rec.tick(base.Add(3 * time.Second))

	pts := rec.data().Points
	require.Len(t, pts, 3)
	assert.EqualValues(t, 3000, pts[0].Rx)
	assert.EqualValues(t, 1000, pts[0].Tx)
	assert.EqualValues(t, 100, pts[1].Rx)
	assert.EqualValues(t, 0, pts[2].Rx)

	m := mergeTimePoints(pts[0], pts[1], 2)
	assert.EqualValues(t, 3100, m.Rx)
	assert.EqualValues(t, 1100, m.Tx)
}

// TestNetFromSeries 总量等于各窗口之和，平均带宽按施压时长，峰值按窗口秒数折算
func TestNetFromSeries(t *testing.T) {
	assert.Nil(t, NetFromSeries(nil, 10, 1))
	assert.Nil(t, NetFromSeries(&TimeSeriesData{IntervalSec: 1, Points: []TimeSeriesPoint{{Req: 5}}}, 5, 5), "没计到字节时不输出")

	ts := &TimeSeriesData{IntervalSec: 2, Points: []TimeSeriesPoint{
		{Rx: 2000, Tx: 400}, {Rx: 6000, Tx: 600},
		{Req: 10, QPS: 20, Rx: 2000}, // 尾巴只压了 0.5 秒：4000 字节/秒，不是按 2 秒窗口的 1000
	}}
	n := NetFromSeries(ts, 100, 25) // 施压 4 秒
	require.NotNil(t, n)
	assert.EqualValues(t, 10000, n.RxBytes)
	assert.EqualValues(t, 1000, n.TxBytes)
	assert.InDelta(t, 2500, n.RxBps, 1e-9)
	assert.InDelta(t, 250, n.TxBps, 1e-9)
	assert.InDelta(t, 4000, n.PeakRxBps, 1e-9, "按尾巴的实际施压时长折算")
	assert.InDelta(t, 300, n.PeakTxBps, 1e-9, "600 字节 / 2 秒窗口")
	assert.InDelta(t, 100, n.AvgRxPerReq, 1e-9)
	assert.InDelta(t, 10, n.AvgTxPerReq, 1e-9)
}

// TestTransactionsSumsAndSeries 事务计数、直方图百分位与时序差分
func TestTransactionsSumsAndSeries(t *testing.T) {
	c := newTestCollector()
	assert.Nil(t, c.TxnSums().Result(10), "没有事务时不输出")
	rec := newTimeSeriesRecorder(c)
	base := time.Now()

	c.RecordTransaction(100*time.Millisecond, true, 3)
	c.RecordTransaction(300*time.Millisecond, false, 3)
	rec.tick(base.Add(time.Second))
	before := c.TxnSums()
	c.RecordTransaction(200*time.Millisecond, true, 3)
	rec.tick(base.Add(2 * time.Second))

	pts := rec.data().Points
	assert.EqualValues(t, 2, pts[0].Txn)
	assert.EqualValues(t, 1, pts[1].Txn)

	r := c.TxnSums().Result(2)
	require.NotNil(t, r)
	assert.Equal(t, 3, r.Steps)
	assert.EqualValues(t, 3, r.Total)
	assert.EqualValues(t, 1, r.Failed)
	assert.InDelta(t, 200, r.AvgMs, 0.01)
	assert.InDelta(t, 1.5, r.TPS, 1e-9)
	assert.InDelta(t, 300, r.P99Ms, 300*0.01)

	// 窗口增量相加还原全程：分布式下 Master 就是这么累加的
	var sum TxnSums
	sum.Add(before)
	sum.Add(c.TxnSums().Sub(before))
	assert.Equal(t, *r, *sum.Result(2))
}
