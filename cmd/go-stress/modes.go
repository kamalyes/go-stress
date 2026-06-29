/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-25 11:57:55
 * @FilePath: \go-stress\modes.go
 * @Description: 各运行模式入口：MCP、对话、master、控制、slave、单机
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	gologger "github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/app/control"
	appserver "github.com/kamalyes/go-stress/internal/app/server"
	"github.com/kamalyes/go-stress/internal/app/worker"
	"github.com/kamalyes/go-stress/internal/assistant"
	"github.com/kamalyes/go-stress/internal/chat"
	"github.com/kamalyes/go-stress/internal/infra/notify"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// runMCPMode 启动 MCP HTTP 服务
//
// 与压测模式互斥：MCP 是一个常驻服务，由 AI 客户端按需调用工具，
// 不在启动时加载或执行任何配置
func runMCPMode() {
	server := mcp.NewServer(logger.Default, buildVersion())
	server.SetRunsDir(runsDir)
	server.SetWorkDir(chatWorkDir)
	logger.Default.InfoKV("🧠 MCP 模式", "addr", fmt.Sprintf("%s:%d", mcpBind, mcpPort),
		"runs_dir", runsDir, "work_dir", server.WorkDir())
	if err := server.Serve(mcpBind, mcpPort); err != nil {
		logger.Default.Fatalf("❌ MCP 服务失败: %v", err)
	}
}

// serveMCPStdio 以 stdio 传输提供 MCP
//
// 外部 AI 客户端（Claude Code / Cursor / Claude Desktop）把本进程当作子进程拉起，
// 通过标准输入输出调用工具；日志一律写 stderr，避免污染协议流
func serveMCPStdio() {
	server := mcp.NewServer(gologger.NewEmptyLogger(), buildVersion())
	server.SetRunsDir(runsDir)
	server.SetWorkDir(chatWorkDir)
	if err := server.ServeStdio(context.Background(), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "❌ MCP stdio 服务失败:", err)
		os.Exit(1)
	}
}

// runChatMode 交互式 AI 会话
//
// 终端里直接写用例、试跑、读报告；模型配置与 MCP / Web 助手共用同一份
// （环境变量或 Web 面板保存的文件），不必为 CLI 单独配一遍
func runChatMode() {
	opts := chat.Options{
		Version:  buildVersion(),
		RunsDir:  runsDir,
		Settings: assistant.SettingsFromEnv(),
		Fake:     chatFake,
		WorkDir:  chatWorkDir,
	}
	if err := chat.Run(opts); err != nil {
		logger.Default.Fatalf("❌ %v", err)
	}
}

// runMasterMode 运行 Master 模式
func runMasterMode() {
	// 通知中心默认落盘到 ~/.go-stress/notifications.json，可用 GO_STRESS_NOTIFY_FILE 覆盖
	notifyPath := os.Getenv("GO_STRESS_NOTIFY_FILE")
	if notifyPath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			notifyPath = filepath.Join(home, ".go-stress", "notifications.json")
		}
	}
	if notifyPath != "" {
		if err := notify.EnablePersistence(notifyPath); err != nil {
			logger.Default.Errorf("❌ 启用通知持久化失败: %v", err)
		}
	}
	// 判断是否有任务配置
	opts := appserver.MasterOptions{
		GRPCPort:          grpcPort,
		HTTPPort:          httpPort,
		Logger:            logger.Default,
		WorkersPerSlave:   workersPerSlave,
		MinSlaveCount:     minSlaveCount,
		HeartbeatInterval: heartbeatInterval,
		HeartbeatTimeout:  heartbeatTimeout,
		MaxFailures:       maxFailures,
		TokenExpiration:   tokenExpiration,
		TokenIssuer:       tokenIssuer,
		Secret:            masterSecret,
		// 多副本部署时按 Pod 派生，避免各副本生成重复的 Snowflake ID
		WorkerID: resolveMasterWorkerID(),

		// 报告产物与访问控制（容器部署经 env 注入）
		ArtifactDir:     envStrOr("GO_STRESS_ARTIFACT_DIR", "runs"),
		DatabaseURL:     os.Getenv("GO_STRESS_DATABASE_URL"),
		ReportRetention: envDurationOr("GO_STRESS_REPORT_RETENTION", 7*24*time.Hour),
		APIToken:        os.Getenv("GO_STRESS_API_TOKEN"),
		APIStrict:       envBoolOr("GO_STRESS_API_STRICT", false),
		CORSOrigins:     splitList(os.Getenv("GO_STRESS_CORS_ORIGINS")),
		OutputURL:       os.Getenv("GO_STRESS_OUTPUT"),
		RecordPort:      recordPort,
		RecordBind:      recordBind,
		Version:         buildVersion(),
	}

	if err := appserver.RunMaster(opts); err != nil {
		logger.Default.Fatalf("❌ 运行 Master 失败: %v", err)
	}
}

