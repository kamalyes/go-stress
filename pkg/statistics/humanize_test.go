/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\pkg\statistics\humanize_test.go
 * @Description: 报告结论人话化测试：结论判断、数字支撑、归因与去套话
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

func TestHumanizeReportUnmetWithErrors(t *testing.T) {
	report := &Report{
		TotalRequests:   100,
		SuccessRequests: 90,
		FailedRequests:  10,
		SuccessRate:     90,
		QPS:             42.5,
		P95Latency:      300 * time.Millisecond,
		P99Latency:      1800 * time.Millisecond,
		Errors:          map[string]uint64{"429 Too Many Requests": 10},
		Goal: &GoalResult{
			Status: GoalStatusUnmet,
			Criteria: []ThresholdResult{
				{Metric: "p(95)", Condition: "p(95)<200", Actual: 300, Passed: false},
				{Metric: "http_req_failed", Condition: "rate<0.001", Actual: 0.1, Passed: false},
			},
		},
	}
	narrative := HumanizeReport(report)
	require.NotNil(t, narrative)
	assert.Equal(t, "未达标", narrative.Verdict)
	assert.Contains(t, narrative.Headline, "100")
	assert.Contains(t, narrative.Headline, "90.00%")
	assert.Contains(t, narrative.Headline, "42.5")
	assert.Contains(t, narrative.Headline, "300.0ms")

	joined := narrative.Headline
	for _, item := range narrative.Findings {
		joined += item
	}
	assert.Contains(t, joined, "存在明显长尾")
	assert.Contains(t, joined, "未达标项")

	attr := ""
	for _, item := range narrative.Attribution {
		attr += item
	}
	assert.Contains(t, attr, "429")
	assert.Contains(t, attr, "限流")
	assert.NotEmpty(t, narrative.Actions)
	assert.False(t, ContainsFlavorPhrase(joined+attr), "结论不得含套话")
}

func TestHumanizeReportMet(t *testing.T) {
	report := &Report{
		TotalRequests:   500,
		SuccessRequests: 500,
		SuccessRate:     100,
		QPS:             120,
		P95Latency:      80 * time.Millisecond,
		P99Latency:      120 * time.Millisecond,
		Goal:            &GoalResult{Status: GoalStatusMet},
	}
	narrative := HumanizeReport(report)
	assert.Equal(t, "达标", narrative.Verdict)
	assert.Contains(t, narrative.Headline, "100.00%")
	findings := ""
	for _, item := range narrative.Findings {
		findings += item
	}
	assert.Contains(t, findings, "没有失败请求")
	assert.Contains(t, findings, "延迟分布较平稳")
	assert.NotEmpty(t, narrative.Actions)
}

func TestHumanizeReportNilAndFlavorCheck(t *testing.T) {
	narrative := HumanizeReport(nil)
	require.NotNil(t, narrative)
	assert.Equal(t, "未设置目标", narrative.Verdict)

	assert.True(t, ContainsFlavorPhrase("综上所述，本次压测效果良好"))
	assert.False(t, ContainsFlavorPhrase("p95 为 80ms，达标"))
}

func TestMarkdownReportContainsNarrativeSection(t *testing.T) {
	report := &Report{
		TotalRequests:  10,
		FailedRequests: 2,
		SuccessRate:    80,
		QPS:            5,
		P95Latency:     100 * time.Millisecond,
		P99Latency:     500 * time.Millisecond,
		Errors:         map[string]uint64{"connection refused": 2},
	}
	md := BuildMarkdownReport(report, DeliverableOptions{Language: ReportLangZhCN})
	assert.Contains(t, md, "## 结论速览")
	assert.Contains(t, md, "未达标")
	assert.Contains(t, md, "连接被拒或被重置")
}
