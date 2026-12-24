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
	Metric    string  `json:"metric"`    // 指标名，如 http_req_duration
	Condition string  `json:"condition"` // 表达式，如 p(95)<300
	Actual    float64 `json:"actual"`    // 实际值，耗时类单位为毫秒，比率类为 0-1
	Passed    bool    `json:"passed"`    // 是否通过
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
		return res
	}

	sub, op, raw := m[1], m[2], m[3]
	expect, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return res
	}

	actual, ok := metricValue(metric, sub, r)
	if !ok {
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
func metricValue(metric, sub string, r *Report) (float64, bool) {
	switch metric {
	case metricReqDuration:
		switch sub {
		case "p(50)", "p50":
			return DurationMillis(r.P50Latency), true
		case "p(90)", "p90":
			return DurationMillis(r.P90Latency), true
		case "p(95)", "p95":
			return DurationMillis(r.P95Latency), true
		case "p(99)", "p99":
			return DurationMillis(r.P99Latency), true
		case "avg", "mean":
			return DurationMillis(r.AvgLatency), true
		case "min":
			return DurationMillis(r.MinLatency), true
		case "max":
			return DurationMillis(r.MaxLatency), true
		default:
			return 0, false
		}

	case metricReqFailed:
		if sub != "rate" && sub != "ratio" {
			return 0, false
		}
		return failureRate(r), true

	case metricReqSuccess, metricChecks:
		if sub != "rate" && sub != "ratio" {
			return 0, false
		}
		return 1 - failureRate(r), true

	case metricReqs:
		switch sub {
		case "count", "total":
			return float64(r.TotalRequests), true
		case "rate", "qps":
			return r.QPS, true
		default:
			return 0, false
		}

	case metricQPS:
		if sub != "rate" && sub != "value" && sub != "qps" {
			return 0, false
		}
		return r.QPS, true

	case metricApdex:
		// 没有直方图数据（旧版节点）时算不出 Apdex，按指标不可用处理而不是当作 0 分
		if (sub != "score" && sub != "value") || r.Apdex == nil {
			return 0, false
		}
		return r.Apdex.Score, true
	}

	return 0, false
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
			fmt.Fprintf(&b, "    <failure message=\"%s\">实际值 %.3f，未满足 %s</failure>\n",
				xmlEscape("threshold not met: "+r.Condition), r.Actual, xmlEscape(r.Condition))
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
