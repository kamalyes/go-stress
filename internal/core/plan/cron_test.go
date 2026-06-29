/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-07-02 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-07-02 00:00:00
 * @FilePath: \go-stress\distributed\master\cron_test.go
 * @Description: cron 解析与下次触发时间计算
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"testing"
	"time"
)

// at 构造本地时区的时刻，避免测试机时区不同导致断言漂移
func at(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, time.Local)
}

// TestParseCronRejectsInvalid 段数、取值、步长写错都要报错
func TestParseCronRejectsInvalid(t *testing.T) {
	bad := []string{
		"",
		"* * * *",
		"* * * * * *",
		"60 * * * *",
		"* 24 * * *",
		"* * 0 * *",
		"* * * 13 *",
		"* * * * 8",
		"*/0 * * * *",
		"1-0 * * * *",
		"a * * * *",
		"1,,2 * * * *",
	}
	for _, expr := range bad {
		if _, err := parseCron(expr); err == nil {
			t.Fatalf("应当解析失败: %q", expr)
		}
	}
}

// TestCronNext 常见表达式的下一次触发
func TestCronNext(t *testing.T) {
	cases := []struct {
		name  string
		expr  string
		after time.Time
		want  time.Time
	}{
		{
			name:  "每天两点",
			expr:  "0 2 * * *",
			after: at(2026, time.July, 4, 12, 30),
			want:  at(2026, time.July, 5, 2, 0),
		},
		{
			name:  "每 15 分钟",
			expr:  "*/15 * * * *",
			after: at(2026, time.July, 4, 12, 0),
			want:  at(2026, time.July, 4, 12, 15),
		},
		{
			name:  "工作日九点半",
			expr:  "30 9 * * 1-5",
			after: at(2026, time.July, 4, 10, 0), // 周六
			want:  at(2026, time.July, 6, 9, 30), // 下周一
		},
		{
			name:  "每月一日零点",
			expr:  "0 0 1 * *",
			after: at(2026, time.July, 4, 0, 0),
			want:  at(2026, time.August, 1, 0, 0),
		},
		{
			// 日与周同时限定时按「或」：每月 1 日与每周一都要命中
			name:  "日与周取或",
			expr:  "0 0 1 * 1",
			after: at(2026, time.July, 4, 0, 0), // 周六
			want:  at(2026, time.July, 6, 0, 0), // 下周一
		},
		{
			name:  "周日写 7 等价于 0",
			expr:  "0 8 * * 7",
			after: at(2026, time.July, 4, 0, 0),
			want:  at(2026, time.July, 5, 8, 0),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sched, err := parseCron(tc.expr)
			if err != nil {
				t.Fatalf("解析失败: %v", err)
			}
			got := sched.Next(tc.after)
			if !got.Equal(tc.want) {
				t.Fatalf("下次触发不符：expr=%q after=%v want=%v got=%v",
					tc.expr, tc.after, tc.want, got)
			}
		})
	}
}

// TestValidateCronUnsatisfiable 无解表达式（2 月 30 日）要在保存时就拦下
func TestValidateCronUnsatisfiable(t *testing.T) {
	if err := ValidateCron("0 0 30 2 *"); err == nil {
		t.Fatal("2 月 30 日应当被判为无解")
	}
	if err := ValidateCron("0 2 * * *"); err != nil {
		t.Fatalf("合法表达式不应报错: %v", err)
	}
}

// TestNextRunAtForInterval interval 模式的下次运行按「上次运行 + 间隔」推算
func TestNextRunAtForInterval(t *testing.T) {
	last := at(2026, time.July, 4, 10, 0)
	plan := &Plan{
		Trigger:   PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 600},
		LastRunAt: last,
	}
	if got := nextRunAt(plan); !got.Equal(last.Add(10 * time.Minute)) {
		t.Fatalf("interval 下次运行不符: %v", got)
	}

	// 手动触发没有下次运行时间
	manual := &Plan{Trigger: PlanTrigger{Mode: planTriggerManual}, LastRunAt: last}
	if got := nextRunAt(manual); !got.IsZero() {
		t.Fatalf("manual 不应有下次运行时间: %v", got)
	}
}
