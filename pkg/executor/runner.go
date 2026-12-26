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
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/infra/notify"
	"github.com/kamalyes/go-stress/pkg/output"
	_ "github.com/kamalyes/go-stress/pkg/output/all" // 注册内置输出适配器
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-toolbox/pkg/osx"
	"github.com/kamalyes/go-toolbox/pkg/units"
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

	// OutputURLs 结果投递的 -out 简写，如 kafka://broker/topic
	OutputURLs []string

	// TaskID 分布式任务 ID；由 Slave 从 Master 下发的 SubTask 传入，
	// 用作结果投递的 run_id，保证同一任务在多节点上的数据可归并
	TaskID string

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

	// === 0. 创建运行策略（策略模式：消除分支判断） ===
	var strategy RunStrategy
	if opts.IsDistributed {
		strategy = NewDistributedStrategy(opts.ExternalContext)
	} else {
		strategy = NewStandaloneStrategy(
			opts.Logger,
			opts.ReportPrefix,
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
	storagePath, err := prepareStoragePath(opts)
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
	runID := opts.TaskID
	if runID == "" {
		runID = output.NewRunID()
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
				runID, output.NodeID(), outputSource, output.RunFromReport(report))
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
		exec.EnableOutput(sink, runID, outputSource, !opts.IsDistributed, !opts.IsDistributed)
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

// applyOverrides 用命令行参数覆盖文件/脚本里的配置
//
// 只有非零值才覆盖，而「非零」由调用方负责保证只在用户显式指定时成立：
// -c / -n / -timeout 的默认值分别是 1 / 1 / 30s，若把默认值一路传进来，
// 脚本里写的并发 50 会被静默改成 1，跑出来的根本不是脚本描述的那个测试
func applyOverrides(cfg *config.Config, opts RunOptions) {
	if opts.Concurrency > 0 {
		cfg.Concurrency = opts.Concurrency
	}
	if opts.Requests > 0 {
		cfg.Requests = opts.Requests
		cfg.Duration = 0
	}
	if opts.Timeout > 0 {
		cfg.Timeout = opts.Timeout
	}
	// 按时长压测与按请求数压测互斥，显式给出时长即清空请求数
	if opts.Duration > 0 {
		cfg.Duration = opts.Duration
		cfg.Requests = 0
	}
	// 实时报告端口：命令行显式给出的优先于配置文件
	if opts.RealtimePort > 0 {
		if cfg.Advanced == nil {
			cfg.Advanced = &config.AdvancedConfig{}
		}
		cfg.Advanced.RealtimePort = opts.RealtimePort
	}
	// 分布式 Slave 只向 Master 上报统计，不需要本地实时报告服务：
	// 无桌面环境打开浏览器必然失败，多实例还会争抢同一端口
	// [EN] Distributed slaves only report stats to master; a local realtime server is unnecessary
	// and would fail to open a browser or fight over the port.
	if opts.IsDistributed {
		if cfg.Advanced == nil {
			cfg.Advanced = &config.AdvancedConfig{}
		}
		cfg.Advanced.DisableRealtime = true
	}
}

// applyStages 把分阶段负载折算成总时长
//
// 阶段模式与「请求数」互斥：每阶段按时间推进，跑完总时长即结束
// 命令行显式给出的 -duration 优先，用于先用短时长验证脚本，不必改配置；
// 命令行显式给出的 -n 同理优先于阶段曲线，此时不再用 stages 折算时长
//
// [EN] Converts staged load into total duration. Explicit -duration or -n on the command line
// takes precedence over the case's stage curve.
func applyStages(cfg *config.Config, opts RunOptions) {
	if cfg == nil || cfg.Advanced == nil || len(cfg.Advanced.Stages) == 0 {
		return
	}
	if opts.Duration > 0 {
		cfg.Requests = 0
		cfg.Duration = opts.Duration
		return
	}
	if opts.Requests > 0 {
		// 请求数模式：清空时间曲线，保留 applyOverrides 写入的 Requests 与 Duration=0
		// [EN] Request-count mode drops the time-based curve and keeps Requests from applyOverrides.
		cfg.Advanced.Stages = nil
		return
	}
	cfg.Requests = 0
	if total := cfg.Advanced.StagesDuration(); total > 0 {
		cfg.Duration = total
	}
}

// printJMXReport 按严重程度分级输出转换报告
//
// 走日志而非 fmt：这份内容在 -quiet 下也该让 FATAL/WARN 可见，
// 且需要与压测过程的其余输出保持同一时间线
func printJMXReport(report *config.JMXReport, log logger.ILogger) {
	if report == nil {
		return
	}
	for _, m := range report.Mapped {
		log.Info("  ✓ %s", m)
	}
	for _, d := range report.Drops {
		switch d.Severity {
		case config.JMXDropFatal:
			log.ErrorKV("✗ 无法导入且会改变施加的负载",
				"element", d.Element, "name", d.Name, "reason", d.Reason)
		case config.JMXDropWarn:
			log.WarnKV("✗ 未能完整导入",
				"element", d.Element, "name", d.Name, "reason", d.Reason)
		default:
			log.DebugKV("- 已忽略", "element", d.Element, "name", d.Name, "reason", d.Reason)
		}
	}
}

// loadConfig 加载配置
func loadConfig(opts RunOptions) (*config.Config, error) {
	var cfg *config.Config
	var err error

	// 从 JMeter 脚本加载
	if opts.JMXFile != "" {
		opts.Logger.InfoKV("📄 解析 JMeter 脚本", "file", opts.JMXFile)
		jmxCfg, report, jmxErr := config.LoadJMeterPlan(opts.JMXFile, opts.JMXLossy)
		// 报告无论成败都要完整呈现：没搬过来的东西必须让人看见
		printJMXReport(report, opts.Logger)
		if jmxErr != nil {
			return nil, jmxErr
		}
		cfg = jmxCfg
	} else if opts.CurlFile != "" {
		opts.Logger.InfoKV("📄 解析curl文件", "file", opts.CurlFile)
		data, err := os.ReadFile(opts.CurlFile)
		if err != nil {
			return nil, fmt.Errorf("读取curl文件失败: %w", err)
		}
		cfg, err = config.NewCurlParser(string(data), opts.Logger)
		if err != nil {
			return nil, fmt.Errorf("解析curl文件失败: %w", err)
		}
	} else if opts.HARFile != "" {
		opts.Logger.InfoKV("📄 解析 HAR 录制", "file", opts.HARFile)
		data, err := os.ReadFile(opts.HARFile)
		if err != nil {
			return nil, fmt.Errorf("读取 HAR 文件失败: %w", err)
		}
		cfg, err = config.ParseHAR(data, opts.Logger)
		if err != nil {
			return nil, fmt.Errorf("解析 HAR 文件失败: %w", err)
		}
		applyOverrides(cfg, opts)
	} else if opts.ConfigFile != "" {
		// 从配置文件加载
		opts.Logger.InfoKV("📄 加载配置文件", "file", opts.ConfigFile)
		loader := config.NewLoader().WithLogger(opts.Logger)
		if opts.Environment != "" {
			loader.WithEnvironment(opts.Environment)
		}
		cfg, err = loader.LoadFromFile(opts.ConfigFile)
		if err != nil {
			return nil, fmt.Errorf("加载配置文件失败: %w", err)
		}
	} else if opts.ConfigFunc != nil {
		// 使用命令行参数
		cfg = opts.ConfigFunc()
	} else {
		return nil, fmt.Errorf("必须提供配置文件、curl文件或命令行参数")
	}

	// 命令行覆盖统一在出口做一次：四条来源都要吃到同一套覆盖，
	// 此前纯命令行模式（ConfigFunc）漏了这一步，-realtime-port 之类
	// 只在有配置文件时才生效
	applyOverrides(cfg, opts)

	inheritCommonVerify(cfg)

	return cfg, nil
}

// inheritCommonVerify 把顶层公共验证下发给未自带验证的 API
//
// 这一步必须放在 loadConfig 的出口 —— 它是四条配置来源（配置文件、curl、
// .jmx、命令行）唯一的汇合点
//
// 此前它只在配置文件加载器的 processConfig 里，另外三条路径都绕过了它
// 当时靠验证中间件兜住：DefaultConfig 总给一条顶层 verify，中间件便总会安装
// 而中间件已被移除（它与 Worker 重复执行验证），若不把继承挪到这里，
// 经 .jmx 或命令行构造出的、未声明断言的 API 会完全不做验证 ——
// HTTP 500 会被记成成功
func inheritCommonVerify(cfg *config.Config) {
	if cfg == nil || cfg.Verify == nil || cfg.Verify.Type == "" {
		return
	}
	for i := range cfg.APIs {
		if len(cfg.APIs[i].Verify) == 0 {
			cfg.APIs[i].Verify = []config.VerifyConfig{*cfg.Verify}
		}
	}
}

// validateConfig 验证配置
func validateConfig(cfg *config.Config) error {
	// 多API模式下，URL已经在config.Loader中验证过了
	// Kafka 协议不需要 URL：单接口模式由 topic 定位目标
	if len(cfg.APIs) == 0 && cfg.Protocol != ProtocolKafka && cfg.Protocol != ProtocolRedis {
		if cfg.URL == "" {
			return fmt.Errorf("URL不能为空")
		}
	}

	if cfg.Concurrency == 0 {
		return fmt.Errorf("并发数不能为0")
	}

	// 限速配置的边界
	//
	// 两者写坏时执行器都会退化成「不限速」：分阶段里没有任何一个合法阶段时
	// NewStageRateLimiter 返回 nil，target_qps 为负数时 NewRateLimiter 返回 nil
	// 于是配置写了限速、实际却全速打满，报告里没有任何迹象说明限速没生效
	//
	// 必须放在「请求数与时长」检查之前：阶段全无效时总时长折算为 0，
	// 否则先报出「请求数不能为0」，把真正的原因盖掉了
	if cfg.Advanced != nil {
		if cfg.Advanced.TargetQPS < 0 {
			return fmt.Errorf("target_qps 不能为负数: %v", cfg.Advanced.TargetQPS)
		}
		if len(cfg.Advanced.Stages) > 0 {
			valid := 0
			for _, s := range cfg.Advanced.Stages {
				if s.Duration > 0 && s.TargetQPS > 0 {
					valid++
				}
			}
			if valid == 0 {
				return fmt.Errorf("stages 中没有任何有效阶段（每个阶段都需要 duration > 0 且 target_qps > 0）")
			}
		}
	}

	// 按时长压测时请求数本就为 0，由 ctx 的截止时间决定何时停止
	if cfg.Requests == 0 && cfg.Duration <= 0 {
		return fmt.Errorf("请求数不能为0（按时长压测请给出 -duration 或配置 duration）")
	}

	// gRPC特定验证
	if cfg.Protocol == ProtocolHTTP || cfg.Protocol == "grpc" {
		// 允许 grpc 字符串
		if cfg.GRPC != nil && cfg.GRPC.UseReflection {
			if cfg.GRPC.Service == "" {
				return fmt.Errorf("gRPC服务名不能为空")
			}
			if cfg.GRPC.Method == "" {
				return fmt.Errorf("gRPC方法名不能为空")
			}
		}
	}

	// 混沌注入：概率必须在 [0,1]，且启用后至少要有一项生效
	if cfg.Chaos != nil && cfg.Chaos.Enabled {
		if cfg.Chaos.Latency < 0 || cfg.Chaos.Jitter < 0 {
			return fmt.Errorf("chaos.latency 与 chaos.jitter 不能为负数")
		}
		if cfg.Chaos.ErrorRate < 0 || cfg.Chaos.ErrorRate > 1 {
			return fmt.Errorf("chaos.error_rate 必须在 0-1 之间: %v", cfg.Chaos.ErrorRate)
		}
		if cfg.Chaos.DropRate < 0 || cfg.Chaos.DropRate > 1 {
			return fmt.Errorf("chaos.drop_rate 必须在 0-1 之间: %v", cfg.Chaos.DropRate)
		}
		if !cfg.Chaos.HasEffect() {
			return fmt.Errorf("chaos 已启用但未配置任何注入项（latency/jitter/error_rate/drop_rate 全为 0）")
		}
	}

	// 准备阶段：每个 API 至少要有一个可用的地址来源，否则配置写了却请求不到东西
	if cfg.Setup.Enabled() {
		for i, api := range cfg.Setup.APIs {
			if api.URL == "" && (api.Path == "" || (api.Host == "" && cfg.Host == "")) {
				return fmt.Errorf("setup.apis[%d] 缺少 url（或 path + host）", i)
			}
		}
	}

	return nil
}

// prepareStoragePath 准备存储路径
func prepareStoragePath(opts RunOptions) (string, error) {
	var storagePath string

	switch opts.StorageMode {
	case StorageModeMemory:
		opts.Logger.Info("💾 存储模式: Memory (高速、无限制、不持久化)")
		storagePath = "" // 内存模式不需要路径

	case StorageModeSQLite:
		reportDir, err := newReportDir(opts.ReportPrefix)
		if err != nil {
			return "", err
		}
		storagePath = filepath.Join(reportDir, "details.db")
		opts.Logger.Info("💾 存储模式: SQLite (持久化、SQL查询、事务支持)")
		opts.Logger.InfoKV("💾 数据库路径", "path", storagePath)

	case StorageModeBadger:
		reportDir, err := newReportDir(opts.ReportPrefix)
		if err != nil {
			return "", err
		}
		storagePath = filepath.Join(reportDir, "badger")
		opts.Logger.Info("💾 存储模式: BadgerDB (高性能写入、LSM-Tree、纯Go实现)")
		opts.Logger.InfoKV("💾 数据库路径", "path", storagePath)

	default:
		return "", fmt.Errorf("不支持的存储模式: %s ，支持的模式: %s, %s, %s",
			opts.StorageMode, StorageModeMemory, StorageModeSQLite, StorageModeBadger)
	}

	return storagePath, nil
}

// newReportDir 在报告前缀下创建以启动时间为名的目录
//
// 存储路径与报告文件都要落在「前缀/时间戳」下，建目录与报错口径只留一份
//
// [EN] Creates the timestamped directory under the report prefix; storage paths and report files both live there,
// so creating the directory and reporting its failure lives in one place.
func newReportDir(prefix string) (string, error) {
	dir := filepath.Join(prefix, fmt.Sprintf("%d", time.Now().Unix()))
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		return "", fmt.Errorf("创建报告目录失败: %w", err)
	}
	return dir, nil
}

// startMemoryMonitor 启动内存监控
func startMemoryMonitor(ctx context.Context, maxMemory string, cancel context.CancelFunc, log logger.ILogger) error {
	threshold, err := units.ParseBytes(maxMemory)
	if err != nil {
		return fmt.Errorf("内存阈值格式错误: %w,将忽略内存监控", err)
	}

	log.Infof("🔍 启动内存监控，阈值: %s (%d MB)", maxMemory, threshold/(1024*1024))

	monitor := osx.NewAdvancedMonitor().
		AddThreshold(osx.LevelWarning, threshold*80/100).
		AddThreshold(osx.LevelCritical, threshold).
		SetMetricType(osx.MetricAlloc).
		SetCheckOnce(false).
		SetMaxHistory(200).
		EnableGrowthCheck(20.0, 30*time.Second).
		OnWarning(func(snapshot osx.Snapshot) {
			log.Warnf("[⚠️  警告] 内存使用: %s / %s (%.1f%%), Goroutines: %d",
				units.FormatBytes(snapshot.Alloc),
				maxMemory,
				float64(snapshot.Alloc)/float64(threshold)*100,
				snapshot.Goroutines)
		}).
		OnCritical(func(snapshot osx.Snapshot) {
			log.Warnf("[🚨 严重] 内存使用超过阈值: %s / %s (%.1f%%)",
				units.FormatBytes(snapshot.Alloc),
				maxMemory,
				float64(snapshot.Alloc)/float64(threshold)*100)
			log.Warnf("  GC次数: %d, Goroutines: %d", snapshot.NumGC, snapshot.Goroutines)
			log.Warn("🛑 自动停止测试任务...")
			cancel()
		}).
		OnGrowthAlert(func(rate osx.GrowthRate, snapshot osx.Snapshot) {
			log.Warnf("[📈 增长告警] 增长率: %.2f%%, 绝对增长: %s, 时间窗口: %v",
				rate.Percentage,
				units.FormatBytes(uint64(rate.Absolute)),
				rate.Duration)
		}).
		OnCheck(func(snapshot osx.Snapshot) {
			log.Debugf("📊 内存监控 - Alloc: %s, Sys: %s, Goroutines: %d, GC: %d",
				units.FormatBytes(snapshot.Alloc),
				units.FormatBytes(snapshot.Sys),
				snapshot.Goroutines,
				snapshot.NumGC)
		})

	go monitor.Start(ctx, 5*time.Second)
	return nil
}

// saveReports 保存报告
func saveReports(exec *Executor, report *statistics.Report, reportPrefix string, log logger.ILogger) error {
	reportDir, err := newReportDir(reportPrefix)
	if err != nil {
		if closeErr := exec.GetCollector().Close(); closeErr != nil {
			log.Warnf("⚠️  关闭存储失败: %v", closeErr)
		}
		return err
	}

	// 生成并保存HTML报告 - 使用 ReportExporter
	htmlReportFile := filepath.Join(reportDir, "index.html")
	totalDuration := time.Duration(0)
	if report != nil {
		totalDuration = report.TotalTime
	}

	// 使用新的 ReportExporter 架构；达标线/目标/基线/收尾结论由运行期叠加进报告
	exporter := statistics.NewReportExporter(exec.GetCollector())
	if err := exporter.ExportHTMLWithOverlay(totalDuration, htmlReportFile, report); err != nil {
		return fmt.Errorf("生成HTML报告失败: %w", err)
	}

	log.Info("🌐 在浏览器中打开查看详细图表: %s", fileURL(htmlReportFile))

	// 交付级报告（Markdown + docx）：失败不阻断主流程，终端提示路径
	if report != nil {
		if mdPath, docxPath, err := statistics.ExportDeliverable(report, reportDir, statistics.DeliverableOptions{}); err != nil {
			log.Warnf("⚠️  生成交付级报告失败: %v", err)
		} else {
			log.Info("📄 交付级报告: %s / %s", mdPath, docxPath)
		}
	}

	// 达标线结果额外落一份 JUnit：CI 直接读它标红，不必解析 HTML/JSON
	if report != nil && len(report.Thresholds) > 0 {
		junitPath := filepath.Join(reportDir, "junit.xml")
		if err := statistics.WriteJUnit(junitPath, report.Thresholds); err != nil {
			log.Warnf("⚠️  生成 JUnit 失败: %v", err)
		} else {
			log.Info("🧪 JUnit 达标线结果: %s", junitPath)
		}
	}

	// 确保所有数据都写入存储
	if err := exec.GetCollector().Close(); err != nil {
		return fmt.Errorf("关闭存储失败: %w", err)
	}

	return nil
}

// fileURL 把本地文件路径转成可点击的 file:// URL
//
// 报告路径是相对于工作目录的（如 stress-report/1793610589/index.html），
// 直接拼 "file:///" + 相对路径得到的是指向文件系统根的坏链接，点开必然 404
// 这里先解析成绝对路径，再交给 url.URL 处理转义（路径含空格时不转义同样打不开）
func fileURL(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	// Windows 的 C:\dir\file 需转成 /C:/dir/file 才是合法的 file URL 路径
	abs = filepath.ToSlash(abs)
	if !strings.HasPrefix(abs, "/") {
		abs = "/" + abs
	}
	u := url.URL{Scheme: "file", Path: abs}
	return u.String()
}

// waitForExit 等待退出
func waitForExit(exec *Executor, ctx context.Context, log logger.ILogger) {
	// 实时报告服务器可能被 advanced.disable_realtime 关掉，或启动失败
	// 此前无条件宣称「服务器仍在运行」并给出地址，关掉它时就会自相矛盾
	if realtimeServer := exec.GetRealtimeServer(); realtimeServer != nil {
		log.Info("💡 提示: 实时报告服务器仍在运行")
		log.Info("   访问 http://localhost:%d 查看实时报告", realtimeServer.GetPort())
	} else {
		log.Info("💡 提示: 实时报告服务器未启用，压测已结束")
		log.Info("   需要立即退出请加 -no-wait")
	}
	log.Info("   按 Ctrl+C 退出程序")

	<-ctx.Done()
	log.Info("👋 程序已退出")
}

// notifyRun 按配置把本轮结果推送到 IM（钉钉 / 企业微信）
//
// 通知失败只告警：摘要没发出去不能改变压测本身的退出码与产物
//
// [EN] Pushes the run summary to an IM webhook. A delivery failure only logs a warning; it must not change the run's
// exit code or artifacts.
func notifyRun(cfg *config.Config, report *statistics.Report, runErr error, log logger.ILogger) {
	if cfg == nil || cfg.Notify == nil || !cfg.Notify.ShouldSend(runErr == nil) {
		return
	}

	timeout := cfg.Notify.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	title, body := buildNotifyMessage(cfg, report, runErr)
	if err := notify.Send(ctx, *cfg.Notify, title, body); err != nil {
		log.Warnf("⚠️  发送压测通知失败: %v", err)
		return
	}
	log.Info("📣 压测结果通知已发送")
}

// buildNotifyMessage 构造通知标题与 markdown 正文
func buildNotifyMessage(cfg *config.Config, report *statistics.Report, runErr error) (string, string) {
	title := "✅ go-stress 压测完成"
	if runErr != nil {
		title = "❌ go-stress 压测未通过"
	}

	var b strings.Builder
	b.WriteString("### ")
	b.WriteString(title)
	b.WriteString("\n\n")

	if report != nil {
		fmt.Fprintf(&b, "- 请求数：%d（成功 %d / 失败 %d / 跳过 %d）\n",
			report.TotalRequests, report.SuccessRequests, report.FailedRequests, report.SkippedRequests)
		fmt.Fprintf(&b, "- 成功率：%.2f%%\n", report.SuccessRate)
		fmt.Fprintf(&b, "- QPS：%.2f\n", report.QPS)
		fmt.Fprintf(&b, "- P95：%s　总耗时：%s\n", report.P95Latency, report.TotalTime)
		if report.RunID != "" {
			fmt.Fprintf(&b, "- Run ID：%s\n", report.RunID)
		}
		for _, t := range report.Thresholds {
			b.WriteString("- ")
			b.WriteString(statistics.FormatThreshold(t))
			b.WriteByte('\n')
		}
	}

	if runErr != nil {
		fmt.Fprintf(&b, "\n> 错误：%v\n", runErr)
	}

	target := cfg.URL
	if target == "" && len(cfg.APIs) > 0 {
		target = cfg.APIs[0].URL
	}
	if target != "" {
		fmt.Fprintf(&b, "\n> 目标：%s\n", target)
	}
	return title, b.String()
}

// watchBreakpoint 运行中每秒按秒级窗口判定破坏点，撑不住即取消执行上下文
func watchBreakpoint(ctx context.Context, spec statistics.BreakpointSpec, collector *statistics.Collector,
	cancel context.CancelFunc, out *atomic.Pointer[statistics.BreakpointResult], log logger.ILogger) {
	ticker := time.NewTicker(abortCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ts := collector.TimeSeries()
			if ts == nil {
				continue
			}
			res := statistics.JudgeBreakpoint(ts.Points, ts.IntervalSec, 0, spec)
			if !res.Broke {
				continue
			}
			out.Store(res)
			log.Warnf("💥 已到破坏点：%s", res.Reason)
			cancel()
			return
		}
	}
}

// abortCheckInterval 熔断判定间隔
var abortCheckInterval = time.Second

// watchAbort 运行中每秒评估达标线，未通过即取消执行上下文
//
// 用与最终报告相同的收集器与口径构建快照，熔断原因与报告里的达标线结论一致
func watchAbort(ctx context.Context, cfg *config.Config, collector *statistics.Collector,
	cancel context.CancelFunc, out *atomic.Pointer[statistics.AbortInfo], log logger.ILogger) {
	policy := statistics.AbortPolicy{Delay: cfg.AbortOnFail.Delay, MinRequests: cfg.AbortOnFail.MinRequests}
	builder := statistics.NewReportBuilder(collector)
	start := time.Now()
	ticker := time.NewTicker(abortCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			elapsed := time.Since(start)
			info := statistics.CheckAbort(cfg.Thresholds, builder.BuildSummary(elapsed), elapsed, policy)
			if info == nil {
				continue
			}
			out.Store(info)
			log.Warnf("🧯 %s", info.Reason)
			cancel()
			return
		}
	}
}
