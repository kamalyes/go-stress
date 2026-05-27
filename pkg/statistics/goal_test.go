/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\goal_test.go
 * @Description: 目标闸门判定与表达式校验单测
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuildGoalResult 三态收敛：无标准 skipped、全过 met、有失败 unmet
func TestBuildGoalResult(t *testing.T) {
	skipped := BuildGoalResult(nil)
	require.NotNil(t, skipped)
	assert.Equal(t, GoalStatusSkipped, skipped.Status)
	assert.True(t, skipped.Passed())

	met := BuildGoalResult([]ThresholdResult{
		{Metric: metricReqDuration, Condition: "p(95)<300", Actual: 120, Passed: true},
	})
	assert.Equal(t, GoalStatusMet, met.Status)
	assert.True(t, met.Passed())
	assert.Contains(t, met.Summary, "1")

	unmet := BuildGoalResult([]ThresholdResult{
		{Metric: metricReqDuration, Condition: "p(95)<300", Actual: 420, Passed: false},
		{Metric: metricReqFailed, Condition: "rate<0.01", Actual: 0.001, Passed: true},
	})
	assert.Equal(t, GoalStatusUnmet, unmet.Status)
	assert.False(t, unmet.Passed())
	assert.Contains(t, unmet.Summary, "1/2")
}

// TestGoalResultNilPassed nil 目标视为通过，避免旧报告被门禁拦住
func TestGoalResultNilPassed(t *testing.T) {
	var goal *GoalResult
	assert.True(t, goal.Passed())
}

// TestValidateThresholdCondition 覆盖合法表达式与各类非法输入
func TestValidateThresholdCondition(t *testing.T) {
	cases := []struct {
		name    string
		metric  string
		expr    string
		wantErr bool
	}{
		{"耗时表达式", metricReqDuration, "p(95)<300", false},
		{"失败率表达式", metricReqFailed, "rate<0.01", false},
		{"QPS 表达式", metricQPS, "value>=1000", false},
		{"请求数表达式", metricReqs, "count>100", false},
		{"表达式格式非法", metricReqDuration, "p95 小于 300", true},
		{"未知指标", "unknown_metric", "rate<1", true},
		{"未知子指标", metricReqDuration, "p(75)<300", true},
		{"阈值为空", metricReqDuration, "p(95)<", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateThresholdCondition(tc.metric, tc.expr)
			if tc.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}
