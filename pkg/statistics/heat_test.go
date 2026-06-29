/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 21:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 21:20:00
 * @FilePath: \go-stress\pkg\statistics\heat_test.go
 * @Description: 延迟热力图分档与双峰识别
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

func TestHeatFromSnapshot(t *testing.T) {
	heat := HeatFromSnapshot(histOf(map[time.Duration]int{4 * time.Millisecond: 30, 150 * time.Millisecond: 10}))
	edges := HeatEdges()
	var sum uint64
	for k, n := range heat {
		sum += n
		require.Less(t, k, len(edges)+1)
	}
	assert.EqualValues(t, 40, sum, "每个请求都落进且只落进一档")
	assert.EqualValues(t, 30, heat[heatIndex(4.01)])
	assert.EqualValues(t, 10, heat[heatIndex(150.5)])
	assert.Nil(t, HeatFromSnapshot(make([]uint64, HistogramBucketCount)))

	m := MergeHeat(map[int]uint64{1: 2}, map[int]uint64{1: 3, 5: 1})
	assert.Equal(t, map[int]uint64{1: 5, 5: 1}, m)
}

func TestDetectBimodal(t *testing.T) {
	two := BuildLatencyDistribution(histOf(map[time.Duration]int{
		4 * time.Millisecond: 700, 5 * time.Millisecond: 100, 150 * time.Millisecond: 200,
	}))
	bm := DetectBimodal(two)
	require.NotNil(t, bm)
	assert.InDelta(t, 80, bm.LowShare, 0.01)
	assert.InDelta(t, 20, bm.HighShare, 0.01)
	assert.Equal(t, "3ms~5ms", BimodalRange(bm.LowFromMs, bm.LowToMs))
	assert.Equal(t, "100ms~200ms", BimodalRange(bm.HighFromMs, bm.HighToMs))

	// 单峰带一点长尾：慢请求不足一成，不算双峰
	tail := BuildLatencyDistribution(histOf(map[time.Duration]int{
		4 * time.Millisecond: 950, 150 * time.Millisecond: 50,
	}))
	assert.Nil(t, DetectBimodal(tail))

	// 两个峰挨得太近（4ms 与 8ms）：只是一个宽峰
	near := BuildLatencyDistribution(histOf(map[time.Duration]int{
		4 * time.Millisecond: 500, 8 * time.Millisecond: 500,
	}))
	assert.Nil(t, DetectBimodal(near))

	// 两峰之间被填平：谷底不够低
	flat := BuildLatencyDistribution(histOf(map[time.Duration]int{
		4 * time.Millisecond: 200, 7 * time.Millisecond: 150, 15 * time.Millisecond: 150, 25 * time.Millisecond: 150,
		40 * time.Millisecond: 150, 70 * time.Millisecond: 150, 150 * time.Millisecond: 200,
	}))
	assert.Nil(t, DetectBimodal(flat))

	assert.Equal(t, "> 500s", BimodalRange(500000, 0))
}
