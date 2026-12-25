/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 13:25:08
 * @FilePath: \go-stress\executor\executor.go
 * @Description: 压测执行器 - 核心编排器
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/constants"
	"github.com/kamalyes/go-stress/pkg/output"
	_ "github.com/kamalyes/go-stress/pkg/output/all" // 注册内置输出适配器
	"github.com/kamalyes/go-stress/pkg/protocol"
	_ "github.com/kamalyes/go-stress/pkg/scripting/all"      // 注册内置脚本引擎（lua/js/go/exec）
	_ "github.com/kamalyes/go-stress/pkg/scripting/function" // 注册脚本自定义函数运行时
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/kamalyes/go-toolbox/pkg/breaker"
)

// Executor 压测执行器（核心编排器）
// 职责：
// 1. 组装各个组件（连接池、中间件、调度器）
// 2. 编排整体压测流程
// 3. 生成最终报告
type Executor struct {
	config         *config.Config
	collector      *statistics.Collector
	scheduler      *Scheduler
	limiter        *RateLimiter // 定速/分阶段限流器，未定速时为 nil
	pool           *ClientPool
	realtimeServer *statistics.RealtimeServer
	logger         logger.ILogger

	// 结果投递（Kafka 等适配器）：窗口按秒投，明细按策略投
	outputSink    output.Sink
	runID         string
	outputSource  string
	emitWindows   bool
	emitLifecycle bool

	// processors 前后置处理器执行器（未配置处理器时 Enabled 为 false）
	processors *ProcessorRunner

	// scripts Lua 脚本钩子执行器（未配置脚本时 Enabled 为 false）
	scripts *ScriptRunner

	// shared 跨 Worker 共享的变量表（后台保活任务写入，请求侧读取）
	shared *SharedVars

	// handler 中间件链末端（熔断/重试/混沌 + 客户端），准备阶段复用同一条链路
	handler RequestHandler
	// middlewareClient 中间件链使用的客户端：请求实际由它发出，压测结束后统一关闭释放资源
	middlewareClient Client
	// csvSource CSV 数据源（准备阶段与主压测共用同一个游标）
	csvSource *CSVSource

	// ticker 后台保活任务（未配置 script.on_tick 时为 nil）
	ticker *ScriptTicker
}

// EnableOutput 启用结果投递
//
// 明细钩子挂在 Collector 上，热路径只做一次采样判断与入队；窗口由独立协程每秒聚合一次
// 分布式 Slave 只投明细（窗口由 Master 汇总后投），避免同一份窗口重复入库
func (e *Executor) EnableOutput(sink output.Sink, runID, source string, emitWindows, emitLifecycle bool) {
	if sink == nil {
		return
	}
	e.outputSink = sink
	e.runID = runID
	e.outputSource = source
	e.emitWindows = emitWindows
	e.emitLifecycle = emitLifecycle

	e.collector.SetDetailHook(func(r *statistics.RequestResult) {
		_ = output.EmitDetail(context.Background(), sink, source, runID, output.NodeID(), r)
	})
}

// emitWindowLoop 每秒投递一个窗口
func (e *Executor) emitWindowLoop(ctx context.Context, start time.Time, stop <-chan struct{}) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	builder := statistics.NewReportBuilder(e.collector)
	for {
		select {
		case <-ctx.Done():
			return
		case <-stop:
			return
		case <-ticker.C:
			report := builder.BuildSummary(time.Since(start))
			_ = output.EmitWindow(context.Background(), e.outputSink, e.runID,
				output.NodeID(), e.outputSource, output.WindowFromReport(report))
		}
	}
}

