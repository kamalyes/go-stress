/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\statistics\thresholds.go
 * @Description: 达标线（SLO 门禁）评估与 JUnit 输出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ErrThresholdFailed 达标线未全部通过
//
// 上层据此把进程退出码置为 99（与 k6 约定一致），CI 无需解析报告即可门禁
var ErrThresholdFailed = errors.New("threshold not met")

// ThresholdResult 单条达标线的评估结果
type ThresholdResult struct {
	Metric    string  `json:"metric"`    // 指标名，如 http_req_duration 或带接口标签的 http_req_duration{api=login}
	Condition string  `json:"condition"` // 表达式，如 p(95)<300
	Actual    float64 `json:"actual"`    // 实际值，耗时类单位为毫秒，比率类为 0-1
	Passed    bool    `json:"passed"`    // 是否通过
	// Message 未通过原因（表达式写错、接口不存在、指标不支持按接口拆分等）；正常通过时为空
	Message string `json:"message,omitempty"`
}

// thresholdExpr 匹配「子指标 + 比较符 + 数值」，如 p(95)<300、rate<0.001
var thresholdExpr = regexp.MustCompile(`^([a-zA-Z_]+(?:\(\d+\))?)\s*(<=|>=|==|<|>)\s*([-+]?\d*\.?\d+)$`)

// 指标别名：k6 用户习惯的写法与内部口径一一对应
const (
	metricReqDuration = "http_req_duration"
	metricReqFailed   = "http_req_failed"
	metricReqSuccess  = "http_req_success"
	metricChecks      = "checks"
	metricReqs        = "http_reqs"
	metricQPS         = "qps"
	metricApdex       = "apdex"
)

// EvaluateThresholds 评估全部达标线
//
// 返回结果按「指标名 + 表达式」排序，保证多次运行输出稳定；
// 表达式非法不会被静默忽略，而是作为未通过项返回，避免配错了却一直是绿的
func EvaluateThresholds(specs map[string][]string, r *Report) []ThresholdResult {
	if len(specs) == 0 || r == nil {
		return nil
	}

	metrics := make([]string, 0, len(specs))
	for m := range specs {
		metrics = append(metrics, m)
	}
	sort.Strings(metrics)

	results := make([]ThresholdResult, 0, len(metrics))
	for _, metric := range metrics {
		for _, expr := range specs[metric] {
			results = append(results, evaluateOne(metric, expr, r))
		}
	}
	return results
}

// evaluateOne 评估单条表达式
func evaluateOne(metric, expr string, r *Report) ThresholdResult {
	res := ThresholdResult{Metric: metric, Condition: expr}

	cond := strings.TrimSpace(expr)
	m := thresholdExpr.FindStringSubmatch(cond)
	if m == nil {
		// 非法表达式按未通过处理，Actual 置 0，报告里能直接看到写错的那一条
		res.Passed = false
		res.Message = "表达式格式错误，应形如 p(95)<300 或 rate<0.01"
		return res
	}

	sub, op, raw := m[1], m[2], m[3]
	expect, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		res.Message = "阈值数值非法"
		return res
	}

	actual, err := metricValue(metric, sub, r)
	if err != nil {
		res.Message = err.Error()
		return res
	}

	res.Actual = actual
	res.Passed = compare(actual, op, expect)
	return res
}

// metricValue 从报告里取出指标值
//
// 耗时统一换算成毫秒：压测圈的表达习惯是 p(95)<300 而不是 <300ms，
// 单位写进表达式里既啰嗦又容易与 Go duration 解析混在一起
//
// 支持 k6 风格的接口标签选择器：http_req_duration{api=login}: ["p(95)<300"]，
// 按单个接口卡的 SLO 门禁比全量聚合更贴近商业压测平台的事务级 SLA
func metricValue(metric, sub string, r *Report) (float64, error) {
	base, apiName, err := parseThresholdSelector(metric)
	if err != nil {
		return 0, err
	}
	if apiName != "" {
		stat, ok := findAPIStat(r, apiName)
		if !ok {
			return 0, fmt.Errorf("接口 %s 不存在或未产生请求", apiName)
		}
		return apiMetricValue(base, sub, stat)
	}
	if err := validateMetricSpec(base, sub); err != nil {
		return 0, err
	}

	switch base {
	case metricReqDuration:
		switch sub {
		case "p(50)", "p50":
			return DurationMillis(r.P50Latency), nil
		case "p(90)", "p90":
			return DurationMillis(r.P90Latency), nil
		case "p(95)", "p95":
			return DurationMillis(r.P95Latency), nil
		case "p(99)", "p99":
			return DurationMillis(r.P99Latency), nil
		case "avg", "mean":
			return DurationMillis(r.AvgLatency), nil
		case "min":
			return DurationMillis(r.MinLatency), nil
		case "max":
			return DurationMillis(r.MaxLatency), nil
		}
	case metricReqFailed:
		return failureRate(r), nil
	case metricReqSuccess, metricChecks:
		return 1 - failureRate(r), nil
	case metricReqs:
		if sub == "count" || sub == "total" {
			return float64(r.TotalRequests), nil
		}
		return r.QPS, nil
	case metricQPS:
		return r.QPS, nil
	case metricApdex:
		// 没有直方图数据（旧版节点）时算不出 Apdex，按指标不可用处理而不是当作 0 分
		if r.Apdex == nil {
			return 0, fmt.Errorf("Apdex 数据不可用（需要延迟直方图）")
		}
		return r.Apdex.Score, nil
	}
	return 0, fmt.Errorf("不支持的指标 %s", base)
}

