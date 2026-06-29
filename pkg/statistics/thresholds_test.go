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

// TestEvaluateThresholdsAPI 按接口标签卡门禁：耗时、失败率、请求数与 QPS 都从对应接口统计取值
func TestEvaluateThresholdsAPI(t *testing.T) {
	report := &Report{
		TotalRequests:   1000,
		SuccessRequests: 990,
		FailedRequests:  10,
		QPS:             200,
		APIStats: []APIStat{
			{Name: "login", Method: "POST", Requests: 200, Success: 198, Failed: 2, Skipped: 20,
				AvgMs: 40, MinMs: 5, MaxMs: 300, P50Ms: 30, P90Ms: 90, P95Ms: 120, P99Ms: 260, QPS: 40},
			{Name: "order", Requests: 300, Success: 285, Failed: 15, P95Ms: 800, QPS: 60},
		},
	}
	specs := map[string][]string{
		"http_req_duration{api=login}": {"p(95)<150", "max<250"},
		"http_req_failed{api=order}":   {"rate<0.01"},
		"http_req_success{name=login}": {"rate>0.98"},
		"http_reqs{api=login}":         {"count>=200"},
		"qps{api=order}":               {"rate>50"},
	}

	results := EvaluateThresholds(specs, report)
	byKey := make(map[string]ThresholdResult, len(results))
	for _, item := range results {
		byKey[item.Metric+" "+item.Condition] = item
	}

	loginP95 := byKey["http_req_duration{api=login} p(95)<150"]
	assert.True(t, loginP95.Passed)
	assert.InDelta(t, 120.0, loginP95.Actual, 0.001)
	assert.Empty(t, loginP95.Message)

	maxResult := byKey["http_req_duration{api=login} max<250"]
	assert.False(t, maxResult.Passed)
	assert.InDelta(t, 300.0, maxResult.Actual, 0.001)

	failedResult := byKey["http_req_failed{api=order} rate<0.01"]
	assert.False(t, failedResult.Passed)
	assert.InDelta(t, 0.05, failedResult.Actual, 0.0001)

	// 分母不含跳过：198/(198+2)=0.99
	assert.True(t, byKey["http_req_success{name=login} rate>0.98"].Passed)
	assert.True(t, byKey["http_reqs{api=login} count>=200"].Passed)
	assert.True(t, byKey["qps{api=order} rate>50"].Passed)
}

// TestEvaluateThresholdsSelectorErrors 接口不存在、标签写错或指标不支持按接口拆分时必须判失败并给出原因
func TestEvaluateThresholdsSelectorErrors(t *testing.T) {
	report := &Report{TotalRequests: 10, APIStats: []APIStat{{Name: "login"}}}
	cases := []struct {
		metric string
		expr   string
		want   string
	}{
		{"http_req_duration{api=pay}", "p(95)<300", "接口 pay 不存在或未产生请求"},
		{"http_req_duration{api=login", "p(95)<300", "标签选择器格式错误"},
		{"http_req_duration{api=login,method=GET}", "p(95)<300", "暂不支持多个标签"},
		{"http_req_duration{region=cn}", "p(95)<300", "不支持标签 region"},
		{"apdex{api=login}", "score>0.9", "不支持按接口拆分"},
		{"http_req_failed{api=login}", "count<1", "只支持 rate"},
	}
	for _, tc := range cases {
		results := EvaluateThresholds(map[string][]string{tc.metric: {tc.expr}}, report)
		require.Len(t, results, 1, tc.metric)
		assert.False(t, results[0].Passed, tc.metric)
		assert.Contains(t, results[0].Message, tc.want, tc.metric)
	}
}

// TestCheckAbortAPISelector 接口还没产生数据时不熔断，真正不达标时熔断原因里带上选择器
func TestCheckAbortAPISelector(t *testing.T) {
	report := &Report{
		TotalRequests: 5000,
		P95Latency:    100 * time.Millisecond,
		APIStats:      []APIStat{{Name: "login", Requests: 1000, Success: 900, Failed: 100, P95Ms: 800}},
	}

	assert.Nil(t, CheckAbort(map[string][]string{
		"http_req_failed{api=pay}": {"rate<0.01"},
	}, report, 2*time.Minute, AbortPolicy{}))

	info := CheckAbort(map[string][]string{
		"http_req_failed{api=login}": {"rate<0.01"},
	}, report, 2*time.Minute, AbortPolicy{})
	require.NotNil(t, info)
	assert.Contains(t, info.Reason, "http_req_failed{api=login}")
}

// TestValidateThresholdConditionAPI 配置校验阶段按接口指标也要通过，写错标签则报错
func TestValidateThresholdConditionAPI(t *testing.T) {
	require.NoError(t, ValidateThresholdCondition("http_req_duration{api=login}", "p(95)<300"))
	require.Error(t, ValidateThresholdCondition("http_req_duration{api=login", "p(95)<300"))
	require.Error(t, ValidateThresholdCondition("http_req_duration{region=cn}", "p(95)<300"))
	require.Error(t, ValidateThresholdCondition("apdex{api=login}", "score>0.9"))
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
