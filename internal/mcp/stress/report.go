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
	"strconv"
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

// diagnose 把指标翻译成人能读的结论与下一步动作
func diagnose(metrics map[string]any, statusCodes map[string]uint64, errors map[string]uint64,
	thresholds []map[string]any, thresholdsPassed bool) ([]string, []string) {

	diagnosis := make([]string, 0, 4)
	suggestions := make([]string, 0, 4)

	total := asUint(metrics, "total_requests")
	successRate := asFloat(metrics, "success_rate")
	p50 := asFloat(metrics, "p50_ms")
	p99 := asFloat(metrics, "p99_ms")
	qps := asFloat(metrics, "qps")

	if total == 0 {
		return []string{"报告里没有任何请求记录，这一轮没有真正发压"}, []string{"确认任务是否启动成功、Slave 是否在线"}
	}

	if successRate >= 99.99 && len(errors) == 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("成功率 %.2f%%，本轮没有失败请求", successRate))
	} else {
		diagnosis = append(diagnosis, fmt.Sprintf("成功率 %.2f%%，失败 %d 次",
			successRate, asUint(metrics, "failed_requests")))
	}

	// 状态码：先把 5xx / 4xx 的分档说清楚
	var serverErr, clientErr uint64
	for code, count := range statusCodes {
		value, err := strconv.Atoi(code)
		switch {
		case err == nil && value >= 500:
			serverErr += count
		case err == nil && value >= 400:
			clientErr += count
		}
	}
	switch {
	case serverErr > 0:
		diagnosis = append(diagnosis, fmt.Sprintf("服务端错误（5xx）%d 次：目标服务自身或下游依赖扛不住当前压力", serverErr))
		suggestions = append(suggestions, "先用更低并发复跑一次，确认 5xx 随并发上升而不是恒定出现；若随并发上升即为容量拐点")
	case clientErr > 0:
		diagnosis = append(diagnosis, fmt.Sprintf("客户端错误（4xx）%d 次：更像用例问题（参数、鉴权、变量未渲染）而非服务端容量", clientErr))
		suggestions = append(suggestions, "检查接口参数与 {{.变量}} 是否都已定义、鉴权 Token 是否有效")
	}

	// 错误文本归类：超时与连接层要分开看
	timeoutCount, connCount := uint64(0), uint64(0)
	for message, count := range errors {
		lower := strings.ToLower(message)
		if strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline") {
			timeoutCount += count
		}
		if strings.Contains(lower, "refused") || strings.Contains(lower, "reset") || strings.Contains(lower, "eof") ||
			strings.Contains(lower, "no such host") || strings.Contains(lower, "broken pipe") {
			connCount += count
		}
	}
	if timeoutCount > 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("超时 %d 次：请求在超时时间内没有返回，可能是排队/慢查询/下游阻塞", timeoutCount))
		suggestions = append(suggestions, "看最慢接口的 p95：若已接近 timeout，先把超时放宽做一次对照，再定位慢在服务端还是下游")
	}
	if connCount > 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("连接层错误 %d 次：连接被拒/被重置，常见于端口耗尽、网关限流或实例扩缩容", connCount))
		suggestions = append(suggestions, "确认压测机 ulimit、TIME_WAIT 数量与目标网关的连接上限")
	}

	// 长尾：p99 远高于 p50 说明少数请求被卡住
	if p50 > 0 && p99 > p50*5 {
		diagnosis = append(diagnosis, fmt.Sprintf("长尾明显：p99 %.0fms 是 p50 %.0fms 的 %.1f 倍", p99, p50, p99/p50))
		suggestions = append(suggestions, "长尾通常来自连接池等待、GC 或锁竞争；把并发阶梯（50/100/200）跑一遍看 p99 何时抬升")
	}
	if qps > 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("实测吞吐 %.2f QPS", qps))
	}

	if len(thresholds) == 0 {
		suggestions = append(suggestions, "本轮没有配置 thresholds 达标线，无法自动判定是否达标；建议补充 p(95)、http_req_failed 两条")
	} else if !thresholdsPassed {
		failed := make([]string, 0, len(thresholds))
		for _, item := range thresholds {
			if asBool(item, "passed") {
				continue
			}
			failed = append(failed, fmt.Sprintf("%s %s（实际 %.2f）",
				asString(item, "metric"), asString(item, "condition"), asFloat(item, "actual")))
		}
		diagnosis = append(diagnosis, "达标线未通过: "+strings.Join(failed, "；"))
		suggestions = append(suggestions, "把未通过的指标作为回归基线，修复后复跑同一份配置对比")
	} else {
		diagnosis = append(diagnosis, "全部达标线通过")
	}

	if len(suggestions) == 0 {
		suggestions = append(suggestions, "指标正常，可以按 1.5~2 倍并发继续阶梯加压，观察拐点")
	}
	return diagnosis, suggestions
}

// targetMetricsBrief 服务端指标去掉逐点曲线，只留模型需要的统计与相关度
func targetMetricsBrief(tm map[string]any) map[string]any {
	out := map[string]any{"source": tm["source"], "suspect": tm["suspect"]}
	raw, _ := tm["series"].([]any)
	series := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		brief := map[string]any{}
		for _, k := range []string{"name", "unit", "query", "avg", "max", "corr_p95", "corr_qps", "knee_change", "error"} {
			if v, ok := m[k]; ok {
				brief[k] = v
			}
		}
		series = append(series, brief)
	}
	out["series"] = series
	return out
}

