/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\mcp\stress\report_test.go
 * @Description: 测试 report.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeRunArtifacts 在 root/runID 下写 report.json，可选 manifest.json，并设置目录修改时间
func writeRunArtifacts(t *testing.T, root, runID string, report, manifest map[string]any, mod time.Time) string {
	t.Helper()
	dir := filepath.Join(root, runID)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	data, err := json.Marshal(report)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, reportFileName), data, 0o644))
	if manifest != nil {
		data, err = json.Marshal(manifest)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0o644))
	}
	if !mod.IsZero() {
		require.NoError(t, os.Chtimes(dir, mod, mod))
	}
	return dir
}

func reportRegistry(t *testing.T, runsDir string) *core.Registry {
	t.Helper()
	return core.NewRegistry("test", t.TempDir(), runsDir)
}

func rawArgs(t *testing.T, v map[string]any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	return data
}

// TestRegisterReportTools 三个报告工具都注册
func TestRegisterReportTools(t *testing.T) {
	registry := core.NewRegistry("test", ".", "runs")
	registerReportTools(registry)
	for _, name := range []string{"stress_report_list", "stress_report_analyze", "stress_goal_check"} {
		_, ok := registry.Get(name)
		assert.True(t, ok, name)
	}
}

// TestGoalCheckTool 三态结论与逐条实际值
func TestGoalCheckTool(t *testing.T) {
	root := t.TempDir()
	writeRunArtifacts(t, root, "met", map[string]any{"thresholds": []any{
		map[string]any{"metric": "p(95)", "condition": "<200", "actual": 123.456, "passed": true},
	}}, nil, time.Time{})
	writeRunArtifacts(t, root, "unmet", map[string]any{"thresholds": []any{
		map[string]any{"metric": "p(95)", "condition": "<200", "actual": 300.0, "passed": false},
		map[string]any{"metric": "qps", "condition": ">10", "actual": 20.0, "passed": true},
		"junk",
	}}, nil, time.Time{})
	writeRunArtifacts(t, root, "none", map[string]any{"total_requests": 1}, nil, time.Time{})
	s := reportRegistry(t, root)

	cases := []struct {
		runID   string
		status  string
		summary string
		met     bool
		count   int
	}{
		{"met", "met", "全部 1 项目标达成", true, 1},
		{"unmet", "unmet", "1/2 项目标未达成", false, 2},
		{"none", "skipped", "未配置目标标准", true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.runID, func(t *testing.T) {
			out, err := goalCheckTool(s, context.Background(), rawArgs(t, map[string]any{"run_id": " " + tc.runID + " "}))
			require.NoError(t, err)
			m := out.(map[string]any)
			assert.Equal(t, tc.runID, m["run_id"])
			assert.Equal(t, filepath.Join(root, tc.runID), m["dir"])
			assert.Equal(t, tc.status, m["status"])
			assert.Equal(t, tc.summary, m["summary"])
			assert.Equal(t, tc.met, m["goal_met"])
			goal := m["goal"].(map[string]any)
			assert.Len(t, goal["criteria"], tc.count)
		})
	}

	out, err := goalCheckTool(s, context.Background(), rawArgs(t, map[string]any{"run_id": "met"}))
	require.NoError(t, err)
	criteria := out.(map[string]any)["goal"].(map[string]any)["criteria"].([]map[string]any)
	assert.Equal(t, map[string]any{"metric": "p(95)", "condition": "<200", "actual": 123.46, "passed": true}, criteria[0])
}

// TestGoalCheckToolErrors 参数非法、路径穿越、报告缺失或损坏、无历史运行
func TestGoalCheckToolErrors(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "broken"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "broken", reportFileName), []byte("{"), 0o644))
	s := reportRegistry(t, root)
	ctx := context.Background()

	_, err := goalCheckTool(s, ctx, json.RawMessage(`{"run_id":1}`))
	assert.ErrorContains(t, err, "参数解析失败")

	for _, id := range []string{"../x", `a\b`, ".", ".."} {
		_, err = goalCheckTool(s, ctx, rawArgs(t, map[string]any{"run_id": id}))
		assert.ErrorContains(t, err, "run_id 不能包含路径分隔符", id)
	}

	_, err = goalCheckTool(s, ctx, rawArgs(t, map[string]any{"run_id": "missing"}))
	assert.ErrorContains(t, err, "读取")

	_, err = goalCheckTool(s, ctx, rawArgs(t, map[string]any{"run_id": "broken"}))
	assert.ErrorContains(t, err, "解析 report.json 失败")

	_, err = goalCheckTool(reportRegistry(t, t.TempDir()), ctx, nil)
	assert.ErrorContains(t, err, "没有可分析的报告")
}

