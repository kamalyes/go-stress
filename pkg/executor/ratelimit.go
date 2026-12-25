/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 17:38:26
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:55:03
 * @FilePath: \go-stress\executor\ratelimit.go
 * @Description: 目标速率限流（定速压测 / 分阶段爬坡）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
)

// RateLimiter 把全部 Worker 的发压速率约束到目标 QPS
//
// 为什么需要它：不限速的压测是「有多快打多快」，施加的压力取决于被测系统的
// 响应速度——系统一变慢，压力自己就降下来了，于是永远测不出「在固定 100 QPS
// 下延迟如何」定速（开环）是容量规划与 SLO 验证的基本手段，也是 JMeter 的
// ConstantThroughputTimer 所表达的语义
//
// 固定速率取匀速发牌而非令牌桶：桶会允许攒够的令牌一次性放行，造成尖刺，
// 而压测要的是平稳的到达率每张牌的时刻由序号推算（start + n*interval），
// 不做增量累加，避免误差逐次累积
//
// 分阶段模式则反过来必须做积分：速率随时间线性变化，第 n 个请求的正确时刻是
// 「累计需求到 n 的时刻」，只能由速率曲线积分反解
type RateLimiter struct {
	interval time.Duration // 相邻两次放行的间隔（固定速率模式）

	// stages 非空时进入分阶段模式：到达率随 elapsed 线性变化
	//
	// 固定速率只能回答「某个速率下表现如何」，回答不了「从哪个速率开始劣化」；
	// 阶段模式按累计时刻插值出当前目标速率，拐点因此能在报告曲线上看出来
	stages []config.Stage
	bounds []time.Duration // 各阶段结束时刻（相对起点）的累计值
	start  time.Time       // 首次 Wait 的时刻，作为阶段计时起点

	mu     sync.Mutex
	next   time.Time // 下一次允许发出请求的时刻（固定速率模式）
	issued uint64    // 分阶段模式下已领取的请求数

	// pace 发压记账：迟发与少发说明并发跟不上目标速率，此时测得的延迟偏乐观
	pace statistics.PacingSums
}

// rateLimiterMaxLag 分阶段模式允许的最大落后量
//
// 落后超过它就重新对齐曲线，而不是把积压的请求一次性补发出去：
// 一次卡顿（GC、网络抖动）之后集中补发上千个请求会形成尖刺，
// 与「平稳到达率」的本意相悖
const rateLimiterMaxLag = time.Second

// NewRateLimiter 创建限流器，qps <= 0 时返回 nil 表示不限速
func NewRateLimiter(qps float64) *RateLimiter {
	if qps <= 0 {
		return nil
	}
	return &RateLimiter{
		interval: time.Duration(float64(time.Second) / qps),
	}
}

// NewStageRateLimiter 创建分阶段限流器
//
// 阶段全部无效（时长或速率非正）时返回 nil，退化为不限速，避免配置写错后
// 悄无声息地以 1 QPS 跑完一整轮
func NewStageRateLimiter(stages []config.Stage) *RateLimiter {
	valid := make([]config.Stage, 0, len(stages))
	var acc time.Duration
	bounds := make([]time.Duration, 0, len(stages))
	for _, s := range stages {
		if s.Duration <= 0 || s.TargetQPS <= 0 {
			continue
		}
		acc += s.Duration
		valid = append(valid, s)
		bounds = append(bounds, acc)
	}
	if len(valid) == 0 {
		return nil
	}
	return &RateLimiter{stages: valid, bounds: bounds}
}

// QPS 返回配置的目标速率（分阶段模式取峰值）
func (r *RateLimiter) QPS() float64 {
	if r == nil {
		return 0
	}
	if len(r.stages) > 0 {
		var peak float64
		for _, s := range r.stages {
			if s.TargetQPS > peak {
				peak = s.TargetQPS
			}
		}
		return peak
	}
	return float64(time.Second) / float64(r.interval)
}

