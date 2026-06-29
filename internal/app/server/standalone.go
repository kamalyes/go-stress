/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-25 12:15:19
 * @FilePath: \go-stress\bootstrap\standalone.go
 * @Description: Standalone 模式启动器
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/executor"
)

// StandaloneOptions Standalone 模式选项
type StandaloneOptions struct {
	ConfigFile   string
	CurlFile     string
	JMXFile      string // JMeter .jmx 脚本路径
	HARFile      string // 浏览器 HAR 录制文件路径
	JMXLossy     bool   // 允许 .jmx 中存在会改变负载的丢失项
	Concurrency  uint64
	Requests     uint64
	Timeout      time.Duration
	Duration     time.Duration // 压测持续时间
	RealtimePort int           // 实时报告端口（覆盖配置文件）
	Environment  string        // 选中的环境名（覆盖配置文件里的 environment）
	StorageMode  executor.StorageMode
	ReportPrefix string
	MaxMemory    string
	BaselinePath string // BaselinePath 基线报告路径（上一轮 report.json），非空时输出对比表
	Logger       logger.ILogger
	ConfigFunc   func() *config.Config

	// 压测结束后的行为开关
	NoReport bool // 不生成报告文件
	NoPrint  bool // 不在终端打印报告表格
	NoWait   bool // 压测结束即退出，不驻留实时报告服务器

	// OutputURLs 结果投递简写（kafka:// influxdb:// otel://），可多次指定
	OutputURLs []string
}

// RunStandalone 运行独立模式
func RunStandalone(opts StandaloneOptions) error {
	result := executor.RunTask(executor.RunOptions{
		ConfigFile:    opts.ConfigFile,
		CurlFile:      opts.CurlFile,
		JMXFile:       opts.JMXFile,
		HARFile:       opts.HARFile,
		JMXLossy:      opts.JMXLossy,
		Concurrency:   opts.Concurrency,
		Requests:      opts.Requests,
		Timeout:       opts.Timeout,
		Duration:      opts.Duration,
		RealtimePort:  opts.RealtimePort,
		Environment:   opts.Environment,
		StorageMode:   opts.StorageMode,
		ReportPrefix:  opts.ReportPrefix,
		MaxMemory:     opts.MaxMemory,
		BaselinePath:  opts.BaselinePath,
		Logger:        opts.Logger,
		ConfigFunc:    opts.ConfigFunc,
		IsDistributed: false,
		NoReport:      opts.NoReport,
		NoPrint:       opts.NoPrint,
		NoWait:        opts.NoWait,
		OutputURLs:    opts.OutputURLs,
	})

	return result.Error
}
