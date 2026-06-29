/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-24 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-24 10:00:00
 * @FilePath: \go-stress\pkg\statistics\htmlreport\formatter.go
 * @Description: 报告格式化器 - 统一的格式化接口层
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package htmlreport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"strconv"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-toolbox/pkg/mathx"
	"github.com/kamalyes/go-toolbox/pkg/units"
)

// ReportFormatter 报告格式化器接口
type ReportFormatter interface {
	// Format 格式化报告为特定格式的字节数据
	Format(report *statistics.Report) ([]byte, error)

	// ContentType 返回内容类型（如 "text/html", "application/json"）
	ContentType() string
}

// ===== JSON 格式化器 =====

// JSONFormatter JSON格式化器
type JSONFormatter struct {
	Indent bool // 是否格式化输出
}

// Format 格式化为JSON
func (f *JSONFormatter) Format(report *statistics.Report) ([]byte, error) {
	if f.Indent {
		return json.MarshalIndent(report, "", "  ")
	}
	return json.Marshal(report)
}

// ContentType 返回JSON内容类型
func (f *JSONFormatter) ContentType() string {
	return "application/json"
}

// ===== HTML 格式化器 =====

// HTMLFormatter HTML格式化器
type HTMLFormatter struct {
	IsRealtime   bool   // 是否实时模式
	JSONFilename string // JSON数据文件名（用于实时报告加载数据）
}

// reportTemplate 报告页模板，进程内只解析一次
//
// 此前每次 Format 都重新 Parse 一遍二十余 KB 的模板：实时页每被打开一次
// 就要付一次词法/语法分析的代价（毫秒级、数百次分配），而这与报告数据无关
// text/template 解析完成后是只读的，可安全并发 Execute
var (
	reportTemplateOnce sync.Once
	reportTemplate     *template.Template
	reportTemplateErr  error
)

// parsedReportTemplate 取解析好的模板（首次调用时解析）
func parsedReportTemplate() (*template.Template, error) {
	reportTemplateOnce.Do(func() {
		reportTemplate, reportTemplateErr = template.New("report").Parse(reportHTML)
	})
	return reportTemplate, reportTemplateErr
}

// TemplateData 模板渲染数据 - 格式化后的展示数据
type TemplateData struct {
	IsRealtime   bool
	GenerateTime string
	JSONFilename string             // JSON数据文件名(用于实时报告加载数据)
	Report       *statistics.Report // 直接传递 Report,在模板中格式化

	// 格式化的辅助方法(在模板中调用)
	FormatDuration  func(time.Duration) string
	FormatPercent   func(float64) string
	FormatSize      func(float64) string
	FormatErrorMap  func(map[string]uint64) []ErrorStat
	FormatStatusMap func(map[int]uint64) []StatusCodeStat
}

// ErrorStat 错误统计项（用于模板展示）
type ErrorStat struct {
	Error      string
	Count      uint64
	Percentage string
}

// StatusCodeStat 状态码统计项（用于模板展示）
type StatusCodeStat struct {
	StatusCode int
	Count      uint64
	Percentage string
}

// Format 格式化为HTML - 直接传Report给模板，避免中间层转换
func (f *HTMLFormatter) Format(report *statistics.Report) ([]byte, error) {
	// 创建模板数据 - 包含Report和格式化函数
	data := &TemplateData{
		IsRealtime:   f.IsRealtime,
		GenerateTime: time.Now().Format(time.DateTime),
		JSONFilename: f.JSONFilename,
		Report:       report,
		// 格式化函数（模板中可以调用）
		FormatDuration: func(d time.Duration) string { return d.String() },
		FormatPercent:  func(v float64) string { return fmt.Sprintf("%.2f%%", v) },
		FormatSize:     func(v float64) string { return units.BytesSize(v) },
		FormatErrorMap: func(errors map[string]uint64) []ErrorStat {
			return f.convertErrors(errors, report.TotalRequests)
		},
		FormatStatusMap: func(codes map[int]uint64) []StatusCodeStat {
			return f.convertStatusCodes(codes, report.TotalRequests)
		},
	}

	// 解析并渲染模板（模板已缓存，这里只是取用）
	tmpl, err := parsedReportTemplate()
	if err != nil {
		return nil, fmt.Errorf("parse template failed: %w", err)
	}

	// 预分配到模板本体的大小：渲染结果的增量主要是统计数字，页首一次扩容
	// 即可装下，省掉 bytes.Buffer 的反复翻倍拷贝
	var buf bytes.Buffer
	buf.Grow(len(reportHTML))
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("execute template failed: %w", err)
	}

	return buf.Bytes(), nil
}

