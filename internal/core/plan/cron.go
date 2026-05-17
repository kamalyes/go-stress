/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-07-02 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-07-02 00:00:00
 * @FilePath: \go-stress\distributed\master\cron.go
 * @Description: 精简 cron 解析：计划按表达式定时触发
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// 只支持标准 5 段表达式（分 时 日 月 周），够覆盖压测计划的调度需求：
// 「每天凌晨跑一遍」「工作日早高峰前跑一遍」这类；秒级调度对压测没有意义，
// 多一段反而让用户更容易写错
const (
	cronFieldCount = 5
	// cronMaxLookahead 计算下次触发时的最大扫描范围
	//
	// 逐分钟推进，扫一年足够覆盖「2 月 29 日」这类稀疏表达式；
	// 超过仍未命中说明表达式无解（例如 2 月 30 日），直接判为非法
	cronMaxLookahead = 366 * 24 * 60
)

// cronSchedule 解析后的表达式
type cronSchedule struct {
	minutes map[int]struct{}
	hours   map[int]struct{}
	doms    map[int]struct{}
	months  map[int]struct{}
	dows    map[int]struct{}
	// domRestricted / dowRestricted 记录字段是否被限定：
	// 两者都限定时按标准 cron 语义取「或」，只限定一个时按「与」
	domRestricted bool
	dowRestricted bool
}

// parseCron 解析 5 段 cron 表达式
func parseCron(expr string) (*cronSchedule, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != cronFieldCount {
		return nil, fmt.Errorf("cron 表达式需要 5 段（分 时 日 月 周），收到 %d 段: %q", len(fields), expr)
	}

	minutes, err := parseCronField(fields[0], 0, 59)
	if err != nil {
		return nil, fmt.Errorf("cron 分钟段非法: %w", err)
	}
	hours, err := parseCronField(fields[1], 0, 23)
	if err != nil {
		return nil, fmt.Errorf("cron 小时段非法: %w", err)
	}
	doms, err := parseCronField(fields[2], 1, 31)
	if err != nil {
		return nil, fmt.Errorf("cron 日字段非法: %w", err)
	}
	months, err := parseCronField(fields[3], 1, 12)
	if err != nil {
		return nil, fmt.Errorf("cron 月字段非法: %w", err)
	}
	// 周日既能写 0 也能写 7，先按 0-7 解析再统一折成 0
	dows, err := parseCronField(fields[4], 0, 7)
	if err != nil {
		return nil, fmt.Errorf("cron 周字段非法: %w", err)
	}
	if _, ok := dows[7]; ok {
		delete(dows, 7)
		dows[0] = struct{}{}
	}

	return &cronSchedule{
		minutes:       minutes,
		hours:         hours,
		doms:          doms,
		months:        months,
		dows:          dows,
		domRestricted: strings.TrimSpace(fields[2]) != "*",
		dowRestricted: strings.TrimSpace(fields[4]) != "*",
	}, nil
}

// parseCronField 解析单个字段：支持 * / 数值 / a-b / 步长 / 逗号列表
func parseCronField(field string, min, max int) (map[int]struct{}, error) {
	out := make(map[int]struct{})
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("存在空的取值范围: %q", field)
		}

		step := 1
		if slash := strings.Index(part, "/"); slash >= 0 {
			rawStep := strings.TrimSpace(part[slash+1:])
			parsed, err := strconv.Atoi(rawStep)
			if err != nil || parsed <= 0 {
				return nil, fmt.Errorf("步长非法: %q", part)
			}
			step = parsed
			part = strings.TrimSpace(part[:slash])
		}

		var from, to int
		switch {
		case part == "*":
			from, to = min, max
		case strings.Contains(part, "-"):
			bounds := strings.SplitN(part, "-", 2)
			var err error
			from, err = strconv.Atoi(strings.TrimSpace(bounds[0]))
			if err != nil {
				return nil, fmt.Errorf("取值范围起点非法: %q", part)
			}
			to, err = strconv.Atoi(strings.TrimSpace(bounds[1]))
			if err != nil {
				return nil, fmt.Errorf("取值范围终点非法: %q", part)
			}
		default:
			value, err := strconv.Atoi(part)
			if err != nil {
				return nil, fmt.Errorf("取值非法: %q", part)
			}
			from, to = value, value
		}

		if from < min || to > max || from > to {
			return nil, fmt.Errorf("超出取值范围 [%d,%d]: %q", min, max, part)
		}
		for value := from; value <= to; value += step {
			out[value] = struct{}{}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("没有解析出任何取值: %q", field)
	}
	return out, nil
}

// match 判断某个时刻是否命中表达式（秒与纳秒忽略）
func (c *cronSchedule) match(t time.Time) bool {
	if _, ok := c.minutes[t.Minute()]; !ok {
		return false
	}
	if _, ok := c.hours[t.Hour()]; !ok {
		return false
	}
	if _, ok := c.months[int(t.Month())]; !ok {
		return false
	}

	_, domHit := c.doms[t.Day()]
	_, dowHit := c.dows[int(t.Weekday())]
	switch {
	case c.domRestricted && c.dowRestricted:
		// 日与周同时限定时取「或」：这是 cron 的标准语义，
		// 「每月 1 日」和「每周一」都该触发，而不是要求同一天
		return domHit || dowHit
	case c.domRestricted:
		return domHit
	case c.dowRestricted:
		return dowHit
	default:
		return true
	}
}

// Next 返回严格晚于 after 的下一个触发时刻；无解返回零值
func (c *cronSchedule) Next(after time.Time) time.Time {
	if c == nil {
		return time.Time{}
	}
	// 从下一分钟开始逐分钟推进：分钟级表达式最多 366 天就能扫完
	cursor := after.Truncate(time.Minute).Add(time.Minute)
	for i := 0; i < cronMaxLookahead; i++ {
		if c.match(cursor) {
			return cursor
		}
		cursor = cursor.Add(time.Minute)
	}
	return time.Time{}
}

// ValidateCron 校验表达式是否可用（无解也要拦下）
func ValidateCron(expr string) error {
	sched, err := parseCron(expr)
	if err != nil {
		return err
	}
	if sched.Next(time.Now()).IsZero() {
		return fmt.Errorf("cron 表达式无解（例如 2 月 30 日）: %q", expr)
	}
	return nil
}
