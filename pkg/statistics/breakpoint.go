/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\statistics\breakpoint.go
 * @Description: 破坏点测试：持续加压，按秒级窗口判定服务何时撑不住，到点自动停止
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"context"
	"fmt"
	"math"
	"time"
)

// 破坏点判定的默认值
const (
	DefaultBreakpointDelay     = 10 * time.Second
	DefaultBreakpointSustain   = 3 * time.Second
	DefaultBreakpointErrorRate = 0.05
)

// 破坏点的触发指标
const (
	BreakpointMetricP95   = "p95"
	BreakpointMetricError = "error"
	BreakpointMetricStall = "stall"
)

// ErrBreakpoint 到达破坏点取消执行上下文时用的 cause
//
// 和熔断一样要能被 errors.Is(err, context.Canceled) 识别，停止那一刻的在途请求不计入失败
var ErrBreakpoint error = breakpointError{}

type breakpointError struct{}

func (breakpointError) Error() string { return "已到破坏点，自动停止" }
func (breakpointError) Unwrap() error { return context.Canceled }

// BreakpointSpec 破坏点判定参数
//
// [EN] Parameters of the breakpoint check.
type BreakpointSpec struct {
	P95Ms     float64       // 窗口 P95 超过多少毫秒算撑不住，0 表示不看延迟
	ErrorRate float64       // 窗口错误率超过多少算撑不住（0.05 = 5%），0 表示不看错误
	Sustain   time.Duration // 连续撑不住多久才判定，过滤偶发抖动
	Delay     time.Duration // 起压后多久开始判定
}

// Normalize 零值取默认；延迟与错误率都没配时按错误率 5% 判定
func (s BreakpointSpec) Normalize() BreakpointSpec {
	if s.Delay == 0 {
		s.Delay = DefaultBreakpointDelay
	}
	if s.Delay < 0 {
		s.Delay = 0
	}
	if s.Sustain <= 0 {
		s.Sustain = DefaultBreakpointSustain
	}
	if s.P95Ms <= 0 && s.ErrorRate <= 0 {
		s.ErrorRate = DefaultBreakpointErrorRate
	}
	return s
}

// BreakpointPoint 一个窗口的负载与表现
type BreakpointPoint struct {
	Sec     float64 `json:"sec"`      // 起压后第几秒（窗口起点）
	VU      uint64  `json:"vu"`       // 活跃并发
	QPS     float64 `json:"qps"`      // 窗口 QPS
	P95     float64 `json:"p95"`      // 窗口 P95（毫秒）
	ErrRate float64 `json:"err_rate"` // 窗口错误率（0~1）
}

// BreakpointResult 破坏点测试结论
//
// [EN] Outcome of a breakpoint (stress-to-failure) run.
type BreakpointResult struct {
	Broke  bool   `json:"broke"`            // 是否撑不住了
	Metric string `json:"metric,omitempty"` // 触发指标：p95 / error / stall
	Reason string `json:"reason,omitempty"` // 人类可读原因
	// At 撑不住的第一个窗口；Broke 为 false 时为空
	At *BreakpointPoint `json:"at,omitempty"`
	// LastGood 撑不住之前最后一个健康窗口：「还能扛住」的负载
	LastGood *BreakpointPoint `json:"last_good,omitempty"`
	// PeakGood 全程健康窗口里 QPS 最高的一个：系统实测的最大健康吞吐
	PeakGood *BreakpointPoint `json:"peak_good,omitempty"`
	// Stopped 是否由破坏点判定在运行中提前停止
	Stopped bool `json:"stopped,omitempty"`

	// 判定口径，报告里原样展示
	LimitP95Ms     float64 `json:"limit_p95_ms,omitempty"`
	LimitErrorRate float64 `json:"limit_error_rate,omitempty"`
	SustainSec     float64 `json:"sustain_sec"`
}

