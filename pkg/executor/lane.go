/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\executor\lane.go
 * @Description: 发压通道：一个调度器 + 一个限流器；多场景时每个场景一条，并行运行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// lane 一条发压通道
type lane struct {
	name      string        // 场景名；未配置场景时为空
	scheduler *Scheduler    // 本通道的 worker 调度
	limiter   *RateLimiter  // 本通道的到达率，未限速时为 nil
	start     time.Duration // 起压后多久开始
	duration  time.Duration // 持续多久，0 表示跟整轮一起结束
}

// laneSpec 构建一条通道需要的参数
type laneSpec struct {
	name        string
	apis        []config.APIConfig
	concurrency uint64
	requests    uint64
	targetQPS   float64
	stages      []config.Stage
	rampUp      time.Duration
	start       time.Duration
	duration    time.Duration
}

// laneSpecs 由配置得出全部通道：未配置场景时是顶层并发与速率组成的一条
func laneSpecs(cfg *config.Config) []laneSpec {
	if len(cfg.Scenarios) == 0 {
		spec := laneSpec{apis: cfg.APIs, concurrency: cfg.Concurrency, requests: cfg.Requests}
		if cfg.Advanced != nil {
			spec.targetQPS, spec.stages, spec.rampUp = cfg.Advanced.TargetQPS, cfg.Advanced.Stages, cfg.Advanced.RampUp
		}
		return []laneSpec{spec}
	}
	specs := make([]laneSpec, 0, len(cfg.Scenarios))
	for _, sc := range cfg.Scenarios {
		specs = append(specs, laneSpec{
			name: sc.Name, apis: cfg.ScenarioAPIs(sc), concurrency: sc.Concurrency,
			targetQPS: sc.TargetQPS, stages: sc.Stages, rampUp: sc.RampUp,
			start: sc.StartTime, duration: sc.Duration,
		})
	}
	return specs
}

// newLaneLimiter 通道的限流器：分阶段优先于固定速率，两者都没有时为 nil（热路径零成本）
func newLaneLimiter(spec laneSpec) *RateLimiter {
	if len(spec.stages) > 0 {
		return NewStageRateLimiter(spec.stages)
	}
	if spec.targetQPS > 0 {
		return NewRateLimiter(spec.targetQPS)
	}
	return nil
}

// buildLanes 为每条通道建调度器与限流器，共用连接池、中间件链、收集器与共享变量
func (e *Executor) buildLanes(csvSource *CSVSource) error {
	specs := laneSpecs(e.config)
	e.lanes = make([]*lane, 0, len(specs))
	for i, spec := range specs {
		// 接口选择器只看本通道的接口：拷一份配置换掉 apis，依赖解析也限定在场景内部
		laneCfg := *e.config
		laneCfg.APIs = spec.apis
		limiter := newLaneLimiter(spec)
		if limiter != nil {
			e.logger.InfoKV("🚦 限速已启用", "scenario", spec.name, "peak_qps", limiter.QPS(), "staged", limiter.Staged())
		}
		maxW := maxWorkers(e.config.Advanced)
		if len(specs) > 1 {
			// 自动扩并发的上限是整轮的：多场景下按本场景占整轮并发的比例分
			maxW = scaleWorkers(maxW, spec.concurrency, e.config.Concurrency)
		}
		sched := NewScheduler(SchedulerConfig{
			WorkerCount:         spec.concurrency,
			RequestPerWorker:    spec.requests,
			RampUpDuration:      spec.rampUp,
			ClientPool:          e.pool,
			Handler:             e.handler,
			Collector:           e.collector,
			APISelector:         CreateAPISelector(&laneCfg),
			VarResolver:         e.config.VarResolver,
			Logger:              e.logger,
			InjectTraceHeader:   e.config.Advanced == nil || !e.config.Advanced.DisableTraceHeader,
			RequestIDHeader:     requestIDHeader(e.config.Advanced),
			TraceCaptureHeaders: traceCaptureHeaders(e.config.Advanced),

			ThinkTime:  e.config.ThinkTime,
			CSVSource:  csvSource,
			Limiter:    limiter,
			Rendezvous: e.rendezvous,
			HTTPCache:  e.httpCache,
			MaxWorkers: maxW,
			Processors: e.processors,
			Scripts:    e.scripts,
			Token:      e.config.Token,
			Shared:     e.shared,
			Quiet:      i > 0,
		})
		e.lanes = append(e.lanes, &lane{name: spec.name, scheduler: sched, limiter: limiter, start: spec.start, duration: spec.duration})
	}
	if len(specs) > 1 {
		for _, l := range e.lanes {
			e.logger.InfoKV("🎬 场景", "name", l.name, "concurrency", l.scheduler.workerCount,
				"target_qps", l.limiter.QPS(), "start", l.start, "duration", l.duration)
		}
	}
	return nil
}

// scaleWorkers 按份额缩放并发上限；未设上限（不大于份额本身）时保持为 0
func scaleWorkers(limit, part, total uint64) uint64 {
	if limit == 0 || total == 0 {
		return 0
	}
	return max(part, limit*part/total)
}

// runLanes 并行运行全部通道：各自等到起始时刻、到自己的时长就停
//
// 单条通道到点停止是它自己的事，不算错误；整轮的取消（时长到、熔断、中断）原样返回
func (e *Executor) runLanes(ctx context.Context) error {
	if len(e.lanes) == 1 && e.lanes[0].start == 0 && e.lanes[0].duration == 0 {
		return e.lanes[0].scheduler.Run(ctx)
	}
	var wg sync.WaitGroup
	errs := make([]error, len(e.lanes))
	for i, l := range e.lanes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = l.run(ctx)
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.Join(errs...)
}

// run 运行一条通道
func (l *lane) run(ctx context.Context) error {
	if !waitCtx(ctx, l.start) {
		return nil
	}
	laneCtx := ctx
	if l.duration > 0 {
		var cancel context.CancelFunc
		laneCtx, cancel = context.WithTimeout(ctx, l.duration)
		defer cancel()
	}
	err := l.scheduler.Run(laneCtx)
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}

// activeWorkers 全部通道正在运行的 worker 数
func (e *Executor) activeWorkers() int64 {
	var n int64
	for _, l := range e.lanes {
		n += l.scheduler.ActiveWorkers()
	}
	return n
}

// pacing 发压记账来源：各通道限流器的记账相加，目标速率取各通道峰值之和；都未限速时为 nil
func (e *Executor) pacing() (func() statistics.PacingSums, float64, bool) {
	var limiters []*RateLimiter
	var qps float64
	staged := false
	for _, l := range e.lanes {
		if l.limiter != nil {
			limiters = append(limiters, l.limiter)
			qps += l.limiter.QPS()
			staged = staged || l.limiter.Staged()
		}
	}
	switch len(limiters) {
	case 0:
		return nil, 0, false
	case 1:
		return limiters[0].Pacing, qps, staged
	}
	return func() statistics.PacingSums {
		var sum statistics.PacingSums
		for _, l := range limiters {
			sum.Add(l.Pacing())
		}
		return sum
	}, qps, staged
}
