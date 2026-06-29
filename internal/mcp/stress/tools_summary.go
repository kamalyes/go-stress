/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 21:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 21:10:00
 * @FilePath: \go-stress\internal\mcp\stress\tools_summary.go
 * @Description: 配置与报告摘要、达标视图
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"fmt"
	"sort"
	"strings"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// loadConfigText 解析配置文本
func loadConfigText(text, format string) (*config.Config, error) {
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("配置不能为空")
	}

	if format == "" {
		format = "yaml"
		if strings.HasPrefix(strings.TrimSpace(text), "{") {
			format = "json"
		}
	}
	return config.NewLoader().WithLogger(logger.NewEmptyLogger()).LoadFromBytes([]byte(text), format)
}

// summarizeConfig 输出便于模型理解的结构化摘要
func summarizeConfig(cfg *config.Config) map[string]any {
	if cfg == nil {
		return nil
	}

	apis := make([]map[string]any, 0, len(cfg.APIs))
	for _, api := range cfg.APIs {
		verifies := make([]map[string]any, 0, len(api.Verify))
		for _, v := range api.Verify {
			item := map[string]any{"type": string(v.Type)}
			if v.JSONPath != "" {
				item["jsonpath"] = v.JSONPath
			}
			if v.Operator != "" {
				item["operator"] = string(v.Operator)
			}
			item["expect"] = v.Expect
			verifies = append(verifies, item)
		}

		extractors := make([]map[string]any, 0, len(api.Extractors))
		for _, e := range api.Extractors {
			item := map[string]any{"name": e.Name, "type": string(e.Type)}
			if e.JSONPath != "" {
				item["jsonpath"] = e.JSONPath
			}
			if e.Header != "" {
				item["header"] = e.Header
			}
			if e.Selector != "" {
				item["selector"] = e.Selector
			}
			if e.Attribute != "" {
				item["attribute"] = e.Attribute
			}
			extractors = append(extractors, item)
		}

		apis = append(apis, map[string]any{
			"name":       api.Name,
			"method":     api.Method,
			"url":        api.URL,
			"depends_on": api.DependsOn,
			"verify":     verifies,
			"extractors": extractors,
		})
	}

	variables := make([]string, 0, len(cfg.Variables))
	for name := range cfg.Variables {
		variables = append(variables, name)
	}
	sort.Strings(variables)

	summary := map[string]any{
		"protocol":    string(cfg.Protocol),
		"concurrency": cfg.Concurrency,
		"requests":    cfg.Requests,
		"duration":    cfg.Duration.String(),
		"timeout":     cfg.Timeout.String(),
		"apis":        apis,
		"variables":   variables,
		"thresholds":  cfg.Thresholds,
	}
	if strings.TrimSpace(cfg.URL) != "" {
		summary["url"] = cfg.URL
	}
	if strings.TrimSpace(cfg.Host) != "" {
		summary["host"] = cfg.Host
	}
	if strings.TrimSpace(cfg.Topic) != "" {
		summary["topic"] = cfg.Topic
	}
	if strings.TrimSpace(cfg.Command) != "" {
		summary["command"] = cfg.Command
	}
	if cfg.CSVData != nil {
		summary["csv_data"] = map[string]any{"path": cfg.CSVData.Path, "variables": cfg.CSVData.Variables}
	}
	if cfg.Notify != nil {
		summary["notify"] = map[string]any{"kind": cfg.Notify.Kind, "on": cfg.Notify.On}
	}
	if cfg.Advanced != nil {
		summary["advanced"] = map[string]any{
			"target_qps": cfg.Advanced.TargetQPS,
			"ramp_up":    cfg.Advanced.RampUp.String(),
			"stages":     cfg.Advanced.Stages,
		}
	}
	return summary
}

// summarizeReport 压测报告摘要
func summarizeReport(report *statistics.Report) map[string]any {
	thresholds := make([]map[string]any, 0, len(report.Thresholds))
	for _, item := range report.Thresholds {
		thresholds = append(thresholds, map[string]any{
			"metric":    item.Metric,
			"condition": item.Condition,
			"actual":    item.Actual,
			"passed":    item.Passed,
		})
	}

	goal := report.Goal
	if goal == nil {
		goal = statistics.BuildGoalResult(report.Thresholds)
	}
	return map[string]any{
		"total_requests":   report.TotalRequests,
		"success_requests": report.SuccessRequests,
		"failed_requests":  report.FailedRequests,
		"skipped_requests": report.SkippedRequests,
		"success_rate":     report.SuccessRate,
		"qps":              report.QPS,
		"avg_ms":           millis(report.AvgLatency),
		"min_ms":           millis(report.MinLatency),
		"max_ms":           millis(report.MaxLatency),
		"p50_ms":           millis(report.P50Latency),
		"p90_ms":           millis(report.P90Latency),
		"p95_ms":           millis(report.P95Latency),
		"p99_ms":           millis(report.P99Latency),
		"thresholds":       thresholds,
		"goal":             goalView(goal),
		"goal_met":         goal.Passed(),
		"status_codes":     report.StatusCodes,
		"errors":           topErrors(report.Errors, 10),
	}
}

// goalView 目标闸门的模型可读视图
//
// [EN] Model-friendly view of the goal gate.
func goalView(goal *statistics.GoalResult) map[string]any {
	if goal == nil {
		return map[string]any{"status": string(statistics.GoalStatusSkipped), "summary": "未配置目标标准"}
	}
	view := map[string]any{
		"status":  string(goal.Status),
		"summary": goal.Summary,
		"met":     goal.Passed(),
	}
	criteria := make([]map[string]any, 0, len(goal.Criteria))
	for _, item := range goal.Criteria {
		criteria = append(criteria, map[string]any{
			"metric":    item.Metric,
			"condition": item.Condition,
			"actual":    item.Actual,
			"passed":    item.Passed,
		})
	}
	if len(criteria) > 0 {
		view["criteria"] = criteria
	}
	return view
}
