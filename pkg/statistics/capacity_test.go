/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 21:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 21:50:00
 * @FilePath: \go-stress\pkg\statistics\capacity_test.go
 * @Description: 容量曲线：USL 拟合能还原已知参数，档位不足或不符合规律时不下结论
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seriesFromUSL 按给定参数生成逐步加压的时序，每档 3 秒，末尾补一个零头点
func seriesFromUSL(lambda, sigma, kappa float64, vus []uint64) *TimeSeriesData {
	ts := &TimeSeriesData{IntervalSec: 1}
	t := int64(100)
	for _, vu := range vus {
		q := uslAt(lambda, sigma, kappa, float64(vu))
		for i := 0; i < 3; i++ {
			ts.Points = append(ts.Points, TimeSeriesPoint{T: t, VU: vu, Req: uint64(q), QPS: q, P95: float64(vu)})
			t++
		}
	}
	ts.Points = append(ts.Points, TimeSeriesPoint{T: t, VU: 1, Req: 1, QPS: 1})
	return ts
}

func TestDetectCapacityRecoversRetrograde(t *testing.T) {
	// λ=100、σ=0.05、κ=0.001：峰值在 √(0.95/0.001) ≈ 30.8 并发
	r := DetectCapacity(seriesFromUSL(100, 0.05, 0.001, []uint64{1, 5, 10, 20, 30, 40, 60, 80}))
	require.NotNil(t, r)
	assert.InDelta(t, 100, r.Lambda, 2)
	assert.InDelta(t, 0.05, r.Sigma, 0.01)
	assert.InDelta(t, 0.001, r.Kappa, 0.0002)
	assert.Greater(t, r.R2, 0.99)
	assert.InDelta(t, 30.8, r.PeakVU, 1.5)
	assert.InDelta(t, uslAt(100, 0.05, 0.001, 30.8), r.PeakQPS, 20)
	assert.True(t, r.Retrograde, "实测到 80 并发，已越过峰值")
	assert.EqualValues(t, 80, r.MaxVU)
	require.Len(t, r.Points, 8)
	assert.InDelta(t, r.Points[3].QPS, r.Points[3].Fit, 2)
}

func TestDetectCapacityNoRetrograde(t *testing.T) {
	// κ=0：吞吐只会趋近 λ/σ = 2000，不会回落
	r := DetectCapacity(seriesFromUSL(100, 0.05, 0, []uint64{1, 2, 4, 8, 16}))
	require.NotNil(t, r)
	assert.False(t, r.Retrograde)
	assert.True(t, r.Extrapolated, "峰值落在实测范围之外，只能外推")
	if r.Kappa > 0 {
		assert.Greater(t, r.PeakVU, float64(r.MaxVU))
	}
}

func TestDetectCapacityNeedsEnoughLevels(t *testing.T) {
	assert.Nil(t, DetectCapacity(seriesFromUSL(100, 0.05, 0.001, []uint64{10, 10, 10, 10, 10})), "恒定并发")
	assert.Nil(t, DetectCapacity(seriesFromUSL(100, 0.05, 0.001, []uint64{10, 12, 14, 16, 18})), "并发跨度不到 3 倍")
	assert.Nil(t, DetectCapacity(seriesFromUSL(100, 0.05, 0.001, []uint64{1, 10, 50})), "档位太少")

	// 吞吐完全随机，不符合任何扩展规律
	ts := &TimeSeriesData{IntervalSec: 1}
	for i, q := range []float64{500, 50, 900, 20, 700, 30, 800, 10} {
		ts.Points = append(ts.Points, TimeSeriesPoint{T: int64(i), VU: uint64(i + 1), Req: uint64(q), QPS: q})
	}
	ts.Points = append(ts.Points, TimeSeriesPoint{T: 99, VU: 1, Req: 1, QPS: 1})
	assert.Nil(t, DetectCapacity(ts))
}
