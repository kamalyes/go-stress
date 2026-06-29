/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 12:00:00
 * @FilePath: \go-stress\executor\scheduler.go
 * @Description: Worker调度器
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// Scheduler Worker调度器
type Scheduler struct {
	workerCount      uint64
	requestPerWorker uint64
	rampUpDuration   time.Duration
	clientPool       *ClientPool
	handler          RequestHandler
	collector        *statistics.Collector
	apiSelector      APISelector // API选择器（统一入口）
	progress         *ProgressTracker
	varResolver      *config.VariableResolver // 变量解析器
	controller       Controller               // 控制器
	logger           logger.ILogger

	injectTraceHeader bool          // 是否向请求注入 traceparent 头
	requestIDHeader   string        // 请求 ID 头名，空串表示不带
	traceCapture      *traceCapture // 响应头追踪 ID 回捞器（全部 Worker 共享）

	thinkTime  *config.ThinkTimeConfig // 全局思考时间
	csvSource  *CSVSource              // CSV 数据源，全部 Worker 共享
	limiter    *RateLimiter            // 速率限流器，全部 Worker 共享
	rendezvous *Rendezvous             // 集合点，全部 Worker 共享
	httpCache  *HTTPCacheLedger        // HTTP 缓存记账，全部 Worker 共享
	// maxWorkers 定速时自动扩并发的上限；不大于 workerCount 时不扩
	maxWorkers uint64

	processors *ProcessorRunner    // 前后置处理器执行器，全部 Worker 共享
	scripts    *ScriptRunner       // Lua 脚本钩子执行器，全部 Worker 共享
	token      *config.TokenConfig // 令牌续期配置，全部 Worker 共用
	shared     *SharedVars         // 跨 Worker 共享的变量表（后台保活写入）

	// alive 正在运行的 worker 数：ramp-up 逐个起、自动加并发追加、跑完退出都会变，趋势图按秒采样
	alive atomic.Int64
}

// ActiveWorkers 正在运行的 worker 数
func (s *Scheduler) ActiveWorkers() int64 { return s.alive.Load() }

// SchedulerConfig 调度器配置
type SchedulerConfig struct {
	WorkerCount      uint64
	RequestPerWorker uint64
	RampUpDuration   time.Duration
	ClientPool       *ClientPool
	Handler          RequestHandler
	Collector        *statistics.Collector
	APISelector      APISelector              // API选择器（必需）
	VarResolver      *config.VariableResolver // 变量解析器
	Controller       Controller               // 控制器（可选）
	Logger           logger.ILogger

	InjectTraceHeader   bool     // 是否向请求注入 traceparent 头
	RequestIDHeader     string   // 请求 ID 头名，空串表示不带
	TraceCaptureHeaders []string // 从响应头回捞的追踪字段（空则取默认列表）

	ThinkTime *config.ThinkTimeConfig // 全局思考时间（可选）
	CSVSource *CSVSource              // CSV 数据源（可选）
	Limiter   *RateLimiter            // 速率限流器（可选）
	// Rendezvous 集合点（可选，全部通道共用一份）
	Rendezvous *Rendezvous
	// HTTPCache HTTP 缓存记账（可选，全部通道共用一份）
	HTTPCache *HTTPCacheLedger
	// MaxWorkers 定速时自动扩并发的上限（可选，需同时给 Limiter 且按时长压测）
	MaxWorkers uint64

	// Processors 前后置处理器执行器（可选，连接池由全部 Worker 共享）
	Processors *ProcessorRunner

	// Scripts Lua 脚本钩子执行器（可选，编译结果由全部 Worker 共享）
	Scripts *ScriptRunner

	// Token 令牌续期配置（可选，全部 Worker 共用同一份只读配置）
	Token *config.TokenConfig

	// Shared 跨 Worker 共享的变量表（可选，后台保活任务写入）
	Shared *SharedVars

	// Quiet 不打印进度：多场景时只由第一个场景打印，各场景的进度都读同一个收集器，打多份是重复的
	Quiet bool
}

