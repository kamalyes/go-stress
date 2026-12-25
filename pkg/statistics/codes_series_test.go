/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 20:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 20:40:00
 * @FilePath: \go-stress\pkg\statistics\codes_series_test.go
 * @Description: 每秒状态码：窗口差分、降采样合并与错误码首次出现时刻
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiffAndMergeCodes(t *testing.T) {
	assert.Equal(t, map[int]uint64{200: 5, 502: 2}, diffCodes(map[int]uint64{200: 15, 502: 2, 404: 1}, map[int]uint64{200: 10, 404: 1}))
	assert.Nil(t, diffCodes(map[int]uint64{200: 3}, map[int]uint64{200: 3}))

	a := map[int]uint64{200: 1}
	m := MergeCodes(a, map[int]uint64{200: 2, 500: 1})
	assert.Equal(t, map[int]uint64{200: 3, 500: 1}, m)
	assert.Equal(t, map[int]uint64{200: 1}, a, "不改动入参")
	assert.Nil(t, MergeCodes(nil, nil))
}

func TestCodeOnsets(t *testing.T) {
	ts := &TimeSeriesData{IntervalSec: 1, Points: []TimeSeriesPoint{
		{T: 100, Req: 10, QPS: 10, Codes: map[int]uint64{200: 10}},
		{T: 101, Req: 10, QPS: 10, Codes: map[int]uint64{200: 8, 429: 2}},
		{T: 102, Req: 10, QPS: 10, Codes: map[int]uint64{200: 4, 429: 1, 502: 5}},
		// 末尾半秒的窗口：5 个 502 折算成 10/秒
		{T: 103, Req: 5, QPS: 10, Codes: map[int]uint64{502: 5}},
	}}
	on := CodeOnsets(ts)
	require.Len(t, on, 2)
	assert.Equal(t, CodeOnset{Code: 429, AtSec: 1, Total: 3, PeakPerSec: 2}, on[0])
	assert.Equal(t, CodeOnset{Code: 502, AtSec: 2, Total: 10, PeakPerSec: 10}, on[1])
	assert.Nil(t, CodeOnsets(&TimeSeriesData{Points: []TimeSeriesPoint{{T: 1, Codes: map[int]uint64{200: 1}}}}))
}
