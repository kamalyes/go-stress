/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\resilience\resilience_test.go
 * @Description: 长稳韧性测试：暂停窗口（含跨天）、错误率暂停、断点续压决策与存储
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package resilience

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseWindowAndPause(t *testing.T) {
	require.NoError(t, ValidatePolicy(&model.ResiliencePolicy{}))
	require.NoError(t, ValidatePolicy(&model.ResiliencePolicy{PauseWindows: []string{"22:00-06:00", "12:00-13:30"}}))
	require.ErrorContains(t, ValidatePolicy(&model.ResiliencePolicy{PauseWindows: []string{"bad"}}), "暂停窗口格式")
	require.ErrorContains(t, ValidatePolicy(&model.ResiliencePolicy{PauseWindows: []string{"25:00-26:00"}}), "小时非法")
	require.ErrorContains(t, ValidatePolicy(&model.ResiliencePolicy{PauseWindows: []string{"12:00-12:00"}}), "不能相同")
	require.ErrorContains(t, ValidatePolicy(&model.ResiliencePolicy{MaxAttempts: 99}), "0-20")
	require.ErrorContains(t, ValidatePolicy(&model.ResiliencePolicy{MaxErrorRate: 2}), "0-1")

	policy := &model.ResiliencePolicy{PauseWindows: []string{"22:00-06:00"}}
	night := time.Date(2026, 12, 19, 23, 30, 0, 0, time.Local)
	state := EvaluatePause(policy, night, 0)
	assert.True(t, state.Paused)
	assert.Contains(t, state.Reason, "22:00-06:00")
	assert.Equal(t, 6, state.Until.Hour())

	earlyMorning := time.Date(2026, 12, 20, 3, 0, 0, 0, time.Local)
	state = EvaluatePause(policy, earlyMorning, 0)
	assert.True(t, state.Paused)
	assert.Equal(t, 20, state.Until.Day())

	noon := time.Date(2026, 12, 19, 12, 0, 0, 0, time.Local)
	assert.False(t, EvaluatePause(policy, noon, 0).Paused)

	// 错误率超阈值
	policy = &model.ResiliencePolicy{MaxErrorRate: 0.05}
	state = EvaluatePause(policy, noon, 0.2)
	assert.True(t, state.Paused)
	assert.Contains(t, state.Reason, "错误率")
	assert.False(t, EvaluatePause(policy, noon, 0.01).Paused)
	assert.False(t, EvaluatePause((*model.ResiliencePolicy)(nil), noon, 1).Paused)
}

func TestDecideResume(t *testing.T) {
	policy := &model.ResiliencePolicy{ResumeOnRestart: true, MaxAttempts: 2}
	cp := &model.ResilienceCheckpoint{TaskID: "t1", TotalRequests: 100, CompletedRequests: 40, Phase: PhaseRunning, Attempts: 1}
	ok, reason := DecideResume(policy, cp)
	assert.True(t, ok)
	assert.Contains(t, reason, "断点")

	ok, reason = DecideResume(policy, nil)
	assert.False(t, ok)
	assert.Contains(t, reason, "没有断点")

	done := *cp
	done.Phase = PhaseDone
	ok, _ = DecideResume(policy, &done)
	assert.False(t, ok)

	done = *cp
	done.CompletedRequests = 100
	ok, reason = DecideResume(policy, &done)
	assert.False(t, ok)
	assert.Contains(t, reason, "已完成")

	done = *cp
	done.Attempts = 2
	ok, reason = DecideResume(policy, &done)
	assert.False(t, ok)
	assert.Contains(t, reason, "上限")

	ok, reason = DecideResume(&model.ResiliencePolicy{ResumeOnRestart: false}, cp)
	assert.False(t, ok)
	assert.Contains(t, reason, "未开启")
}
