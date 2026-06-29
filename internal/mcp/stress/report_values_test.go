/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\mcp\stress\report_values_test.go
 * @Description: 测试 report_values.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGoalFromThresholds 无达标线 skipped、全部通过 met、否则统计未达成数
func TestGoalFromThresholds(t *testing.T) {
	skipped := goalFromThresholds(nil, false)
	assert.Equal(t, "skipped", skipped["status"])
	assert.Equal(t, true, skipped["met"])
	assert.NotContains(t, skipped, "criteria")

	items := []map[string]any{{"passed": true}, {"passed": false}, {"name": "x"}}
	met := goalFromThresholds(items, true)
	assert.Equal(t, "met", met["status"])
	assert.Equal(t, "全部 3 项目标达成", met["summary"])
	assert.Equal(t, true, met["met"])

	unmet := goalFromThresholds(items, false)
	assert.Equal(t, "unmet", unmet["status"])
	assert.Equal(t, "2/3 项目标未达成", unmet["summary"], "缺 passed 字段按未通过计")
	assert.Equal(t, false, unmet["met"])
	assert.Equal(t, items, unmet["criteria"])
}

// TestShrink 去掉明细与时序，保留其他字段
func TestShrink(t *testing.T) {
	in := map[string]any{"request_details": 1, "timeseries": 2, "metrics": 3}
	out := shrink(in)
	assert.Equal(t, map[string]any{"metrics": 3}, out)
}

// TestDecodeObject 数字保留为 json.Number；非对象报错
func TestDecodeObject(t *testing.T) {
	out, err := decodeObject([]byte(`{"big":12345678901234567890,"f":1.5}`))
	require.NoError(t, err)
	assert.Equal(t, json.Number("12345678901234567890"), out["big"])
	assert.Equal(t, json.Number("1.5"), out["f"])

	_, err = decodeObject([]byte(`[1]`))
	assert.Error(t, err)
	_, err = decodeObject([]byte(`{`))
	assert.Error(t, err)
}

// TestToFloat 各种数值类型与无法识别的类型
func TestToFloat(t *testing.T) {
	cases := []struct {
		in   any
		want float64
	}{
		{1.5, 1.5},
		{float32(2.5), 2.5},
		{3, 3},
		{int64(4), 4},
		{json.Number("5.25"), 5.25},
		{"6.5", 6.5},
		{"abc", 0},
		{true, 0},
		{nil, 0},
		{uint64(7), 0}, // 未覆盖的类型按 0
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, toFloat(tc.in), "%T(%v)", tc.in, tc.in)
	}
	assert.Equal(t, 2.0, asFloat(map[string]any{"k": 2}, "k"))
	assert.Zero(t, asFloat(map[string]any{}, "k"))
}

// TestToUint 各种数值类型与无法识别的类型
func TestToUint(t *testing.T) {
	cases := []struct {
		in   any
		want uint64
	}{
		{9.9, 9},
		{3, 3},
		{uint64(4), 4},
		{int64(5), 5},
		{json.Number("6"), 6},
		{json.Number("6.5"), 0}, // 小数无法转整数
		{"7", 7},
		{"-1", 0},
		{false, 0},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, toUint(tc.in), "%T(%v)", tc.in, tc.in)
	}
	assert.Equal(t, uint64(8), asUint(map[string]any{"k": json.Number("8")}, "k"))
	assert.Equal(t, 12, asInt(map[string]any{"k": 12.7}, "k"))
}

// TestAsStringAndBool 类型不符返回零值
func TestAsStringAndBool(t *testing.T) {
	m := map[string]any{"s": "x", "n": 1, "b": true, "bs": "true"}
	assert.Equal(t, "x", asString(m, "s"))
	assert.Empty(t, asString(m, "n"))
	assert.Empty(t, asString(m, "missing"))
	assert.True(t, asBool(m, "b"))
	assert.False(t, asBool(m, "bs"))
	assert.False(t, asBool(m, "missing"))
}

// TestAsStringSlice 只保留字符串元素
func TestAsStringSlice(t *testing.T) {
	assert.Equal(t, []string{"a", "b"}, asStringSlice([]any{"a", 1, "b", nil}))
	assert.Equal(t, []string{}, asStringSlice([]any{}))
	assert.Nil(t, asStringSlice([]string{"a"}), "非 []any 返回 nil")
	assert.Nil(t, asStringSlice(nil))
}

// TestDetailTime 优先 started_at，解析失败回退 completed_at
func TestDetailTime(t *testing.T) {
	start := "2026-12-01T10:00:00.5Z"
	end := "2026-12-01T11:00:00Z"
	parsedStart, _ := time.Parse(time.RFC3339Nano, start)
	parsedEnd, _ := time.Parse(time.RFC3339Nano, end)

	assert.Equal(t, parsedStart, detailTime(map[string]any{"started_at": start, "completed_at": end}))
	assert.Equal(t, parsedEnd, detailTime(map[string]any{"started_at": "bad", "completed_at": end}))
	assert.True(t, detailTime(map[string]any{"started_at": "bad"}).IsZero())
	assert.True(t, detailTime(map[string]any{}).IsZero())
}

// TestFileTimeAndExists 报告文件存在时返回修改时间
func TestFileTimeAndExists(t *testing.T) {
	dir := t.TempDir()
	assert.Empty(t, fileTime(dir))
	assert.True(t, exists(dir))
	path := filepath.Join(dir, reportFileName)
	assert.False(t, exists(path))

	require.NoError(t, os.WriteFile(path, []byte("{}"), 0o644))
	mod := time.Date(2026, 12, 1, 8, 30, 0, 0, time.Local)
	require.NoError(t, os.Chtimes(path, mod, mod))
	assert.Equal(t, mod.Format(time.RFC3339), fileTime(dir))
	assert.True(t, exists(path))
}

// TestRound2 保留两位小数，四舍五入
func TestRound2(t *testing.T) {
	cases := map[float64]float64{
		1.234:  1.23,
		1.235:  1.24,
		0:      0,
		99.999: 100,
		-1.236: -1.24,
		-1.234: -1.23,
		-0.005: -0.01,
	}
	for in, want := range cases {
		assert.InDelta(t, want, round2(in), 1e-9, "in=%v", in)
	}
}

// TestFirstNonEmpty 跳过空白串
func TestFirstNonEmpty(t *testing.T) {
	assert.Equal(t, "b", firstNonEmpty("", "  ", "b", "c"))
	assert.Empty(t, firstNonEmpty("", " "))
	assert.Empty(t, firstNonEmpty())
}

// TestFirstNonZeroInt 负数也算非零
func TestFirstNonZeroInt(t *testing.T) {
	assert.Equal(t, -2, firstNonZeroInt(0, -2, 3))
	assert.Equal(t, 0, firstNonZeroInt(0, 0))
	assert.Equal(t, 0, firstNonZeroInt())
}
