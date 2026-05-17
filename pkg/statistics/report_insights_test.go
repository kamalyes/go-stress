/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\statistics\report_insights_test.go
 * @Description: 报告诊断信息（错误聚合、失败样本、基线对比）测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuildErrorGroupsMergesVolatileParts 只有数字/ID 不同的错误应归为一类
func TestBuildErrorGroupsMergesVolatileParts(t *testing.T) {
	groups := BuildErrorGroups(map[string]uint64{
		"connect to 10.0.0.1:80: timeout after 3s":              5,
		"connect to 10.0.0.2:81: timeout after 7s":              2,
		"request 6f1c2a90-1234-5678-9abc-def012345678 rejected": 1,
	})

	require.Len(t, groups, 2, "两类错误：连接超时与请求被拒")
	assert.EqualValues(t, 7, groups[0].Count)
	assert.Contains(t, groups[0].Pattern, "timeout after <n>s")
	assert.Equal(t, "connect to 10.0.0.1:80: timeout after 3s", groups[0].Example,
		"示例取组内出现次数最多的原始消息，保证同一份数据每次生成一致")
	assert.Contains(t, groups[1].Pattern, "<id>")
}

// TestNormalizeErrorIdempotent 归一化结果再归一化不应继续变化
func TestNormalizeErrorIdempotent(t *testing.T) {
	once := NormalizeError("order 12345 failed: 500 after  12ms")
	assert.Equal(t, "order <n> failed: <n> after <n>ms", once)
	assert.Equal(t, once, NormalizeError(once))
}

// TestFailureSamplesKeepLatestAndTrimBody 环形缓冲只留最近 N 条，且裁剪报文
func TestFailureSamplesKeepLatestAndTrimBody(t *testing.T) {
	samples := newFailureSamples(3)
	for i := 0; i < 5; i++ {
		samples.record(&RequestResult{
			APIName:      "read",
			StatusCode:   500 + i,
			Body:         strings.Repeat("x", failureSampleBodyLimit+10),
			ResponseBody: strings.Repeat("y", failureSampleBodyLimit+10),
			Error:        errors.New("boom"),
		})
	}

	got := samples.snapshot()
	require.Len(t, got, 3)
	assert.Equal(t, 502, got[0].StatusCode, "最早的 500/501 已被覆盖")
	assert.Equal(t, 504, got[2].StatusCode, "最新的排在最后")
	assert.Len(t, got[2].Body, failureSampleBodyLimit+3, "报文截断后带省略号")
	assert.Len(t, got[2].ResponseBody, failureSampleBodyLimit+3)
	assert.Nil(t, got[2].Error, "样本不持有原始 error")
	assert.Equal(t, "boom", got[2].ErrorMsg, "错误消息仍然保留")
}

// TestBaselineRoundTripAndRegression 基线的写入与读取口径一致，并判定变差
func TestBaselineRoundTripAndRegression(t *testing.T) {
	base := &Report{
		TotalRequests:   100,
		SuccessRequests: 100,
		SuccessRate:     100,
		QPS:             50,
		AvgLatency:      10 * time.Millisecond,
		P50Latency:      8 * time.Millisecond,
		P90Latency:      15 * time.Millisecond,
		P95Latency:      18 * time.Millisecond,
		P99Latency:      20 * time.Millisecond,
	}
	data, err := json.Marshal(base)
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "report.json")
	require.NoError(t, os.WriteFile(path, data, 0644))

	loaded, err := LoadBaseline(path)
	require.NoError(t, err)
	assert.Equal(t, 10.0, loaded.AvgLatencyMs, "耗时按毫秒读写，不会退化成纳秒")
	assert.Equal(t, 50.0, loaded.QPS)

	current := &Report{
		TotalRequests:   100,
		SuccessRequests: 100,
		SuccessRate:     100,
		QPS:             40,
		AvgLatency:      12 * time.Millisecond,
		P50Latency:      9 * time.Millisecond,
		P90Latency:      16 * time.Millisecond,
		P95Latency:      19 * time.Millisecond,
		P99Latency:      21 * time.Millisecond,
	}
	comparison, err := CompareWithBaseline(current, path)
	require.NoError(t, err)

	qps := findBaselineMetric(t, comparison, "QPS")
	assert.True(t, qps.Regressed, "QPS 变低是变差")
	assert.InDelta(t, -20, qps.DeltaPercent, 0.01)

	avg := findBaselineMetric(t, comparison, "平均耗时")
	assert.True(t, avg.Regressed, "耗时变高是变差")
	assert.InDelta(t, 20, avg.DeltaPercent, 0.01)

	success := findBaselineMetric(t, comparison, "成功率")
	assert.False(t, success.Regressed, "成功率持平不应报变差")
}

// TestLoadBaselineRejectsEmptyReport 空报告要显式报错，而不是给出一份全零对比
func TestLoadBaselineRejectsEmptyReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"total_requests":0,"qps":0}`), 0644))

	_, err := LoadBaseline(path)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "缺少可比较指标")
}

// findBaselineMetric 按名字取对比项
func findBaselineMetric(t *testing.T, comparison *BaselineComparison, name string) BaselineMetric {
	t.Helper()
	for _, m := range comparison.Metrics {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("对比结果里没有指标 %q", name)
	return BaselineMetric{}
}
