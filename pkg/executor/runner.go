/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 00:00:00
 * @FilePath: \go-stress\executor\runner.go
 * @Description: 通用任务执行器 - 支持独立模式和分布式模式
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/output"
	_ "github.com/kamalyes/go-stress/pkg/output/all" // 注册内置输出适配器
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// RunOptions 任务执行选项（通用，支持独立模式和分布式模式）
type RunOptions struct {
	// === 配置来源（三选一） ===
	ConfigFile string                // 配置文件路径
	CurlFile   string                // curl 文件路径
	JMXFile    string                // JMeter .jmx 脚本路径
	HARFile    string                // 浏览器 HAR 录制文件路径
	JMXLossy   bool                  // 允许 .jmx 中存在会改变负载的丢失项
	ConfigFunc func() *config.Config // 从命令行构建配置的函数

	// === 运行时参数 ===
	Concurrency uint64        // 并发数（可覆盖配置文件）
	Requests    uint64        // 请求数（可覆盖配置文件）
	Timeout     time.Duration // 超时时间（可覆盖配置文件）
	Duration    time.Duration // 压测持续时间，非零时优先于 Requests

	// RealtimePort 实时报告端口（可覆盖配置文件里的 advanced.realtime_port）
	//
	// -realtime-port 此前只在 Slave 启动时生效，单机模式下写了也不起作用：
	// 端口永远取 8088，被占用时只能报错退出
	RealtimePort int

	// Environment 选中的环境名，覆盖配置文件里的 environment
	Environment string

	// OutputURLs 结果投递的 -out 简写：kafka:// influxdb:// otel://
	OutputURLs []string

	// TaskID 分布式任务 ID；由 Slave 从 Master 下发的 SubTask 传入，
	// 用作结果投递的 run_id，保证同一任务在多节点上的数据可归并
	TaskID string
	// NodeID 结果投递的节点标识；Slave 传自己的 slave-id，同机多个 Slave 才分得开，留空用主机名
	NodeID string

	// === 存储配置 ===
	StorageMode  StorageMode // 存储模式
	ReportPrefix string      // 报告文件前缀
	MaxMemory    string      // 内存阈值
	// BaselinePath 基线报告路径（上一轮的 report.json），非空时输出对比表
	BaselinePath string

	// === 日志配置 ===
	Logger logger.ILogger // 日志器

	// === 分布式模式专用 ===
	IsDistributed     bool                  // 是否为分布式模式
	ExternalContext   context.Context       // 外部传入的 context（用于 Slave 控制）
	ExternalCollector *statistics.Collector // 外部 Collector（Slave 模式使用）
	NoReport          bool                  // 不生成报告文件（Slave 模式与 -no-report 使用）
	NoPrint           bool                  // 不打印报告（Slave 模式与 -no-print 使用）
	NoWait            bool                  // 不等待退出（Slave 模式与 -no-wait 使用）
}

// RunResult 任务执行结果
type RunResult struct {
	Report   *statistics.Report
	Executor *Executor
	Error    error

	// ThresholdFailed 达标线是否未通过，供上层决定退出码
	ThresholdFailed bool
}

