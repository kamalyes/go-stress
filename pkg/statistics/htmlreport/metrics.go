/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\pkg\statistics\htmlreport\metrics.go
 * @Description: 单机实时报告的 Prometheus 指标出口
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package htmlreport

import (
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// RenderReportMetrics 把单次运行的报告渲染为 Prometheus 文本
//
// 单机进程本身就是一轮 run，因此不带 run_id 标签；分布式模式由 Master 的
// /metrics 按 run_id 输出，两者指标同名同口径，看板可以复用
func RenderReportMetrics(r *statistics.Report) string {
	if r == nil {
		return ""
	}
	var b strings.Builder

	b.WriteString("# HELP go_stress_requests_total 累计请求数\n")
	b.WriteString("# TYPE go_stress_requests_total counter\n")
	fmt.Fprintf(&b, "go_stress_requests_total %d\n", r.TotalRequests)

	b.WriteString("# HELP go_stress_success_total 成功请求数\n")
	b.WriteString("# TYPE go_stress_success_total counter\n")
	fmt.Fprintf(&b, "go_stress_success_total %d\n", r.SuccessRequests)

	b.WriteString("# HELP go_stress_failed_total 失败请求数\n")
	b.WriteString("# TYPE go_stress_failed_total counter\n")
	fmt.Fprintf(&b, "go_stress_failed_total %d\n", r.FailedRequests)

	b.WriteString("# HELP go_stress_qps 平均到达率\n")
	b.WriteString("# TYPE go_stress_qps gauge\n")
	fmt.Fprintf(&b, "go_stress_qps %.3f\n", r.QPS)

	b.WriteString("# HELP go_stress_success_rate 成功率（百分比）\n")
	b.WriteString("# TYPE go_stress_success_rate gauge\n")
	fmt.Fprintf(&b, "go_stress_success_rate %.3f\n", r.SuccessRate)

	b.WriteString("# HELP go_stress_latency_seconds 延迟分位（秒）\n")
	b.WriteString("# TYPE go_stress_latency_seconds gauge\n")
	fmt.Fprintf(&b, "go_stress_latency_seconds{quantile=\"0.5\"} %.6f\n", r.P50Latency.Seconds())
	fmt.Fprintf(&b, "go_stress_latency_seconds{quantile=\"0.9\"} %.6f\n", r.P90Latency.Seconds())
	fmt.Fprintf(&b, "go_stress_latency_seconds{quantile=\"0.95\"} %.6f\n", r.P95Latency.Seconds())
	fmt.Fprintf(&b, "go_stress_latency_seconds{quantile=\"0.99\"} %.6f\n", r.P99Latency.Seconds())

	// 达标线：未配置时没有序列，配置后按每一条输出 0/1，便于直接告警
	if len(r.Thresholds) > 0 {
		b.WriteString("# HELP go_stress_threshold_passed 达标线是否通过（1 通过 / 0 未通过）\n")
		b.WriteString("# TYPE go_stress_threshold_passed gauge\n")
		for _, t := range r.Thresholds {
			v := 0
			if t.Passed {
				v = 1
			}
			fmt.Fprintf(&b, "go_stress_threshold_passed{metric=%q,condition=%q} %d\n",
				EscapePromLabel(t.Metric), EscapePromLabel(t.Condition), v)
		}
	}

	return b.String()
}

// EscapePromLabel 转义 Prometheus 标签值
//
// 单机与 Master 两处指标出口共用同一份转义，避免 `\`、换行或引号在一侧漏转义
// 而让另一侧的文本格式解析失败
//
// [EN] Escapes a Prometheus label value. The single-node and Master exporters share this, so backslashes, newlines and
// quotes cannot be escaped in one place but not the other.
func EscapePromLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	return v
}