// NewExecutor 根据存储模式创建执行器（使用存储工厂）
func NewExecutor(cfg *config.Config, storageMode StorageMode, storagePath string, log logger.ILogger) (*Executor, error) {
	// 把日志器注入配置：依赖解析器等下游组件经 cfg.GetLogger() 取用，
	// 不注入的话任何带 depends_on/extractors 的配置都会在 nil 上调用而 panic
	cfg.SetLogger(log)

	// 先创建 Executor 实例
	e := &Executor{
		config: cfg,
		logger: log,
	}

	// 使用存储工厂创建存储
	factory := storage.NewStorageFactory(e.logger)

	storageConfig := &storage.StorageConfig{
		Type:   storageMode,
		Path:   storagePath,
		NodeID: "local",
	}

	strg, err := factory.CreateStorage(storageConfig)
	if err != nil {
		// 不静默降级为内存模式
		//
		// 存储模式是使用者显式选的，选 sqlite/badger 就是为了事后能查明细
		// 原先失败即降级并继续，于是「要了持久化、拿到一次成功的压测、
		// 数据一条没落盘」，退出码还是 0典型触发场景是 CGO_ENABLED=0 构建的
		// 二进制用 -storage sqlite：go-sqlite3 退化为 stub，建表必然失败
		return nil, fmt.Errorf("创建 %s 存储失败: %w（需要内存模式请显式指定 -storage memory；"+
			"sqlite 依赖 cgo，若二进制以 CGO_ENABLED=0 构建请改用 badger）", storageMode, err)
	}

	// 创建 Collector
	e.collector = statistics.NewCollector(strg, e.logger)

	// 设置运行模式
	e.collector.SetRunMode(e.config.RunMode)

	// 设置配置信息（用于报告显示）
	e.collector.SetConfig(
		string(e.config.Protocol),
		e.config.Concurrency,
		e.config.Requests,
	)
	e.collector.SetApdexThreshold(e.config.ApdexT)

	// 1. 创建客户端工厂
	clientFactory := e.createClientFactory()

	// 2. 创建连接池
	e.pool = NewClientPool(clientFactory)

	// 3. 构建中间件链
	handler, err := e.buildMiddlewareChain(clientFactory)
	if err != nil {
		return nil, fmt.Errorf("构建中间件链失败: %w", err)
	}
	e.handler = handler

	// 4. 创建API选择器（统一处理：CreateAPISelector 内部会判断单/多API）
	apiSelector := CreateAPISelector(e.config)

	apiCount := len(e.config.APIs)
	if apiCount == 0 {
		apiCount = 1 // 单API模式
	}
	e.logger.Info("📋 API配置: %d个", apiCount)

	// 5. 载入 CSV 数据源（整份读入，热路径上不做 IO）
	var csvSource *CSVSource
	if e.config.CSVData != nil {
		data, err := config.LoadCSVData(e.config.CSVData)
		if err != nil {
			return nil, fmt.Errorf("载入 CSV 数据源失败: %w", err)
		}
		csvSource = NewCSVSource(data)
		e.csvSource = csvSource
		e.logger.InfoKV("📑 CSV 数据源已载入",
			"path", e.config.CSVData.Path,
			"rows", csvSource.RowCount(),
			"shard_rows", csvSource.ShardRows(),
			"shard", fmt.Sprintf("%d/%d", csvSource.ShardIndex()+1, csvSource.ShardCount()),
			"variables", csvSource.Variables(),
			"sharing", string(csvSource.Sharing()),
			"recycle", csvSource.Recycle(),
			"bind_row", csvSource.BindRow(),
			"rotate_rows", csvSource.RotateRows())
	}

	// 6. 创建速率限流器（目标速率为 0 时返回 nil，热路径上零成本）
	//
	// 分阶段负载优先于固定速率：两者同时配置时以阶段为准，避免「写了 stages
	// 却因为残留 target_qps 而只按固定速率跑」这种静默行为
	var limiter *RateLimiter
	if e.config.Advanced != nil && len(e.config.Advanced.Stages) > 0 {
		limiter = NewStageRateLimiter(e.config.Advanced.Stages)
		if limiter != nil {
			e.logger.InfoKV("🚦 分阶段爬坡已启用",
				"stages", len(limiter.stages),
				"peak_qps", limiter.QPS(),
				"duration", e.config.Duration)
		}
	} else if e.config.Advanced != nil && e.config.Advanced.TargetQPS > 0 {
		limiter = NewRateLimiter(e.config.Advanced.TargetQPS)
		e.logger.InfoKV("🚦 定速压测已启用", "target_qps", limiter.QPS())
	}

	e.limiter = limiter
	e.bindPacing()

	// 7. 创建调度器
	var rampUp time.Duration
	if e.config.Advanced != nil {
		rampUp = e.config.Advanced.RampUp
	}

	// 前后置处理器：连接按名懒建，全部 Worker 共享
	e.processors = NewProcessorRunner(e.config, e.logger)
	if e.processors.Enabled() {
		e.logger.InfoKV("🔌 前后置处理器已启用",
			"pre", len(e.config.PreProcessors),
			"post", len(e.config.PostProcessors),
			"connections", len(e.config.Connections))
	}

	// 脚本钩子：启动时就编译，语法错误当场失败，而不是压测时每个请求失败一次
	e.scripts, err = NewScriptRunner(e.config, e.logger)
	if err != nil {
		return nil, fmt.Errorf("编译脚本失败: %w", err)
	}
	if e.scripts.Enabled() {
		e.logger.InfoKV("🪄 脚本钩子已启用",
			"request", e.config.Script != nil && e.config.Script.Request != "",
			"response", e.config.Script != nil && e.config.Script.Response != "")
	}

	// 跨 Worker 共享变量表：后台保活任务写入的值让所有 Worker 同时看见，
	// 否则 -c 个 Worker 会各自去换一次同一个会话
	e.shared = NewSharedVars(e.scripts.Statics())
	e.ticker = NewScriptTicker(e.scripts, e.shared, e.collector, e.logger)
	if e.ticker != nil {
		e.logger.InfoKV("🫀 脚本后台保活已启用",
			"interval", e.ticker.Interval(),
			"engine", e.config.Script.EngineName())
	}

	// 直接从 config 取变量解析器
	e.scheduler = NewScheduler(SchedulerConfig{
		WorkerCount:         e.config.Concurrency,
		RequestPerWorker:    e.config.Requests,
		RampUpDuration:      rampUp,
		ClientPool:          e.pool,
		Handler:             handler,
		Collector:           e.collector,
		APISelector:         apiSelector,
		VarResolver:         e.config.VarResolver,
		Controller:          nil, // 稍后设置
		Logger:              e.logger,
		InjectTraceHeader:   e.config.Advanced == nil || !e.config.Advanced.DisableTraceHeader,
		RequestIDHeader:     requestIDHeader(e.config.Advanced),
		TraceCaptureHeaders: traceCaptureHeaders(e.config.Advanced),

		ThinkTime:  e.config.ThinkTime,
		CSVSource:  csvSource,
		Limiter:    limiter,
		MaxWorkers: maxWorkers(e.config.Advanced),
		Processors: e.processors,
		Scripts:    e.scripts,
		Token:      e.config.Token,
		Shared:     e.shared,
	})
	e.collector.SetWorkersSource(e.scheduler.ActiveWorkers)
	// 连接层收发字节：时序在压测开始时以当下读数为基线，同进程之前的流量不算进来
	e.collector.SetNetSource(protocol.NetBytes)

	return e, nil
}

