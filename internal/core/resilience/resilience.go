/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\resilience\resilience.go
 * @Description: 长稳压测韧性：断点续压决策、峰谷暂停窗口与策略校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package resilience

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// 断点阶段
const (
	PhaseRunning = "running"
	PhasePaused  = "paused"
	PhaseDone    = "done"
)

// ValidatePolicy 校验策略配置
//
// [EN] Validates a resilience policy.
func ValidatePolicy(p *model.ResiliencePolicy) error {
	if p == nil {
		return nil
	}
	if p.CheckpointIntervalSeconds < 0 {
		return fmt.Errorf("断点间隔不能为负数")
	}
	if p.MaxAttempts < 0 || p.MaxAttempts > 20 {
		return fmt.Errorf("原地重启次数需在 0-20 之间")
	}
	if p.MaxErrorRate < 0 || p.MaxErrorRate > 1 {
		return fmt.Errorf("错误率阈值需在 0-1 之间")
	}
	for _, window := range p.PauseWindows {
		if _, err := ParseWindow(window); err != nil {
			return err
		}
	}
	return nil
}

// Window 暂停窗口（分钟粒度，支持跨天）
type Window struct {
	StartMinute int
	EndMinute   int
	Label       string
}

// ParseWindow 解析 HH:MM-HH:MM 窗口；跨天窗口（如 22:00-06:00）自动处理
//
// [EN] Parses an HH:MM-HH:MM window, handling cross-midnight ranges.
func ParseWindow(raw string) (Window, error) {
	parts := strings.Split(strings.TrimSpace(raw), "-")
	if len(parts) != 2 {
		return Window{}, fmt.Errorf("暂停窗口格式应为 HH:MM-HH:MM，收到 %q", raw)
	}
	start, err := parseClock(parts[0])
	if err != nil {
		return Window{}, err
	}
	end, err := parseClock(parts[1])
	if err != nil {
		return Window{}, err
	}
	if start == end {
		return Window{}, fmt.Errorf("暂停窗口起止时间不能相同: %q", raw)
	}
	return Window{StartMinute: start, EndMinute: end, Label: strings.TrimSpace(raw)}, nil
}

// parseClock 解析 HH:MM 为当天分钟数
func parseClock(raw string) (int, error) {
	seg := strings.Split(strings.TrimSpace(raw), ":")
	if len(seg) != 2 {
		return 0, fmt.Errorf("时间格式应为 HH:MM，收到 %q", raw)
	}
	hour, err := strconv.Atoi(seg[0])
	if err != nil || hour < 0 || hour > 23 {
		return 0, fmt.Errorf("小时非法: %q", raw)
	}
	minute, err := strconv.Atoi(seg[1])
	if err != nil || minute < 0 || minute > 59 {
		return 0, fmt.Errorf("分钟非法: %q", raw)
	}
	return hour*60 + minute, nil
}

// Contains 判断给定时间是否落在窗口内
func (w Window) Contains(now time.Time) bool {
	current := now.Hour()*60 + now.Minute()
	if w.StartMinute < w.EndMinute {
		return current >= w.StartMinute && current < w.EndMinute
	}
	// 跨天：22:00-06:00 表示 >=22:00 或 <06:00
	return current >= w.StartMinute || current < w.EndMinute
}

// PauseState 暂停判定结果
type PauseState struct {
	Paused bool      `json:"paused"`
	Reason string    `json:"reason,omitempty"`
	Until  time.Time `json:"until,omitempty"`
}

// EvaluatePause 判断当前是否需要暂停：命中暂停窗口或错误率超阈值
//
// [EN] Decides whether the run should pause due to a pause window or error-rate threshold.
func EvaluatePause(p *model.ResiliencePolicy, now time.Time, errorRate float64) PauseState {
	if p == nil {
		return PauseState{}
	}
	for _, raw := range p.PauseWindows {
		window, err := ParseWindow(raw)
		if err != nil {
			continue
		}
		if window.Contains(now) {
			return PauseState{Paused: true, Reason: "处于暂停窗口 " + window.Label, Until: windowEnd(now, window)}
		}
	}
	if p.MaxErrorRate > 0 && errorRate > p.MaxErrorRate {
		return PauseState{
			Paused: true,
			Reason: fmt.Sprintf("错误率 %.2f%% 超过阈值 %.2f%%", errorRate*100, p.MaxErrorRate*100),
			Until:  now.Add(time.Minute),
		}
	}
	return PauseState{}
}

// windowEnd 计算窗口结束时间点
func windowEnd(now time.Time, w Window) time.Time {
	end := time.Date(now.Year(), now.Month(), now.Day(), w.EndMinute/60, w.EndMinute%60, 0, 0, now.Location())
	if w.StartMinute >= w.EndMinute && end.Before(now) {
		end = end.AddDate(0, 0, 1)
	}
	return end
}

// RemainingRequests 剩余请求数；总数为 0 表示按时长压测，返回 0 表示时长模式
func RemainingRequests(c model.ResilienceCheckpoint) uint64 {
	if c.TotalRequests <= c.CompletedRequests {
		return 0
	}
	return c.TotalRequests - c.CompletedRequests
}

// DecideResume 决定是否从断点恢复：已完成、达到重启上限或未开启续压则不恢复
//
// [EN] Decides whether a checkpoint should be resumed.
func DecideResume(p *model.ResiliencePolicy, checkpoint *model.ResilienceCheckpoint) (bool, string) {
	if checkpoint == nil {
		return false, "没有断点"
	}
	if checkpoint.Phase == PhaseDone {
		return false, "任务已完成"
	}
	if p == nil || !p.ResumeOnRestart {
		return false, "未开启断点续压"
	}
	if p.MaxAttempts > 0 && checkpoint.Attempts >= p.MaxAttempts {
		return false, fmt.Sprintf("原地重启次数已达上限 %d", p.MaxAttempts)
	}
	if checkpoint.TotalRequests > 0 && RemainingRequests(*checkpoint) == 0 {
		return false, "请求量已完成"
	}
	return true, "从断点继续剩余压测"
}
