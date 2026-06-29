/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\report\service.go
 * @Description: 报告交付 RPC：交付级报告导出与多轮对比
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package report

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/server/service/common"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/statistics/deliverable"
	"google.golang.org/genproto/googleapis/api/httpbody"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// Settings 报告 RPC 服务构造参数
//
// [EN] Dependencies of the report RPC service.
type Settings struct {
	RunsDir string
	Logger  logger.ILogger
}

// Service 报告 RPC 服务：导出与对比只做协议转换，统计逻辑在 pkg/statistics
//
// [EN] Report RPC service: conversion only; statistics logic lives in pkg/statistics.
type Service struct {
	consolepb.UnimplementedReportServiceServer

	runsDir string
	logger  logger.ILogger
}

// New 创建报告 RPC 服务
//
// [EN] Creates the report RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	return &Service{runsDir: settings.RunsDir, logger: log}
}

// ExportReport 导出交付级报告：md / docx 直接返回文件内容，both 返回下载地址
//
// [EN] Exports a deliverable report: md/docx return file bytes, both returns download URLs.
func (s *Service) ExportReport(ctx context.Context, req *consolepb.ExportReportRequest) (*httpbody.HttpBody, error) {
	runID := strings.TrimSpace(req.GetRunId())
	if runID == "" || strings.ContainsAny(runID, `/\`) || runID == "." || runID == ".." {
		return nil, common.Argument("run_id 非法或缺失")
	}
	dir := filepath.Join(s.runsDir, runID)
	report, err := statistics.LoadReportFile(filepath.Join(dir, statistics.ArtifactJSON))
	if err != nil {
		return nil, common.NotFound("未找到该运行的报告: " + err.Error())
	}
	opts := deliverable.Options{
		Language: languageFromPB(req.GetLang()),
		Project:  strings.TrimSpace(req.GetProject()),
		Issuer:   strings.TrimSpace(req.GetIssuer()),
		Operator: strings.TrimSpace(req.GetOperator()),
	}
	switch req.GetFormat() {
	case consolepb.ReportExportFormat_REPORT_EXPORT_FORMAT_DOCX:
		data, buildErr := deliverable.BuildDocx(report, opts)
		if buildErr != nil {
			return nil, common.Internal(buildErr.Error())
		}
		filename := fmt.Sprintf("report-%s.docx", runID)
		setHeader(ctx, "content-disposition", contentDisposition(filename))
		return &httpbody.HttpBody{
			ContentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
			Data:        data,
		}, nil
	case consolepb.ReportExportFormat_REPORT_EXPORT_FORMAT_PDF:
		data, buildErr := deliverable.BuildPDF(report, opts)
		if buildErr != nil {
			return nil, common.Internal(buildErr.Error())
		}
		filename := fmt.Sprintf("report-%s.pdf", runID)
		setHeader(ctx, "content-disposition", contentDisposition(filename))
		return &httpbody.HttpBody{
			ContentType: "application/pdf",
			Data:        data,
		}, nil
	case consolepb.ReportExportFormat_REPORT_EXPORT_FORMAT_BOTH:
		mdPath, docxPath, exportErr := deliverable.Export(report, dir, opts)
		if exportErr != nil {
			return nil, common.Internal(exportErr.Error())
		}
		payload, marshalErr := json.Marshal(map[string]string{
			"run_id": runID,
			"md":     "/runs/" + runID + "/" + filepath.Base(mdPath),
			"docx":   "/runs/" + runID + "/" + filepath.Base(docxPath),
			"pdf":    "/runs/" + runID + "/" + deliverable.ArtifactPDF,
		})
		if marshalErr != nil {
			return nil, common.Internal(marshalErr.Error())
		}
		return &httpbody.HttpBody{ContentType: "application/json", Data: payload}, nil
	default:
		content := deliverable.BuildMarkdown(report, opts)
		filename := fmt.Sprintf("report-%s.md", runID)
		setHeader(ctx, "content-disposition", contentDisposition(filename))
		return &httpbody.HttpBody{
			ContentType: "text/markdown; charset=utf-8",
			Data:        []byte(content),
		}, nil
	}
}

// CompareReports 多轮报告对比：指标差异、置信区间与趋势
//
// [EN] Compares multiple runs: metric diffs, confidence intervals and trend.
func (s *Service) CompareReports(_ context.Context, req *consolepb.CompareReportsRequest) (*consolepb.CompareReportsResponse, error) {
	runs := req.GetRuns()
	if len(runs) == 0 && len(req.GetRunIds()) > 0 {
		for _, raw := range req.GetRunIds() {
			if id := strings.TrimSpace(raw); id != "" {
				runs = append(runs, &consolepb.ReportRunRef{RunId: id})
			}
		}
	}
	if len(runs) < 2 {
		return nil, common.Argument("至少需要两次运行才能对比")
	}
	reports := make([]*statistics.Report, 0, len(runs))
	labels := make([]statistics.RunLabel, 0, len(runs))
	for _, run := range runs {
		runID := strings.TrimSpace(run.GetRunId())
		if runID == "" || strings.ContainsAny(runID, `/\`) || strings.Contains(runID, "..") {
			return nil, common.Argument("非法 run_id")
		}
		data, err := os.ReadFile(filepath.Join(s.runsDir, runID, statistics.ArtifactJSON))
		if err != nil {
			return nil, common.NotFound("找不到运行报告: " + runID)
		}
		var report statistics.Report
		if err := json.Unmarshal(data, &report); err != nil {
			return nil, common.Argument("解析报告失败: " + err.Error())
		}
		reports = append(reports, &report)
		labels = append(labels, statistics.RunLabel{
			RunID:       runID,
			Label:       run.GetLabel(),
			Version:     run.GetVersion(),
			Environment: run.GetEnvironment(),
		})
	}
	comparison := statistics.CompareRuns(reports, labels)
	return &consolepb.CompareReportsResponse{
		Comparison: comparisonToPB(comparison),
		Markdown:   comparison.RenderMarkdown(),
	}, nil
}

// languageFromPB 报告语言枚举转领域字面量
//
// [EN] Converts the report language enum into the domain literal.
func languageFromPB(lang consolepb.ReportLanguage) string {
	switch lang {
	case consolepb.ReportLanguage_REPORT_LANGUAGE_ZH_CN:
		return "zh-CN"
	case consolepb.ReportLanguage_REPORT_LANGUAGE_ZH_TW:
		return "zh-TW"
	case consolepb.ReportLanguage_REPORT_LANGUAGE_EN:
		return "en"
	default:
		return ""
	}
}

// contentDisposition 生成带 UTF-8 文件名的下载头
//
// [EN] Builds a Content-Disposition header with a UTF-8 filename.
func contentDisposition(filename string) string {
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, filename, url.PathEscape(filename))
}

// setHeader 通过响应头元数据写入自定义 HTTP 头
//
// [EN] Writes a custom HTTP header through response header metadata.
func setHeader(ctx context.Context, key, value string) {
	if err := grpc.SetHeader(ctx, metadata.Pairs(key, value)); err != nil {
		_ = err
	}
}

// comparisonToPB 多轮对比结果转协议
//
// [EN] Converts a multi-run comparison into its proto message.
func comparisonToPB(in *statistics.MultiComparison) *consolepb.ReportComparison {
	if in == nil {
		return nil
	}
	out := &consolepb.ReportComparison{
		Trend:   compareTrendToPB(in.Trend),
		Summary: in.Summary,
	}
	out.Runs = make([]*consolepb.ReportMetricSummary, 0, len(in.Runs))
	for _, run := range in.Runs {
		out.Runs = append(out.Runs, &consolepb.ReportMetricSummary{
			RunId:            run.RunID,
			Label:            run.Label,
			Version:          run.Version,
			Environment:      run.Environment,
			TotalRequests:    run.TotalRequests,
			FailedRequests:   run.FailedRequests,
			SuccessRate:      run.SuccessRate,
			SuccessRateLower: run.SuccessRateLower,
			SuccessRateUpper: run.SuccessRateUpper,
			Qps:              run.QPS,
			AvgLatencyMs:     run.AvgLatencyMS,
			P95LatencyMs:     run.P95LatencyMS,
			P99LatencyMs:     run.P99LatencyMS,
		})
	}
	out.Pairs = make([]*consolepb.ReportPairComparison, 0, len(in.Pairs))
	for _, pair := range in.Pairs {
		item := &consolepb.ReportPairComparison{
			BaseRunId:       pair.BaseRunID,
			CandidateRunId:  pair.CandidateRunID,
			Significant:     pair.Significant,
			Hints:           append([]string(nil), pair.Hints...),
			SuccessRateDiff: pair.SuccessRateDiff,
		}
		item.Metrics = make([]*consolepb.ReportMetricComparison, 0, len(pair.Metrics))
		for _, metric := range pair.Metrics {
			item.Metrics = append(item.Metrics, &consolepb.ReportMetricComparison{
				Name:         metric.Name,
				Unit:         metric.Unit,
				Base:         metric.Base,
				Candidate:    metric.Candidate,
				Delta:        metric.Delta,
				DeltaPercent: metric.DeltaPercent,
				Direction:    compareDirectionToPB(metric.Direction),
				Significant:  metric.Significant,
				Note:         metric.Note,
			})
		}
		out.Pairs = append(out.Pairs, item)
	}
	return out
}

// compareDirectionToPB 对比方向字面量转枚举
//
// [EN] Converts a comparison direction literal into its enum.
func compareDirectionToPB(direction string) consolepb.CompareDirection {
	switch direction {
	case "better":
		return consolepb.CompareDirection_COMPARE_DIRECTION_BETTER
	case "worse":
		return consolepb.CompareDirection_COMPARE_DIRECTION_WORSE
	case "unchanged":
		return consolepb.CompareDirection_COMPARE_DIRECTION_UNCHANGED
	default:
		return consolepb.CompareDirection_COMPARE_DIRECTION_UNSPECIFIED
	}
}

// compareTrendToPB 对比趋势字面量转枚举
//
// [EN] Converts a comparison trend literal into its enum.
func compareTrendToPB(trend string) consolepb.CompareTrend {
	switch trend {
	case "improving":
		return consolepb.CompareTrend_COMPARE_TREND_IMPROVING
	case "regressing":
		return consolepb.CompareTrend_COMPARE_TREND_REGRESSING
	case "stable":
		return consolepb.CompareTrend_COMPARE_TREND_STABLE
	case "insufficient":
		return consolepb.CompareTrend_COMPARE_TREND_INSUFFICIENT
	default:
		return consolepb.CompareTrend_COMPARE_TREND_UNSPECIFIED
	}
}
