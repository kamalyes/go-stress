/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 22:30:00
 * @FilePath: \go-stress\executor\run_strategy.go
 * @Description: 运行策略接口 - 消除独立模式和分布式模式的分支判断
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// RunStrategy 运行策略接口（策略模式）
type RunStrategy interface {
	// PrepareContext 准备执行上下文和信号处理
	PrepareContext(baseCtx context.Context) (context.Context, context.CancelFunc, chan os.Signal)

	// AfterExecution 执行完成后的处理（打印报告、保存文件等）
	AfterExecution(exec *Executor, report *statistics.Report) error

	// WaitForExit 等待退出
	WaitForExit(exec *Executor, sigCh chan os.Signal, ctx context.Context)
}

// StandaloneStrategy 独立模式策略
type StandaloneStrategy struct {
	logger       logger.ILogger
	reportDir    string
	noPrint      bool
	noReport     bool
	noWait       bool
	baselinePath string
}

// NewStandaloneStrategy 创建独立模式策略
//
// reportDir 是本次运行的报告目录（前缀/运行 ID），与存储目录一致
func NewStandaloneStrategy(logger logger.ILogger, reportDir string, noPrint, noReport, noWait bool,
	baselinePath string) *StandaloneStrategy {
	return &StandaloneStrategy{
		logger:       logger,
		reportDir:    reportDir,
		noPrint:      noPrint,
		noReport:     noReport,
		noWait:       noWait,
		baselinePath: baselinePath,
	}
}

// PrepareContext 准备独立模式的上下文（带信号监听）
func (s *StandaloneStrategy) PrepareContext(baseCtx context.Context) (context.Context, context.CancelFunc, chan os.Signal) {
	ctx, cancel := context.WithCancel(baseCtx)

	// 独立模式：启动信号监听
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		defer signal.Stop(sigCh)
		select {
		case <-sigCh:
			// 恢复默认信号处理：再次 Ctrl+C 可直接结束进程
			signal.Stop(sigCh)
			s.logger.Warn("⚠️  收到中断信号，正在停止...再次按 Ctrl+C 强制退出")
			cancel()
		case <-ctx.Done():
		}
	}()

	return ctx, func() {
		signal.Stop(sigCh)
		cancel()
	}, sigCh
}

// AfterExecution 独立模式的后处理（打印报告、保存文件）
func (s *StandaloneStrategy) AfterExecution(exec *Executor, report *statistics.Report) error {
	// 基线对比：必须在打印与保存之前完成，
	// 否则导出的 JSON/HTML 里不会带上对比结果
	if s.baselinePath != "" && report != nil {
		comparison, err := statistics.CompareWithBaseline(report, s.baselinePath)
		if err != nil {
			s.logger.Warnf("⚠️  基线对比失败: %v", err)
		} else {
			report.Baseline = comparison
		}
	}

	// 打印报告
	if !s.noPrint && report != nil {
		report.Print()
		s.printThresholds(report)
	}

	// 保存报告文件
	if !s.noReport {
		if err := saveReports(exec, report, s.reportDir, s.logger); err != nil {
			s.logger.Warnf("⚠️  保存报告失败: %v", err)
			return err
		}
	}

	return nil
}

// printThresholds 打印达标线明细
//
// 与报告表格分开打印：口径不同，混在一起会让人误以为它们是同一组指标
func (s *StandaloneStrategy) printThresholds(report *statistics.Report) {
	if report == nil || len(report.Thresholds) == 0 {
		return
	}
	s.logger.Info("🎯 达标线:")
	for _, t := range report.Thresholds {
		s.logger.Info("   %s", statistics.FormatThreshold(t))
	}
}

// WaitForExit 独立模式的等待退出
func (s *StandaloneStrategy) WaitForExit(exec *Executor, sigCh chan os.Signal, ctx context.Context) {
	if !s.noWait {
		waitForExit(exec, ctx, s.logger)
	}
}

// DistributedStrategy 分布式模式策略（Slave节点）
type DistributedStrategy struct {
	externalCtx context.Context
}

// NewDistributedStrategy 创建分布式模式策略
func NewDistributedStrategy(externalCtx context.Context) *DistributedStrategy {
	return &DistributedStrategy{
		externalCtx: externalCtx,
	}
}

// PrepareContext 准备分布式模式的上下文（使用外部传入的context）
func (d *DistributedStrategy) PrepareContext(baseCtx context.Context) (context.Context, context.CancelFunc, chan os.Signal) {
	// 分布式模式：使用外部 context（由 Master 控制）
	if d.externalCtx != nil {
		return d.externalCtx, func() {}, nil
	}
	// 降级：创建一个新的 context
	ctx, cancel := context.WithCancel(baseCtx)
	return ctx, cancel, nil
}

// AfterExecution 分布式模式的后处理（不做任何操作，由Master统一处理）
func (d *DistributedStrategy) AfterExecution(exec *Executor, report *statistics.Report) error {
	// 分布式模式：不打印报告，不保存文件
	return nil
}

// WaitForExit 分布式模式的等待退出（不等待，由Master控制）
func (d *DistributedStrategy) WaitForExit(exec *Executor, sigCh chan os.Signal, ctx context.Context) {
	// 分布式模式：不等待
}
