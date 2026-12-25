/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\pkg\statistics\error_timeline_test.go
 * @Description: 错误时间线测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seriesWithErrs 造一段 n 秒的时序，每秒的错误由 fn 给出
func seriesWithErrs(n int, fn func(i int) map[string]uint64) *TimeSeriesData {
	ts := &TimeSeriesData{IntervalSec: 1}
	for i := 0; i < n; i++ {
		ts.Points = append(ts.Points, TimeSeriesPoint{T: int64(1000 + i), Req: 100, VU: uint64(10 + i), Errs: fn(i)})
	}
	return ts
}

func TestErrorPatternsNormalizeAndTrim(t *testing.T) {
	raw := map[string]uint64{
		"dial tcp 10.0.0.1:80: i/o timeout": 3,
		"dial tcp 10.0.0.2:81: i/o timeout": 2,
		"HTTP 503":                          1,
	}
	cache := map[string]string{}
	got := ErrorPatterns(raw, cache)
	assert.Equal(t, map[string]uint64{"dial tcp <n>.<n>:<n>: i/o timeout": 5, "HTTP 503": 1}, got)
	assert.Len(t, cache, 3, "原始消息都应进缓存")

	// 超过上限只留次数最多的几类
	many := map[string]uint64{}
	for i := 0; i < errSeriesMax+5; i++ {
		many[fmt.Sprintf("err kind %c", 'a'+i)] = uint64(i + 1)
	}
	trimmed := ErrorPatterns(many, nil)
	require.Len(t, trimmed, errSeriesMax)
	_, hasSmallest := trimmed["err kind a"]
	assert.False(t, hasSmallest, "次数最少的应被截掉")

	assert.Nil(t, ErrorPatterns(nil, nil))
}

func TestErrorPatternCacheBounded(t *testing.T) {
	cache := map[string]string{}
	for i := 0; i < errPatternCacheMax+50; i++ {
		ErrorPatterns(map[string]uint64{fmt.Sprintf("req %x failed", i*7919+0xabcdef123456): 1}, cache)
	}
	assert.LessOrEqual(t, len(cache), errPatternCacheMax)
}

func TestDiffErrors(t *testing.T) {
	assert.Equal(t, map[string]uint64{"a": 2, "c": 1}, diffErrors(map[string]uint64{"a": 5, "b": 1, "c": 1}, map[string]uint64{"a": 3, "b": 1}))
	assert.Nil(t, diffErrors(map[string]uint64{"a": 1}, map[string]uint64{"a": 1}))
}

func TestBuildErrorTimelineKinds(t *testing.T) {
	ts := seriesWithErrs(100, func(i int) map[string]uint64 {
		m := map[string]uint64{}
		if i%10 != 0 { // 持续：90% 的秒
			m["HTTP <n>"] = 2
		}
		if i < 5 { // 只在开头
			m["dial tcp <n>: connection refused"] = 4
		}
		if i >= 60 { // 第 60 秒起持续到结束
			m["context deadline exceeded"] = 7
		}
		if i >= 30 && i < 35 { // 一小段突发
			m["read: connection reset by peer"] = 20
		}
		if i == 15 || i == 50 || i == 85 { // 断续
			m["EOF"] = 1
		}
		return m
	})
	groups := []ErrorGroup{{Pattern: "HTTP <n>", Example: "HTTP 503"}}
	tl := BuildErrorTimeline(ts, groups)
	require.Len(t, tl, 5)

	by := map[string]ErrorTimeline{}
	for _, e := range tl {
		by[e.Pattern] = e
		assert.Len(t, e.Series, 100)
	}
	assert.Equal(t, ErrorKindContinuous, by["HTTP <n>"].Kind)
	assert.Equal(t, "HTTP 503", by["HTTP <n>"].Example)
	assert.Equal(t, ErrorKindStartup, by["dial tcp <n>: connection refused"].Kind)

	late := by["context deadline exceeded"]
	assert.Equal(t, ErrorKindLate, late.Kind)
	assert.Equal(t, int64(60), late.FirstSec)
	assert.Equal(t, int64(99), late.LastSec)
	assert.Equal(t, int64(40), late.ActiveSec)
	assert.Equal(t, uint64(70), late.FirstVU, "首次出现时的并发")
	assert.Equal(t, uint64(280), late.Count)

	burst := by["read: connection reset by peer"]
	assert.Equal(t, ErrorKindBurst, burst.Kind)
	assert.Equal(t, 20.0, burst.PeakPerSec)
	assert.Equal(t, ErrorKindIntermittent, by["EOF"].Kind)

	// 按次数降序
	assert.Equal(t, "context deadline exceeded", tl[0].Pattern)
}

