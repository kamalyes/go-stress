/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\plan\schedule_test.go
 * @Description: 计划调度增强测试：一次性/每小时/每天/每周触发与失败重试策略
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newScheduleStore(t *testing.T) *PlanStore {
	t.Helper()
	return NewPlanStore(t.TempDir(), nil, logger.NewEmptyLogger())
}

func basePlan(trigger PlanTrigger) *Plan {
	return &Plan{
		Name:    "调度测试",
		Enabled: true,
		Stages:  []PlanStage{{Name: "阶段一", Cases: []string{"case-1"}}},
		Trigger: trigger,
	}
}

func TestNormalizeNewTriggerModes(t *testing.T) {
	store := newScheduleStore(t)

	// 一次性触发必须带 run_at
	_, err := store.Create(basePlan(PlanTrigger{Mode: "once"}))
	require.ErrorContains(t, err, "run_at")

	runAt := time.Now().Add(time.Hour)
	created, err := store.Create(basePlan(PlanTrigger{Mode: "once", RunAt: &runAt}))
	require.NoError(t, err)
	assert.Equal(t, "once", created.Trigger.Mode)
	assert.False(t, created.NextRunAt.IsZero())

	for _, mode := range []string{"hourly", "daily", "weekly"} {
		plan, err := store.Create(basePlan(PlanTrigger{Mode: mode}))
		require.NoError(t, err, mode)
		assert.Equal(t, mode, plan.Trigger.Mode)
		assert.False(t, plan.NextRunAt.IsZero(), mode)
	}

	_, err = store.Create(basePlan(PlanTrigger{Mode: "yearly"}))
	require.ErrorContains(t, err, "不支持的触发方式")
}

func TestNormalizeRetryPolicy(t *testing.T) {
	store := newScheduleStore(t)
	_, err := store.Create(basePlan(PlanTrigger{Mode: "manual", Retry: PlanRetry{MaxRetries: 9}}))
	require.ErrorContains(t, err, "失败重试次数")

	_, err = store.Create(basePlan(PlanTrigger{Mode: "manual", Retry: PlanRetry{RetryIntervalSeconds: 9999}}))
	require.ErrorContains(t, err, "重试间隔")

	created, err := store.Create(basePlan(PlanTrigger{Mode: "manual", Retry: PlanRetry{MaxRetries: 2, RetryIntervalSeconds: 10, Backoff: true}}))
	require.NoError(t, err)
	assert.Equal(t, 2, created.Trigger.Retry.MaxRetries)
	assert.True(t, created.Trigger.Retry.Backoff)
}

func TestNextRunAtModes(t *testing.T) {
	base := time.Date(2026, 12, 19, 10, 30, 15, 0, time.Local)

	// 每小时：下一个整点
	hourly := &Plan{CreatedAt: base, Trigger: PlanTrigger{Mode: "hourly"}}
	assert.Equal(t, time.Date(2026, 12, 19, 11, 0, 0, 0, time.Local), nextRunAt(hourly))

	// 每天：默认次日 00:00；指定 09:15 时落在次日 09:15
	daily := &Plan{CreatedAt: base, Trigger: PlanTrigger{Mode: "daily"}}
	assert.Equal(t, time.Date(2026, 12, 20, 0, 0, 0, 0, time.Local), nextRunAt(daily))
	slot := time.Date(2026, 1, 1, 9, 15, 0, 0, time.Local)
	dailySlot := &Plan{CreatedAt: base, Trigger: PlanTrigger{Mode: "daily", RunAt: &slot}}
	assert.Equal(t, time.Date(2026, 12, 20, 9, 15, 0, 0, time.Local), nextRunAt(dailySlot))

	// 每周：2026-12-19 是周六，下一次应落到周一 00:00
	weekly := &Plan{CreatedAt: base, Trigger: PlanTrigger{Mode: "weekly"}}
	next := nextRunAt(weekly)
	assert.Equal(t, time.Monday, next.Weekday())
	assert.True(t, next.After(base))

	// 一次性：触发前返回计划时刻，触发后返回零值
	runAt := base.Add(2 * time.Hour)
	once := &Plan{CreatedAt: base, Trigger: PlanTrigger{Mode: "once", RunAt: &runAt}}
	assert.Equal(t, runAt, nextRunAt(once))
	once.LastRunAt = runAt
	assert.True(t, nextRunAt(once).IsZero())
}

func TestPlanRetryDelayBackoff(t *testing.T) {
	assert.Equal(t, 30*time.Second, planRetryDelay(PlanRetry{}, 0))
	assert.Equal(t, 10*time.Second, planRetryDelay(PlanRetry{RetryIntervalSeconds: 10}, 2))
	// 指数退避：10s → 20s → 40s → 封顶 300s
	assert.Equal(t, 10*time.Second, planRetryDelay(PlanRetry{RetryIntervalSeconds: 10, Backoff: true}, 0))
	assert.Equal(t, 20*time.Second, planRetryDelay(PlanRetry{RetryIntervalSeconds: 10, Backoff: true}, 1))
	assert.Equal(t, 40*time.Second, planRetryDelay(PlanRetry{RetryIntervalSeconds: 10, Backoff: true}, 2))
	assert.Equal(t, time.Duration(planMaxRetryBackoffSecs)*time.Second,
		planRetryDelay(PlanRetry{RetryIntervalSeconds: 200, Backoff: true}, 5))
}

func TestUpdateClearsPauseWhenReenabled(t *testing.T) {
	store := newScheduleStore(t)
	created, err := store.Create(basePlan(PlanTrigger{Mode: "hourly"}))
	require.NoError(t, err)
	store.mutate(created.ID, func(p *model.Plan) {
		p.Enabled = false
		p.ConsecutiveFailures = 3
		p.PausedReason = "连续失败 3 次，已自动暂停"
	})

	updated, err := store.Update(created.ID, &Plan{
		Name:    created.Name,
		Enabled: true,
		Stages:  created.Stages,
		Trigger: created.Trigger,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, updated.ConsecutiveFailures)
	assert.Empty(t, updated.PausedReason)
}