// diagnoseTargetMetrics 点名与延迟同步变化的服务端指标，或报告指标全部查询失败
func diagnoseTargetMetrics(diagnosis, suggestions []string, tm map[string]any) ([]string, []string) {
	raw, _ := tm["series"].([]any)
	okCount := 0
	for _, item := range raw {
		m, _ := item.(map[string]any)
		if asString(m, "error") == "" {
			okCount++
		}
		if name := asString(tm, "suspect"); name != "" && asString(m, "name") == name {
			msg := fmt.Sprintf("服务端指标「%s」与延迟同涨同落（相关度 %.2f）", name, asFloat(m, "corr_p95"))
			if _, has := m["knee_change"]; has {
				msg += fmt.Sprintf("，拐点后变化 %+.1f%%", asFloat(m, "knee_change"))
			}
			diagnosis = append(diagnosis, msg)
			suggestions = append(suggestions, fmt.Sprintf("优先排查「%s」对应的资源：它是延迟上涨时同步变化最明显的服务端指标", name))
		}
	}
	if len(raw) > 0 && okCount == 0 {
		diagnosis = append(diagnosis, "配置的服务端指标全部没有查到数据")
		suggestions = append(suggestions, "检查 monitor.prometheus 地址、鉴权头与 PromQL 标签选择器是否匹配被测服务")
	}
	return diagnosis, suggestions
}

// diagnoseGenerator 压测机过载时放在结论最前：延迟里混着压测机自身的排队，其余结论都要打折
func diagnoseGenerator(diagnosis, suggestions []string, gen map[string]any) ([]string, []string) {
	if !asBool(gen, "overloaded") {
		return diagnosis, suggestions
	}
	msg := fmt.Sprintf("压测机过载：平均 CPU %.1f%%，峰值 %.1f%%，%.1f%% 的时间高于 85%%，内存峰值 %.1f%%；本轮延迟偏高、吞吐偏低，不能当作被测服务的真实表现",
		asFloat(gen, "cpu_avg"), asFloat(gen, "cpu_max"), asFloat(gen, "hot_rate"), asFloat(gen, "mem_max"))
	diagnosis = append([]string{msg}, diagnosis...)
	suggestions = append([]string{"降低单机并发或增加 Slave 分摊压力，确认压测机 CPU 低于 85% 后再看延迟"}, suggestions...)
	return diagnosis, suggestions
}

// diagnoseTxn 业务事务的结论：先给每秒完成多少笔，再看有多少笔没走完全链路
//
// 接口成功率高而事务成功率明显更低，说明失败集中在链路后段：前面的步骤都成功了，用户却没办完事
func diagnoseTxn(diagnosis, suggestions []string, txn map[string]any) ([]string, []string) {
	rate := asFloat(txn, "success_rate")
	diagnosis = append(diagnosis, fmt.Sprintf("业务事务（%d 步一笔）每秒完成 %.2f 笔，成功率 %.2f%%，耗时 P95 %.0fms（不含思考时间）",
		asInt(txn, "steps"), asFloat(txn, "tps"), rate, asFloat(txn, "p95_ms")))
	if rate < 99 {
		suggestions = append(suggestions, fmt.Sprintf("有 %d 笔事务没走完全链路：按接口看失败集中在哪一步，后段步骤失败多说明前面的步骤成功了但用户没办完事",
			asUint(txn, "failed")))
	}
	return diagnosis, suggestions
}

// diagnoseDrift 稳定性漂移：恒定负载下指标单调变差，提示泄漏与堆积；长时间平稳也说一句
func diagnoseDrift(diagnosis, suggestions []string, d map[string]any) ([]string, []string) {
	findings, _ := d["findings"].([]any)
	span := asFloat(d, "to_sec") - asFloat(d, "from_sec")
	if len(findings) == 0 {
		if span >= 300 {
			diagnosis = append(diagnosis, fmt.Sprintf("恒定负载 %.0f 分钟内延迟、吞吐、错误率都没有持续漂移，服务运行平稳", span/60))
		}
		return diagnosis, suggestions
	}
	parts := make([]string, 0, len(findings))
	for _, raw := range findings {
		f, _ := raw.(map[string]any)
		switch asString(f, "metric") {
		case "p95":
			parts = append(parts, fmt.Sprintf("P95 从 %.0fms 爬到 %.0fms（%+.0f%%，每小时 %+.0fms）", asFloat(f, "from"), asFloat(f, "to"), asFloat(f, "change_pct"), asFloat(f, "per_hour")))
		case "qps":
			parts = append(parts, fmt.Sprintf("QPS 从 %.0f 降到 %.0f（%+.0f%%）", asFloat(f, "from"), asFloat(f, "to"), asFloat(f, "change_pct")))
		default:
			parts = append(parts, fmt.Sprintf("错误率从 %.2f%% 升到 %.2f%%", asFloat(f, "from"), asFloat(f, "to")))
		}
	}
	diagnosis = append(diagnosis, "恒定负载下出现持续漂移（趋势检验 p<0.01）："+strings.Join(parts, "；"))
	suggestions = append(suggestions, "负载不变而指标单调变差，常见于内存泄漏、连接或队列堆积、缓存膨胀：延长压测时间并对照服务端内存、GC、连接数与队列长度的走势")
	return diagnosis, suggestions
}

