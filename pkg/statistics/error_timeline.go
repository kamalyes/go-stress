/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\pkg\statistics\error_timeline.go
 * @Description: 错误时间线：每类错误什么时候出现、持续多久、是突发还是持续
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"sort"
)

const (
	// errSeriesMax 每个时序点最多记的错误类型数：次数最多的几类足以看出时段，
	// 其余仍计在 Err 里，不会让点随错误种类膨胀
	errSeriesMax = 8
	// errPatternCacheMax 原始消息 → 归一化模式的缓存上限：消息里带随机 ID 时
	// 种类无上限，满了就只算不存
	errPatternCacheMax = 1024
	// errTimelineMax 时间线最多展示的错误类型数
	errTimelineMax = 6
	// errTimelineMinSec 压测不足这么多秒时不判断形态，只给时段
	errTimelineMinSec = 10
)

// ErrorTimelineKind 错误在时间上的形态
type ErrorTimelineKind string

const (
	// ErrorKindContinuous 大部分时间都在出：容量或配置问题
	ErrorKindContinuous ErrorTimelineKind = "continuous"
	// ErrorKindStartup 只在开头出：预热、冷启动、连接建立
	ErrorKindStartup ErrorTimelineKind = "startup"
	// ErrorKindLate 中途出现并一直持续到结束：压力超过某个点后服务撑不住
	ErrorKindLate ErrorTimelineKind = "late"
	// ErrorKindBurst 集中在一小段：瞬时故障、限流窗口、上游抖动
	ErrorKindBurst ErrorTimelineKind = "burst"
	// ErrorKindIntermittent 断断续续：偶发问题
	ErrorKindIntermittent ErrorTimelineKind = "intermittent"
)

// ErrorTimeline 一类错误在整场压测里的时间分布
type ErrorTimeline struct {
	Pattern string `json:"pattern"`
	Example string `json:"example,omitempty"` // 该类里出现最多的原始消息
	Count   uint64 `json:"count"`             // 时序里记到的次数
	// FirstSec / LastSec 首次、末次出现的窗口起点，相对压测开始的秒数
	FirstSec int64 `json:"first_sec"`
	LastSec  int64 `json:"last_sec"`
	// ActiveSec 有该错误的秒数（降采样后按窗口秒数计）
	ActiveSec int64 `json:"active_sec"`
	// PeakPerSec 单秒最多出现的次数
	PeakPerSec float64 `json:"peak_per_sec"`
	// FirstVU 首次出现时的并发：逐步加压时就是「压到多少开始报错」
	FirstVU uint64            `json:"first_vu,omitempty"`
	Kind    ErrorTimelineKind `json:"kind,omitempty"`
	// Series 每个时序点上的次数，与 Timeseries.Points 一一对应，画泳道用
	Series []uint64 `json:"series"`
}

// Label 给人看的名字：有原始示例就用示例，模式里的 <n> 占位符读起来别扭
func (t ErrorTimeline) Label() string {
	if t.Example != "" {
		return t.Example
	}
	return t.Pattern
}

// errPatternCache 原始消息到归一化模式的缓存；只在采样协程里用，不加锁
type errPatternCache map[string]string

// pattern 取消息的归一化模式，缓存未命中时现算
func (c errPatternCache) pattern(msg string) string {
	if p, ok := c[msg]; ok {
		return p
	}
	p := NormalizeError(msg)
	if len(c) < errPatternCacheMax {
		c[msg] = p
	}
	return p
}

// ErrorPatterns 把一个窗口内的原始错误增量归一化成「模式 → 次数」，只留次数最多的几类
//
// cache 可为 nil；采样协程每秒调用时传入同一个缓存，避免对同一条消息反复跑正则
func ErrorPatterns(raw map[string]uint64, cache map[string]string) map[string]uint64 {
	if len(raw) == 0 {
		return nil
	}
	if cache == nil {
		cache = make(map[string]string, len(raw))
	}
	pc := errPatternCache(cache)
	out := make(map[string]uint64, min(len(raw), errSeriesMax))
	for msg, n := range raw {
		if n == 0 {
			continue
		}
		if p := pc.pattern(msg); p != "" {
			out[p] += n
		}
	}
	return trimErrs(out)
}

