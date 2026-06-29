/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\statistics\collector_sources_test.go
 * @Description: 测试 collector_sources.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCollectorTokenAndScriptCounters 续期与保活计数，nil 收集器安全
func TestCollectorTokenAndScriptCounters(t *testing.T) {
	c := newTestCollector()
	c.AddTokenRefresh()
	c.AddTokenRefresh()
	c.AddScriptTick(false)
	c.AddScriptTick(true)
	c.AddScriptTick(true)
	assert.Equal(t, uint64(2), c.TokenRefreshes())
	assert.Equal(t, uint64(3), c.ScriptTicks())
	assert.Equal(t, uint64(2), c.ScriptTickFailures())

	var nilC *Collector
	assert.NotPanics(t, func() {
		nilC.AddTokenRefresh()
		nilC.AddScriptTick(true)
	})
	assert.Zero(t, nilC.TokenRefreshes())
	assert.Zero(t, nilC.ScriptTicks())
	assert.Zero(t, nilC.ScriptTickFailures())
	assert.Equal(t, RunMode(""), nilC.RunMode())
}

// TestCollectorReporterAndDetailHook 上报器与明细钩子各自生效，可清除
func TestCollectorReporterAndDetailHook(t *testing.T) {
	c := NewCollector(storage.NewMemoryStorage("n", logger.NewEmptyLogger()), logger.NewEmptyLogger())
	var reported, hooked atomic.Int32
	c.SetExternalReporter(func(*RequestResult) { reported.Add(1) })
	c.SetDetailHook(func(*RequestResult) { hooked.Add(1) })
	c.Collect(&RequestResult{Success: true, Duration: time.Millisecond})
	assert.Equal(t, int32(1), reported.Load())
	assert.Equal(t, int32(1), hooked.Load())

	c.ClearExternalReporter()
	c.Collect(&RequestResult{Success: true, Duration: time.Millisecond})
	assert.Equal(t, int32(1), reported.Load())
	assert.Equal(t, int32(2), hooked.Load())

	c.SetExternalReporter(func(*RequestResult) { reported.Add(1) })
	c.SetExternalReporter(nil)
	c.SetDetailHook(nil)
	c.Collect(&RequestResult{Success: true, Duration: time.Millisecond})
	assert.Equal(t, int32(1), reported.Load())
	assert.Equal(t, int32(2), hooked.Load())
}

// TestCollectorRunModeAndConfig 运行模式与配置写入
func TestCollectorRunModeAndConfig(t *testing.T) {
	c := newTestCollector()
	c.SetRunMode(types.RunMode("master"))
	assert.Equal(t, types.RunMode("master"), c.RunMode())
	c.SetConfig("grpc", 32, 1000)
	assert.Equal(t, "grpc", c.protocol)
	assert.Equal(t, uint64(32), c.concurrency)
	assert.Equal(t, uint64(1000), c.totalReqs)
}

// TestCollectorRecordApdex 按阈值归入满意、容忍、失望三段
func TestCollectorRecordApdex(t *testing.T) {
	tests := []struct {
		name    string
		t       time.Duration
		success bool
		d       time.Duration
		want    ApdexCounts
	}{
		{"满意", 100 * time.Millisecond, true, 100 * time.Millisecond, ApdexCounts{Satisfied: 1}},
		{"容忍", 100 * time.Millisecond, true, 400 * time.Millisecond, ApdexCounts{Tolerating: 1}},
		{"超四倍失望", 100 * time.Millisecond, true, 401 * time.Millisecond, ApdexCounts{Frustrated: 1}},
		{"失败失望", 100 * time.Millisecond, false, time.Millisecond, ApdexCounts{Frustrated: 1}},
		{"非正阈值取默认满意", 0, true, DefaultApdexT, ApdexCounts{Satisfied: 1}},
		{"非正阈值取默认容忍", -time.Second, true, DefaultApdexT + time.Millisecond, ApdexCounts{Tolerating: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestCollector()
			c.SetApdexThreshold(tt.t)
			c.recordApdex(tt.success, tt.d)
			assert.Equal(t, tt.want, c.ApdexCounts())
		})
	}
}