// parseThresholdSelector 拆分指标名与标签选择器
//
// 仅支持单标签 api（别名 name），对应报告里的 APIStats.Name：
// http_req_duration{api=login} → base=http_req_duration、apiName=login、err=nil
func parseThresholdSelector(metric string) (string, string, error) {
	trimmed := strings.TrimSpace(metric)
	open := strings.Index(trimmed, "{")
	if open < 0 {
		return trimmed, "", nil
	}
	closeIdx := strings.LastIndex(trimmed, "}")
	if closeIdx < open || strings.TrimSpace(trimmed[closeIdx+1:]) != "" {
		return "", "", fmt.Errorf("标签选择器格式错误，应形如 http_req_duration{api=login}")
	}
	base := strings.TrimSpace(trimmed[:open])
	if base == "" {
		return "", "", fmt.Errorf("缺少指标名，应形如 http_req_duration{api=login}")
	}
	body := strings.TrimSpace(trimmed[open+1 : closeIdx])
	if body == "" {
		return "", "", fmt.Errorf("标签选择器不能为空，应形如 {api=login}")
	}
	if strings.Contains(body, ",") {
		return "", "", fmt.Errorf("暂不支持多个标签，只支持单个接口标签，如 {api=login}")
	}
	parts := strings.SplitN(body, "=", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("标签选择器应形如 key=value，如 {api=login}")
	}
	key := strings.ToLower(strings.TrimSpace(parts[0]))
	value := strings.TrimSpace(strings.Trim(parts[1], `"'`))
	if key != "api" && key != "name" {
		return "", "", fmt.Errorf("不支持标签 %s，目前仅支持 api（别名 name）", key)
	}
	if value == "" {
		return "", "", fmt.Errorf("标签 %s 的接口名不能为空", key)
	}
	return base, value, nil
}

// validateMetricSpec 校验指标与子项是否受支持，不依赖报告里的真实数据
//
// 配置保存与目标编辑时调用：按接口拆分的指标在还没跑之前也应当能通过校验
func validateMetricSpec(metric, sub string) error {
	switch metric {
	case metricReqDuration:
		switch sub {
		case "p(50)", "p50", "p(90)", "p90", "p(95)", "p95", "p(99)", "p99", "avg", "mean", "min", "max":
			return nil
		}
		return fmt.Errorf("指标 %s 不支持子项 %s（支持 p(50)/p(90)/p(95)/p(99)/avg/min/max）", metric, sub)
	case metricReqFailed, metricReqSuccess, metricChecks:
		if sub == "rate" || sub == "ratio" {
			return nil
		}
		return fmt.Errorf("指标 %s 只支持 rate", metric)
	case metricReqs:
		switch sub {
		case "count", "total", "rate", "qps":
			return nil
		}
		return fmt.Errorf("指标 %s 只支持 count/rate", metric)
	case metricQPS:
		if sub == "rate" || sub == "value" || sub == "qps" {
			return nil
		}
		return fmt.Errorf("指标 %s 只支持 rate/value", metric)
	case metricApdex:
		if sub == "score" || sub == "value" {
			return nil
		}
		return fmt.Errorf("指标 %s 只支持 score", metric)
	}
	return fmt.Errorf("不支持的指标 %s", metric)
}

