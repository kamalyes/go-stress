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
		avg := firstNonZeroFloat(asFloat(entry, "avg_latency"))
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
				"p95_ms":       round2(asFloat(entry, "p95_latency")),
				"p99_ms":       round2(asFloat(entry, "p99_latency")),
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

func firstNonZeroFloat(values ...float64) float64 {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}

func firstNonZeroInt(values ...int) int {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}