// createClientFactory 创建客户端工厂
func (e *Executor) createClientFactory() ClientFactory {
	return func() (Client, error) {
		// Debug 而非 Info：本闭包每个 worker 各调一次，-c 1000 时会刷出一千行同样的内容
		e.logger.Debugf("创建客户端: protocol=%s (type=%T)", e.config.Protocol, e.config.Protocol)
		switch e.config.Protocol {
		case ProtocolHTTP:
			return protocol.NewHTTPClient(e.config)
		case ProtocolGRPC:
			return protocol.NewGRPCClient(e.config)
		case ProtocolWebSocket:
			return protocol.NewWebSocketClient(e.config)
		case ProtocolKafka:
			return protocol.NewKafkaClient(e.config)
		case ProtocolRedis:
			return protocol.NewRedisClient(e.config)
		default:
			return nil, fmt.Errorf("不支持的协议: %s (type=%T, raw=%q)", e.config.Protocol, e.config.Protocol, string(e.config.Protocol))
		}
	}
}

// buildMiddlewareChain 构建中间件链
// 执行顺序：熔断器 -> 重试器 -> 验证器 -> 客户端
func (e *Executor) buildMiddlewareChain(factory ClientFactory) (RequestHandler, error) {
	// 创建临时客户端用于中间件
	client, err := factory()
	if err != nil {
		return nil, fmt.Errorf("创建客户端失败: %w", err)
	}
	e.middlewareClient = client

	chain := NewMiddlewareChain()

	// 1. 熔断器中间件（最外层）
	if e.config.Advanced != nil && e.config.Advanced.EnableBreaker {
		circuit := breaker.New("stress-test", breaker.Config{
			MaxFailures:       e.config.Advanced.MaxFailures,
			ResetTimeout:      e.config.Advanced.ResetTimeout,
			HalfOpenSuccesses: 2,
		})
		chain.Use(BreakerMiddleware(circuit))
	}

	// 2. 重试中间件
	//
	// 次数与间隔取自 advanced.max_retries / retry_interval；未配置时按 3 次、
	// 100ms 兜底 —— 开了 enable_retry 却拿到「一次都不重试」是此前的老毛病
	if e.config.Advanced != nil && e.config.Advanced.EnableRetry {
		maxRetries := e.config.Advanced.MaxRetries
		if maxRetries <= 0 {
			maxRetries = 3
		}
		retryInterval := e.config.Advanced.RetryInterval
		if retryInterval <= 0 {
			retryInterval = 100 * time.Millisecond
		}
		chain.Use(RetryMiddleware(maxRetries, retryInterval))
	}

	// 3. 混沌注入（紧贴客户端）
	//
	// 放在重试/熔断之后，使注入的延迟与失败先经过这些容错逻辑，观察系统能否兜住
	if e.config.Chaos.HasEffect() {
		chain.Use(ChaosMiddleware(e.config.Chaos))
		e.logger.InfoKV("🧨 混沌注入已启用",
			"latency", e.config.Chaos.Latency,
			"jitter", e.config.Chaos.Jitter,
			"error_rate", e.config.Chaos.ErrorRate,
			"drop_rate", e.config.Chaos.DropRate)
	}

	// 4. 构建处理器（客户端是最底层）
	//
	// 这里不再装验证中间件：验证统一由 Worker 执行
	//
	// 此前两条路径并存，而 DefaultConfig 总会给出一条顶层 verify（STATUS_CODE=200），
	// 于是 config.Verify 从不为 nil、中间件总被安装；同时 loader 又把这条顶层配置
	// 复制进每个未自带 verify 的 API，Worker 再跑一遍结果每个请求被验证两次，
	// 报告里出现两条一模一样的验证记录 —— 声明 1 条却显示 2 条
	//
	// 选 Worker 而非中间件作为唯一入口，是因为只有它拿得到：
	//   - 每个 API 各自的多条验证规则（中间件只有那一条全局配置）
	//   - 期望值里的变量替换结果（如 expect: "{{.token}}"）
	// 单 URL 模式也不会丢验证：CreateAPISelector 会把顶层 verify 带进合成的那个 API
	//
	// 代价：验证失败不再触发重试与熔断这对压测更正确 ——
	// 因断言不通过而重试会多发请求，报告里的请求数便不再是你要求的那个数
	handler := chain.Build(ClientMiddleware(client))

	return handler, nil
}