// Wait 阻塞到允许发出下一个请求为止
//
// late 是本请求晚于计划发出时刻的情况：协调遗漏校正把它加回延迟，
// 口径同 wrk2 与 Gatling 的「按计划时刻计延迟」
// ok 为 false 表示等待期间 ctx 已取消nil 接收者直接放行，
// 使调用方无需在热路径上判空
func (r *RateLimiter) Wait(ctx context.Context) (late types.Lateness, ok bool) {
	if r == nil {
		return late, ctx.Err() == nil
	}

	r.mu.Lock()
	waitFor, late := r.scheduleLocked(time.Now())
	r.mu.Unlock()

	return late, waitCtx(ctx, waitFor)
}

// scheduleLocked 领取本次请求的发出时刻，返回还需等待的时长与晚于计划时刻的情况；调用方须持锁
//
// 重新对齐时游标前移，但晚到时长仍按原计划时刻算：那段时间请求确实被耽搁了
func (r *RateLimiter) scheduleLocked(now time.Time) (wait time.Duration, late types.Lateness) {
	if len(r.stages) == 0 {
		// 固定速率：以当下为起点，逐格推进
		if r.next.IsZero() {
			r.next = now
		}
		// 即使已经落后（next 远早于 now）也照常推进而不跳到 now：
		// 落后说明此前有请求被阻塞耽搁，补发这部分才能让长期平均速率回到目标值
		slot := r.next
		r.next = r.next.Add(r.interval)
		// 落后太多时重新对齐，否则一次长时间卡顿后会拼命补发造成尖刺；
		// 跳过的这些计划时刻就是少发的请求
		late.Step = r.interval
		if gap := now.Sub(r.next); gap > r.interval*10 {
			late.Missed = uint64(gap / r.interval)
			r.pace.Dropped += late.Missed
			r.next = now
		}
		late.Delay = max(now.Sub(slot), 0)
		r.recordLagLocked(now.Sub(slot), r.interval)
		return slot.Sub(now), late
	}

	// 分阶段：第 n 个请求的时刻由速率曲线积分反解得到
	//
	// 此前是「上一个时刻 + 当下速率对应的间隔」爬坡起点的速率为 0，
	// 兜底成 1 QPS 后游标立刻被推后一整秒，而这一秒内曲线早已爬到目标速率；
	// 实测 5s→10 QPS、5s→50 QPS 的两段配置，十秒里只发出了 10 个请求
	if r.start.IsZero() {
		r.start = now
	}
	r.issued++
	at := r.timeForRequest(float64(r.issued))
	slot := r.start.Add(time.Duration(at * float64(time.Second)))
	lag := now.Sub(slot)
	rate := r.qpsAt(now.Sub(r.start))
	if lag > rateLimiterMaxLag {
		// 重新对齐：把曲线起点前移到「此刻正好该发第 n 个请求」，
		// 随后按原曲线继续推进；曲线前移掉的这段时间里本该发的请求就是少发的
		late.Missed = uint64(lag.Seconds() * rate)
		r.pace.Dropped += late.Missed
		r.start = now.Add(-time.Duration(at * float64(time.Second)))
		slot = now
	}
	var interval time.Duration
	if rate > 0 {
		interval = time.Duration(float64(time.Second) / rate)
	}
	r.recordLagLocked(lag, interval)
	late.Delay, late.Step = max(lag, 0), interval
	return slot.Sub(now), late
}

// pacingJitter 晚于计划时刻但不超过它的放行算调度抖动，不计迟发
const pacingJitter = 2 * time.Millisecond

// recordLagLocked 记一次放行：晚于计划时刻超过一个发送间隔（至少 pacingJitter）记为迟发
func (r *RateLimiter) recordLagLocked(lag, interval time.Duration) {
	r.pace.Issued++
	if lag <= max(interval, pacingJitter) {
		return
	}
	r.pace.Late++
	r.pace.LagSumNs += uint64(lag)
	if uint64(lag) > r.pace.LagMaxNs {
		r.pace.LagMaxNs = uint64(lag)
	}
}

