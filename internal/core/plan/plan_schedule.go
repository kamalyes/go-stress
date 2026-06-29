/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\internal\core\plan\plan_schedule.go
 * @Description: 计划定时调度
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"context"
	"time"
)

// StartScheduler 启动定时调度
//
// 只做「到点触发」这一件事：间隔判断放在 tick 里按 LastRunAt 计算，
// 因此 Master 重启后同一计划不会因为进程生命周期重置而漏跑或连跑
//
// 基上下文在这里同步记录：HTTP 手动触发要在调度循环启动前也能拿到
// 同一个可取消上下文，否则 Master 关停时那些计划停不下来
func (r *PlanRunner) StartScheduler(ctx context.Context) {
	r.mu.Lock()
	r.baseCtx = ctx
	r.mu.Unlock()

	go r.scheduleLoop(ctx)
}

// scheduleLoop 周期性检查定时计划
func (r *PlanRunner) scheduleLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Duration(planScheduleTick) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			r.tickSchedule(now)
		}
	}
}

// nextRunAt 计算计划的下次触发时刻（manual 返回零值）
//
// 起点统一取「上次运行时间，没有则创建时间」：这样 Master 重启、
// 调度器漏 tick 都不会改变下一次的触发点，也避免计划刚建好就立刻跑一轮
func nextRunAt(p *Plan) time.Time {
	if p == nil {
		return time.Time{}
	}
	base := p.LastRunAt
	if base.IsZero() {
		base = p.CreatedAt
	}
	if base.IsZero() {
		base = time.Now()
	}

	switch p.Trigger.Mode {
	case planTriggerInterval:
		if p.Trigger.IntervalSeconds <= 0 {
			return time.Time{}
		}
		return base.Add(time.Duration(p.Trigger.IntervalSeconds) * time.Second)
	case planTriggerCron:
		sched, err := parseCron(p.Trigger.Cron)
		if err != nil {
			return time.Time{}
		}
		return sched.Next(base)
	case planTriggerOnce:
		if p.Trigger.RunAt == nil || p.Trigger.RunAt.IsZero() {
			return time.Time{}
		}
		// 已触发过（LastRunAt 不早于计划时刻）则不再触发
		if !p.LastRunAt.IsZero() && !p.LastRunAt.Before(*p.Trigger.RunAt) {
			return time.Time{}
		}
		return *p.Trigger.RunAt
	case planTriggerHourly:
		// 按 base 所在时区的整点对齐：Truncate 按绝对时间对齐，在 +05:30 等时区会落到半点
		return time.Date(base.Year(), base.Month(), base.Day(), base.Hour()+1, 0, 0, 0, base.Location())
	case planTriggerDaily:
		return nextFixedSlot(base, p.Trigger.RunAt, 24*time.Hour)
	case planTriggerWeekly:
		return nextFixedSlot(base, p.Trigger.RunAt, 7*24*time.Hour)
	default:
		return time.Time{}
	}
}

// nextFixedSlot 计算每天 / 每周固定时刻的下一次触发
//
// slot 指定时分（空则按 00:00）；先对齐到当天/本周的触发点，已过则顺延一个周期
func nextFixedSlot(base time.Time, slot *time.Time, period time.Duration) time.Time {
	hour, minute := 0, 0
	if slot != nil {
		hour, minute = slot.Hour(), slot.Minute()
	}
	loc := base.Location()
	candidate := time.Date(base.Year(), base.Month(), base.Day(), hour, minute, 0, 0, loc)
	if period == 7*24*time.Hour {
		// 对齐到周一：Go 里 Sunday=0，换算成「距周一的天数」
		offset := (int(base.Weekday()) + 6) % 7
		monday := candidate.AddDate(0, 0, -offset)
		if !monday.After(base) {
			monday = monday.AddDate(0, 0, 7)
		}
		return monday
	}
	if !candidate.After(base) {
		candidate = candidate.AddDate(0, 0, 1)
	}
	return candidate
}

// tickSchedule 检查一次所有定时计划
func (r *PlanRunner) tickSchedule(now time.Time) {
	for _, p := range r.store.List() {
		if p.Trigger.Mode == planTriggerManual || p.Running {
			continue
		}
		// 停用只约束自动调度：手动触发始终可用
		if !p.Enabled {
			continue
		}
		next := nextRunAt(p)
		if next.IsZero() || now.Before(next) {
			continue
		}
		if err := r.Run(p.ID); err != nil {
			r.logger.WarnKV("定时计划触发失败", "plan_id", p.ID, "error", err)
			continue
		}
		r.logger.InfoKV("定时计划已触发", "plan_id", p.ID, "name", p.Name, "mode", p.Trigger.Mode)
	}
}