// diagnoseScenarios 多场景：逐个场景报实际速率，固定速率没压到九成的点名并给出方向
func diagnoseScenarios(diagnosis, suggestions []string, list []any) ([]string, []string) {
	parts := make([]string, 0, len(list))
	var short []string
	for _, raw := range list {
		sc, _ := raw.(map[string]any)
		part := fmt.Sprintf("%s %.1f QPS、失败率 %.2f%%", asString(sc, "name"), asFloat(sc, "qps"), asFloat(sc, "err_pct"))
		if a := asFloat(sc, "achieved"); a > 0 {
			part += fmt.Sprintf("（目标 %.1f，达成 %.0f%%）", asFloat(sc, "target_qps"), a)
			if a < 90 {
				short = append(short, asString(sc, "name"))
			}
		}
		if api := asString(sc, "slow_api"); api != "" {
			part += fmt.Sprintf("，最慢接口 %s P95 %.0fms", api, asFloat(sc, "slow_p95_ms"))
		}
		parts = append(parts, part)
	}
	diagnosis = append(diagnosis, fmt.Sprintf("%d 个场景并行：%s", len(list), strings.Join(parts, "；")))
	if len(short) > 0 {
		suggestions = append(suggestions, fmt.Sprintf("场景 %s 没压到目标速率：调大该场景的 concurrency，或先看它的接口是不是变慢了（并发 = 目标速率 × 单次耗时）", strings.Join(short, "、")))
	}
	return diagnosis, suggestions
}

// diagnoseRendezvous 集合点：每批多少人同时放行；多数批次凑不满的点名，尖峰没压到配置人数
func diagnoseRendezvous(diagnosis, suggestions []string, list []any) ([]string, []string) {
	parts := make([]string, 0, len(list))
	var weak []string
	for _, raw := range list {
		r, _ := raw.(map[string]any)
		api := asString(r, "api")
		parts = append(parts, fmt.Sprintf("%s 每批 %.0f 人、%d 批、到齐率 %.1f%%、平均集合 %.0fms",
			api, asFloat(r, "size"), asUint(r, "batches"), asFloat(r, "full_rate"), asFloat(r, "avg_gather_ms")))
		if asBool(r, "weak") {
			weak = append(weak, api)
		}
	}
	diagnosis = append(diagnosis, "集合点："+strings.Join(parts, "；"))
	if len(weak) > 0 {
		suggestions = append(suggestions, fmt.Sprintf("集合点 %s 多数批次没凑齐就超时放行，尖峰没压到配置人数：调大并发、调小 rendezvous.size，或检查前面的接口是否太慢", strings.Join(weak, "、")))
	}
	return diagnosis, suggestions
}

// diagnoseNetwork 网络环境模拟：延迟里有刻意加上的时延和限速，不能直接当服务端性能下结论
func diagnoseNetwork(diagnosis, suggestions []string, n map[string]any) ([]string, []string) {
	down, up, rtt := asFloat(n, "download_kbps"), asFloat(n, "upload_kbps"), asFloat(n, "latency_ms")
	if down > 0 || up > 0 || rtt > 0 {
		kbps := func(v float64) string {
			if v <= 0 {
				return "不限"
			}
			return fmt.Sprintf("%.0f kbps", v)
		}
		profile := asString(n, "profile")
		if profile != "" {
			profile = strings.ToUpper(profile) + " 档，"
		}
		diagnosis = append(diagnosis, fmt.Sprintf("网络环境模拟：%s每条连接下行 %s / 上行 %s，往返另加 %.0fms", profile, kbps(down), kbps(up), rtt))
		suggestions = append(suggestions, "这次延迟里含模拟的网络时延与限速，代表弱网用户的体验；判断服务端本身的处理能力要另跑一次不开 http.network 的对照")
	}
	if ips := asFloat(n, "source_ips"); ips > 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("出口 IP：配置 %.0f 个，按新建连接轮流绑定（各节点只用本机网卡上有的），被测服务按 IP 限流或做负载均衡时按这些来源计", ips))
	}
	return diagnosis, suggestions
}

// diagnoseBreakpoint 破坏点测试：崩在多大负载、此前最后健康负载，给出容量建议
func diagnoseBreakpoint(diagnosis, suggestions []string, bp map[string]any) ([]string, []string) {
	good, _ := bp["last_good"].(map[string]any)
	peak, _ := bp["peak_good"].(map[string]any)
	if !asBool(bp, "broke") {
		if len(peak) > 0 {
			diagnosis = append(diagnosis, fmt.Sprintf("破坏点测试压到结束也没有撑不住，最高健康吞吐 %.0f QPS（并发 %.0f）", asFloat(peak, "qps"), asFloat(peak, "vu")))
			suggestions = append(suggestions, "还没找到破坏点：提高 stages 的目标速率或 ramp_up 的并发上限再跑一次")
		}
		return diagnosis, suggestions
	}
	at, _ := bp["at"].(map[string]any)
	var what string
	switch asString(bp, "metric") {
	case "error":
		what = fmt.Sprintf("错误率升到 %.1f%%", asFloat(at, "err_rate")*100)
	case "p95":
		what = fmt.Sprintf("P95 升到 %.0fms", asFloat(at, "p95"))
	default:
		what = "有并发但没有请求完成（服务无响应）"
	}
	line := fmt.Sprintf("破坏点：第 %.0f 秒、并发 %.0f、%.0f QPS 时撑不住，%s", asFloat(at, "sec"), asFloat(at, "vu"), asFloat(at, "qps"), what)
	if len(good) > 0 {
		line += fmt.Sprintf("；此前最后健康负载为并发 %.0f、%.0f QPS、P95 %.0fms", asFloat(good, "vu"), asFloat(good, "qps"), asFloat(good, "p95"))
	}
	diagnosis = append(diagnosis, line)
	if len(peak) > 0 && asFloat(peak, "qps") > asFloat(at, "qps")*1.2 && asFloat(peak, "vu") < asFloat(at, "vu") {
		diagnosis = append(diagnosis, fmt.Sprintf("吞吐在并发 %.0f 时就到顶（%.0f QPS），之后加并发只让延迟变长：系统在那之后已经过载排队", asFloat(peak, "vu"), asFloat(peak, "qps")))
	}
	if len(good) > 0 {
		suggestions = append(suggestions, fmt.Sprintf("容量规划以最后健康负载 %.0f QPS 为上限并留 30%% 余量；拿撑不住那几秒的服务端 CPU、连接池、线程池与依赖指标找出最先打满的资源", asFloat(good, "qps")))
	}
	return diagnosis, suggestions
}

