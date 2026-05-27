/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\assistant\goal_test.go
 * @Description: 会话目标闸门解析单测
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGoalFromToolContent 解析 stress_run / stress_goal_check 的 goal 结构
func TestGoalFromToolContent(t *testing.T) {
	content := `{"run_id":"r1","goal":{"status":"unmet","summary":"1/2 项目标未达成","criteria":[` +
		`{"metric":"http_req_duration","condition":"p(95)<300","actual":420.5,"passed":false},` +
		`{"metric":"http_req_failed","condition":"rate<0.01","actual":0.001,"passed":true}]}}`
	goal := goalFromToolContent(content)
	require.NotNil(t, goal)
	assert.Equal(t, "unmet", goal.Status)
	assert.Equal(t, "r1", goal.RunID)
	assert.Equal(t, "1/2 项目标未达成", goal.Summary)
	require.Len(t, goal.Criteria, 2)
	assert.Equal(t, "http_req_duration", goal.Criteria[0].Metric)
	assert.InDelta(t, 420.5, goal.Criteria[0].Actual, 0.001)
	assert.False(t, goal.Criteria[0].Passed)
	assert.True(t, goal.Criteria[1].Passed)
}

// TestGoalFromToolContentInvalid 非 JSON、缺少 goal 或缺少 status 都返回 nil
func TestGoalFromToolContentInvalid(t *testing.T) {
	assert.Nil(t, goalFromToolContent(""))
	assert.Nil(t, goalFromToolContent("not-json"))
	assert.Nil(t, goalFromToolContent(`{"ok":true}`))
	assert.Nil(t, goalFromToolContent(`{"goal":{"summary":"no status"}}`))
}
