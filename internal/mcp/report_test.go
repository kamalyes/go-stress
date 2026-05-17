/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 11:00:00
 * @FilePath: \go-stress\mcp\report_test.go
 * @Description: 报告工具测试：列表、分析、非法 run_id、最新运行选择
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeRun 造一份运行产物（字段形状与 statistics.Report 的 JSON 输出一致）
func writeRun(t *testing.T, root, runID string, started time.Time, report map[string]any) {
	t.Helper()
	dir := filepath.Join(root, runID)
	require.NoError(t, os.MkdirAll(dir, 0o755))

	data, err := json.Marshal(report)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "report.json"), data, 0o644))

	manifest := map[string]any{
		"run_id":         runID,
		"target":         "https://api.example.com/orders",
		"protocol":       "http",
		"concurrency":    200,
		"state":          "completed",
		"spec_hash":      "abc123",
		"binary_version": "test",
		"started_at":     started.Format(time.RFC3339),
		"completed_at":   started.Add(2 * time.Minute).Format(time.RFC3339),
	}
	raw, err := json.Marshal(manifest)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o644))
}

func newReportServer(t *testing.T, root string) *Server {
	t.Helper()
	server := NewServer(logger.NewEmptyLogger(), "test")
	server.SetRunsDir(root)
	return server
}

func TestReportListAndAnalyze(t *testing.T) {
	root := t.TempDir()
	base := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)

	writeRun(t, root, "run-old", base.Add(-time.Hour), map[string]any{
		"total_requests":   100,
		"success_requests": 100,
		"failed_requests":  0,
		"success_rate":     100.0,
		"qps":              10.0,
		"avg_latency":      20.0,
		"p50_latency":      18.0,
		"p95_latency":      30.0,
		"p99_latency":      40.0,
		"elapsed_seconds":  10,
	})
	writeRun(t, root, "run-new", base, map[string]any{
		"total_requests":   1000,
		"success_requests": 940,
		"failed_requests":  60,
		"success_rate":     94.0,
		"qps":              190.5,
		"avg_latency":      120.0,
		"p50_latency":      90.0,
		"p95_latency":      600.0,
		"p99_latency":      1500.0,
		"elapsed_seconds":  5,
		"status_codes":     map[string]any{"200": 940, "502": 60},
		"errors":           map[string]any{"read tcp: connection reset by peer": 60},
		"thresholds": []any{
			map[string]any{"metric": "http_req_duration", "condition": "p(95)<300", "actual": 600.0, "passed": false},
		},
		"api_stats": []any{
			map[string]any{"name": "下单", "method": "POST", "url": "https://api.example.com/orders", "requests": 1000,
				"failed": 60, "success_rate": 94.0, "avg_latency": 120.0, "p95_latency": 600.0, "p99_latency": 1500.0},
		},
	})

	server := newReportServer(t, root)

	text, isErr, err := server.CallTool(context.Background(), "stress_report_list", json.RawMessage(`{"limit":5}`))
	require.NoError(t, err)
	require.False(t, isErr)

	var list struct {
		Count int `json:"count"`
		Runs  []struct {
			RunID string `json:"run_id"`
		} `json:"runs"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &list))
	assert.Equal(t, 2, list.Count)
	require.Len(t, list.Runs, 2)
	assert.Equal(t, "run-new", list.Runs[0].RunID, "应按开始时间倒序")

	// 不传 run_id 时分析最新一次
	text, isErr, err = server.CallTool(context.Background(), "stress_report_analyze", json.RawMessage(`{}`))
	require.NoError(t, err)
	require.False(t, isErr)

	var analysis struct {
		RunID       string         `json:"run_id"`
		Target      string         `json:"target"`
		Metrics     map[string]any `json:"metrics"`
		Diagnosis   []string       `json:"diagnosis"`
		Suggestions []string       `json:"suggestions"`
		Slowest     []map[string]any
		Passed      *bool `json:"thresholds_passed"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &analysis))
	assert.Equal(t, "run-new", analysis.RunID)
	assert.Equal(t, "https://api.example.com/orders", analysis.Target)
	require.Contains(t, analysis.Metrics, "success_rate")
	assert.InDelta(t, 94.0, analysis.Metrics["success_rate"].(float64), 0.01)
	require.NotNil(t, analysis.Passed)
	assert.False(t, *analysis.Passed)
	assert.NotEmpty(t, analysis.Diagnosis)
	assert.NotEmpty(t, analysis.Suggestions)
}

func TestReportAnalyzeRejectsPathTraversal(t *testing.T) {
	server := newReportServer(t, t.TempDir())

	text, isErr, err := server.CallTool(context.Background(), "stress_report_analyze", json.RawMessage(`{"run_id":"../etc"}`))
	require.NoError(t, err)
	assert.True(t, isErr)
	assert.Contains(t, text, "路径分隔符")
}

func TestReportAnalyzeWithoutArtifacts(t *testing.T) {
	root := t.TempDir()
	server := newReportServer(t, root)

	text, isErr, err := server.CallTool(context.Background(), "stress_report_analyze", json.RawMessage(`{}`))
	require.NoError(t, err)
	assert.True(t, isErr)
	assert.Contains(t, text, "没有可分析的报告")
}
