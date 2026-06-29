/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 00:00:00
 * @FilePath: \go-stress\pkg\executor\runner_finish.go
 * @Description: 报告保存、内存监控、通知与中止巡检
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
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
	_ "github.com/kamalyes/go-stress/pkg/output/all" // 注册内置输出适配器
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/statistics/deliverable"
	"github.com/kamalyes/go-stress/pkg/statistics/htmlreport"
	"github.com/kamalyes/go-toolbox/pkg/osx"
	"github.com/kamalyes/go-toolbox/pkg/units"
)

// reportDirOf 本次运行的报告目录：前缀/本机运行 ID（未传 TaskID 时即 run_id）
//
// RunTask 开始时确定一次，存储（details.db / badger）与报告文件共用；
// 运行 ID 以秒级时间开头便于排序，带随机后缀保证同一秒多次运行不冲突
func reportDirOf(prefix, runID string) string {
	return filepath.Join(prefix, runID)
}

// ensureReportDir 建报告目录，可重复调用
func ensureReportDir(dir string) error {
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		return fmt.Errorf("创建报告目录失败: %w", err)
	}
	return nil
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
//
// reportDir 由 RunTask 在运行开始时确定，与存储目录是同一个
func saveReports(exec *Executor, report *statistics.Report, reportDir string, log logger.ILogger) error {
	if err := ensureReportDir(reportDir); err != nil {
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
	exporter := htmlreport.NewReportExporter(exec.GetCollector())
	if err := exporter.ExportHTMLWithOverlay(totalDuration, htmlReportFile, report); err != nil {
		return fmt.Errorf("生成HTML报告失败: %w", err)
	}

	log.Info("🌐 在浏览器中打开查看详细图表: %s", fileURL(htmlReportFile))

	// 交付级报告（Markdown + docx）：失败不阻断主流程，终端提示路径
	if report != nil {
		if mdPath, docxPath, err := deliverable.Export(report, reportDir, deliverable.Options{}); err != nil {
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
// 报告路径是相对于工作目录的（如 stress-report/20261226-150305-1a2b3c5d/index.html），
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
