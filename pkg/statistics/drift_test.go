/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 22:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 22:00:00
 * @FilePath: \go-stress\pkg\statistics\drift_test.go
 * @Description: 稳定性漂移：缓慢爬升能抓到，尖刺与平稳噪声不误报，变并发不分析
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"math/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// steadySeries 恒定 10 并发、n 秒的时序；p95At、qpsAt、errAt 给出每秒的取值
func steadySeries(n int, p95At, qpsAt func(i int) float64, errAt func(i int) uint64) *TimeSeriesData {
	ts := &TimeSeriesData{IntervalSec: 1}
	for i := 0; i < n; i++ {
		q := qpsAt(i)
		ts.Points = append(ts.Points, TimeSeriesPoint{T: int64(1000 + i), VU: 10, Req: uint64(q), QPS: q, P95: p95At(i), Err: errAt(i)})
	}
	ts.Points = append(ts.Points, TimeSeriesPoint{T: int64(1000 + n), VU: 10, Req: 3, QPS: 3})
	return ts
}

func TestDetectDriftCatchesSlowLeak(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	// P95 从 50ms 线性爬到约 80ms，叠加 ±5ms 噪声和几个尖刺；QPS 平稳
	ts := steadySeries(300,
		func(i int) float64 {
			v := 50 + float64(i)*0.1 + rng.Float64()*10 - 5
			if i%47 == 0 {
				v += 400
			}
			return v
		},
		func(i int) float64 { return 1000 + rng.Float64()*40 - 20 },
		func(int) uint64 { return 0 })
	r := DetectDrift(ts)
	require.NotNil(t, r)
	require.Len(t, r.Findings, 1)
	f := r.Findings[0]
	assert.Equal(t, DriftMetricP95, f.Metric)
	assert.InDelta(t, 0.1*3600, f.PerHour, 0.02*3600, "Sen 斜率不被尖刺带偏")
	assert.Greater(t, f.ChangePct, 40.0)
	assert.Greater(t, f.Z, driftZ)
	assert.EqualValues(t, 30, r.FromSec, "跳过前 10% 预热")
}

func TestDetectDriftQPSAndErrors(t *testing.T) {
	ts := steadySeries(200,
		func(int) float64 { return 50 },
		func(i int) float64 { return 1000 - float64(i)*1.5 },
		func(i int) uint64 { return uint64(i / 5) })
	r := DetectDrift(ts)
	require.NotNil(t, r)
	metrics := map[string]DriftFinding{}
	for _, f := range r.Findings {
		metrics[f.Metric] = f
	}
	require.Contains(t, metrics, DriftMetricQPS)
	assert.Less(t, metrics[DriftMetricQPS].ChangePct, -10.0)
	require.Contains(t, metrics, DriftMetricErr)
	assert.Greater(t, metrics[DriftMetricErr].ChangePct, 2.0)
	assert.NotContains(t, metrics, DriftMetricP95)
}

func TestDetectDriftStableAndSkipped(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	stable := DetectDrift(steadySeries(300,
		func(int) float64 { return 50 + rng.Float64()*10 },
		func(int) float64 { return 1000 + rng.Float64()*50 },
		func(int) uint64 { return 0 }))
	require.NotNil(t, stable, "能分析")
	assert.Empty(t, stable.Findings, "平稳噪声不误报")

	assert.Nil(t, DetectDrift(steadySeries(20, func(int) float64 { return 50 }, func(int) float64 { return 100 }, func(int) uint64 { return 0 })), "点太少")

	ramp := steadySeries(100, func(i int) float64 { return float64(i) }, func(int) float64 { return 100 }, func(int) uint64 { return 0 })
	for i := range ramp.Points {
		ramp.Points[i].VU = uint64(i + 1)
	}
	assert.Nil(t, DetectDrift(ramp), "逐步加压不是恒定负载")
}

// TestDetectDriftLongSeries 一小时的单机时序也能在有限内存内分析
func TestDetectDriftLongSeries(t *testing.T) {
	ts := steadySeries(3599,
		func(i int) float64 { return 50 + float64(i)*0.01 },
		func(int) float64 { return 1000 },
		func(int) uint64 { return 0 })
	r := DetectDrift(ts)
	require.NotNil(t, r)
	require.Len(t, r.Findings, 1)
	assert.InDelta(t, 36, r.Findings[0].PerHour, 1)
}