// Run 执行压测
func (e *Executor) Run(ctx context.Context) (report *statistics.Report, err error) {
	// 打印启动信息
	e.printStartInfo()

	// 中间件客户端（请求实际由它发出）随压测结束统一关闭，释放连接与共享生产者
	defer func() {
		if e.middlewareClient != nil {
			_ = e.middlewareClient.Close()
		}
	}()

	// 启动实时报告服务器
	e.startRealtimeServer()

	// 收尾清理：无论正常结束、按时长结束还是中断，都要把这一轮造出来的数据收拾掉
	// 放在这里（而不是成功返回前）是因为中断与出错时更需要清理现场；
	// 结果写进 report.Hook，让「有没有清干净」在报告里可见
	defer func() {
		if hookReport := e.RunHook(ctx); hookReport != nil && report != nil {
			report.Hook = hookReport
		}
	}()

	// 准备阶段：主压测前先跑一遍造数/预热链，产物经共享变量表交给全部 Worker
	//
	// 放在按时长的 ctx 生效之前：准备阶段该花多久就花多久，
	// 否则一次 30 秒的造数会把 duration: 60s 的压测吃掉一半
	if err := e.runSetup(ctx); err != nil {
		return nil, err
	}

	// 按时长压测：到点即取消 ctx，Worker 据此停止
	//
	// duration 字段此前只有校验与分布式协议读过，独立模式的执行器从不理它 ——
	// 配置文件里写 duration: 3s 会被完全忽略，跑的是默认的「每并发 1 个请求」
	if e.config.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.config.Duration)
		defer cancel()
	}

	startTime := time.Now()

	// 结果投递：运行开始事件与按秒窗口
	stopWindows := make(chan struct{})
	if e.outputSink != nil && e.emitLifecycle {
		_ = output.EmitRun(context.Background(), e.outputSink, output.TypeRunStarted,
			e.runID, output.NodeID(), e.outputSource, output.RunFromConfig(e.config))
	}
	if e.outputSink != nil && e.emitWindows {
		go e.emitWindowLoop(ctx, startTime, stopWindows)
	}

	// 启动秒级时序记录：每秒采样 QPS 与延迟百分位，供实时页与最终报告画时间轴曲线；
	// 用户中断（ctx 结束）时记录器自动补采并停止
	e.collector.StartTimeSeries(ctx)
	defer e.collector.StopTimeSeries() // 兜底：中断路径也要停

	// 后台保活任务：与整轮压测同生命周期
	//
	// 先起后停而不是交给 Scheduler：它是全局唯一的任务，不属于任何 Worker，
	// 也就不会随 Worker 的启停（ramp_up、CSV 取完）被反复创建
	stopTicker := e.ticker.Start(ctx)
	defer stopTicker()

	// 运行调度器
	err = e.scheduler.Run(ctx)
	// 先停保活任务：让共享变量表在停止的那一刻定稿，报告里的失败次数才是完整的
	stopTicker()
	close(stopWindows)

	totalDuration := time.Since(startTime)

	// 停止时序记录并补采最后一段，保证报告曲线完整到压测结束时刻（幂等，上面的 defer 再触发一次不会有副作用）
	e.collector.StopTimeSeries()

	// 标记测试完成（固定 QPS 计算时间）
	if e.realtimeServer != nil {
		e.realtimeServer.MarkCompleted()
	}

	// 清理资源
	e.pool.Close()
	// 处理器连接池跟压测同生命周期：跑完即释放，避免连接泄漏到进程尾部
	if e.processors != nil {
		_ = e.processors.Close()
	}

	// 生成报告（即使出错也要生成）- 使用 ReportBuilder
	builder := statistics.NewReportBuilder(e.collector)
	report = builder.BuildSummary(totalDuration)
	report.RunID = e.runID
	report.Execution = e.buildExecutionInfo(startTime, totalDuration)

	// 按时长压测到点结束：这是正常完成而非失败
	//
	// Worker 在 ctx 结束时返回 ctx.Err()，于是按时长跑完必然得到
	// DeadlineExceeded此前它落进「其他错误」分支，使一次正常的定时压测
	// 以 FATAL 收场，报告也不生成
	if err != nil && e.config.Duration > 0 && errors.Is(err, context.DeadlineExceeded) {
		e.logger.Infof("⏱️  已达到设定时长 %s，压测结束", e.config.Duration)
		err = nil
	}

	// 检查是否因为context取消而中断
	if err != nil {
		// 用户主动取消：不关闭实时服务器，返回当前报告
		if errors.Is(err, context.Canceled) {
			if cause := context.Cause(ctx); cause != nil && cause != context.Canceled { //nolint:errorlint // 只认「带了自定义 cause」
				e.logger.Warnf("⏹️  压测已中止：%v", cause)
			} else {
				e.logger.Warn("⚠️  压测已被用户中断")
			}
			e.logger.Info("📊 正在保存当前统计数据...")
			return report, fmt.Errorf("执行压测失败: %w", err)
		}
		// 其他错误，关闭服务器
		if e.realtimeServer != nil {
			e.realtimeServer.Stop()
		}
		return nil, fmt.Errorf("执行压测失败: %w", err)
	}

	e.logger.Info("✅ 压测完成!")
	// 只在服务器真的在跑时才这么说：它可能被 advanced.disable_realtime 关掉
	// 或启动失败，而无条件宣称「继续运行」会与前一行的关闭日志自相矛盾
	if e.realtimeServer != nil {
		e.logger.Info("📊 实时报告服务器继续运行，按 Ctrl+C 可停止并退出")
	}
	return report, nil
}

