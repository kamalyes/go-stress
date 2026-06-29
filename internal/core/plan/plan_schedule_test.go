/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\plan\plan_schedule_test.go
 * @Description: 测试 plan_schedule.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStartSchedulerRecordsBaseContext 启动调度同步记录基上下文，取消后循环退出
func TestStartSchedulerRecordsBaseContext(t *testing.T) {
	runner := NewPlanRunner(nil, newScheduleStore(t), nil)
	ctx, cancel := context.WithCancel(context.Background())
	runner.StartScheduler(ctx)
	runner.mu.Lock()
	base := runner.baseCtx
	runner.mu.Unlock()
	assert.Equal(t, ctx, base)
	cancel()
}

// TestScheduleLoopExitsOnCancel 已取消的上下文让调度循环立即返回
func TestScheduleLoopExitsOnCancel(t *testing.T) {
	runner := NewPlanRunner(nil, newScheduleStore(t), nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		runner.scheduleLoop(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("调度循环未随上下文退出")
	}
}

// TestNextRunAtEdges nil、无效配置与未知模式返回零值；起点回落到创建时间
func TestNextRunAtEdges(t *testing.T) {
	created := time.Date(2026, 12, 1, 8, 0, 0, 0, time.Local)
	lastRun := time.Date(2026, 12, 2, 8, 0, 0, 0, time.Local)
	cases := []struct {
		name string
		plan *Plan
		want time.Time
	}{
		{"nil", nil, time.Time{}},
		{"manual", &Plan{CreatedAt: created, Trigger: PlanTrigger{Mode: planTriggerManual}}, time.Time{}},
		{"未知模式", &Plan{CreatedAt: created, Trigger: PlanTrigger{Mode: "yearly"}}, time.Time{}},
		{"间隔为 0", &Plan{CreatedAt: created, Trigger: PlanTrigger{Mode: planTriggerInterval}}, time.Time{}},
		{"间隔按创建时间", &Plan{CreatedAt: created, Trigger: PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 60}},
			created.Add(time.Minute)},
		{"间隔按上次运行", &Plan{CreatedAt: created, LastRunAt: lastRun, Trigger: PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 60}},
			lastRun.Add(time.Minute)},
		{"cron 非法", &Plan{CreatedAt: created, Trigger: PlanTrigger{Mode: planTriggerCron, Cron: "bad"}}, time.Time{}},
		{"cron 每天 9 点", &Plan{CreatedAt: created, Trigger: PlanTrigger{Mode: planTriggerCron, Cron: "0 9 * * *"}},
			time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)},
		{"once 缺时刻", &Plan{CreatedAt: created, Trigger: PlanTrigger{Mode: planTriggerOnce}}, time.Time{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.True(t, tc.want.Equal(nextRunAt(tc.plan)), "got %v want %v", nextRunAt(tc.plan), tc.want)
		})
	}

	// 无创建时间时以当前时间为起点
	before := time.Now()
	next := nextRunAt(&Plan{Trigger: PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 60}})
	assert.False(t, next.Before(before.Add(time.Minute)))
	assert.False(t, next.After(time.Now().Add(time.Minute)))

	// once 上次运行早于计划时刻仍可触发
	runAt := lastRun.Add(time.Hour)
	assert.Equal(t, runAt, nextRunAt(&Plan{LastRunAt: lastRun, Trigger: PlanTrigger{Mode: planTriggerOnce, RunAt: &runAt}}))
}

