/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:00:00
 * @FilePath: \go-stress\mcp\report.go
 * @Description: 报告工具：列出历史运行、读取产物做归因分析
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

// defaultRunsDir 与 Master 的 artifact-dir 默认值保持一致
const defaultRunsDir = "runs"

// reportFileName 与 statistics.ArtifactJSON 一致（此处不引统计包，避免跨层依赖）
const reportFileName = "report.json"

func registerReportTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_report_list",
		Description: "列出历史压测运行（runs/<run_id>/ 下的产物）：目标、并发、成功率、QPS、延迟分位、是否达标" +
			"分析报告前先用它找到 run_id",
		InputSchema: core.Object(map[string]any{
			"dir":   core.Prop("string", "产物根目录；留空用服务端默认的 runs 目录"),
			"limit": core.Prop("integer", "最多返回多少条，默认 10"),
		}),
		Call: core.Bind(s, reportListTool),
	})

	s.Add(&core.Tool{
		Name: "stress_report_analyze",
		Description: "读取一次运行的 report.json / manifest.json / junit.xml，输出指标、状态码分布、错误 TopN、" +
			"最慢接口、达标线与归因建议不传 run_id 时分析最新一次运行",
		InputSchema: core.Object(map[string]any{
			"run_id": core.Prop("string", "运行 ID（任务 ID）；留空分析最新一次"),
			"dir":    core.Prop("string", "产物根目录；留空用服务端默认的 runs 目录"),
		}),
		Call: core.Bind(s, reportAnalyzeTool),
	})

	s.Add(&core.Tool{
		Name: "stress_goal_check",
		Description: "按 report.json 里的达标线判定目标闸门：返回 met / unmet / skipped、逐条实际值与结论" +
			"不传 run_id 时检查最新一次运行；适合在修复后复跑前确认是否满足验收标准",
		InputSchema: core.Object(map[string]any{
			"run_id": core.Prop("string", "运行 ID（任务 ID）；留空检查最新一次"),
			"dir":    core.Prop("string", "产物根目录；留空用服务端默认的 runs 目录"),
		}),
		Call: core.Bind(s, goalCheckTool),
	})
}