// diagnoseRunTrend 与同配置历次运行对比：退化项写进诊断并建议对照变更；历史不足 3 次不下结论
func diagnoseRunTrend(diagnosis, suggestions []string, tr map[string]any) ([]string, []string) {
	n := asFloat(tr, "baseline_runs")
	if n < 3 {
		return diagnosis, suggestions
	}
	findings, _ := tr["findings"].([]any)
	var worse []string
	for _, raw := range findings {
		f, _ := raw.(map[string]any)
		if !asBool(f, "worse") {
			continue
		}
		switch asString(f, "metric") {
		case "p95":
			worse = append(worse, fmt.Sprintf("P95 %.0fms → %.0fms（%+.0f%%）", asFloat(f, "baseline"), asFloat(f, "current"), asFloat(f, "change_pct")))
		case "qps":
			worse = append(worse, fmt.Sprintf("QPS %.0f → %.0f（%+.0f%%）", asFloat(f, "baseline"), asFloat(f, "current"), asFloat(f, "change_pct")))
		default:
			worse = append(worse, fmt.Sprintf("失败率 %.2f%% → %.2f%%", asFloat(f, "baseline"), asFloat(f, "current")))
		}
	}
	if len(worse) == 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("与同配置近 %.0f 次运行相比没有退化", n))
		return diagnosis, suggestions
	}
	diagnosis = append(diagnosis, fmt.Sprintf("与同配置近 %.0f 次运行的中位数相比退化：%s", n, strings.Join(worse, "；")))
	suggestions = append(suggestions, "配置没变而结果变差，问题多半出在被测服务或环境：对照上次正常运行之后的发布、配置变更与依赖状态，确认压测机与网络没有变化后复跑一次排除偶然")
	return diagnosis, suggestions
}

// slowPhaseAdvice 慢请求主耗阶段的说法与排查方向，键与 statistics.SlowPhase 一致
var slowPhaseAdvice = map[string][2]string{
	"blocked": {"等连接", "最慢的请求多数在等可用连接：调大连接池或降低单机并发，确认被测服务没有限制连接数"},
	"dns":     {"DNS 解析", "最慢的请求多数卡在 DNS：检查解析服务，或让压测复用连接"},
	"connect": {"TCP 建连", "最慢的请求多数卡在建 TCP 连接：确认 keep-alive 生效，排查网络与服务端 backlog"},
	"tls":     {"TLS 握手", "最慢的请求多数卡在 TLS 握手：确认连接复用，检查证书链与服务端 TLS 开销"},
	"send":    {"发送请求", "最慢的请求多数卡在发送：请求体过大或上行带宽不足"},
	"wait":    {"等待首字节", "最慢的请求多数慢在服务端处理：拿样本里的追踪 ID 去服务端链路查这几条慢在哪个依赖"},
	"receive": {"接收响应", "最慢的请求多数卡在下载响应：响应体过大或下行带宽不足，考虑压缩或分页"},
}

// diagnoseSlow 最慢请求：最慢那条与共性（多数慢在哪一段、是否集中在一个接口）
func diagnoseSlow(diagnosis, suggestions []string, samples []map[string]any, v map[string]any) ([]string, []string) {
	top := samples[0]
	name := asString(top, "api")
	if name == "" {
		name = asString(top, "url")
	}
	line := fmt.Sprintf("最慢一条 %.0fms（%s", asFloat(top, "duration_ms"), name)
	if tid := asString(top, "trace_id"); tid != "" {
		line += "，追踪 ID " + tid
	}
	line += "）"
	if adv, ok := slowPhaseAdvice[asString(v, "phase")]; ok {
		line += fmt.Sprintf("；最慢的 %.0f 条里 %.0f 条主要耗在%s", asFloat(v, "total"), asFloat(v, "phase_count"), adv[0])
		suggestions = append(suggestions, adv[1])
	}
	if api := asString(v, "api"); api != "" {
		line += fmt.Sprintf("；%.0f 条来自接口 %s", asFloat(v, "api_count"), api)
	}
	diagnosis = append(diagnosis, line)
	return diagnosis, suggestions
}

// errKindAdvice 各种错误形态的说法与排查方向，键与 statistics.ErrorTimelineKind 一致
var errKindAdvice = map[string][2]string{
	"continuous":   {"大部分时间都在出", "错误贯穿全程，多是容量或配置问题：核对超时、连接池与限流配置，看服务端在压测开始后是否一直有该错误日志"},
	"startup":      {"只在开头出现", "错误只在开头出现，多是预热、冷启动或连接建立：加预热阶段或放缓加压后复跑，确认稳定期是否干净"},
	"late":         {"中途出现后持续到结束", "错误在中途出现后一直持续，说明压力过了某个点服务就撑不住：以首次出现时的并发为容量参考，对照该时刻服务端的资源与依赖"},
	"burst":        {"集中突发", "错误集中在一小段，多是瞬时故障、限流窗口或上游抖动：对照该时段服务端与依赖的日志、发布与告警记录"},
	"intermittent": {"断续出现", "错误断续出现，偶发为主：从失败样本看是否集中在特定参数或特定节点"},
}