// RunTask 执行压测任务（使用策略模式，消除分支判断）
func RunTask(opts RunOptions) *RunResult {
	result := &RunResult{}

	// 运行开始即定下运行 ID 与报告目录：存储与报告共用这一个目录
	localRunID := output.NewRunID()
	runID := opts.TaskID
	if runID == "" {
		runID = localRunID
	}
	reportDir := reportDirOf(opts.ReportPrefix, localRunID)

	// === 0. 创建运行策略（策略模式：消除分支判断） ===
	var strategy RunStrategy
	if opts.IsDistributed {
		strategy = NewDistributedStrategy(opts.ExternalContext)
	} else {
		strategy = NewStandaloneStrategy(
			opts.Logger,
			reportDir,
			opts.NoPrint,
			opts.NoReport,
			opts.NoWait,
			opts.BaselinePath,
		)
	}

	// === 1. 加载配置 ===
	cfg, err := loadConfig(opts)
	if err != nil {
		result.Error = err
		return result
	}

	// === 1.5 分阶段负载：总时长由各阶段之和决定 ===
	//
	// 必须在 validateConfig 之前折算：阶段模式下 Requests 为 0，
	// 校验依赖 Duration 非零才放行
	applyStages(cfg, opts)

	// === 1.6 存储模式：配置文件可指定，命令行显式给出时优先 ===
	//
	// 命令行的 -storage 默认值是 memory，无法与「用户显式要求 memory」区分，
	// 故由调用方只在显式指定时传值（与 -c / -n 同一套办法，见 applyOverrides）
	if opts.StorageMode == "" {
		opts.StorageMode = StorageMode(cfg.Storage)
	}
	if opts.StorageMode == "" {
		opts.StorageMode = StorageModeMemory
	}

	// === 2. 验证配置 ===
	// 多场景的并发与时长汇总到顶层：配置也可能不经加载器直接传进来（MCP、测试），这里再落一次，重复调用结果不变
	if err := cfg.ApplyScenarios(); err != nil {
		result.Error = fmt.Errorf("配置验证失败: %w", err)
		return result
	}
	if err := cfg.ApplyRendezvous(); err != nil {
		result.Error = fmt.Errorf("配置验证失败: %w", err)
		return result
	}
	if err := cfg.ApplyNetwork(); err != nil {
		result.Error = fmt.Errorf("配置验证失败: %w", err)
		return result
	}
	if err := cfg.ApplyResources(); err != nil {
		result.Error = fmt.Errorf("配置验证失败: %w", err)
		return result
	}
	if err := cfg.ApplyHTTPCache(); err != nil {
		result.Error = fmt.Errorf("配置验证失败: %w", err)
		return result
	}
	if err := validateConfig(cfg); err != nil {
		result.Error = fmt.Errorf("配置验证失败: %w", err)
		return result
	}

	// === 3. 准备存储路径 ===
	storagePath, err := prepareStoragePath(opts, reportDir)
	if err != nil {
		result.Error = err
		return result
	}

	// === 4. 创建执行器 ===
	exec, err := NewExecutor(cfg, opts.StorageMode, storagePath, opts.Logger)
	if err != nil {
		result.Error = fmt.Errorf("创建执行器失败: %w", err)
		return result
	}
	result.Executor = exec

	// 存储层是异步批量写入：任何提前返回（解析 -out 失败、初始化投递失败、
	// 压测执行报错）都必须关闭，否则攒在通道里的明细不会落盘，sqlite 还会留下
	// 未合并的 WALClose 幂等，正常路径在步骤 8.1 已提前关过一次
	//
	// 只关本轮自建的 Collector：Slave 模式传入的是 Slave 长生命周期持用的实例，
	// 跨任务复用，关掉之后后续任务的明细会被存储层静默丢弃
	if opts.ExternalCollector == nil {
		defer func() {
			if err := exec.GetCollector().Close(); err != nil {
				opts.Logger.Warnf("⚠️  关闭存储失败: %v", err)
			}
		}()
	}

	// 如果提供了外部 Collector，替换掉
	if opts.ExternalCollector != nil {
		exec.ReplaceCollector(opts.ExternalCollector)
	}

	// === 4.5 结果投递（Kafka 等适配器） ===
	nodeID := opts.NodeID
	if nodeID == "" {
		nodeID = output.NodeID()
	}
	for _, raw := range opts.OutputURLs {
		oc, err := config.ParseOutputURL(raw)
		if err != nil {
			result.Error = fmt.Errorf("解析 -out 失败: %w", err)
			return result
		}
		cfg.Outputs = append(cfg.Outputs, *oc)
	}
	sink, err := output.Open(cfg.Outputs, opts.Logger)
	if err != nil {
		result.Error = fmt.Errorf("初始化结果投递失败: %w", err)
		return result
	}
	outputSource := "standalone"
	if opts.IsDistributed {
		outputSource = "slave"
	}

	// finishOutput 投递结束事件并排空；defer 兜底，正常路径提前调用一次
	var report *statistics.Report
	finishOutput := func() {
		if sink == nil {
			return
		}
		if report != nil {
			_ = output.EmitRun(context.Background(), sink, output.TypeRunFinished,
				runID, nodeID, outputSource, output.RunFromReport(report))
		}
		closeCtx, cancelClose := context.WithTimeout(context.Background(), 5*time.Second)
		if err := sink.Close(closeCtx); err != nil {
			opts.Logger.Warnf("⚠️  排空结果投递失败: %v", err)
		}
		cancelClose()
		st := sink.Stats()
		opts.Logger.InfoKV("📤 结果投递结束",
			"sink", sink.Name(), "produced", st.Produced, "failed", st.Failed, "dropped", st.Dropped)
		sink = nil
	}

	if sink != nil {
		// 分布式 Slave 只投明细：窗口由 Master 汇总后统一投递，避免重复
		exec.EnableOutput(sink, runID, nodeID, outputSource, !opts.IsDistributed, !opts.IsDistributed)
		opts.Logger.InfoKV("📤 结果投递已启用", "sink", sink.Name(), "run_id", runID, "source", outputSource)
		defer finishOutput()
	}

	// === 5. 准备执行上下文（策略决定） ===
	ctx, cancel, sigCh := strategy.PrepareContext(context.Background())
	defer cancel()

	// 确保程序退出前关闭实时报告服务器
	defer func() {
		if exec.GetRealtimeServer() != nil {
			if err := exec.GetRealtimeServer().Stop(); err != nil {
				opts.Logger.Warnf("⚠️  关闭实时报告服务器失败: %v", err)
			}
		}
	}()

	// === 6. 启动内存监控 ===
	if opts.MaxMemory != "" {
		if err := startMemoryMonitor(ctx, opts.MaxMemory, cancel, opts.Logger); err != nil {
			opts.Logger.Warnf("⚠️  %v", err)
		}
	}

	// === 6.5 阈值熔断与破坏点（仅单机；分布式由 Master 用全局聚合数据统一判定） ===
	var abortInfo atomic.Pointer[statistics.AbortInfo]
	var breakInfo atomic.Pointer[statistics.BreakpointResult]
	if (cfg.AbortActive() || cfg.BreakpointActive()) && !opts.IsDistributed {
		// 带 cause 取消：执行器据此把收尾日志写成「已熔断 / 已到破坏点」而不是「用户中断」
		stopCtx, cancelCause := context.WithCancelCause(ctx)
		defer cancelCause(nil)
		ctx = stopCtx
		if cfg.AbortActive() {
			go watchAbort(ctx, cfg, exec.GetCollector(), func() { cancelCause(statistics.ErrAborted) }, &abortInfo, opts.Logger)
		}
		if cfg.BreakpointActive() {
			go watchBreakpoint(ctx, cfg.Breakpoint.Spec(), exec.GetCollector(), func() { cancelCause(statistics.ErrBreakpoint) }, &breakInfo, opts.Logger)
		}
	}

	// === 7. 执行压测 ===
	report, err = exec.Run(ctx)
	result.Report = report
	if report != nil {
		report.RunID = runID
	}
	aborted := abortInfo.Load()
	if aborted != nil && report != nil {
		report.Aborted = aborted
	}
	broke := breakInfo.Load()
	if cfg.BreakpointActive() && report != nil && !opts.IsDistributed {
		report.SetBreakpoint(cfg.Breakpoint.Spec(), broke)
	}
	if report != nil && !opts.IsDistributed {
		report.Scenarios = statistics.BuildScenarioResults(cfg.ScenarioSpecs(), report.APIStats, report.TotalTime.Seconds())
	}

	if err != nil {
		// 如果是用户中断或阈值熔断（context canceled），不视为执行错误；
		// 熔断的结论由下面的达标线判定给出（进程以 99 退出）
		if errors.Is(err, context.Canceled) && (aborted != nil || broke != nil) {
			// 熔断与破坏点的原因已在触发时打印过，这里不重复
		} else if errors.Is(err, context.Canceled) {
			opts.Logger.Warn("⚠️  用户已中断压测")
		} else {
			result.Error = fmt.Errorf("压测执行失败: %w", err)
			notifyRun(cfg, nil, result.Error, opts.Logger)
			return result
		}
	}

	// === 7.5 关联被测服务指标 ===
	//
	// 放在导出之前，报告页、交付文档与 AI 分析才能看到；也要先于达标线，server{metric=...} 依赖它
	// 用独立的超时上下文：用户中断压测时 ctx 已取消，但压过的那段指标仍然值得拉回来对照
	if cfg.Monitor != nil && report != nil && !opts.IsDistributed {
		mctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		report.TargetMetrics = statistics.CollectTargetMetrics(mctx, cfg.Monitor.Source(), report)
		cancel()
	}

	// === 7.6 评估达标线与目标闸门 ===
	//
	// 必须在后处理之前完成：报告导出与 JUnit 都依赖这份结论，
	// 放到后面会导致「终端判红、报告里却没有达标线」的口径分家
	//
	// [EN] Evaluate thresholds before post-processing so exported reports and JUnit share the verdict.
	// 分布式下每个 Slave 只看得到自己那一份流量，达标线由 Master 用汇总数据统一判定，
	// 这里再判一次会让某个节点凭局部数据把整个任务标成失败
	if len(cfg.Thresholds) > 0 && report != nil && !opts.IsDistributed {
		results := statistics.EvaluateThresholds(cfg.Thresholds, report)
		report.Thresholds = results
		report.Goal = statistics.BuildGoalResult(results)
	}

	// === 8. 执行后处理（策略决定：打印报告、保存文件等） ===
	if err := strategy.AfterExecution(exec, report); err != nil {
		opts.Logger.Warnf("⚠️  后处理失败: %v", err)
	}

	// === 8.1 关闭收集器/存储（幂等） ===
	//
	// 存储层是异步批量写入：SQLite 走 WAL + 攒批，Badger 走 writeChan + WriteBatch，
	// 不 Close 就不落盘、也不 checkpoint此前只有 saveReports 里会关，
	// 于是 -no-report 时 sqlite 明细一条都留不下（库里只有空表和一个未合并的 WAL），
	// 而用户恰恰是「不用报告、只查库」的场景
	//
	// 只关本次 RunTask 自己创建的 Collector：分布式模式下 Collector 由 Slave 长期
	// 持有，任务结束后仍要对外提供明细查询，下一个任务还要继续往里写
	if opts.ExternalCollector == nil {
		if err := exec.GetCollector().Close(); err != nil {
			opts.Logger.Warnf("⚠️  关闭存储失败: %v", err)
		}
	}

	// === 8.5 达标线门禁（SLO 门禁） ===
	//
	// 结论已在 7.5 算好：这里只负责按结论决定是否跳过驻留等待，
	// 让进程立刻以约定退出码结束
	if report != nil && len(report.Thresholds) > 0 {
		if !statistics.ThresholdsPassed(report.Thresholds) {
			result.ThresholdFailed = true
			failed := statistics.FailedThresholds(report.Thresholds)
			opts.Logger.Errorf("❌ 达标线未通过 %d/%d 项", len(failed), len(report.Thresholds))
			result.Error = fmt.Errorf("%w: %s", statistics.ErrThresholdFailed, statistics.ThresholdFailureDetail(failed))
			notifyRun(cfg, report, result.Error, opts.Logger)
			return result
		}
		opts.Logger.Info("✅ 达标线全部通过（%d 项）", len(report.Thresholds))
	}

	// 通过路径的通知；与失败分支共用同一份消息构造
	notifyRun(cfg, report, nil, opts.Logger)

	// 结束事件带达标线结论；排空后再进入驻留等待，避免消息留在队列里
	finishOutput()

	// === 9. 等待退出（策略决定） ===
	strategy.WaitForExit(exec, sigCh, ctx)

	return result
}