// diffErrors 本窗口各原始错误消息的增量；没有新增时返回 nil
func diffErrors(cur, last map[string]uint64) map[string]uint64 {
	var out map[string]uint64
	for msg, n := range cur {
		if prev := last[msg]; n > prev {
			if out == nil {
				out = make(map[string]uint64)
			}
			out[msg] = n - prev
		}
	}
	return out
}

// MergeErrs 两个窗口的错误类型计数相加，超出上限的按次数截掉；不改动入参
func MergeErrs(a, b map[string]uint64) map[string]uint64 {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	out := make(map[string]uint64, len(a)+len(b))
	for p, n := range a {
		out[p] += n
	}
	for p, n := range b {
		out[p] += n
	}
	return trimErrs(out)
}

// trimErrs 只保留次数最多的 errSeriesMax 类；次数相同按模式排，结果确定
func trimErrs(m map[string]uint64) map[string]uint64 {
	if len(m) == 0 {
		return nil
	}
	if len(m) <= errSeriesMax {
		return m
	}
	keys := make([]string, 0, len(m))
	for p := range m {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	for _, p := range keys[errSeriesMax:] {
		delete(m, p)
	}
	return m
}

// BuildErrorTimeline 由时序推出每类错误的时间分布，按次数降序取前几类
//
// groups 只用来给每类配一条原始示例；时序里没有错误类型时返回 nil
func BuildErrorTimeline(ts *TimeSeriesData, groups []ErrorGroup) []ErrorTimeline {
	if ts == nil || len(ts.Points) == 0 {
		return nil
	}
	interval := max(ts.IntervalSec, 1)
	n := len(ts.Points)
	start := ts.Points[0].T

	byPattern := make(map[string]*ErrorTimeline)
	for i, p := range ts.Points {
		for pattern, c := range p.Errs {
			if c == 0 {
				continue
			}
			tl, ok := byPattern[pattern]
			if !ok {
				tl = &ErrorTimeline{Pattern: pattern, FirstSec: p.T - start, FirstVU: p.VU, Series: make([]uint64, n)}
				byPattern[pattern] = tl
			}
			tl.Series[i] = c
			tl.Count += c
			tl.LastSec = p.T - start
			tl.ActiveSec += interval
			tl.PeakPerSec = max(tl.PeakPerSec, float64(c)/float64(interval))
		}
	}
	if len(byPattern) == 0 {
		return nil
	}

	examples := make(map[string]string, len(groups))
	for _, g := range groups {
		examples[g.Pattern] = g.Example
	}
	duration := int64(n) * interval
	out := make([]ErrorTimeline, 0, len(byPattern))
	for _, tl := range byPattern {
		tl.Example = examples[tl.Pattern]
		tl.Kind = errorKind(tl, duration, interval)
		out = append(out, *tl)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Pattern < out[j].Pattern
	})
	if len(out) > errTimelineMax {
		out = out[:errTimelineMax]
	}
	return out
}

// errorKind 按出现时段判断形态；压测太短时不判断
//
// 判断顺序有讲究：先认「大部分时间都在出」，再认首尾两种有明确含义的形态，
// 最后才按跨度区分突发与断续
func errorKind(tl *ErrorTimeline, duration, interval int64) ErrorTimelineKind {
	if duration < errTimelineMinSec {
		return ""
	}
	d := float64(duration)
	first, last := float64(tl.FirstSec), float64(tl.LastSec+interval)
	span := last - first
	switch {
	case float64(tl.ActiveSec) >= 0.6*d:
		return ErrorKindContinuous
	case first < 0.1*d && last <= 0.25*d:
		return ErrorKindStartup
	case first >= 0.2*d && last >= d-float64(2*interval) && float64(tl.ActiveSec) >= 0.5*span:
		return ErrorKindLate
	case span <= 0.25*d:
		return ErrorKindBurst
	default:
		return ErrorKindIntermittent
	}
}