// JudgeBreakpoint 按秒级窗口判定是否到达破坏点
//
// 用窗口口径而非累计口径：加压测试前半程都是健康流量，累计 P95 会被稀释，
// 等累计值越线时服务早已崩了很久。连续 Sustain 时长的窗口都越线才算撑不住；
// 有并发却一个请求都没完成的窗口视为「无响应」，同样计入越线
//
// start 为起压时刻（Unix 秒），0 时取第一个窗口；interval 为窗口秒数
//
// [EN] Judges the breakpoint on per-window (not cumulative) metrics.
func JudgeBreakpoint(points []TimeSeriesPoint, interval, start int64, spec BreakpointSpec) *BreakpointResult {
	spec = spec.Normalize()
	if interval <= 0 {
		interval = 1
	}
	res := &BreakpointResult{
		LimitP95Ms:     spec.P95Ms,
		LimitErrorRate: spec.ErrorRate,
		SustainSec:     spec.Sustain.Seconds(),
	}
	if len(points) == 0 {
		return res
	}
	if start == 0 {
		start = points[0].T
	}
	need := int(math.Ceil(spec.Sustain.Seconds() / float64(interval)))
	if need < 1 {
		need = 1
	}
	from := start + int64(math.Ceil(spec.Delay.Seconds()))

	var lastGood *BreakpointPoint
	streak := 0
	streakStart := -1
	streakGood := (*BreakpointPoint)(nil)
	for i, p := range points {
		if p.T < from {
			continue
		}
		bp := breakpointPointOf(p, start)
		metric := breachOf(p, spec)
		if metric == "" {
			if p.Req > 0 {
				lastGood = bp
				if res.PeakGood == nil || bp.QPS > res.PeakGood.QPS {
					res.PeakGood = bp
				}
			}
			streak, streakStart = 0, -1
			continue
		}
		if streak == 0 {
			streakStart, streakGood = i, lastGood
		}
		streak++
		if streak < need {
			continue
		}
		first := points[streakStart]
		res.Broke = true
		res.Metric = breachOf(first, spec)
		res.At = breakpointPointOf(first, start)
		res.LastGood = streakGood
		res.Reason = breakpointReason(res, spec)
		return res
	}
	return res
}

// breachOf 窗口是否越线，返回越线指标；健康或无流量返回空串
func breachOf(p TimeSeriesPoint, spec BreakpointSpec) string {
	if p.Req == 0 {
		if p.VU > 0 {
			return BreakpointMetricStall
		}
		return ""
	}
	if spec.ErrorRate > 0 && float64(p.Err)/float64(p.Req) > spec.ErrorRate {
		return BreakpointMetricError
	}
	if spec.P95Ms > 0 && p.P95 > spec.P95Ms {
		return BreakpointMetricP95
	}
	return ""
}

func breakpointPointOf(p TimeSeriesPoint, start int64) *BreakpointPoint {
	bp := &BreakpointPoint{Sec: float64(p.T - start), VU: p.VU, QPS: p.QPS, P95: p.P95}
	if p.Req > 0 {
		bp.ErrRate = float64(p.Err) / float64(p.Req)
	}
	return bp
}

// breakpointReason 生成人类可读原因
func breakpointReason(r *BreakpointResult, spec BreakpointSpec) string {
	at := r.At
	var what string
	switch r.Metric {
	case BreakpointMetricError:
		what = fmt.Sprintf("错误率 %.1f%% 超过 %.1f%%", at.ErrRate*100, spec.ErrorRate*100)
	case BreakpointMetricP95:
		what = fmt.Sprintf("P95 %.0fms 超过 %.0fms", at.P95, spec.P95Ms)
	default:
		what = "有并发但没有请求完成"
	}
	msg := fmt.Sprintf("第 %.0f 秒起连续 %.0f 秒，%s（并发 %d）", at.Sec, spec.Sustain.Seconds(), what, at.VU)
	if g := r.LastGood; g != nil {
		msg += fmt.Sprintf("；此前最后健康负载：并发 %d、%.0f QPS、P95 %.0fms", g.VU, g.QPS, g.P95)
	}
	return msg
}

// SetBreakpoint 写入破坏点结论：运行中触发过的以触发记录为准，否则按完整时序判定
func (r *Report) SetBreakpoint(spec BreakpointSpec, live *BreakpointResult) {
	if live != nil {
		live.Stopped = true
		r.Breakpoint = live
		return
	}
	var points []TimeSeriesPoint
	var interval int64
	if r.Timeseries != nil {
		points, interval = r.Timeseries.Points, r.Timeseries.IntervalSec
	}
	r.Breakpoint = JudgeBreakpoint(points, interval, 0, spec)
}