// TestCollectorWorkersAndNetSource 并发与网络来源的接入、负值截断与解绑
func TestCollectorWorkersAndNetSource(t *testing.T) {
	c := newTestCollector()
	assert.Zero(t, c.ActiveWorkers())
	rx, tx := c.NetBytes()
	assert.Zero(t, rx)
	assert.Zero(t, tx)

	n := int64(7)
	c.SetWorkersSource(func() int64 { return n })
	assert.Equal(t, uint64(7), c.ActiveWorkers())
	n = -3
	assert.Zero(t, c.ActiveWorkers())
	c.SetWorkersSource(nil)
	assert.Zero(t, c.ActiveWorkers())

	c.SetNetSource(func() (uint64, uint64) { return 10, 20 })
	rx, tx = c.NetBytes()
	assert.Equal(t, uint64(10), rx)
	assert.Equal(t, uint64(20), tx)
	c.SetNetSource(nil)
	rx, _ = c.NetBytes()
	assert.Zero(t, rx)
}

// TestCollectorPacingSourceUnbind 解绑发压来源后不再出报告
func TestCollectorPacingSourceUnbind(t *testing.T) {
	c := newTestCollector()
	assert.Nil(t, c.pacingReport(10, time.Millisecond))
	c.SetPacingSource(func() PacingSums { return PacingSums{Issued: 5, Dropped: 1} }, 50, true)
	sums, ok := c.PacingSums()
	require.True(t, ok)
	assert.Equal(t, uint64(5), sums.Issued)
	assert.Equal(t, uint64(1), sums.Dropped)
	r := c.pacingReport(50, time.Millisecond)
	require.NotNil(t, r)
	assert.True(t, r.Staged)
	assert.Equal(t, 50.0, r.TargetQPS)

	c.SetPacingSource(nil, 0, false)
	_, ok = c.PacingSums()
	assert.False(t, ok)
	assert.Nil(t, c.pacingReport(50, time.Millisecond))
}

// TestCollectorSnapshotsAccessors 分阶段、延迟直方图快照
func TestCollectorSnapshotsAccessors(t *testing.T) {
	c := newTestCollector()
	c.latency.Record(3 * time.Millisecond)
	c.latency.Record(5 * time.Millisecond)
	var total uint64
	for _, v := range c.LatencySnapshot() {
		total += v
	}
	assert.Equal(t, uint64(2), total)
	assert.Equal(t, PhaseSums{}, c.PhaseSums())
}

// TestCollectorClose 关闭后标记生效，无存储时返回 nil
func TestCollectorClose(t *testing.T) {
	c := NewCollector(nil, logger.NewEmptyLogger())
	require.NoError(t, c.Close())
	assert.True(t, c.closed.Load())

	withStore := NewCollector(storage.NewMemoryStorage("n", logger.NewEmptyLogger()), logger.NewEmptyLogger())
	require.NoError(t, withStore.Close())
	assert.True(t, withStore.closed.Load())
}

// TestCollectorTimeSeriesLifecycle 未启动时为零值，启动幂等，停止后有数据结构
func TestCollectorTimeSeriesLifecycle(t *testing.T) {
	c := newTestCollector()
	assert.Nil(t, c.TimeSeries())
	assert.Equal(t, GeneratorSums{}, c.GeneratorSums())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.StartTimeSeries(ctx)
	first := c.series.Load()
	require.NotNil(t, first)
	c.StartTimeSeries(ctx)
	assert.Same(t, first, c.series.Load())

	c.StopTimeSeries()
	c.StopTimeSeries()
	assert.NotPanics(t, func() { _ = c.TimeSeries() })
}
