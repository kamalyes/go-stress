/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-25 11:57:20
 * @FilePath: \go-stress\internal\app\server\server.go
 * @Description: Master 模式启动器
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	kube "github.com/kamalyes/go-kube-runtime"
	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/internal/distributed/master"
	"github.com/kamalyes/go-stress/internal/infra/observability"
)

// MasterOptions Master 启动选项
type MasterOptions struct {
	GRPCPort int
	HTTPPort int
	Secret   string
	Logger   logger.ILogger

	// Snowflake WorkerID（0-31）
	// 多 Master 副本部署时各副本必须不同，否则任务 ID 冲突；
	// 0 视为未设置，由 NewMaster 兜底为 1（单机行为不变）
	WorkerID int

	// Slave 数量计算配置
	WorkersPerSlave int // 每个 Slave 承担的 Worker 数量,默认 100
	MinSlaveCount   int // 最小需要的 Slave 数量,默认 1

	// Master 配置
	HeartbeatInterval time.Duration // 心跳间隔,默认 5s
	HeartbeatTimeout  time.Duration // 心跳超时,默认 15s
	MaxFailures       int           // 最大失败次数,默认 3
	TokenExpiration   time.Duration // Token 过期时间,默认 24h
	TokenIssuer       string        // Token 签发者,默认 "go-stress-master"

	// 报告产物与访问控制
	ArtifactDir     string        // 报告产物根目录
	DatabaseURL     string        // 控制台 PostgreSQL 连接串
	ReportRetention time.Duration // 报告保留期
	APIToken        string        // 管理 API 令牌，空表示不鉴权
	APIStrict       bool          // 所有管理接口都要求令牌
	CORSOrigins     []string      // 允许的跨域来源
	OutputURL       string        // 结果投递地址（kafka:// influxdb:// otel://）
	RecordPort      int           // 录制代理端口，0 表示不启用
	RecordBind      string        // 录制代理监听地址，默认 127.0.0.1

	// Version 构建版本，写入报告 manifest
	Version string
}