func TestBuildErrorTimelineEdgeCases(t *testing.T) {
	assert.Nil(t, BuildErrorTimeline(nil, nil))
	assert.Nil(t, BuildErrorTimeline(seriesWithErrs(30, func(int) map[string]uint64 { return nil }), nil))

	// 太短不判断形态
	short := BuildErrorTimeline(seriesWithErrs(5, func(int) map[string]uint64 { return map[string]uint64{"x": 1} }), nil)
	require.Len(t, short, 1)
	assert.Empty(t, short[0].Kind)

	// 降采样后按窗口秒数算持续时间与单秒峰值
	ts := seriesWithErrs(20, func(i int) map[string]uint64 { return map[string]uint64{"x": 10} })
	ts.IntervalSec = 2
	for i := range ts.Points {
		ts.Points[i].T = int64(1000 + 2*i)
	}
	tl := BuildErrorTimeline(ts, nil)
	require.Len(t, tl, 1)
	assert.Equal(t, int64(40), tl[0].ActiveSec)
	assert.Equal(t, 5.0, tl[0].PeakPerSec)
	assert.Equal(t, int64(38), tl[0].LastSec)
}

func TestMergeErrsKeepsInputs(t *testing.T) {
	a := map[string]uint64{"x": 1}
	b := map[string]uint64{"x": 2, "y": 3}
	m := MergeErrs(a, b)
	assert.Equal(t, map[string]uint64{"x": 3, "y": 3}, m)
	assert.Equal(t, map[string]uint64{"x": 1}, a)
	assert.Nil(t, MergeErrs(nil, nil))
}

func TestErrTimeLine(t *testing.T) {
	lanes := []ErrorTimeline{
		{Pattern: "context deadline exceeded", Kind: ErrorKindLate, FirstSec: 60, LastSec: 99, PeakPerSec: 7, FirstVU: 70},
		{Pattern: "HTTP <n>", Example: "HTTP 503", Kind: ErrorKindContinuous, FirstSec: 0, LastSec: 99, PeakPerSec: 2, FirstVU: 10},
		{Pattern: "no kind", FirstSec: 1, LastSec: 2},
	}
	for _, lang := range []string{ReportLangZhCN, ReportLangZhTW, ReportLangEn} {
		_, s := stringsFor(lang)
		line := errTimeLine(s, lanes)
		assert.Contains(t, line, "context deadline exceeded", lang)
		assert.Contains(t, line, "70", "中途出现的写明首次出现时的并发："+lang)
		assert.NotContains(t, line, "no kind", "没有形态的不写："+lang)
	}
	_, s := stringsFor(ReportLangZhCN)
	assert.Equal(t, "context deadline exceeded：中途出现后持续到结束，第 60～99 秒，峰值 7.0/秒，首次出现时并发 70；HTTP 503：大部分时间都在出，第 0～99 秒，峰值 2.0/秒", errTimeLine(s, lanes))
	assert.Empty(t, errTimeLine(s, nil))
}

func TestNormalizeErrorKeepsHTTPStatus(t *testing.T) {
	assert.Equal(t, "验证失败: STATUS_CODE（HTTP 503，共 <n>/<n> 条未通过）", NormalizeError("验证失败: STATUS_CODE（HTTP 503，共 1/1 条未通过）"))
	assert.NotEqual(t, NormalizeError("HTTP 503 after 12ms"), NormalizeError("HTTP 429 after 7ms"))
	assert.Equal(t, "HTTP 500 after <n>ms", NormalizeError("HTTP 500 after 31ms"))
	assert.Equal(t, "HTTP <n> rows", NormalizeError("HTTP 1234 rows"), "不是三位状态码的照常抹掉")
	assert.Equal(t, "retry <n> HTTP 200", NormalizeError("retry 3 HTTP 200"))
}