// buildExecutionInfo 汇总单机压测的 Worker 与运行配置信息
//
// [EN] Builds execution info (workers, target, runtime params) for standalone reports.
func (e *Executor) buildExecutionInfo(start time.Time, total time.Duration) *statistics.ExecutionInfo {
	cfg := e.config
	if cfg == nil {
		return nil
	}
	mode := "standalone"
	if e.collector != nil && e.collector.RunMode() != "" {
		mode = string(e.collector.RunMode())
	}
	info := &statistics.ExecutionInfo{
		Mode:          mode,
		BinaryVersion: constants.BuildVersion(),
		WorkerCount:   cfg.Concurrency,
		NodeCount:     1,
		WorkerID:      0,
		Target:        cfg.URL,
		APICount:      len(cfg.APIs),
		Timeout:       cfg.Timeout,
		StartedAt:     start,
		CompletedAt:   start.Add(total),
	}
	if info.Target == "" {
		info.Target = cfg.Host
	}
	if info.APICount == 0 && (info.Target != "" || cfg.Topic != "" || cfg.Command != "") {
		info.APICount = 1
	}
	if cfg.Advanced != nil {
		info.RampUp = cfg.Advanced.RampUp
	}
	return info
}

// printStartInfo 打印启动信息
func (e *Executor) printStartInfo() {
	e.logger.Info("🚀 开始压测...")
	e.logger.Info("📊 协议: %s", e.config.Protocol)
	e.logger.Info("🔢 并发数: %d", e.config.Concurrency)
	e.logger.Info("📈 每并发请求数: %d", e.config.Requests)
	e.logger.Info("⏱️  超时时间: %v", e.config.Timeout)
	if e.config.Advanced != nil && e.config.Advanced.RampUp > 0 {
		e.logger.Info("⏲️  渐进启动: %v", e.config.Advanced.RampUp)
	}
	e.logger.Info("")
}