// RunMaster 运行 Master 节点
//
// 开启 GO_STRESS_LEADER_ELECT=true 且处于 in-cluster 环境时，先经 K8s
// Lease 选主再运行：多副本部署中同一时刻只有主副本提供服务，备副本待命
func RunMaster(opts MasterOptions) error {
	opts.Logger.Info("🎯 启动 Master 节点...")

	// 转换计划在接请求之前建好
	registerConverters()

	// 报告 manifest 里要能追溯构建版本
	master.SetBuildVersion(opts.Version)

	masterCfg := &common.MasterConfig{
		GRPCPort:          opts.GRPCPort,
		HTTPPort:          opts.HTTPPort,
		HeartbeatInterval: opts.HeartbeatInterval, // 由 master.go 中 mathx.IfZero 兜底为 5s
		HeartbeatTimeout:  opts.HeartbeatTimeout,  // 由 master.go 中 mathx.IfZero 兜底为 15s
		MaxFailures:       opts.MaxFailures,       // 由 master.go 中 mathx.IfNotZero 兜底为 3
		Secret:            opts.Secret,            // 由 master.go 中 mathx.IfEmpty 兜底为默认密钥
		TokenExpiration:   opts.TokenExpiration,   // 由 master.go 中 mathx.IfZero 兜底为 24h
		TokenIssuer:       opts.TokenIssuer,       // 由 master.go 中 mathx.IfEmpty 兜底为 "go-stress-master"
		WorkersPerSlave:   opts.WorkersPerSlave,   // 由 master.go 中 mathx.IfNotZero 兜底为 100
		MinSlaveCount:     opts.MinSlaveCount,     // 由 master.go 中 mathx.IfNotZero 兜底为 1
		WorkerID:          opts.WorkerID,

		ArtifactDir:     opts.ArtifactDir,
		DatabaseURL:     opts.DatabaseURL,
		ReportRetention: opts.ReportRetention,
		APIToken:        opts.APIToken,
		APIStrict:       opts.APIStrict,
		CORSOrigins:     opts.CORSOrigins,
		OutputURL:       opts.OutputURL,
		RecordPort:      opts.RecordPort,
		RecordBind:      opts.RecordBind,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 控制面链路追踪：按环境变量决定是否导出 span，未配置时保持无导出
	shutdownTracing, tracingEnabled, traceErr := observability.SetupTracing(ctx, observability.Config{
		ServiceName: "go-stress-master",
		Version:     opts.Version,
	})
	if traceErr != nil {
		opts.Logger.WarnKV("OpenTelemetry 初始化失败，继续无链路模式运行", "error", traceErr)
	} else {
		defer func() {
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer shutdownCancel()
			if err := shutdownTracing(shutdownCtx); err != nil {
				opts.Logger.WarnKV("OpenTelemetry 关闭失败", "error", err)
			}
		}()
		if tracingEnabled {
			opts.Logger.InfoKV("OpenTelemetry 链路追踪已启用", "service", "go-stress-master")
		}
	}

	// 监听信号
	watchStopSignal(opts.Logger, cancel)

	// runOnce 构建 Master 并阻塞运行直到 ctx 结束
	//
	// 选主模式下失去主身份会取消 runCtx，runOnce 随之返回错误，
	// 进程退出由 K8s 重新拉起——旧 Master 的内存态不可原地复用
	runOnce := func(runCtx context.Context) error {
		m, err := master.NewMaster(masterCfg, opts.Logger)
		if err != nil {
			return fmt.Errorf("创建 Master 失败: %w", err)
		}

		cfg := m.Config()
		// 数据库与业务存储由装配层创建，master 只接受注入的窄端口
		// [EN] The assembly layer owns the database and business stores; master only receives injected ports
		db, err := openDatabase(cfg.DatabaseURL, opts.Logger)
		if err != nil {
			return err
		}
		if db != nil {
			defer func() {
				if err := db.Close(); err != nil {
					opts.Logger.WarnKV("关闭控制台数据库失败", "error", err)
				}
			}()
		}
		// 装配层构造录制、用例、计划、数据源与助手等全部业务服务
		// [EN] The assembly layer builds recording, cases, plans, data sources and assistant services
		services, err := initServices(m, cfg.ArtifactDir, db, opts.Logger)
		if err != nil {
			return fmt.Errorf("初始化控制台服务失败: %w", err)
		}
		// 控制面 RPC 实现注入 master：master 只负责注册，业务不落回调度包
		// [EN] The control-plane RPC implementation is injected; master only registers it
		m.SetControlService(services.control)
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := services.record.Close(ctx); err != nil {
				opts.Logger.WarnKV("停止录制代理失败", "error", err)
			}
		}()

		// 管理端 HTTP 由装配层拉起：master 自己只负责调度与 gRPC，不反向依赖传输实现
		// [EN] The console HTTP server is started here; master owns scheduling and gRPC only
		var console *consoleServer
		if opts.HTTPPort > 0 {
			console, err = newConsole(m, opts.HTTPPort, opts.Logger, services.svc, services.control,
				services.audit, services.runs.BaseDir(), services.assistant, services.toolbox)
			if err != nil {
				return fmt.Errorf("创建 HTTP 管理端失败: %w", err)
			}
			if err := console.Start(); err != nil {
				return fmt.Errorf("启动 HTTP 管理端失败: %w", err)
			}
			defer func() {
				if err := console.Stop(); err != nil {
					opts.Logger.WarnKV("停止 HTTP 管理端", "error", err)
				}
			}()
		}

		// ctx 结束（含失去主身份）时停服，让 GracefulStop 收掉 gRPC/HTTP
		go func() {
			<-runCtx.Done()
			if err := m.Stop(); err != nil && runCtx.Err() != nil {
				opts.Logger.WarnKV("停止 Master", "error", err)
			}
		}()

		if err := m.Start(runCtx); err != nil {
			return fmt.Errorf("启动 Master 失败: %w", err)
		}
		// 计划定时调度、Swagger 定时同步与任务终态通知由装配层启动，生命周期跟随 runCtx
		// [EN] Plan scheduling, Swagger sync and terminal notifications are started by the assembly layer
		services.planRunner.StartScheduler(runCtx)
		go services.svc.StartSwaggerScheduler(runCtx)
		go services.notify.WatchTerminal(runCtx, m.GetTaskQueue().GetAllTasks, services.runs.Get)
		<-runCtx.Done()
		return runCtx.Err()
	}

	// K8s 多副本部署：Lease 选主，仅主副本运行
	//
	// 选主实现来自 go-kube-runtime（K8s Lease 纯标准库，k3s/k8s 通用），
	// 这里只保留 go-stress 既有的部署契约：
	//   - 开关：GO_STRESS_LEADER_ELECT=true
	//   - Lease 名：GO_STRESS_LEASE_NAME 覆盖，默认 go-stress-master
	leaseName := os.Getenv("GO_STRESS_LEASE_NAME")
	if leaseName == "" {
		leaseName = "go-stress-master"
	}
	electionOpts := kube.ElectionOptions{
		EnableEnv: "GO_STRESS_LEADER_ELECT",
		LeaseName: leaseName,
	}
	if kube.LeaderElectionEnabled(electionOpts) {
		// 先起探针端口再进选主：备副本在等待 Lease 时没有业务服务，
		// 若不提前暴露存活探针，等待中的 pod 会被 livenessProbe 反复杀掉，
		// 滚动更新永远收敛不了（新 pod 等租约、旧 pod 等新 pod 就绪）
		var leader atomic.Bool
		probe, probeErr := startProbeServer(&leader, opts.Logger)
		if probeErr != nil {
			return probeErr
		}
		defer probe.Close(context.Background())

		// runOnce 被调用即说明已当选，返回即说明失去主身份
		gated := func(runCtx context.Context) error {
			leader.Store(true)
			defer leader.Store(false)
			return runOnce(runCtx)
		}

		err := kube.RunWithLeaderElection(ctx, electionOpts, gated, opts.Logger)
		if err != nil {
			return fmt.Errorf("选主运行结束: %w", err)
		}
		opts.Logger.Info("👋 Master 节点已停止")
		return nil
	}

	// 常规单机/裸机路径：ctx.Err() 为 nil 说明是 SIGTERM 正常退出
	if err := runOnce(ctx); err != nil && ctx.Err() == nil {
		return err
	}
	opts.Logger.Info("👋 Master 节点已停止")
	return nil
}