// goalCheckTool 目标闸门检查：从报告里的达标线结果收敛为三态结论
//
// [EN] Evaluates the goal gate from the thresholds stored in report.json.
func goalCheckTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		RunID string `json:"run_id"`
		Dir   string `json:"dir"`
	}
	if len(bytes.TrimSpace(args)) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
	}

	root := resolveRunsDir(s, in.Dir)
	runID := strings.TrimSpace(in.RunID)
	if runID == "" {
		latest, err := latestRunID(root)
		if err != nil {
			return nil, err
		}
		runID = latest
	}
	if strings.ContainsAny(runID, `/\`) || runID == "." || runID == ".." {
		return nil, fmt.Errorf("run_id 不能包含路径分隔符: %s", runID)
	}

	dir := filepath.Join(root, runID)
	data, err := os.ReadFile(filepath.Join(dir, reportFileName))
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", filepath.Join(dir, reportFileName), err)
	}
	report, err := decodeObject(data)
	if err != nil {
		return nil, fmt.Errorf("解析 report.json 失败: %w", err)
	}

	criteria := make([]map[string]any, 0, 4)
	passedCount := 0
	if raw, ok := report["thresholds"].([]any); ok {
		for _, item := range raw {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			passed := asBool(entry, "passed")
			if passed {
				passedCount++
			}
			criteria = append(criteria, map[string]any{
				"metric":    asString(entry, "metric"),
				"condition": asString(entry, "condition"),
				"actual":    round2(asFloat(entry, "actual")),
				"passed":    passed,
			})
		}
	}

	status := "skipped"
	summary := "未配置目标标准"
	met := true
	switch {
	case len(criteria) == 0:
	case passedCount == len(criteria):
		status = "met"
		summary = fmt.Sprintf("全部 %d 项目标达成", len(criteria))
	default:
		status = "unmet"
		met = false
		summary = fmt.Sprintf("%d/%d 项目标未达成", len(criteria)-passedCount, len(criteria))
	}

	return map[string]any{
		"run_id":   runID,
		"dir":      dir,
		"goal":     map[string]any{"status": status, "summary": summary, "met": met, "criteria": criteria},
		"goal_met": met,
		"status":   status,
		"summary":  summary,
	}, nil
}

func resolveRunsDir(s *core.Registry, dir string) string {
	if strings.TrimSpace(dir) != "" {
		return strings.TrimSpace(dir)
	}
	if s.RunsDir() != "" {
		return s.RunsDir()
	}
	return defaultRunsDir
}

func reportListTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Dir   string `json:"dir"`
		Limit int    `json:"limit"`
	}
	if len(bytes.TrimSpace(args)) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
	}
	if in.Limit <= 0 {
		in.Limit = 10
	}

	root := resolveRunsDir(s, in.Dir)
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]any{
				"dir":   root,
				"count": 0,
				"runs":  []map[string]any{},
				"note":  "产物目录不存在，还没有历史压测运行；跑完一次任务后生成 report.json 再查看",
			}, nil
		}
		return nil, fmt.Errorf("读取产物目录失败（%s）: %w", root, err)
	}

	type item struct {
		RunID    string
		Started  time.Time
		Detail   map[string]any
		Passed   bool
		HasThres bool
	}
	list := make([]item, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		runDir := filepath.Join(root, entry.Name())
		detail, err := analyzeRunDir(runDir)
		if err != nil {
			continue
		}
		detail["run_id"] = entry.Name()
		list = append(list, item{RunID: entry.Name(), Started: detailTime(detail), Detail: detail})
	}

	sort.Slice(list, func(i, j int) bool {
		if !list[i].Started.Equal(list[j].Started) {
			return list[i].Started.After(list[j].Started)
		}
		return list[i].RunID > list[j].RunID
	})
	if len(list) > in.Limit {
		list = list[:in.Limit]
	}

	runs := make([]map[string]any, 0, len(list))
	for _, entry := range list {
		runs = append(runs, entry.Detail)
	}
	return map[string]any{
		"dir":   root,
		"count": len(runs),
		"runs":  runs,
		"note":  "分析单次运行请把 run_id 传给 stress_report_analyze",
	}, nil
}

func reportAnalyzeTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		RunID string `json:"run_id"`
		Dir   string `json:"dir"`
	}
	if len(bytes.TrimSpace(args)) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
	}

	root := resolveRunsDir(s, in.Dir)
	runID := strings.TrimSpace(in.RunID)
	if runID == "" {
		latest, err := latestRunID(root)
		if err != nil {
			return nil, err
		}
		runID = latest
	}
	if strings.ContainsAny(runID, `/\`) || runID == "." || runID == ".." {
		return nil, fmt.Errorf("run_id 不能包含路径分隔符: %s", runID)
	}

	detail, err := analyzeRunDir(filepath.Join(root, runID))
	if err != nil {
		return nil, err
	}
	detail["run_id"] = runID
	detail["run_dir"] = filepath.Join(root, runID)
	return detail, nil
}

// latestRunID 找到最近一次有产物的运行
func latestRunID(root string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", fmt.Errorf("读取产物目录失败（%s）: %w", root, err)
	}

	latest := ""
	var latestAt time.Time
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, entry.Name(), reportFileName)); err != nil {
			continue
		}
		if latest == "" || info.ModTime().After(latestAt) {
			latest, latestAt = entry.Name(), info.ModTime()
		}
	}
	if latest == "" {
		return "", fmt.Errorf("%s 下没有可分析的报告，请先跑一次压测", root)
	}
	return latest, nil
}

// analyzeRunDir 读取单个运行目录并产出可读结论
func analyzeRunDir(dir string) (map[string]any, error) {
	reportPath := filepath.Join(dir, reportFileName)
	data, err := os.ReadFile(reportPath)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", reportPath, err)
	}
	report, err := decodeObject(data)
	if err != nil {
		return nil, fmt.Errorf("解析 %s 失败: %w", reportPath, err)
	}

	manifest := map[string]any{}
	if raw, err := os.ReadFile(filepath.Join(dir, "manifest.json")); err == nil {
		if decoded, err := decodeObject(raw); err == nil {
			manifest = decoded
		}
	}

	total := asUint(report, "total_requests")
	success := asUint(report, "success_requests")
	failed := asUint(report, "failed_requests")
	successRate := asFloat(report, "success_rate")

	statusCodes := map[string]uint64{}
	if raw, ok := report["status_codes"].(map[string]any); ok {
		for code, value := range raw {
			statusCodes[code] = toUint(value)
		}
	}
	errors := map[string]uint64{}
	if raw, ok := report["errors"].(map[string]any); ok {
		for message, value := range raw {
			errors[message] = toUint(value)
		}
	}

	thresholds := make([]map[string]any, 0, 4)
	thresholdsPassed := true
	if raw, ok := report["thresholds"].([]any); ok {
		for _, item := range raw {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			passed := asBool(entry, "passed")
			if !passed {
				thresholdsPassed = false
			}
			thresholds = append(thresholds, map[string]any{
				"metric":    asString(entry, "metric"),
				"condition": asString(entry, "condition"),
				"actual":    asFloat(entry, "actual"),
				"passed":    passed,
			})
		}
	} else {
		thresholdsPassed = false
	}

	metrics := map[string]any{
		"total_requests":   total,
		"success_requests": success,
		"failed_requests":  failed,
		"success_rate":     round2(successRate),
		"qps":              round2(asFloat(report, "qps")),
		"avg_ms":           round2(asFloat(report, "avg_latency")),
		"min_ms":           round2(asFloat(report, "min_latency")),
		"max_ms":           round2(asFloat(report, "max_latency")),
		"p50_ms":           round2(asFloat(report, "p50_latency")),
		"p90_ms":           round2(asFloat(report, "p90_latency")),
		"p95_ms":           round2(asFloat(report, "p95_latency")),
		"p99_ms":           round2(asFloat(report, "p99_latency")),
		"duration_seconds": asInt(report, "elapsed_seconds"),
	}

	started := firstNonEmpty(asString(manifest, "started_at"), fileTime(dir))
	detail := map[string]any{
		"target":       firstNonEmpty(asString(manifest, "target"), asString(report, "target")),
		"protocol":     firstNonEmpty(asString(manifest, "protocol"), asString(report, "protocol")),
		"concurrency":  firstNonZeroInt(asInt(manifest, "concurrency"), asInt(report, "concurrency")),
		"state":        asString(manifest, "state"),
		"spec_hash":    asString(manifest, "spec_hash"),
		"version":      asString(manifest, "binary_version"),
		"slaves":       asStringSlice(manifest["slaves"]),
		"started_at":   started,
		"completed_at": asString(manifest, "completed_at"),
		"metrics":      metrics,
		"status_codes": statusCodes,
		"errors":       topErrors(errors, 5),
		"slowest_apis": slowestAPIs(report),
		"thresholds":   thresholds,
	}

	// 保留原有 metrics 的两位小数契约，另附复盘需要的原始精度。
	precise := map[string]any{}
	for _, key := range []string{"avg", "min", "max", "p50", "p90", "p95", "p99"} {
		if v, ok := report[key+"_latency"]; ok {
			precise[key+"_ms"] = v
		}
	}
	for _, key := range []string{"qps", "success_rate"} {
		if v, ok := report[key]; ok {
			precise[key] = v
		}
	}
	detail["precise_metrics"] = precise
	for _, key := range []string{"apdex", "is_completed"} {
		if v, ok := report[key]; ok {
			detail[key] = v
		}
	}
	if series, ok := report["timeseries"].(map[string]any); ok {
		if points, ok := series["points"].([]any); ok {
			if peaks := samplePeaks(points); len(peaks) > 0 {
				detail["sample_peaks"] = peaks
			}
		}
	}

	if len(thresholds) > 0 {
		detail["thresholds_passed"] = thresholdsPassed
	}
	goal := goalFromThresholds(thresholds, thresholdsPassed)
	detail["goal"] = goal
	detail["goal_met"] = goal["met"]

	diagnosis, suggestions := diagnose(metrics, statusCodes, errors, thresholds, thresholdsPassed)
	phases, _ := report["phases"].(map[string]any)
	pacing, _ := report["pacing"].(map[string]any)
	knee, _ := report["knee"].(map[string]any)
	if tm, _ := report["target_metrics"].(map[string]any); len(tm) > 0 {
		detail["target_metrics"] = targetMetricsBrief(tm)
		diagnosis, suggestions = diagnoseTargetMetrics(diagnosis, suggestions, tm)
	}
	if gen, _ := report["generator"].(map[string]any); len(gen) > 0 {
		detail["generator"] = gen
		diagnosis, suggestions = diagnoseGenerator(diagnosis, suggestions, gen)
	}
	if txn, _ := report["transactions"].(map[string]any); len(txn) > 0 {
		detail["transactions"] = txn
		diagnosis, suggestions = diagnoseTxn(diagnosis, suggestions, txn)
	}
	if d, _ := report["drift"].(map[string]any); len(d) > 0 {
		detail["drift"] = d
		diagnosis, suggestions = diagnoseDrift(diagnosis, suggestions, d)
	}
	if scn, _ := report["scenarios"].([]any); len(scn) > 0 {
		detail["scenarios"] = scn
		diagnosis, suggestions = diagnoseScenarios(diagnosis, suggestions, scn)
	}
	if rv, _ := report["rendezvous"].([]any); len(rv) > 0 {
		detail["rendezvous"] = rv
		diagnosis, suggestions = diagnoseRendezvous(diagnosis, suggestions, rv)
	}
	if hc, _ := report["cache"].([]any); len(hc) > 0 {
		detail["cache"] = hc
	}
	if ex, _ := report["execution"].(map[string]any); len(ex) > 0 {
		if n, _ := ex["network"].(map[string]any); len(n) > 0 {
			detail["network"] = n
			diagnosis, suggestions = diagnoseNetwork(diagnosis, suggestions, n)
		}
	}
	if bp, _ := report["breakpoint"].(map[string]any); len(bp) > 0 {
		detail["breakpoint"] = bp
		diagnosis, suggestions = diagnoseBreakpoint(diagnosis, suggestions, bp)
	}
	if tr, _ := report["run_trend"].(map[string]any); len(tr) > 0 {
		detail["run_trend"] = tr
		diagnosis, suggestions = diagnoseRunTrend(diagnosis, suggestions, tr)
	}
	if samples, _ := report["slow_samples"].([]any); len(samples) > 0 {
		brief := make([]map[string]any, 0, len(samples))
		for _, raw := range samples {
			sm, _ := raw.(map[string]any)
			cp := make(map[string]any, len(sm))
			for k, v := range sm {
				if k != "response" && k != "curl" { // 报文与复现命令留给报告页，诊断只看耗时构成
					cp[k] = v
				}
			}
			brief = append(brief, cp)
		}
		detail["slow_samples"] = brief
		v, _ := report["slow_verdict"].(map[string]any)
		diagnosis, suggestions = diagnoseSlow(diagnosis, suggestions, brief, v)
	}
	if lanes, _ := report["error_timeline"].([]any); len(lanes) > 0 {
		brief := make([]map[string]any, 0, len(lanes))
		for _, raw := range lanes {
			l, _ := raw.(map[string]any)
			cp := make(map[string]any, len(l))
			for k, v := range l {
				if k != "series" { // 逐秒数据只给画图用，诊断看汇总即可
					cp[k] = v
				}
			}
			brief = append(brief, cp)
		}
		detail["error_timeline"] = brief
		diagnosis, suggestions = diagnoseErrTimeline(diagnosis, suggestions, brief)
	}
	if c, _ := report["capacity"].(map[string]any); len(c) > 0 {
		cp := make(map[string]any, len(c))
		for k, v := range c {
			if k != "points" {
				cp[k] = v
			}
		}
		detail["capacity"] = cp
		diagnosis, suggestions = diagnoseCapacity(diagnosis, suggestions, c)
	}
	if nodes, _ := report["node_stats"].([]any); len(nodes) > 0 {
		detail["node_stats"] = nodes
		diagnosis, suggestions = diagnoseNodes(diagnosis, suggestions, nodes)
	}
	if bm, _ := report["bimodal"].(map[string]any); len(bm) > 0 {
		detail["bimodal"] = bm
		diagnosis, suggestions = diagnoseBimodal(diagnosis, suggestions, bm)
	}
	if onsets := codeOnsets(report); len(onsets) > 0 {
		detail["error_codes"] = onsets
		diagnosis, suggestions = diagnoseCodes(diagnosis, suggestions, onsets)
	}
	if checks := checksBrief(report); checks != nil {
		detail["checks"] = checks
		diagnosis, suggestions = diagnoseChecks(diagnosis, suggestions, checks)
	}
	if net, _ := report["net"].(map[string]any); len(net) > 0 {
		detail["net"] = net
		diagnosis, suggestions = diagnoseNet(diagnosis, suggestions, net)
	}
	if len(knee) > 0 {
		detail["knee"] = knee
		diagnosis, suggestions = diagnoseKnee(diagnosis, suggestions, knee)
	}
	if len(phases) > 0 {
		detail["phases"] = phases
	}
	if len(pacing) > 0 {
		detail["pacing"] = pacing
	}
	diagnosis, suggestions = diagnoseLoad(diagnosis, suggestions, phases, pacing)
	detail["diagnosis"] = diagnosis
	detail["suggestions"] = suggestions
	detail["artifacts"] = map[string]any{
		"report":   "/runs/" + filepath.Base(dir) + "/index.html",
		"junit":    exists(filepath.Join(dir, "junit.xml")),
		"manifest": len(manifest) > 0,
	}

	// 明细里最占体积的是接口级与请求级数据，模型只需要结论
	return shrink(detail), nil
}

// slowestAPIs 按平均耗时倒序取接口，最多 5 条
func slowestAPIs(report map[string]any) []map[string]any {
	raw, ok := report["api_stats"].([]any)
	if !ok {
		return nil
	}

	type stat struct {
		Detail map[string]any
		Avg    float64
	}
	list := make([]stat, 0, len(raw))
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		avg := asFloat(entry, "avg_ms")
		list = append(list, stat{
			Avg: avg,
			Detail: map[string]any{
				"name":         asString(entry, "name"),
				"method":       asString(entry, "method"),
				"url":          asString(entry, "url"),
				"requests":     asUint(entry, "requests"),
				"failed":       asUint(entry, "failed"),
				"success_rate": round2(asFloat(entry, "success_rate")),
				"avg_ms":       round2(avg),
				"p95_ms":       round2(asFloat(entry, "p95_ms")),
				"p99_ms":       round2(asFloat(entry, "p99_ms")),
			},
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Avg > list[j].Avg })
	if len(list) > 5 {
		list = list[:5]
	}

	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		out = append(out, item.Detail)
	}
	return out
}

// samplePeaks 只比较有请求的窗口，同时保留样本量，避免孤立尖峰被误读为持续退化。
func samplePeaks(points []any) map[string]any {
	peaks := map[string]any{}
	var start float64
	peakIndex := -1
	for i, raw := range points {
		p, _ := raw.(map[string]any)
		if i == 0 {
			start = asFloat(p, "t")
		}
		if asUint(p, "req") == 0 {
			continue
		}
		for _, k := range []string{"p95", "qps", "err"} {
			prev, _ := peaks[k].(map[string]any)
			if asFloat(p, k) <= asFloat(prev, "value") {
				continue
			}
			if k == "p95" {
				peakIndex = i
			}
			peaks[k] = map[string]any{"value": asFloat(p, k), "requests": asUint(p, "req"), "offset_sec": asFloat(p, "t") - start}
		}
	}
	// 仅传峰值附近的真实窗口。没有请求的窗口不补零，接口名只留在本地。
	if peakIndex >= 0 {
		peak := peaks["p95"].(map[string]any)
		var nearby []map[string]any
		for j := max(0, peakIndex-2); j <= min(len(points)-1, peakIndex+2); j++ {
			p, _ := points[j].(map[string]any)
			if asUint(p, "req") == 0 || p["p95"] == nil {
				continue
			}
			if j != peakIndex {
				nearby = append(nearby, map[string]any{"offset_sec": asFloat(p, "t") - start, "requests": asUint(p, "req"), "p95_ms": asFloat(p, "p95")})
				continue
			}
			peak["failed"] = asUint(p, "err")
			var slow map[string]any
			rows, _ := p["api"].([]any)
			for _, row := range rows {
				api, _ := row.(map[string]any)
				if asUint(api, "req") > 0 && asFloat(api, "p95") > asFloat(slow, "p95") {
					slow = api
				}
			}
			if slow != nil {
				peak["highest_api_p95_ms"] = asFloat(slow, "p95")
				peak["highest_api_requests"] = asUint(slow, "req")
			}
		}
		if len(nearby) > 0 {
			peak["nearby"] = nearby
		}
	}
	return peaks
}
