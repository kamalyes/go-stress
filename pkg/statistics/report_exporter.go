/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 21:00:00
 * @FilePath: \go-stress\statistics\report_exporter.go
 * @Description: 报告导出器 - 职责单一化重构
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
)

// ReportExporter 报告导出器（职责单一：只负责导出报告到文件）
type ReportExporter struct {
	collector *Collector
	builder   *ReportBuilder
	logger    logger.ILogger
}

// NewReportExporter 创建报告导出器
func NewReportExporter(collector *Collector) *ReportExporter {
	return &ReportExporter{
		collector: collector,
		builder:   NewReportBuilder(collector),
		logger:    collector.logger,
	}
}

// defaultHTMLDetailsLimit HTML 报告默认携带的明细条数
//
// 历史行为是把全量明细（最多 1000 万条）MarshalIndent 进 JSON 再由浏览器整体
// 加载，文件可达 GB 级、页面打开极慢汇总指标、时序与分布才是报告页的主角，
// 明细只保留一份近端样本用于回看；需要全量明细时用 ExportJSON，
// 或调 ExportHTMLWithLimit 自行放宽
const defaultHTMLDetailsLimit = 2000

// ExportHTML 导出HTML报告（默认携带最近 2000 条明细样本）
func (e *ReportExporter) ExportHTML(totalTime time.Duration, filename string) error {
	return e.ExportHTMLWithLimit(totalTime, filename, defaultHTMLDetailsLimit)
}

// ExportHTMLWithLimit 导出HTML报告（指定详情导出数量）
func (e *ReportExporter) ExportHTMLWithLimit(totalTime time.Duration, filename string, detailsLimit int) error {
	return e.exportHTML(totalTime, filename, detailsLimit, nil)
}

// ExportHTMLWithOverlay 导出 HTML 报告，并用运行期结论覆盖构建报告中的同名字段
//
// 达标线、目标闸门、基线、收尾结果与服务端指标都在收集器之外算出来，构建器无从得知；
// 不叠加就会导致「终端判红、报告页却看不到为什么」
//
// [EN] Exports the HTML report while overlaying run-time conclusions (thresholds, goal,
// [EN] baseline, hook, abort, breakpoint) that the collector-backed builder cannot know about.
func (e *ReportExporter) ExportHTMLWithOverlay(totalTime time.Duration, filename string, overlay *Report) error {
	return e.exportHTML(totalTime, filename, defaultHTMLDetailsLimit, overlay)
}

// exportHTML 导出 HTML 报告的公共实现
func (e *ReportExporter) exportHTML(totalTime time.Duration, filename string, detailsLimit int, overlay *Report) error {
	// 第一步：使用 ReportBuilder 构建完整报告（包含明细）
	report := e.builder.BuildFullReportWithLimit(totalTime, detailsLimit)
	if overlay != nil {
		report.Thresholds = overlay.Thresholds
		report.Goal = overlay.Goal
		report.Baseline = overlay.Baseline
		report.Hook = overlay.Hook
		report.Aborted = overlay.Aborted
		report.Breakpoint = overlay.Breakpoint
		report.Scenarios = overlay.Scenarios
		report.TargetMetrics = overlay.TargetMetrics
		// 执行环境（模式、版本、网络模拟）只在运行结束时由执行器填好，导出时一并带上
		report.Execution = overlay.Execution
		report.RunID = overlay.RunID
	}

	// 第二步：生成报告目录和文件名
	reportDir := filepath.Dir(filename)
	baseName := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	jsonFilename := baseName + ".json"
	jsonFullPath := filepath.Join(reportDir, jsonFilename)

	// 第三步：生成并保存 JSON 数据文件
	// 紧凑序列化：浏览器解析更快、文件体积减半以上，人读交给报告页
	if err := writeReportJSON(report, jsonFullPath); err != nil {
		return fmt.Errorf("write JSON file failed: %w", err)
	}
	e.logger.Info("✅ JSON数据已生成: %s", jsonFullPath)

	// 第四步：生成静态资源文件（CSS、JS）
	if err := e.generateStaticFiles(reportDir, jsonFilename); err != nil {
		return fmt.Errorf("generate static files failed: %w", err)
	}

	// 第五步：使用 HTMLFormatter 格式化为 HTML
	formatter := &HTMLFormatter{
		IsRealtime:   false,
		JSONFilename: jsonFilename,
	}
	htmlBytes, err := formatter.Format(report)
	if err != nil {
		return fmt.Errorf("format HTML failed: %w", err)
	}

	// 第六步：写入 HTML 文件
	if err := os.WriteFile(filename, htmlBytes, 0644); err != nil {
		return fmt.Errorf("write file failed: %w", err)
	}

	e.logger.Info("✅ HTML报告已生成: %s", filename)
	return nil
}

// ExportJSON 导出JSON报告
func (e *ReportExporter) ExportJSON(totalTime time.Duration, filename string, includeDetails bool) error {
	// 使用 ReportBuilder 构建报告
	report := e.builder.BuildReport(totalTime, includeDetails)

	// 使用 JSONFormatter 格式化
	formatter := &JSONFormatter{Indent: true}
	jsonBytes, err := formatter.Format(report)
	if err != nil {
		return fmt.Errorf("format JSON failed: %w", err)
	}

	// 写入文件
	if err := os.WriteFile(filename, jsonBytes, 0644); err != nil {
		return fmt.Errorf("write file failed: %w", err)
	}

	e.logger.Info("✅ JSON报告已生成: %s", filename)
	return nil
}

// generateStaticFiles 生成静态资源文件（CSS、JS）
func (e *ReportExporter) generateStaticFiles(reportDir, jsonFilename string) error {
	if err := e.writeStatic(filepath.Join(reportDir, "report.css"), []byte(reportCSS), "CSS"); err != nil {
		return err
	}

	if err := e.writeStatic(filepath.Join(reportDir, "report_actions.js"), []byte(reportActionsJS), "Actions JS"); err != nil {
		return err
	}

	// 生成 JS 文件（静态模式：IS_REALTIME = false，替换JSON文件名占位符）
	return e.writeStatic(filepath.Join(reportDir, "report.js"), staticReportJS(jsonFilename), "JS")
}

// writeReportJSON 把报告紧凑序列化后写入 path
//
// 单机导出与分布式产物导出都要落一份同样的 report.json，序列化口径只留一份
func writeReportJSON(report *Report, path string) error {
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

// staticReportJS 生成静态模式的 report.js：关闭实时模式并绑定 JSON 文件名
func staticReportJS(jsonFilename string) []byte {
	return reportJSMode("false", jsonFilename, "/stream", false)
}

// writeStatic 写出一个静态资源文件并记录日志
//
// 三种资源的写入与报错只有文件名和展示名不同，逻辑留一份
func (e *ReportExporter) writeStatic(path string, content []byte, label string) error {
	if err := os.WriteFile(path, content, 0644); err != nil {
		return fmt.Errorf("write %s file failed: %w", label, err)
	}
	e.logger.Info("✅ %s文件已生成: %s", label, path)
	return nil
}