// ContentType 返回HTML内容类型
func (f *HTMLFormatter) ContentType() string {
	return "text/html; charset=utf-8"
}

// convertToStats 通用的统计转换函数（消除重复）
func convertToStats[K comparable, V any](data map[K]uint64, total uint64, creator func(K, uint64, string) V, sorter func([]V)) []V {
	result := make([]V, 0, len(data))
	for key, count := range data {
		percentage := mathx.Percentage(count, total)
		percentageStr := fmt.Sprintf("%.2f%%", percentage)
		result = append(result, creator(key, count, percentageStr))
	}
	sorter(result)
	return result
}

// convertErrors 转换错误统计为展示格式
func (f *HTMLFormatter) convertErrors(errors map[string]uint64, total uint64) []ErrorStat {
	return convertToStats(errors, total,
		func(err string, count uint64, percentage string) ErrorStat {
			return ErrorStat{
				Error:      err,
				Count:      count,
				Percentage: percentage,
			}
		},
		func(result []ErrorStat) {
			// 按数量降序排序
			mathx.SortByCount(result, func(e ErrorStat) uint64 { return e.Count })
		},
	)
}

// convertStatusCodes 转换状态码统计为展示格式
func (f *HTMLFormatter) convertStatusCodes(codes map[int]uint64, total uint64) []StatusCodeStat {
	return convertToStats(codes, total,
		func(code int, count uint64, percentage string) StatusCodeStat {
			return StatusCodeStat{
				StatusCode: code,
				Count:      count,
				Percentage: percentage,
			}
		},
		func(result []StatusCodeStat) {
			// 按状态码升序排序
			mathx.SortByKey(result, func(s StatusCodeStat) int { return s.StatusCode })
		},
	)
}

// ===== 文本格式化器 =====

// TextFormatter 纯文本格式化器（控制台输出）
type TextFormatter struct{}

// Format 格式化为纯文本
func (f *TextFormatter) Format(report *statistics.Report) ([]byte, error) {
	var buf bytes.Buffer

	buf.WriteString("\n📊 压测统计报告\n\n")
	buf.WriteString(fmt.Sprintf("总请求数: %d\n", report.TotalRequests))
	buf.WriteString(fmt.Sprintf("成功请求: %d\n", report.SuccessRequests))
	buf.WriteString(fmt.Sprintf("失败请求: %d\n", report.FailedRequests))
	buf.WriteString(fmt.Sprintf("成功率: %.2f%%\n", report.SuccessRate))
	buf.WriteString(fmt.Sprintf("QPS: %.2f\n", report.QPS))
	buf.WriteString(fmt.Sprintf("总耗时: %s\n", report.TotalTime))
	buf.WriteString(fmt.Sprintf("最小耗时: %s\n", report.MinLatency))
	buf.WriteString(fmt.Sprintf("最大耗时: %s\n", report.MaxLatency))
	buf.WriteString(fmt.Sprintf("平均耗时: %s\n", report.AvgLatency))
	buf.WriteString(fmt.Sprintf("P50: %s\n", report.P50Latency))
	buf.WriteString(fmt.Sprintf("P90: %s\n", report.P90Latency))
	buf.WriteString(fmt.Sprintf("P95: %s\n", report.P95Latency))
	buf.WriteString(fmt.Sprintf("P99: %s\n", report.P99Latency))
	buf.WriteString(fmt.Sprintf("总数据量: %s\n", units.BytesSize(report.TotalSize)))

	// 错误统计与状态码统计结构相同，只有键的展示方式不同
	writeCountSection(&buf, "错误统计", report.Errors, report.TotalRequests, func(err string) string { return err })
	writeCountSection(&buf, "状态码统计", report.StatusCodes, report.TotalRequests,
		func(code int) string { return strconv.Itoa(code) })

	return buf.Bytes(), nil
}

// writeCountSection 写一段“标题 + 计数（占比）”的统计；统计为空时整段不写
//
// [EN] Writes one section of counts with their share; an empty map writes nothing at all
func writeCountSection[K comparable](buf *bytes.Buffer, title string, counts map[K]uint64, total uint64, keyText func(K) string) {
	if len(counts) == 0 {
		return
	}
	buf.WriteString("\n")
	buf.WriteString(title)
	buf.WriteString(":\n")
	for key, count := range counts {
		percentage := mathx.Percentage(count, total)
		buf.WriteString(fmt.Sprintf("  %s: %d (%.2f%%)\n", keyText(key), count, percentage))
	}
}

// ContentType 返回文本内容类型
func (f *TextFormatter) ContentType() string {
	return "text/plain; charset=utf-8"
}
