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
	"sync"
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

	thinkTime *config.ThinkTimeConfig // 全局思考时间
	csvSource *CSVSource              // CSV 数据源，全部 Worker 共享
	limiter   *RateLimiter            // 速率限流器，全部 Worker 共享

	processors *ProcessorRunner    // 前后置处理器执行器，全部 Worker 共享
	scripts    *ScriptRunner       // Lua 脚本钩子执行器，全部 Worker 共享
	token      *config.TokenConfig // 令牌续期配置，全部 Worker 共用
	shared     *SharedVars         // 跨 Worker 共享的变量表（后台保活写入）
}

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

	// Processors 前后置处理器执行器（可选，连接池由全部 Worker 共享）
	Processors *ProcessorRunner

	// Scripts Lua 脚本钩子执行器（可选，编译结果由全部 Worker 共享）
	Scripts *ScriptRunner

	// Token 令牌续期配置（可选，全部 Worker 共用同一份只读配置）
	Token *config.TokenConfig

	// Shared 跨 Worker 共享的变量表（可选，后台保活任务写入）
	Shared *SharedVars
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
		progress:         NewProgressTrackerWithCollector(totalRequests, cfg.Collector, cfg.WorkerCount, cfg.Logger),
		varResolver:      cfg.VarResolver,
		controller:       ctrl,
		logger:           cfg.Logger,

		injectTraceHeader: cfg.InjectTraceHeader,
		requestIDHeader:   cfg.RequestIDHeader,
		// 回捞器在此构造一次，所有 Worker 共享同一份只读实例
		traceCapture: newTraceCapture(cfg.TraceCaptureHeaders),

		thinkTime: cfg.ThinkTime,
		csvSource: cfg.CSVSource,
		limiter:   cfg.Limiter,

		processors: cfg.Processors,
		scripts:    cfg.Scripts,
		token:      cfg.Token,
		shared:     cfg.Shared,
	}
}

// Run 运行调度器
func (s *Scheduler) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	errChan := make(chan error, s.workerCount)

	// 启动进度跟踪
	progressCtx, cancelProgress := context.WithCancel(ctx)
	defer cancelProgress()
	go s.progress.Start(progressCtx)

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

		wg.Add(1)
		go func(workerID uint64) {
			defer wg.Done()

			if err := s.runWorker(ctx, workerID); err != nil {
				select {
				case errChan <- err:
				default:
				}
			}
		}(i)
	}

	// 等待所有worker完成
	wg.Wait()
	close(errChan)

	// 停止进度跟踪并关闭表格
	cancelProgress()
	s.progress.Complete()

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
	return func(ctx context.Context, req *Request) (*Response, error) {
		resp, err := handler(ctx, req)
		s.progress.Increment()
		return resp, err
	}
}
