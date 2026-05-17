/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\statistics\thresholds_test.go
 * @Description: 达标线评估与 JUnit 输出测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEvaluateThresholds 覆盖耗时、失败率、QPS 三类表达式
func TestEvaluateThresholds(t *testing.T) {
	report := &Report{
		TotalRequests:   1000,
		SuccessRequests: 995,
		FailedRequests:  5,
		P95Latency:      120 * time.Millisecond,
		P99Latency:      500 * time.Millisecond,
		QPS:             250,
	}

	specs := map[string][]string{
		"http_req_duration": {"p(95)<300", "p(99)<400"},
		"http_req_failed":   {"rate<0.01"},
		"qps":               {"rate>200"},
	}

	results := EvaluateThresholds(specs, report)
	require.Len(t, results, 4)

	failed := FailedThresholds(results)
	require.Len(t, failed, 1, "只有 p(99)<400 应判定未通过")
	assert.Equal(t, "p(99)<400", failed[0].Condition)
	assert.InDelta(t, 500.0, failed[0].Actual, 0.001)
	assert.False(t, ThresholdsPassed(results))
}

// TestEvaluateThresholdsInvalidExpr 非法表达式必须判为未通过，不能静默忽略
func TestEvaluateThresholdsInvalidExpr(t *testing.T) {
	results := EvaluateThresholds(map[string][]string{
		"http_req_duration": {"p95 less than 300"},
	}, &Report{TotalRequests: 1})

	require.Len(t, results, 1)
	assert.False(t, results[0].Passed)
}

// TestEvaluateThresholdsEmptyReport 空报告按 0 失败率计算，避免空跑被判失败
func TestEvaluateThresholdsEmptyReport(t *testing.T) {
	results := EvaluateThresholds(map[string][]string{
		"http_req_failed": {"rate<0.001"},
	}, &Report{})

	require.Len(t, results, 1)
	assert.True(t, results[0].Passed)
}

// TestWriteJUnit 校验 XML 结构与转义
func TestWriteJUnit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "junit.xml")

	results := []ThresholdResult{
		{Metric: "http_req_duration", Condition: "p(95)<300", Actual: 120, Passed: true},
		{Metric: "http_req_duration", Condition: "p(99)<400", Actual: 500, Passed: false},
	}
	require.NoError(t, WriteJUnit(path, results))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	body := string(data)

	assert.Contains(t, body, `tests="2"`)
	assert.Contains(t, body, `failures="1"`)
	// 表达式里的 < 必须被转义，否则 CI 解析 XML 会失败
	assert.Contains(t, body, "p(99)&lt;400")
	assert.NotContains(t, body, `name="http_req_duration p(99)<400"`)
}