// TestNextRunAtHourlyHalfHourZone hourly 在 +05:30 等非整小时时区按本地整点触发
func TestNextRunAtHourlyHalfHourZone(t *testing.T) {
	for _, offset := range []int{5*3600 + 1800, -(3*3600 + 1800), 5*3600 + 2700, 0} {
		loc := time.FixedZone("z", offset)
		created := time.Date(2026, 12, 1, 10, 20, 0, 0, loc)
		next := nextRunAt(&Plan{CreatedAt: created, Trigger: PlanTrigger{Mode: planTriggerHourly}})
		assert.True(t, time.Date(2026, 12, 1, 11, 0, 0, 0, loc).Equal(next), "offset %d got %v", offset, next)
		assert.Zero(t, next.In(loc).Minute())
	}

	// 恰在整点时顺延到下一个整点
	loc := time.FixedZone("ist", 5*3600+1800)
	onHour := time.Date(2026, 12, 1, 23, 0, 0, 0, loc)
	next := nextRunAt(&Plan{LastRunAt: onHour, Trigger: PlanTrigger{Mode: planTriggerHourly}})
	assert.True(t, time.Date(2026, 12, 2, 0, 0, 0, 0, loc).Equal(next), "got %v", next)
}

// TestNextFixedSlot 每天 / 每周固定时刻的对齐与顺延
func TestNextFixedSlot(t *testing.T) {
	day := 24 * time.Hour
	week := 7 * day
	slot := time.Date(2000, 1, 1, 9, 30, 0, 0, time.Local)
	// 2026-12-23 是周三
	wed := func(h, m int) time.Time { return time.Date(2026, 12, 23, h, m, 0, 0, time.Local) }
	cases := []struct {
		name   string
		base   time.Time
		slot   *time.Time
		period time.Duration
		want   time.Time
	}{
		{"当天未到", wed(8, 0), &slot, day, wed(9, 30)},
		{"当天已过", wed(10, 0), &slot, day, time.Date(2026, 12, 24, 9, 30, 0, 0, time.Local)},
		{"恰好等于顺延", wed(9, 30), &slot, day, time.Date(2026, 12, 24, 9, 30, 0, 0, time.Local)},
		{"无时刻取零点", wed(0, 0), nil, day, time.Date(2026, 12, 24, 0, 0, 0, 0, time.Local)},
		{"周中到下周一", wed(8, 0), &slot, week, time.Date(2026, 12, 28, 9, 30, 0, 0, time.Local)},
		{"周一未到当天触发", time.Date(2026, 12, 21, 8, 0, 0, 0, time.Local), &slot, week, time.Date(2026, 12, 21, 9, 30, 0, 0, time.Local)},
		{"周日到次日周一", time.Date(2026, 12, 27, 23, 0, 0, 0, time.Local), nil, week, time.Date(2026, 12, 28, 0, 0, 0, 0, time.Local)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, nextFixedSlot(tc.base, tc.slot, tc.period))
		})
	}
}

// TestTickSchedule 只触发已启用、未运行且到点的定时计划
func TestTickSchedule(t *testing.T) {
	store := newScheduleStore(t)
	create := func(name string, trigger PlanTrigger, enabled bool) string {
		p := basePlan(trigger)
		p.Name = name
		p.Enabled = enabled
		created, err := store.Create(p)
		require.NoError(t, err)
		return created.ID
	}
	due := create("到点", PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 60}, true)
	disabled := create("停用", PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 60}, false)
	manual := create("手动", PlanTrigger{Mode: planTriggerManual}, true)
	notYet := create("未到", PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 7200}, true)
	running := create("运行中", PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 60}, true)
	store.mutate(running, func(p *Plan) { p.Running = true })

	var mu sync.Mutex
	triggered := map[string]int{}
	runner := NewPlanRunner(nil, store, nil)
	runner.runCase = func(_ context.Context, plan *Plan, _ PlanStage, _ string) (string, error) {
		mu.Lock()
		triggered[plan.ID]++
		mu.Unlock()
		return "task", nil
	}

	runner.tickSchedule(time.Now().Add(time.Hour))
	waitPlanIdle(t, runner, due)
	duePlan, _ := store.Get(due)
	assert.False(t, duePlan.Running)
	assert.False(t, duePlan.LastRunAt.IsZero())

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, map[string]int{due: 1}, triggered)
	for _, id := range []string{disabled, manual, notYet} {
		p, _ := store.Get(id)
		assert.True(t, p.LastRunAt.IsZero(), p.Name)
	}
}