// NewScheduler 创建调度器
func NewScheduler(cfg SchedulerConfig) *Scheduler {
	totalRequests := cfg.WorkerCount * cfg.RequestPerWorker
	ctrl := cfg.Controller
	if ctrl == nil {
		ctrl = &NoOpController{}
	}
	return &Scheduler{
		workerCount:      cfg.WorkerCount,
		requestPerWorker: cfg.RequestPerWorker,
		rampUpDuration:   cfg.RampUpDuration,
		clientPool:       cfg.ClientPool,
		handler:          cfg.Handler,
		collector:        cfg.Collector,
		apiSelector:      cfg.APISelector,
		progress:         progressOf(cfg, totalRequests),
		varResolver:      cfg.VarResolver,
		controller:       ctrl,
		logger:           cfg.Logger,

		injectTraceHeader: cfg.InjectTraceHeader,
		requestIDHeader:   cfg.RequestIDHeader,
		// 回捞器在此构造一次，所有 Worker 共享同一份只读实例
		traceCapture: newTraceCapture(cfg.TraceCaptureHeaders),

		thinkTime:  cfg.ThinkTime,
		csvSource:  cfg.CSVSource,
		limiter:    cfg.Limiter,
		rendezvous: cfg.Rendezvous,
		httpCache:  cfg.HTTPCache,
		maxWorkers: cfg.MaxWorkers,

		processors: cfg.Processors,
		scripts:    cfg.Scripts,
		token:      cfg.Token,
		shared:     cfg.Shared,
	}
}

// progressOf 进度跟踪器；静默的调度器不跟踪
func progressOf(cfg SchedulerConfig, totalRequests uint64) *ProgressTracker {
	if cfg.Quiet {
		return nil
	}
	return NewProgressTrackerWithCollector(totalRequests, cfg.Collector, cfg.WorkerCount, cfg.Logger)
}

// Run 运行调度器
func (s *Scheduler) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	errChan := make(chan error, s.maxWorkerCount())
	spawn := func(workerID uint64) {
		wg.Add(1)
		s.alive.Add(1)
		go func() {
			defer wg.Done()
			defer s.alive.Add(-1)
			if err := s.runWorker(ctx, workerID); err != nil {
				select {
				case errChan <- err:
				default:
				}
			}
		}()
	}

	// 启动进度跟踪
	progressCtx, cancelProgress := context.WithCancel(ctx)
	defer cancelProgress()
	if s.progress != nil {
		go s.progress.Start(progressCtx)
	}

	// 启动workers
	launchStart := time.Now()
launchLoop:
	for i := uint64(0); i < s.workerCount; i++ {
		if ctx.Err() != nil {
			break
		}
		// 按统一起点分配启动时间，避免每轮累加等待放大 ramp_up
		if s.rampUpDuration > 0 {
			offset := time.Duration(float64(s.rampUpDuration) / float64(s.workerCount) * float64(i))
			if !waitCtx(ctx, time.Until(launchStart.Add(offset))) {
				break launchLoop
			}
		}
		if ctx.Err() != nil {
			break
		}

		spawn(i)
	}

	// 自动扩并发在全部起始 worker 就位后才开始：ramp-up 期间的迟发是爬坡本身造成的
	if s.autoscaleEnabled() && ctx.Err() == nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.autoscale(ctx, spawn, s.alive.Load)
		}()
	}

	// 等待所有worker完成
	wg.Wait()
	close(errChan)

	// 停止进度跟踪并关闭表格
	cancelProgress()
	if s.progress != nil {
		s.progress.Complete()
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	// 检查是否有错误
	for err := range errChan {
		if err != nil {
			return err
		}
	}

	return nil
}