// GetCollector 获取统计收集器
func (e *Executor) GetCollector() *statistics.Collector {
	return e.collector
}

// ReplaceCollector 替换 Collector（用于分布式模式重用 Collector）
func (e *Executor) ReplaceCollector(collector *statistics.Collector) {
	e.collector = collector
	// 更新 Scheduler 的 Collector
	if e.scheduler != nil {
		e.scheduler.collector = collector
	}
	// 记账来源挂在收集器上：换了收集器要重新挂，否则 Slave 永远读不到限流器
	e.bindPacing()
}

// bindPacing 把限流器的发压记账与活跃并发接到当前收集器
//
// Slave 的收集器跨任务复用：未定速的任务必须清掉上一个任务的记账来源
func (e *Executor) bindPacing() {
	if e.scheduler != nil {
		e.collector.SetWorkersSource(e.scheduler.ActiveWorkers)
	}
	if e.limiter != nil {
		e.collector.SetPacingSource(e.limiter.Pacing, e.limiter.QPS(), e.limiter.Staged())
		return
	}
	e.collector.SetPacingSource(nil, 0, false)
}

// GetRealtimeServer 获取实时报告服务器
func (e *Executor) GetRealtimeServer() *statistics.RealtimeServer {
	return e.realtimeServer
}

// startRealtimeServer 启动实时报告服务器
//
// advanced.disable_realtime 为真时整段跳过：CI 与批量跑并不需要它占端口，
// 而此前它总是启动且无从关闭，示例配置里的 realtime.enabled 写了也不生效
func (e *Executor) startRealtimeServer() {
	if e.config.Advanced != nil && e.config.Advanced.DisableRealtime {
		e.logger.Debug("实时报告服务器已按配置关闭")
		return
	}

	port := 8088 // 默认端口
	if e.config.Advanced != nil && e.config.Advanced.RealtimePort > 0 {
		port = e.config.Advanced.RealtimePort
	}

	server := statistics.NewRealtimeServer(e.collector, port, e.logger)
	if err := server.Start(); err != nil {
		e.logger.Warnf("⚠️  启动实时报告服务器失败: %v", err)
		// 启动失败时不保留引用，避免后续误操作
		e.realtimeServer = nil
		return
	}

	e.realtimeServer = server
	// 将 RealtimeServer 设置为控制器
	e.scheduler.controller = server

	realtimeURL := fmt.Sprintf("http://localhost:%d", port)
	e.logger.Info("🌐 实时监控地址: %s", realtimeURL)
	go e.openBrowser(realtimeURL)
}