// diagnoseErrTimeline 错误时间线：每类错误的形态、时段、峰值，按形态给排查方向（每种形态只建议一次）
func diagnoseErrTimeline(diagnosis, suggestions []string, lanes []map[string]any) ([]string, []string) {
	parts := make([]string, 0, 3)
	advised := map[string]bool{}
	for _, l := range lanes {
		kind := asString(l, "kind")
		adv, ok := errKindAdvice[kind]
		if !ok {
			continue
		}
		if len(parts) < 3 {
			name := asString(l, "example")
			if name == "" {
				name = asString(l, "pattern")
			}
			line := fmt.Sprintf("「%s」%s（第 %.0f～%.0f 秒，峰值 %.1f/秒", name, adv[0], asFloat(l, "first_sec"), asFloat(l, "last_sec"), asFloat(l, "peak_per_sec"))
			if kind == "late" && asFloat(l, "first_vu") > 0 {
				line += fmt.Sprintf("，首次出现时并发 %.0f", asFloat(l, "first_vu"))
			}
			parts = append(parts, line+"）")
		}
		if !advised[kind] {
			advised[kind] = true
			suggestions = append(suggestions, adv[1])
		}
	}
	if len(parts) > 0 {
		diagnosis = append(diagnosis, "错误时段："+strings.Join(parts, "；"))
	}
	return diagnosis, suggestions
}

// diagnoseCapacity 容量曲线：越过峰值、仍在上升、接近峰值三种结论；σ、κ 谁大说明瓶颈的性质
func diagnoseCapacity(diagnosis, suggestions []string, c map[string]any) ([]string, []string) {
	peakVU, peakQPS := asFloat(c, "peak_vu"), asFloat(c, "peak_qps")
	switch {
	case asBool(c, "retrograde"):
		diagnosis = append(diagnosis, fmt.Sprintf("已越过容量峰值：约 %.0f 并发时吞吐最高（约 %.0f QPS），实测加到 %d 并发后吞吐反而下降", peakVU, peakQPS, asUint(c, "max_vu")))
	case asBool(c, "extrapolated"):
		diagnosis = append(diagnosis, fmt.Sprintf("实测最高 %d 并发、%.0f QPS 仍在上升段，按 USL 外推吞吐上限约 %.0f QPS（超出实测范围，仅供参考）", asUint(c, "max_vu"), asFloat(c, "max_qps"), peakQPS))
	default:
		diagnosis = append(diagnosis, fmt.Sprintf("约 %.0f 并发时吞吐到顶（约 %.0f QPS），再加并发收益很小", peakVU, peakQPS))
	}
	if asFloat(c, "kappa") > 0 && asBool(c, "retrograde") {
		suggestions = append(suggestions, "吞吐过峰回落说明有一致性开销（κ）：节点间协调、分布式锁、缓存频繁失效或连接数过多互相争抢；生产并发控制在峰值附近，扩容前先消除这类交叉通信")
	} else if asFloat(c, "sigma") > 0.1 {
		suggestions = append(suggestions, "吞吐增长很快放缓说明争用（σ）偏高：排查串行段、全局锁、单点数据库或连接池上限")
	}
	return diagnosis, suggestions
}

// nodeIssueText 节点异常类别的文字，键与 statistics.NodeIssue* 一致
var nodeIssueText = map[string]string{
	"slow":       "延迟明显高于其他节点",
	"errors":     "失败率明显高于其他节点",
	"overloaded": "压测机 CPU 或内存打满",
	"light":      "发出的请求明显少于平均",
}

// diagnoseNodes 分布式各节点对比：点名拖累整体结果的压测机
func diagnoseNodes(diagnosis, suggestions []string, nodes []any) ([]string, []string) {
	var parts []string
	slow := false
	for _, raw := range nodes {
		n, _ := raw.(map[string]any)
		issues, _ := n["issues"].([]any)
		if len(issues) == 0 {
			continue
		}
		texts := make([]string, 0, len(issues))
		for _, i := range issues {
			key, _ := i.(string)
			texts = append(texts, nodeIssueText[key])
			slow = slow || key == "slow" || key == "overloaded"
		}
		parts = append(parts, fmt.Sprintf("%s（%s）", asString(n, "id"), strings.Join(texts, "、")))
	}
	if len(parts) == 0 {
		return append(diagnosis, fmt.Sprintf("%d 个压测节点表现一致，没有哪台压测机拖累整体结果", len(nodes))), suggestions
	}
	diagnosis = append(diagnosis, "压测节点异常："+strings.Join(parts, "；"))
	if slow {
		suggestions = append(suggestions, "延迟偏高或过载的节点会把整体 P95 拉高：检查该机到被测服务的网络（同机房、带宽）与自身负载，排除后复跑再下结论")
	} else {
		suggestions = append(suggestions, "失败偏多或发压偏少的节点：查看该节点日志，确认它到被测服务的连通性、DNS 与是否中途掉线重连")
	}
	return diagnosis, suggestions
}

