/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 00:00:00
 * @FilePath: \go-stress\pkg\executor\runner_config.go
 * @Description: 运行前的配置加载、覆盖与校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	_ "github.com/kamalyes/go-stress/pkg/output/all" // 注册内置输出适配器
)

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
	// Kafka / Redis / MQTT 协议不需要 URL：单接口模式由 topic 或 command 定位目标
	if len(cfg.APIs) == 0 && cfg.Protocol != ProtocolKafka && cfg.Protocol != ProtocolRedis && cfg.Protocol != ProtocolMQTT {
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

// prepareStoragePath 准备存储路径；持久化模式落在本次运行的报告目录 reportDir 下
func prepareStoragePath(opts RunOptions, reportDir string) (string, error) {
	var storagePath string

	switch opts.StorageMode {
	case StorageModeMemory:
		opts.Logger.Info("💾 存储模式: Memory (高速、无限制、不持久化)")
		storagePath = "" // 内存模式不需要路径

	case StorageModeSQLite:
		if err := ensureReportDir(reportDir); err != nil {
			return "", err
		}
		storagePath = filepath.Join(reportDir, "details.db")
		opts.Logger.Info("💾 存储模式: SQLite (持久化、SQL查询、事务支持)")
		opts.Logger.InfoKV("💾 数据库路径", "path", storagePath)

	case StorageModeBadger:
		if err := ensureReportDir(reportDir); err != nil {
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