// openBrowser 在默认浏览器中打开URL
func (e *Executor) openBrowser(url string) {
	var err error
	switch runtime.GOOS {
	case "linux":
		err = exec.Command("xdg-open", url).Start()
	case "windows":
		err = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		err = exec.Command("open", url).Start()
	default:
		err = fmt.Errorf("不支持的操作系统: %s", runtime.GOOS)
	}
	if err != nil {
		e.logger.Debugf("自动打开浏览器失败: %v", err)
	}
}

// requestIDHeader 取请求 ID 头名
//
// 配置省略时给默认的 X-Request-Id，填 "-" 表示不带与 DisableTraceHeader
// 取同一个开关：关掉 trace 头的场景（逐字节复现原始请求）同样不该多带这个
func requestIDHeader(adv *config.AdvancedConfig) string {
	if adv == nil {
		return HeaderRequestID
	}
	switch strings.TrimSpace(adv.RequestIDHeader) {
	case "":
		return HeaderRequestID
	case DisableMarker:
		return ""
	default:
		return strings.TrimSpace(adv.RequestIDHeader)
	}
}

// traceCaptureHeaders 取从响应头回捞的字段列表，nil 表示用内置默认列表
func traceCaptureHeaders(adv *config.AdvancedConfig) []string {
	if adv == nil {
		return nil
	}
	return adv.TraceCaptureHeaders
}

// maxWorkers 定速压测自动扩并发的上限，未配置时为 0
func maxWorkers(a *config.AdvancedConfig) uint64 {
	if a == nil {
		return 0
	}
	return a.MaxConcurrency
}