// diagnoseBimodal 延迟双峰：平均值与 P95 落在两峰之间，描述的是不存在的请求
func diagnoseBimodal(diagnosis, suggestions []string, bm map[string]any) ([]string, []string) {
	rng := func(from, to float64) string {
		if to <= 0 {
			return fmt.Sprintf("> %gms", from)
		}
		return fmt.Sprintf("%g~%gms", from, to)
	}
	diagnosis = append(diagnosis, fmt.Sprintf("延迟呈双峰：%.1f%% 的请求在 %s，%.1f%% 在 %s，平均值与 P95 落在两峰之间，不代表任何一群请求",
		asFloat(bm, "low_share"), rng(asFloat(bm, "low_from_ms"), asFloat(bm, "low_to_ms")),
		asFloat(bm, "high_share"), rng(asFloat(bm, "high_from_ms"), asFloat(bm, "high_to_ms"))))
	suggestions = append(suggestions, "请求走了两条不同的路径：按接口拆开看是不是某个接口独占慢峰；同一接口内则排查缓存命中率、重试、连接池等待或某个慢依赖")
	return diagnosis, suggestions
}

// codeOnsets 4xx/5xx 状态码各自从第几秒开始出现，按出现先后排序，最多 5 个
//
// 口径与 statistics.CodeOnsets 一致（此处不引统计包，理由同 reportFileName）
func codeOnsets(report map[string]any) []map[string]any {
	ts, _ := report["timeseries"].(map[string]any)
	points, _ := ts["points"].([]any)
	if len(points) == 0 {
		return nil
	}
	interval := max(asFloat(ts, "interval_sec"), 1)
	first := int64(asFloat(points[0].(map[string]any), "t"))
	byCode := map[string]map[string]any{}
	var out []map[string]any
	for _, raw := range points {
		p, _ := raw.(map[string]any)
		codes, _ := p["codes"].(map[string]any)
		sec := interval
		if req, qps := asFloat(p, "req"), asFloat(p, "qps"); req > 0 && qps > 0 {
			sec = req / qps
		}
		for code, v := range codes {
			n, _ := v.(float64)
			c, err := strconv.Atoi(code)
			if err != nil || c < 400 || n <= 0 {
				continue
			}
			o, ok := byCode[code]
			if !ok {
				o = map[string]any{"code": c, "at_sec": int64(asFloat(p, "t")) - first, "total": uint64(0), "peak_per_sec": 0.0}
				byCode[code] = o
				out = append(out, o)
			}
			o["total"] = o["total"].(uint64) + uint64(n)
			o["peak_per_sec"] = max(o["peak_per_sec"].(float64), round2(n/sec))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ai, aj := out[i]["at_sec"].(int64), out[j]["at_sec"].(int64)
		if ai != aj {
			return ai < aj
		}
		return out[i]["code"].(int) < out[j]["code"].(int)
	})
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// diagnoseCodes 错误状态码的结论：哪个码从第几秒开始出现；不是开头就有的，提示对照那一刻的服务端
func diagnoseCodes(diagnosis, suggestions []string, onsets []map[string]any) ([]string, []string) {
	parts := make([]string, 0, len(onsets))
	late := map[string]any(nil)
	for _, o := range onsets {
		parts = append(parts, fmt.Sprintf("%d 自第 %d 秒起出现（共 %d 次，峰值 %.1f/秒）", o["code"], o["at_sec"], o["total"], o["peak_per_sec"]))
		if late == nil && o["at_sec"].(int64) > 0 {
			late = o
		}
	}
	diagnosis = append(diagnosis, "错误状态码："+strings.Join(parts, "；"))
	if late != nil {
		suggestions = append(suggestions, fmt.Sprintf("%d 在压测进行到第 %d 秒才出现，说明是压力上来后才触发：对照那一刻的服务端连接池、线程池、限流配置与网关日志", late["code"], late["at_sec"]))
	}
	return diagnosis, suggestions
}

// checksBrief 汇总各接口的断言通过率，列出失败最多的 5 条；没有断言时返回 nil
//
// 口径与 statistics.SummarizeChecks 一致（此处不引统计包，理由同 reportFileName）
func checksBrief(report map[string]any) map[string]any {
	raw, _ := report["api_stats"].([]any)
	var pass, fail uint64
	rules := 0
	var failed []map[string]any
	for _, item := range raw {
		api, _ := item.(map[string]any)
		checks, _ := api["checks"].([]any)
		for _, c := range checks {
			check, _ := c.(map[string]any)
			if check == nil {
				continue
			}
			p, f := asUint(check, "pass"), asUint(check, "fail")
			pass += p
			fail += f
			rules++
			if f > 0 {
				failed = append(failed, map[string]any{
					"api":       asString(api, "name"),
					"check":     checkLabel(check),
					"fail":      f,
					"pass_rate": round2(asFloat(check, "pass_rate")),
				})
			}
		}
	}
	if pass+fail == 0 {
		return nil
	}
	sort.SliceStable(failed, func(i, j int) bool { return failed[i]["fail"].(uint64) > failed[j]["fail"].(uint64) })
	if len(failed) > 5 {
		failed = failed[:5]
	}
	return map[string]any{
		"rules":     rules,
		"total":     pass + fail,
		"fail":      fail,
		"pass_rate": round2(float64(pass) / float64(pass+fail) * 100),
		"failed":    failed,
	}
}

// checkLabel 断言的可读名称，口径与 statistics.CheckLabel 一致
func checkLabel(check map[string]any) string {
	if d := asString(check, "description"); d != "" {
		return d
	}
	parts := make([]string, 0, 3)
	for _, k := range []string{"type", "field", "operator"} {
		if v := asString(check, k); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, " ")
}

// diagnoseChecks 断言的结论：先给整体通过率，有失败时点名失败最多的那条
func diagnoseChecks(diagnosis, suggestions []string, checks map[string]any) ([]string, []string) {
	diagnosis = append(diagnosis, fmt.Sprintf("断言 %d 条规则共执行 %d 次，通过率 %.2f%%",
		checks["rules"], checks["total"], checks["pass_rate"]))
	failed, _ := checks["failed"].([]map[string]any)
	if len(failed) == 0 {
		return diagnosis, suggestions
	}
	top := failed[0]
	suggestions = append(suggestions, fmt.Sprintf("断言失败最多的是 %s 接口的「%s」（失败 %d 次）：请求本身成功但返回内容不符合预期，查看该接口的失败明细对比实际返回",
		top["api"], top["check"], top["fail"]))
	return diagnosis, suggestions
}

// netBusyMbps 单方向峰值带宽超过这个值就提示可能是网络瓶颈：千兆网卡扣掉协议开销后实际约 940 Mbps
const netBusyMbps = 800.0

// diagnoseNet 网络吞吐接近千兆上限时提示带宽可能是瓶颈
func diagnoseNet(diagnosis, suggestions []string, net map[string]any) ([]string, []string) {
	rx, tx := asFloat(net, "peak_rx_bps")*8/1e6, asFloat(net, "peak_tx_bps")*8/1e6
	if max(rx, tx) < netBusyMbps {
		return diagnosis, suggestions
	}
	diagnosis = append(diagnosis, fmt.Sprintf("网络带宽峰值接收 %.0f Mbps、发送 %.0f Mbps，已接近千兆网卡上限；QPS 上不去或延迟上涨可能是带宽打满，而不是服务端处理能力不足", rx, tx))
	suggestions = append(suggestions, fmt.Sprintf("每请求平均接收 %.0f 字节：开启 gzip、精简返回字段，或把压测机换到更高带宽的网络、增加 Slave 分摊流量后复跑",
		asFloat(net, "avg_rx_per_req")))
	return diagnosis, suggestions
}

// diagnoseKnee 补充性能拐点的结论
func diagnoseKnee(diagnosis, suggestions []string, knee map[string]any) ([]string, []string) {
	if !asBool(knee, "found") {
		return append(diagnosis, fmt.Sprintf("全程没有出现拐点：P95 稳定在 %.0fms 附近，三秒平均峰值吞吐 %.2f QPS",
			asFloat(knee, "baseline_p95"), asFloat(knee, "peak_qps"))), suggestions
	}
	cause := fmt.Sprintf("P95 从 %.0fms 升到 %.0fms", asFloat(knee, "baseline_p95"), asFloat(knee, "p95"))
	if asString(knee, "reason") == "errors" {
		cause = fmt.Sprintf("错误率升到 %.2f%%", asFloat(knee, "err_rate"))
	}
	at := fmt.Sprintf("第 %d 秒", asInt(knee, "at_sec"))
	if vu := asUint(knee, "vu"); vu > 0 {
		at += fmt.Sprintf("（%d 并发）", vu)
	}
	if api := asString(knee, "api"); api != "" {
		if asString(knee, "reason") == "errors" {
			cause += fmt.Sprintf("，劣化最明显的接口是 %s（错误率 %.2f%% → %.2f%%）", api, asFloat(knee, "api_from"), asFloat(knee, "api_to"))
		} else {
			cause += fmt.Sprintf("，劣化最明显的接口是 %s（P95 %.0fms → %.0fms）", api, asFloat(knee, "api_from"), asFloat(knee, "api_to"))
		}
	}
	diagnosis = append(diagnosis, fmt.Sprintf("%s出现拐点：%s，拐点前稳定承载约 %.2f QPS", at, cause, asFloat(knee, "qps")))
	suggestions = append(suggestions, "把拐点前的吞吐当作当前容量上限；逐步加压时拐点即瓶颈出现的时刻，对照该时刻的服务端 CPU、连接池与慢查询定位")
	return diagnosis, suggestions
}

// diagnoseLoad 补充定速发压与耗时拆解的结论
//
// 发压不足放在最前：压测机没按计划发出请求时，延迟和吞吐都会偏乐观，后面的结论都要打折
func diagnoseLoad(diagnosis, suggestions []string, phases, pacing map[string]any) ([]string, []string) {
	scaled := asUint(pacing, "scaled")
	if asBool(pacing, "insufficient") {
		msg := fmt.Sprintf("发压不足：目标 %.0f QPS，实际 %.2f QPS，%.2f%% 的请求晚于计划时间发出（最大滞后 %.0fms），少发约 %d 个",
			asFloat(pacing, "target_qps"), asFloat(pacing, "achieved_qps"), asFloat(pacing, "steady_late_rate"),
			asFloat(pacing, "max_lag_ms"), asUint(pacing, "dropped")-asUint(pacing, "warm_dropped"))
		advice := "设置 advanced.max_concurrency 让定速压测自动加并发，或手动加大并发（并发 ≥ 目标 QPS × 平均耗时秒数 × 1.5）/增加 Slave 后复跑，确认发压达标再看延迟"
		if scaled > 0 {
			msg += fmt.Sprintf("，已自动加并发 %d 个仍未追上", scaled)
			advice = "调高 advanced.max_concurrency 或增加 Slave 后复跑；若压测机 CPU 已经很高，加并发也无济于事，应加节点"
		}
		diagnosis = append([]string{msg + "；本轮延迟与吞吐偏乐观，不能当作目标负载下的结果"}, diagnosis...)
		suggestions = append([]string{advice}, suggestions...)
	} else if scaled > 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("定速压测自动加并发 %d 个后追上了目标速率；追赶期迟发 %d 个，已排除在判定之外",
			scaled, asUint(pacing, "warm_late")))
	}
	if asBool(pacing, "omission") {
		diagnosis = append(diagnosis, fmt.Sprintf("协调遗漏：按计划发出时刻计 P99 为 %.2fms，比实测多 %.2fms；请求排队等待发出的时间没算进实测延迟，判断延迟应以 pacing.intended_p99_ms 为准",
			asFloat(pacing, "intended_p99_ms"), asFloat(pacing, "hidden_p99_ms")))
	}
	if asUint(phases, "samples") == 0 {
		return diagnosis, suggestions
	}
	names := []struct{ key, label string }{
		{"blocked_ms", "等待连接"}, {"dns_ms", "DNS 解析"}, {"connect_ms", "TCP 建连"}, {"tls_ms", "TLS 握手"},
		{"send_ms", "发送请求"}, {"wait_ms", "等待首字节"}, {"receive_ms", "接收响应"},
	}
	total, hotKey, hotLabel, hotVal := 0.0, "", "", 0.0
	for _, n := range names {
		v := asFloat(phases, n.key)
		total += v
		if v > hotVal {
			hotKey, hotLabel, hotVal = n.key, n.label, v
		}
	}
	if total <= 0 {
		return diagnosis, suggestions
	}
	diagnosis = append(diagnosis, fmt.Sprintf("耗时拆解：%s 占 %.0f%%（平均 %.2fms），连接复用率 %.2f%%",
		hotLabel, hotVal/total*100, hotVal, asFloat(phases, "conn_reuse_rate")))
	switch hotKey {
	case "wait_ms":
		suggestions = append(suggestions, "时间主要花在等服务端首字节：瓶颈在被测服务或其下游，去看服务端慢日志与依赖耗时")
	case "blocked_ms":
		suggestions = append(suggestions, "时间主要花在等空闲连接：压测端连接池不够用，调大连接数或降低并发后对照")
	case "dns_ms", "connect_ms", "tls_ms":
		suggestions = append(suggestions, "时间主要花在建连：检查是否关闭了长连接（复用率低）或网关频繁断开连接")
	case "receive_ms":
		suggestions = append(suggestions, "时间主要花在接收响应体：响应过大或带宽不足，考虑压缩或分页")
	}
	return diagnosis, suggestions
}