// apiMetricValue 取单个接口的指标值：字段口径与全局一致，耗时毫秒、比率 0-1
func apiMetricValue(metric, sub string, s *APIStat) (float64, error) {
	if err := validateMetricSpec(metric, sub); err != nil {
		return 0, err
	}
	switch metric {
	case metricReqDuration:
		switch sub {
		case "p(50)", "p50":
			return s.P50Ms, nil
		case "p(90)", "p90":
			return s.P90Ms, nil
		case "p(95)", "p95":
			return s.P95Ms, nil
		case "p(99)", "p99":
			return s.P99Ms, nil
		case "avg", "mean":
			return s.AvgMs, nil
		case "min":
			return s.MinMs, nil
		case "max":
			return s.MaxMs, nil
		}
	case metricReqFailed:
		return apiFailureRate(s), nil
	case metricReqSuccess, metricChecks:
		return 1 - apiFailureRate(s), nil
	case metricReqs:
		if sub == "count" || sub == "total" {
			return float64(s.Requests), nil
		}
		return s.QPS, nil
	case metricQPS:
		return s.QPS, nil
	}
	return 0, fmt.Errorf("指标 %s 不支持按接口拆分", metric)
}

// findAPIStat 按 API 名称查统计；重名时取第一条
func findAPIStat(r *Report, name string) (*APIStat, bool) {
	for i := range r.APIStats {
		if r.APIStats[i].Name == name {
			return &r.APIStats[i], true
		}
	}
	return nil, false
}

// apiFailureRate 单接口失败率：分母不含跳过，与接口成功率的统计口径一致
func apiFailureRate(s *APIStat) float64 {
	total := s.Success + s.Failed
	if total == 0 {
		return 0
	}
	return float64(s.Failed) / float64(total)
}

// failureRate 失败率，总数为 0 时视为 0，避免空跑被判定为全失败
func failureRate(r *Report) float64 {
	if r.TotalRequests == 0 {
		return 0
	}
	return float64(r.FailedRequests) / float64(r.TotalRequests)
}

// ThresholdsPassed 是否全部通过
func ThresholdsPassed(results []ThresholdResult) bool {
	for _, r := range results {
		if !r.Passed {
			return false
		}
	}
	return true
}

// FailedThresholds 返回未通过的条目
func FailedThresholds(results []ThresholdResult) []ThresholdResult {
	failed := make([]ThresholdResult, 0, len(results))
	for _, r := range results {
		if !r.Passed {
			failed = append(failed, r)
		}
	}
	return failed
}

// compare 按比较符比较
func compare(actual float64, op string, expect float64) bool {
	switch op {
	case "<":
		return actual < expect
	case "<=":
		return actual <= expect
	case ">":
		return actual > expect
	case ">=":
		return actual >= expect
	case "==":
		return actual == expect
	}
	return false
}

// FormatThreshold 把结果格式化成一行可读文本，供终端输出
func FormatThreshold(r ThresholdResult) string {
	status := "✅"
	if !r.Passed {
		status = "❌"
	}
	if !r.Passed && r.Message != "" {
		return fmt.Sprintf("%s %s %s（%s）", status, r.Metric, r.Condition, r.Message)
	}
	return fmt.Sprintf("%s %s %s（实际 %.3f）", status, r.Metric, r.Condition, r.Actual)
}

// WriteJUnit 把达标线结果写为 JUnit XML，供 CI 直接展示
//
// 失败项写成 <failure>，这样 GitLab/Jenkins/GitHub Actions 都会把它标红，
// 不需要额外解析 JSON
func WriteJUnit(path string, results []ThresholdResult) error {
	if len(results) == 0 {
		return nil
	}

	failures := len(FailedThresholds(results))
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	fmt.Fprintf(&b, "<testsuite name=\"go-stress.thresholds\" tests=\"%d\" failures=\"%d\">\n",
		len(results), failures)

	for _, r := range results {
		name := xmlEscape(r.Metric + " " + r.Condition)
		fmt.Fprintf(&b, "  <testcase classname=\"thresholds\" name=\"%s\">\n", name)
		if !r.Passed {
			body := fmt.Sprintf("实际值 %.3f，未满足 %s", r.Actual, xmlEscape(r.Condition))
			if r.Message != "" {
				body = xmlEscape(r.Message)
			}
			fmt.Fprintf(&b, "    <failure message=\"%s\">%s</failure>\n",
				xmlEscape("threshold not met: "+r.Condition), body)
		}
		b.WriteString("  </testcase>\n")
	}

	b.WriteString("</testsuite>\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// xmlEscape 转义 XML 文本，表达式里的 < / > 不转义会让 CI 解析失败
func xmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\"", "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}