// TestGoalCheckToolLatest 不传 run_id 时取最新运行
func TestGoalCheckToolLatest(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeRunArtifacts(t, root, "old", map[string]any{}, nil, now.Add(-time.Hour))
	writeRunArtifacts(t, root, "new", map[string]any{}, nil, now)
	out, err := goalCheckTool(reportRegistry(t, root), context.Background(), json.RawMessage("  "))
	require.NoError(t, err)
	assert.Equal(t, "new", out.(map[string]any)["run_id"])
}

// TestResolveRunsDir 入参优先，其次注册表配置
func TestResolveRunsDir(t *testing.T) {
	s := core.NewRegistry("test", ".", "/data/runs")
	assert.Equal(t, "/tmp/x", resolveRunsDir(s, " /tmp/x "))
	assert.Equal(t, "/data/runs", resolveRunsDir(s, "  "))

	// 注册表未指定时取默认 runs
	assert.Equal(t, defaultRunsDir, resolveRunsDir(core.NewRegistry("test", ".", ""), ""))
}

// TestReportListTool 目录不存在给提示；按开始时间倒序并截断
func TestReportListTool(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	out, err := reportListTool(reportRegistry(t, missing), context.Background(), nil)
	require.NoError(t, err)
	m := out.(map[string]any)
	assert.Equal(t, 0, m["count"])
	assert.Equal(t, []map[string]any{}, m["runs"])
	assert.Contains(t, m["note"], "产物目录不存在")

	root := t.TempDir()
	writeRunArtifacts(t, root, "a", map[string]any{}, map[string]any{"started_at": "2026-12-01T10:00:00Z"}, time.Time{})
	writeRunArtifacts(t, root, "b", map[string]any{}, map[string]any{"started_at": "2026-12-03T10:00:00Z"}, time.Time{})
	writeRunArtifacts(t, root, "c", map[string]any{}, map[string]any{"started_at": "2026-12-02T10:00:00Z"}, time.Time{})
	require.NoError(t, os.MkdirAll(filepath.Join(root, "empty"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o644))

	out, err = reportListTool(reportRegistry(t, t.TempDir()), context.Background(), rawArgs(t, map[string]any{"dir": root, "limit": 2}))
	require.NoError(t, err)
	m = out.(map[string]any)
	assert.Equal(t, root, m["dir"])
	assert.Equal(t, 2, m["count"])
	runs := m["runs"].([]map[string]any)
	assert.Equal(t, "b", runs[0]["run_id"])
	assert.Equal(t, "c", runs[1]["run_id"])

	out, err = reportListTool(reportRegistry(t, root), context.Background(), rawArgs(t, map[string]any{"limit": 0}))
	require.NoError(t, err)
	assert.Equal(t, 3, out.(map[string]any)["count"], "无效目录被跳过，limit<=0 取默认")

	_, err = reportListTool(reportRegistry(t, root), context.Background(), json.RawMessage(`{"limit":"x"}`))
	assert.ErrorContains(t, err, "参数解析失败")
}

// TestReportAnalyzeTool 带回 run_id 与 run_dir；校验 run_id
func TestReportAnalyzeTool(t *testing.T) {
	root := t.TempDir()
	writeRunArtifacts(t, root, "r1", map[string]any{"total_requests": 10, "success_rate": 100}, nil, time.Time{})
	s := reportRegistry(t, root)

	out, err := reportAnalyzeTool(s, context.Background(), nil)
	require.NoError(t, err)
	m := out.(map[string]any)
	assert.Equal(t, "r1", m["run_id"])
	assert.Equal(t, filepath.Join(root, "r1"), m["run_dir"])

	_, err = reportAnalyzeTool(s, context.Background(), rawArgs(t, map[string]any{"run_id": "a/b"}))
	assert.ErrorContains(t, err, "run_id 不能包含路径分隔符")
	_, err = reportAnalyzeTool(s, context.Background(), rawArgs(t, map[string]any{"run_id": "zz"}))
	assert.ErrorContains(t, err, "读取")
	_, err = reportAnalyzeTool(s, context.Background(), json.RawMessage(`[`))
	assert.ErrorContains(t, err, "参数解析失败")
	_, err = reportAnalyzeTool(reportRegistry(t, filepath.Join(root, "missing")), context.Background(), nil)
	assert.ErrorContains(t, err, "读取产物目录失败")
}

// TestLatestRunID 只看有 report.json 的目录，按修改时间取最新
func TestLatestRunID(t *testing.T) {
	root := t.TempDir()
	_, err := latestRunID(root)
	assert.ErrorContains(t, err, "下没有可分析的报告")

	now := time.Now()
	writeRunArtifacts(t, root, "older", map[string]any{}, nil, now.Add(-2*time.Hour))
	writeRunArtifacts(t, root, "newer", map[string]any{}, nil, now.Add(-time.Hour))
	noReport := filepath.Join(root, "no-report")
	require.NoError(t, os.MkdirAll(noReport, 0o755))
	require.NoError(t, os.Chtimes(noReport, now, now))

	id, err := latestRunID(root)
	require.NoError(t, err)
	assert.Equal(t, "newer", id)

	_, err = latestRunID(filepath.Join(root, "missing"))
	assert.ErrorContains(t, err, "读取产物目录失败")
}

// TestAnalyzeRunDirCore 指标换算、manifest 优先、达标线、裁剪与产物标记
func TestAnalyzeRunDirCore(t *testing.T) {
	root := t.TempDir()
	report := map[string]any{
		"total_requests": 100, "success_requests": 95, "failed_requests": 5, "success_rate": 95.004,
		"qps": 33.336, "avg_latency": 10.555, "p50_latency": 8, "p99_latency": 90, "elapsed_seconds": 30,
		"target": "http://report", "protocol": "http", "concurrency": 8,
		"status_codes": map[string]any{"200": 95, "503": 5},
		"errors":       map[string]any{"timeout": 5},
		"thresholds": []any{
			map[string]any{"metric": "p(95)", "condition": "<50", "actual": 60, "passed": false},
		},
		"request_details": []any{1},
		"timeseries":      map[string]any{"points": []any{}},
	}
	manifest := map[string]any{"target": "http://manifest", "concurrency": 0, "state": "completed",
		"spec_hash": "h", "binary_version": "v1", "slaves": []any{"s1", "s2"},
		"started_at": "2026-12-01T10:00:00Z", "completed_at": "2026-12-01T10:00:30Z"}
	dir := writeRunArtifacts(t, root, "run-1", report, manifest, time.Time{})
	require.NoError(t, os.WriteFile(filepath.Join(dir, "junit.xml"), []byte("<x/>"), 0o644))

	detail, err := analyzeRunDir(dir)
	require.NoError(t, err)
	assert.Equal(t, "http://manifest", detail["target"], "manifest 优先")
	assert.Equal(t, "http", detail["protocol"], "manifest 缺失回退报告")
	assert.Equal(t, 8, detail["concurrency"], "manifest 为 0 回退报告")
	assert.Equal(t, "completed", detail["state"])
	assert.Equal(t, "v1", detail["version"])
	assert.Equal(t, []string{"s1", "s2"}, detail["slaves"])
	assert.Equal(t, "2026-12-01T10:00:00Z", detail["started_at"])

	metrics := detail["metrics"].(map[string]any)
	assert.Equal(t, uint64(100), metrics["total_requests"])
	assert.Equal(t, 95.0, metrics["success_rate"])
	assert.Equal(t, 33.34, metrics["qps"])
	assert.Equal(t, 10.56, metrics["avg_ms"])
	assert.Equal(t, 30, metrics["duration_seconds"])

	assert.Equal(t, map[string]uint64{"200": 95, "503": 5}, detail["status_codes"])
	assert.Equal(t, false, detail["thresholds_passed"])
	assert.Equal(t, false, detail["goal_met"])
	assert.Equal(t, "unmet", detail["goal"].(map[string]any)["status"])
	assert.NotContains(t, detail, "request_details")
	assert.NotContains(t, detail, "timeseries")
	assert.Equal(t, map[string]any{"report": "/runs/run-1/index.html", "junit": true, "manifest": true}, detail["artifacts"])

	diagnosis := detail["diagnosis"].([]string)
	assert.Contains(t, diagnosis, "服务端错误（5xx）5 次：目标服务自身或下游依赖扛不住当前压力")
	assert.Contains(t, diagnosis, "超时 5 次：请求在超时时间内没有返回，可能是排队/慢查询/下游阻塞")
	assert.NotEmpty(t, detail["suggestions"])
}

// TestAnalyzeRunDirNoManifest 无 manifest 时开始时间取文件修改时间，无达标线不写 thresholds_passed
func TestAnalyzeRunDirNoManifest(t *testing.T) {
	dir := writeRunArtifacts(t, t.TempDir(), "r", map[string]any{"total_requests": 0}, nil, time.Time{})
	mod := time.Date(2026, 12, 2, 9, 0, 0, 0, time.Local)
	require.NoError(t, os.Chtimes(filepath.Join(dir, reportFileName), mod, mod))

	detail, err := analyzeRunDir(dir)
	require.NoError(t, err)
	assert.Equal(t, mod.Format(time.RFC3339), detail["started_at"])
	assert.NotContains(t, detail, "thresholds_passed")
	assert.Equal(t, "skipped", detail["goal"].(map[string]any)["status"])
	assert.Equal(t, map[string]any{"report": "/runs/r/index.html", "junit": false, "manifest": false}, detail["artifacts"])
	assert.Equal(t, []string{"报告里没有任何请求记录，这一轮没有真正发压"}, detail["diagnosis"])
}

// TestAnalyzeRunDirSections 各附加分区写入明细并裁掉逐点数据
func TestAnalyzeRunDirSections(t *testing.T) {
	report := map[string]any{
		"total_requests": 10, "success_rate": 100,
		"transactions":   map[string]any{"steps": 2, "tps": 1, "success_rate": 100},
		"scenarios":      []any{map[string]any{"name": "s"}},
		"cache":          []any{map[string]any{"api": "a"}},
		"execution":      map[string]any{"network": map[string]any{"latency_ms": 50}},
		"breakpoint":     map[string]any{"broke": false},
		"slow_samples":   []any{map[string]any{"api": "a", "duration_ms": 9, "response": "body", "curl": "curl x"}},
		"error_timeline": []any{map[string]any{"pattern": "p", "kind": "burst", "series": []any{1}}},
		"capacity":       map[string]any{"peak_vu": 1, "points": []any{1}},
		"net":            map[string]any{"peak_rx_bps": 1},
		"knee":           map[string]any{"found": false},
		"phases":         map[string]any{"samples": 0},
		"pacing":         map[string]any{"scaled": 0},
	}
	dir := writeRunArtifacts(t, t.TempDir(), "r", report, nil, time.Time{})
	detail, err := analyzeRunDir(dir)
	require.NoError(t, err)
	for _, key := range []string{"transactions", "scenarios", "cache", "network", "breakpoint", "slow_samples",
		"error_timeline", "capacity", "net", "knee", "phases", "pacing"} {
		assert.Contains(t, detail, key)
	}
	sample := detail["slow_samples"].([]map[string]any)[0]
	assert.NotContains(t, sample, "response")
	assert.NotContains(t, sample, "curl")
	assert.NotContains(t, detail["error_timeline"].([]map[string]any)[0], "series")
	assert.NotContains(t, detail["capacity"].(map[string]any), "points")
}

// TestAnalyzeRunDirErrors 报告缺失或损坏
func TestAnalyzeRunDirErrors(t *testing.T) {
	_, err := analyzeRunDir(t.TempDir())
	assert.ErrorContains(t, err, "读取")

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, reportFileName), []byte("[]"), 0o644))
	_, err = analyzeRunDir(dir)
	assert.ErrorContains(t, err, "解析")
}

// TestSlowestAPIsSortLimit 按平均耗时倒序取前 5，跳过非对象，无 api_stats 返回 nil
func TestSlowestAPIsSortLimit(t *testing.T) {
	assert.Nil(t, slowestAPIs(map[string]any{}))

	stats := []any{"junk"}
	for i := 1; i <= 7; i++ {
		stats = append(stats, map[string]any{"name": string(rune('a' + i)), "avg_ms": float64(i), "requests": json.Number("3"),
			"success_rate": 99.999})
	}
	out := slowestAPIs(map[string]any{"api_stats": stats})
	require.Len(t, out, 5)
	assert.Equal(t, "h", out[0]["name"])
	assert.Equal(t, 7.0, out[0]["avg_ms"])
	assert.Equal(t, uint64(3), out[0]["requests"])
	assert.Equal(t, 100.0, out[0]["success_rate"])
	assert.Equal(t, "d", out[4]["name"])
}
