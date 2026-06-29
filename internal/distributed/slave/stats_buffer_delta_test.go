/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\distributed\slave\stats_buffer_delta_test.go
 * @Description: 测试 stats_buffer_delta.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newDeltaBuffer() *StatsBuffer {
	return NewStatsBuffer("slave-1", 16, logger.New())
}

// TestPacingDelta 增量按上次快照求差；读失败或计数回退返回空
func TestPacingDelta(t *testing.T) {
	sb := newDeltaBuffer()
	assert.Equal(t, statistics.PacingSums{}, sb.pacingDelta(), "未设置来源")

	cur := statistics.PacingSums{Issued: 10, Late: 2, LagMaxNs: 50}
	ok := true
	sb.SetPacingSource(func() (statistics.PacingSums, bool) { return cur, ok })

	d := sb.pacingDelta()
	assert.Equal(t, uint64(10), d.Issued)
	assert.Equal(t, uint64(2), d.Late)

	cur = statistics.PacingSums{Issued: 25, Late: 3, LagMaxNs: 70}
	d = sb.pacingDelta()
	assert.Equal(t, uint64(15), d.Issued)
	assert.Equal(t, uint64(1), d.Late)
	assert.Equal(t, uint64(70), d.LagMaxNs, "最大值沿用当前值")

	ok = false
	assert.Equal(t, statistics.PacingSums{}, sb.pacingDelta(), "读失败")

	ok = true
	cur = statistics.PacingSums{Issued: 5}
	assert.Equal(t, statistics.PacingSums{}, sb.pacingDelta(), "计数回退")

	// ResetPacing 后从零开始求差
	sb.ResetPacing()
	assert.Equal(t, uint64(5), sb.pacingDelta().Issued)
}

// TestSetPacingSourceResetsPrev 重新设置来源时清空上次快照
func TestSetPacingSourceResetsPrev(t *testing.T) {
	sb := newDeltaBuffer()
	sb.SetPacingSource(func() (statistics.PacingSums, bool) { return statistics.PacingSums{Issued: 100}, true })
	sb.pacingDelta()
	sb.SetPacingSource(func() (statistics.PacingSums, bool) { return statistics.PacingSums{Issued: 3}, true })
	assert.Equal(t, uint64(3), sb.pacingDelta().Issued)
}

// TestSetWorkersSource 设置活跃并发来源
func TestSetWorkersSource(t *testing.T) {
	sb := newDeltaBuffer()
	sb.SetWorkersSource(func() uint64 { return 42 })
	require.NotNil(t, sb.workersRead)
	assert.Equal(t, uint64(42), sb.workersRead())
}

// TestNetDelta 设置时取基线；计数回退时本窗口记 0 并重置基线
func TestNetDelta(t *testing.T) {
	sb := newDeltaBuffer()
	rx0, tx0 := sb.netDelta()
	assert.Zero(t, rx0)
	assert.Zero(t, tx0)

	rx, tx := uint64(100), uint64(50)
	sb.SetNetSource(func() (uint64, uint64) { return rx, tx })
	assert.Equal(t, uint64(100), sb.netPrevRx, "设置来源时读取基线")

	rx, tx = 160, 80
	gotRx, gotTx := sb.netDelta()
	assert.Equal(t, uint64(60), gotRx)
	assert.Equal(t, uint64(30), gotTx)

	// 一侧回退：整窗口记 0
	rx, tx = 10, 90
	gotRx, gotTx = sb.netDelta()
	assert.Zero(t, gotRx)
	assert.Zero(t, gotTx)

	rx, tx = 15, 95
	gotRx, gotTx = sb.netDelta()
	assert.Equal(t, uint64(5), gotRx)
	assert.Equal(t, uint64(5), gotTx)

	sb.SetNetSource(nil)
	gotRx, gotTx = sb.netDelta()
	assert.Zero(t, gotRx+gotTx)
}