// Pacing 当前的发压记账
func (r *RateLimiter) Pacing() statistics.PacingSums {
	if r == nil {
		return statistics.PacingSums{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pace
}

// currentQPS 当下的目标速率：固定速率即配置值，分阶段按已过时长在曲线上取值
func (r *RateLimiter) currentQPS() float64 {
	if len(r.stages) == 0 {
		return r.QPS()
	}
	r.mu.Lock()
	start := r.start
	r.mu.Unlock()
	if start.IsZero() {
		return 0
	}
	return r.qpsAt(time.Since(start))
}

// addScaled 记下自动追加的 worker 数，随发压记账一起进报告
func (r *RateLimiter) addScaled(n uint64) {
	r.mu.Lock()
	r.pace.Scaled += n
	r.pace.WarmIssued, r.pace.WarmLate, r.pace.WarmDropped = r.pace.Issued, r.pace.Late, r.pace.Dropped
	r.mu.Unlock()
}

// Staged 是否分阶段爬坡
func (r *RateLimiter) Staged() bool { return r != nil && len(r.stages) > 0 }

// timeForRequest 返回第 n 个请求（从 1 开始）相对起点的发出时刻（秒）
//
// 第 n 个请求应发的时刻 T 满足 ∫₀ᵀ rate(t)dt = n：速率曲线是分段线性的，
// 逐段累计可发的请求数，再用一元二次方程在该段内反解出具体位置
func (r *RateLimiter) timeForRequest(n float64) float64 {
	if n <= 0 {
		return 0
	}

	cum := 0.0
	var prevBound time.Duration
	prevRate := 0.0
	for i, s := range r.stages {
		span := (r.bounds[i] - prevBound).Seconds()
		rate := s.TargetQPS
		if span <= 0 {
			prevBound, prevRate = r.bounds[i], rate
			continue
		}

		// 该段能发出的请求数：阶梯模式是矩形面积（整段恒定），线性模式是梯形面积
		if isStepStage(s) {
			segReqs := rate * span
			if n <= cum+segReqs {
				return prevBound.Seconds() + (n-cum)/rate
			}
			cum += segReqs
			prevBound, prevRate = r.bounds[i], rate
			continue
		}
		segReqs := (prevRate + rate) / 2 * span
		if n <= cum+segReqs {
			offset := solveLinearRamp(prevRate, rate, span, n-cum)
			return prevBound.Seconds() + offset
		}

		cum += segReqs
		prevBound, prevRate = r.bounds[i], rate
	}

	// 超出全部阶段后保持末阶段速率
	if prevRate <= 0 {
		return prevBound.Seconds()
	}
	return prevBound.Seconds() + (n-cum)/prevRate
}

// solveLinearRamp 在一段「速率由 from 线性变化到 to、跨度 span 秒」的区间内，
// 解出累计发出 q 个请求所需的时长（秒）
//
// 即解 ∫₀^d (from + k·x) dx = q，其中 k=(to-from)/span；
// 等价于 (k/2)d² + from·d - q = 0
func solveLinearRamp(from, to, span, q float64) float64 {
	if q <= 0 {
		return 0
	}
	k := (to - from) / span // 速率的变化率（QPS/秒）

	var d float64
	if math.Abs(k) < 1e-9 {
		if from <= 0 {
			return 0
		}
		d = q / from
	} else {
		// 取正根：(-from + sqrt(from² + 2kq)) / k
		disc := from*from + 2*k*q
		if disc < 0 {
			disc = 0
		}
		d = (-from + math.Sqrt(disc)) / k
	}

	if d < 0 {
		return 0
	}
	if d > span {
		return span
	}
	return d
}

// qpsAt 计算 elapsed 时刻的目标速率
//
// 第 i 阶段从上一阶段目标线性推进到本阶段目标；超出全部阶段后保持末阶段速率
func (r *RateLimiter) qpsAt(elapsed time.Duration) float64 {
	if elapsed <= 0 {
		return 0
	}
	prevBound := time.Duration(0)
	prevTarget := 0.0
	for i, s := range r.stages {
		if elapsed <= r.bounds[i] {
			if isStepStage(s) {
				return s.TargetQPS
			}
			span := s.Duration
			if span <= 0 {
				return s.TargetQPS
			}
			ratio := float64(elapsed-prevBound) / float64(span)
			return prevTarget + (s.TargetQPS-prevTarget)*ratio
		}
		prevBound = r.bounds[i]
		prevTarget = s.TargetQPS
	}
	return prevTarget
}

// isStepStage 是否为阶梯模式阶段（整段恒定速率）
func isStepStage(s config.Stage) bool {
	return strings.EqualFold(strings.TrimSpace(s.Mode), config.StageModeStep)
}