// goalFromThresholds 由达标线结果推导目标闸门视图
//
// 无达标线时 skipped；全部通过 met；否则 unmet
//
// [EN] Derives the goal gate view from threshold results: skipped / met / unmet.
func goalFromThresholds(thresholds []map[string]any, passed bool) map[string]any {
	if len(thresholds) == 0 {
		return map[string]any{
			"status":  "skipped",
			"summary": "未配置目标标准",
			"met":     true,
		}
	}
	if passed {
		return map[string]any{
			"status":   "met",
			"summary":  fmt.Sprintf("全部 %d 项目标达成", len(thresholds)),
			"met":      true,
			"criteria": thresholds,
		}
	}
	failed := 0
	for _, item := range thresholds {
		if !asBool(item, "passed") {
			failed++
		}
	}
	return map[string]any{
		"status":   "unmet",
		"summary":  fmt.Sprintf("%d/%d 项目标未达成", failed, len(thresholds)),
		"met":      false,
		"criteria": thresholds,
	}
}

// shrink 控制返回体积：请求级明细与时序曲线对归因没有帮助，直接不返回
func shrink(detail map[string]any) map[string]any {
	delete(detail, "request_details")
	delete(detail, "timeseries")
	return detail
}

// decodeObject 用 json.Number 解析，避免大整数/小数精度差异
func decodeObject(data []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var out map[string]any
	if err := decoder.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func asFloat(source map[string]any, key string) float64 {
	return toFloat(source[key])
}

func toFloat(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case json.Number:
		f, _ := v.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(v, 64)
		return f
	default:
		return 0
	}
}