// runControlMode 启动 HTTP / SSE 边缘
//
// control 与 master 分成两个进程：master 只回 RPC 并持有状态，control 只管
// 浏览器协议。同一份二进制加 GO_STRESS_MODE=control 就能单独起边缘，
// 也可以直接用 cmd/go-stress-control 那个只含边缘的精简二进制。
//
// [EN] Starts the HTTP / SSE edge. control and master are separate processes: master only answers RPC
// [EN] and owns state while control owns the browser protocols. This binary can run the edge alone with
// [EN] GO_STRESS_MODE=control, or use the smaller cmd/go-stress-control binary.
func runControlMode() {
	masterAddr := os.Getenv("GO_STRESS_CONTROL_MASTER_ADDR")
	if masterAddr == "" {
		masterAddr = fmt.Sprintf("127.0.0.1:%d", grpcPort)
	}

	opts := control.Options{
		MasterAddr: masterAddr,
		HTTPPort:   httpPort,
		Logger:     logger.Default,
	}
	if err := control.Run(opts); err != nil {
		logger.Default.Fatalf("❌ 运行 control 失败: %v", err)
	}
}

// runSlaveMode 运行 Slave 模式
func runSlaveMode() {
	opts := worker.SlaveOptions{
		SlaveID:       slaveID,
		MasterAddr:    masterAddr,
		GRPCPort:      grpcPort,
		RealtimePort:  realtimePort,
		AdvertiseIP:   slaveIP,
		AdvertisePort: advertisePort,
		Region:        region,
		// K8s 下由 CRD/Deployment 通过 GO_STRESS_MAX_CONCURRENCY 控制单 Slave 容量
		MaxConcurrency: envIntOr("GO_STRESS_MAX_CONCURRENCY", 5),
		CanReuse:       true,
		// 主备切换窗口内任务会沦为"孤儿"，开启后失联超阈值即中止（详见 docs/architecture/distributed.md）
		AbortOnMasterLost: envBoolOr("GO_STRESS_ABORT_ON_MASTER_LOST", false),
		Logger:            logger.Default,
	}
	if err := worker.RunSlave(opts); err != nil {
		logger.Default.Fatalf("❌ 运行 Slave 失败: %v", err)
	}
}

// runStandaloneMode 运行独立模式
func runStandaloneMode() {
	opts := appserver.StandaloneOptions{
		ConfigFile: configFile,
		CurlFile:   curlFile,
		HARFile:    harFile,
		// 这三项只在用户显式指定时才有值，用于覆盖文件/脚本里的同名配置；
		// 传默认值会把脚本里的并发悄悄改掉，详见 flagExplicitlySet
		Concurrency: overrideConcurrency(),
		Requests:    overrideRequests(),
		Timeout:     overrideTimeout(),
		Duration:    overrideDuration(),
		// 实时报告端口：单机与 Slave 都能用，0 表示取配置文件/默认 8088
		RealtimePort: realtimePort,
		Environment:  environment,
		// 只在显式 -storage 时覆盖配置文件里的 storage，理由同 -c / -n
		StorageMode:  overrideStorage(),
		ReportPrefix: reportPrefix,
		BaselinePath: baselinePath,
		MaxMemory:    maxMemory,
		Logger:       logger.Default,
		ConfigFunc:   buildConfigFromFlags,
		JMXFile:      jmxFile,
		JMXLossy:     jmxLossy,
		NoReport:     noReport,
		NoPrint:      noPrint,
		NoWait:       noWait,
		OutputURLs:   outputURLs,
	}
	if err := appserver.RunStandalone(opts); err != nil {
		// 达标线未通过属于「压测完成但结果不合格」，与执行失败区分退出码
		if errors.Is(err, statistics.ErrThresholdFailed) {
			logger.Default.Errorf("❌ 压测未达标: %v", err)
			exitCode = exitThresholdFailed
			return
		}
		logger.Default.Fatalf("❌ 运行 Standalone 失败: %v", err)
	}
}