// TestTxnDelta 设置时取基线；总数未变化不推进
func TestTxnDelta(t *testing.T) {
	sb := newDeltaBuffer()
	assert.Equal(t, statistics.TxnSums{}, sb.txnDelta())

	cur := statistics.TxnSums{Total: 5, Success: 4, Nanos: 500, Steps: 2}
	sb.SetTxnSource(func() statistics.TxnSums { return cur })
	assert.Equal(t, statistics.TxnSums{}, sb.txnDelta(), "基线即当前值")

	cur = statistics.TxnSums{Total: 8, Success: 6, Nanos: 900, Steps: 2}
	d := sb.txnDelta()
	assert.Equal(t, uint64(3), d.Total)
	assert.Equal(t, uint64(2), d.Success)
	assert.Equal(t, int64(400), d.Nanos)
	assert.Equal(t, 2, d.Steps)

	assert.Equal(t, statistics.TxnSums{}, sb.txnDelta(), "无变化")
}

// TestRendezvousDelta 只上报有新批次的接口，并推进快照
func TestRendezvousDelta(t *testing.T) {
	sb := newDeltaBuffer()
	assert.Nil(t, sb.rendezvousDelta())

	cur := []statistics.RendezvousSums{{API: "a", Batches: 2, Arrivals: 20}, {API: "b"}}
	sb.SetRendezvousSource(func() []statistics.RendezvousSums { return cur })
	d := sb.rendezvousDelta()
	require.Len(t, d, 1)
	assert.Equal(t, "a", d[0].API)
	assert.Equal(t, uint64(2), d[0].Batches)

	cur = []statistics.RendezvousSums{{API: "a", Batches: 3, Arrivals: 30}, {API: "b", Batches: 1}}
	d = sb.rendezvousDelta()
	require.Len(t, d, 2)
	assert.Equal(t, uint64(1), d[0].Batches)
	assert.Equal(t, uint64(10), d[0].Arrivals)
	assert.Equal(t, uint64(1), d[1].Batches)

	assert.Empty(t, sb.rendezvousDelta(), "无新批次")

	// 重设来源后快照清空
	sb.SetRendezvousSource(func() []statistics.RendezvousSums { return cur })
	assert.Len(t, sb.rendezvousDelta(), 2)
}

// TestCacheDelta 只上报有变化的接口，并推进快照
func TestCacheDelta(t *testing.T) {
	sb := newDeltaBuffer()
	assert.Nil(t, sb.cacheDelta())

	cur := []statistics.CacheSums{{API: "a", Hits: 4, Conditional: 2, NotModified: 1}}
	sb.SetCacheSource(func() []statistics.CacheSums { return cur })
	d := sb.cacheDelta()
	require.Len(t, d, 1)
	assert.Equal(t, uint64(4), d[0].Hits)

	cur = []statistics.CacheSums{{API: "a", Hits: 6, Conditional: 2, NotModified: 1}}
	d = sb.cacheDelta()
	require.Len(t, d, 1)
	assert.Equal(t, statistics.CacheSums{API: "a", Hits: 2}, d[0])

	assert.Empty(t, sb.cacheDelta())

	sb.SetCacheSource(func() []statistics.CacheSums { return cur })
	d = sb.cacheDelta()
	require.Len(t, d, 1)
	assert.Equal(t, uint64(6), d[0].Hits, "重设来源后从零求差")
}

// TestSlowTopLazyInit 惰性创建且只创建一次
func TestSlowTopLazyInit(t *testing.T) {
	sb := newDeltaBuffer()
	first := sb.slowTop()
	require.NotNil(t, first)
	assert.Same(t, first, sb.slowTop())
}

// TestSampleHostFirstCallPrimes 首次采样只做预热，不计样本
func TestSampleHostFirstCallPrimes(t *testing.T) {
	sb := newDeltaBuffer()
	g := sb.sampleHost()
	assert.Equal(t, statistics.GeneratorSums{}, g)
	// 后续采样最多计一次
	g = sb.sampleHost()
	assert.LessOrEqual(t, g.Samples, uint64(1))
}

// TestSetApdexThreshold 阈值以纳秒存储
func TestSetApdexThreshold(t *testing.T) {
	sb := newDeltaBuffer()
	sb.SetApdexThreshold(250 * time.Millisecond)
	assert.Equal(t, int64(250*time.Millisecond), sb.apdexT.Load())
}