func asUint(source map[string]any, key string) uint64 {
	return toUint(source[key])
}

func toUint(value any) uint64 {
	switch v := value.(type) {
	case float64:
		return uint64(v)
	case int:
		return uint64(v)
	case uint64:
		return v
	case int64:
		return uint64(v)
	case json.Number:
		n, _ := v.Int64()
		return uint64(n)
	case string:
		n, _ := strconv.ParseUint(v, 10, 64)
		return n
	default:
		return 0
	}
}

func asInt(source map[string]any, key string) int {
	return int(toUint(source[key]))
}

func asString(source map[string]any, key string) string {
	if value, ok := source[key].(string); ok {
		return value
	}
	return ""
}

func asBool(source map[string]any, key string) bool {
	if value, ok := source[key].(bool); ok {
		return value
	}
	return false
}

func asStringSlice(value any) []string {
	raw, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func detailTime(detail map[string]any) time.Time {
	for _, key := range []string{"started_at", "completed_at"} {
		if text := asString(detail, key); text != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
				return parsed
			}
		}
	}
	return time.Time{}
}

func fileTime(dir string) string {
	info, err := os.Stat(filepath.Join(dir, reportFileName))
	if err != nil {
		return ""
	}
	return info.ModTime().Format(time.RFC3339)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func round2(value float64) float64 {
	return float64(int64(value*100+0.5)) / 100
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func firstNonZeroInt(values ...int) int {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}
