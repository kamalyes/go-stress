/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\pkg\statistics\htmlreport\artifact.go
 * @Description: 静态报告产物导出（不依赖 Collector，供分布式 Master 使用）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package htmlreport

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// HTML 报告的静态资源文件名
const (
	artifactCSS    = "report.css"
	artifactJS     = "report.js"
	artifactAction = "report_actions.js"
)

// ExportStaticReport 把一份已构建好的 Report 落成静态报告目录
//
// 与单机链路复用同一套模板与前端资源：分布式压完打开的报告页，与单机跑完的
// 是同一份页面，字段与图表口径不会分家目录内 index.html 会自动加载同目录的
// report.json（report.js 的 autoLoadJSON），因此直接由 HTTP 静态服务即可查看
func ExportStaticReport(report *statistics.Report, dir string) error {
	if report == nil {
		return fmt.Errorf("报告为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建报告目录失败: %w", err)
	}

	// 1. JSON 数据（页面唯一取数来源）
	if err := statistics.WriteReportJSON(report, filepath.Join(dir, statistics.ArtifactJSON)); err != nil {
		return fmt.Errorf("写入 report.json 失败: %w", err)
	}

	// 2. 前端静态资源
	if err := os.WriteFile(filepath.Join(dir, artifactCSS), []byte(reportCSS), 0o644); err != nil {
		return fmt.Errorf("写入 report.css 失败: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, artifactAction), []byte(reportActionsJS), 0o644); err != nil {
		return fmt.Errorf("写入 report_actions.js 失败: %w", err)
	}

	if err := os.WriteFile(filepath.Join(dir, artifactJS), staticReportJS(statistics.ArtifactJSON), 0o644); err != nil {
		return fmt.Errorf("写入 report.js 失败: %w", err)
	}

	// 3. HTML 骨架
	formatter := &HTMLFormatter{IsRealtime: false, JSONFilename: statistics.ArtifactJSON}
	htmlBytes, err := formatter.Format(report)
	if err != nil {
		return fmt.Errorf("生成报告 HTML 失败: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, statistics.ArtifactHTML), htmlBytes, 0o644); err != nil {
		return fmt.Errorf("写入 index.html 失败: %w", err)
	}

	return nil
}
