/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\pkg\statistics\compare_test.go
 * @Description: 多轮对比测试：置信区间、显著性、趋势判断与 Markdown 渲染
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

func TestCompareRunsImprovingAndRegressing(t *testing.T) {
	base := &Report{TotalRequests: 1000, FailedRequests: 100, SuccessRate: 90, QPS: 100, P95Latency: 200 * time.Millisecond, P99Latency: 400 * time.Millisecond}
	better := &Report{TotalRequests: 1000, FailedRequests: 10, SuccessRate: 99, QPS: 110, P95Latency: 150 * time.Millisecond, P99Latency: 300 * time.Millisecond}
	labels := []RunLabel{
		{RunID: "run-1", Label: "v1", Version: "1.0", Environment: "prod"},
		{RunID: "run-2", Label: "v2", Version: "1.1", Environment: "prod"},
	}
	result := CompareRuns([]*Report{base, better}, labels)
	require.Len(t, result.Runs, 2)
	assert.Equal(t, "improving", result.Trend)
	require.Len(t, result.Pairs, 1)
	pair := result.Pairs[0]
	assert.True(t, pair.Significant)
	assert.InDelta(t, 9, pair.SuccessRateDiff, 0.001)
	assert.NotEmpty(t, pair.Hints)
	assert.Equal(t, "better", pair.Metrics[0].Direction)
	// 置信区间应包含样本成功率附近
	assert.LessOrEqual(t, result.Runs[0].SuccessRateLower, 90.0)
	assert.GreaterOrEqual(t, result.Runs[0].SuccessRateUpper, 90.0)
	md := result.RenderMarkdown()
	assert.Contains(t, md, "## 多轮对比")
	assert.Contains(t, md, "run-1")
	assert.Contains(t, md, "95% 置信区间")
}

func TestCompareRunsRegressingAndInsufficient(t *testing.T) {
	base := &Report{TotalRequests: 500, SuccessRate: 99.5, QPS: 80, P95Latency: 100 * time.Millisecond}
	worse := &Report{TotalRequests: 500, SuccessRate: 95, QPS: 70, P95Latency: 160 * time.Millisecond}
	result := CompareRuns([]*Report{base, worse}, nil)
	assert.Equal(t, "regressing", result.Trend)
	pair := result.Pairs[0]
	assert.True(t, pair.Significant)
	foundLongTail := false
	for _, hint := range pair.Hints {
		if hint != "" {
			foundLongTail = true
		}
	}
	assert.True(t, foundLongTail)

	single := CompareRuns([]*Report{base}, nil)
	assert.Equal(t, "insufficient", single.Trend)
	assert.Empty(t, single.Pairs)

	empty := CompareRuns(nil, nil)
	assert.Equal(t, "insufficient", empty.Trend)
	assert.Empty(t, (*MultiComparison)(nil).RenderMarkdown())
}

func TestCompareRunsStableAndZeroRequests(t *testing.T) {
	run1 := &Report{TotalRequests: 100, SuccessRate: 99, P95Latency: 100 * time.Millisecond}
	run2 := &Report{TotalRequests: 100, SuccessRate: 99.1, P95Latency: 102 * time.Millisecond}
	result := CompareRuns([]*Report{run1, run2}, nil)
	assert.Equal(t, "stable", result.Trend)
	assert.False(t, result.Pairs[0].Significant)

	zero := CompareRuns([]*Report{{TotalRequests: 0}, {TotalRequests: 0}}, nil)
	assert.Equal(t, 0.0, zero.Runs[0].SuccessRateLower)
	assert.Equal(t, 0.0, zero.Runs[0].SuccessRateUpper)
	assert.False(t, zero.Pairs[0].Significant)
}

func TestCompareRunsMultipleRounds(t *testing.T) {
	first := &Report{TotalRequests: 1000, SuccessRate: 90, QPS: 100, P95Latency: 200 * time.Millisecond}
	second := &Report{TotalRequests: 1000, SuccessRate: 95, QPS: 105, P95Latency: 180 * time.Millisecond}
	third := &Report{TotalRequests: 1000, SuccessRate: 99, QPS: 110, P95Latency: 150 * time.Millisecond}
	labels := []RunLabel{
		{RunID: "run-1", Version: "v1", Environment: "staging"},
		{RunID: "run-2", Version: "v2", Environment: "staging"},
		{RunID: "run-3", Version: "v3", Environment: "prod"},
	}

	result := CompareRuns([]*Report{first, second, third}, labels)
	require.Len(t, result.Runs, 3)
	require.Len(t, result.Pairs, 2)
	// 多轮对比固定以第一轮为基线，其余每轮各成一对
	assert.Equal(t, "run-1", result.Pairs[0].BaseRunID)
	assert.Equal(t, "run-2", result.Pairs[0].CandidateRunID)
	assert.Equal(t, "run-1", result.Pairs[1].BaseRunID)
	assert.Equal(t, "run-3", result.Pairs[1].CandidateRunID)
	assert.Equal(t, "improving", result.Trend)
	assert.Contains(t, result.Summary, "共 3 轮")
	assert.Equal(t, "prod", result.Runs[2].Environment)

	md := result.RenderMarkdown()
	assert.Contains(t, md, "run-1 → run-3")
	assert.Contains(t, md, "v3")
	assert.Contains(t, md, "prod")
}