// runWorker 运行单个worker
func (s *Scheduler) runWorker(ctx context.Context, workerID uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// 从连接池获取客户端
	client, err := s.clientPool.Get()
	if err != nil {
		s.logger.Errorf("❌ Worker %d: 获取客户端失败: %v", workerID, err)
		return err
	}
	defer s.clientPool.Put(client)

	// 创建worker，传递变量解析器和控制器
	worker := NewWorker(WorkerConfig{
		ID:          workerID,
		Client:      client,
		Handler:     s.wrapHandlerWithProgress(s.handler),
		Collector:   s.collector,
		ReqCount:    s.requestPerWorker,
		APISelector: s.apiSelector,
		Controller:  s.controller,
		Logger:      s.logger,

		InjectTraceHeader: s.injectTraceHeader,
		RequestIDHeader:   s.requestIDHeader,
		TraceCapture:      s.traceCapture,

		ThinkTime:  s.thinkTime,
		CSVSource:  s.csvSource,
		Limiter:    s.limiter,
		Rendezvous: s.rendezvous,
		HTTPCache:  s.httpCache,
		Processors: s.processors,
		Scripts:    s.scripts,
		Token:      s.token,
		Shared:     s.shared,
	}, s.varResolver)

	// 运行worker
	return worker.Run(ctx)
}

// wrapHandlerWithProgress 包装处理器以跟踪进度
func (s *Scheduler) wrapHandlerWithProgress(handler RequestHandler) RequestHandler {
	if s.progress == nil {
		return handler
	}
	return func(ctx context.Context, req *Request) (*Response, error) {
		resp, err := handler(ctx, req)
		s.progress.Increment()
		return resp, err
	}
}

// autoscaleInterval 自动扩并发的检查周期
const autoscaleInterval = 500 * time.Millisecond

// autoscaleEnabled 定速、按时长压测且上限大于起始并发时才自动扩
//
// 按次数压测时每个 worker 跑固定请求数，加 worker 会改变总请求量，因此不扩
func (s *Scheduler) autoscaleEnabled() bool {
	return s.limiter != nil && s.requestPerWorker == 0 && s.maxWorkers > s.workerCount
}

// maxWorkerCount 本轮最多可能同时存在的 worker 数
func (s *Scheduler) maxWorkerCount() uint64 {
	if s.autoscaleEnabled() {
		return s.maxWorkers
	}
	return s.workerCount
}

// autoscale 周期检查发压记账：本周期出现少发或迟发超过 5% 就追加 worker
//
// 追加量按「目标速率 / 实际放行速率」推算所需 worker 数并留两成余量，一轮就能大致追上；
// 单轮最多翻四倍，防止实际速率极低时一次起出成千上万个 worker
// worker 只增不减：速率回落时多出的 worker 只是在限流器上等待，几乎不占资源
// alive 归零说明 worker 都已退出（出错或任务结束），此时停止，避免在 Run 返回后再起 worker
func (s *Scheduler) autoscale(ctx context.Context, spawn func(uint64), alive func() int64) {
	ticker := time.NewTicker(autoscaleInterval)
	defer ticker.Stop()

	workers := s.workerCount
	prev := s.limiter.Pacing()
	for workers < s.maxWorkers {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if alive() == 0 {
			return
		}
		cur := s.limiter.Pacing()
		delta := cur.Sub(prev)
		prev = cur
		if !behindSchedule(delta) {
			continue
		}
		want := workersNeeded(workers, s.limiter.currentQPS(), float64(delta.Issued)/autoscaleInterval.Seconds())
		add := min(max(want, workers+1), s.maxWorkers) - workers
		for i := uint64(0); i < add; i++ {
			spawn(workers + i)
		}
		workers += add
		s.limiter.addScaled(add)
		s.logger.InfoKV("📈 发压跟不上目标速率，自动加并发",
			"added", add, "workers", workers, "max", s.maxWorkers,
			"late", delta.Late, "dropped", delta.Dropped, "issued", delta.Issued)
	}
}

// workersNeeded 按速率比例推算追上目标所需的 worker 数（含两成余量，单轮至多翻四倍）
func workersNeeded(workers uint64, target, achieved float64) uint64 {
	limit := workers * 4
	if achieved <= 0 || target <= 0 {
		return limit
	}
	need := uint64(math.Ceil(float64(workers) * target / achieved * 1.2))
	return min(need, limit)
}

// behindSchedule 一个周期内有少发，或迟发占放行的 5% 以上
func behindSchedule(d statistics.PacingSums) bool {
	return d.Issued > 0 && (d.Dropped > 0 || d.Late*20 > d.Issued)
}
