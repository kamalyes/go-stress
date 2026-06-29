/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\mcp\stress\report_diagnose_test.go
 * @Description: 测试 report_diagnose.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDiagnoseNoRequests 没有请求直接给出未发压结论
func TestDiagnoseNoRequests(t *testing.T) {
	diagnosis, suggestions := diagnose(map[string]any{"total_requests": 0.0}, nil, nil, nil, false)
	assert.Equal(t, []string{"报告里没有任何请求记录，这一轮没有真正发压"}, diagnosis)
	assert.Equal(t, []string{"确认任务是否启动成功、Slave 是否在线"}, suggestions)
}

// TestDiagnoseHealthy 成功率达标、无错误、全部达标线通过
func TestDiagnoseHealthy(t *testing.T) {
	metrics := map[string]any{"total_requests": 100.0, "success_rate": 99.99, "p50_ms": 10.0, "p99_ms": 50.0, "qps": 12.345}
	diagnosis, suggestions := diagnose(metrics, map[string]uint64{"200": 100}, nil,
		[]map[string]any{{"passed": true}}, true)
	assert.Equal(t, []string{
		"成功率 99.99%，本轮没有失败请求",
		"实测吞吐 12.35 QPS",
		"全部达标线通过",
	}, diagnosis, "p99 恰为 p50 的 5 倍不算长尾")
	assert.Equal(t, []string{"指标正常，可以按 1.5~2 倍并发继续阶梯加压，观察拐点"}, suggestions)
}

// TestDiagnoseSuccessRateBoundary 成功率低于 99.99 或有错误时报失败次数
func TestDiagnoseSuccessRateBoundary(t *testing.T) {
	cases := []struct {
		name   string
		rate   float64
		errors map[string]uint64
		want   string
	}{
		{"刚好低于阈值", 99.98, nil, "成功率 99.98%，失败 3 次"},
		{"达标但有错误", 100, map[string]uint64{"x": 1}, "成功率 100.00%，失败 3 次"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			metrics := map[string]any{"total_requests": 10.0, "success_rate": tc.rate, "failed_requests": 3.0}
			diagnosis, _ := diagnose(metrics, nil, tc.errors, nil, false)
			assert.Equal(t, tc.want, diagnosis[0])
		})
	}
}

// TestDiagnoseStatusCodes 5xx 优先于 4xx；非数字状态码忽略
func TestDiagnoseStatusCodes(t *testing.T) {
	metrics := map[string]any{"total_requests": 10.0, "success_rate": 50.0}

	diagnosis, suggestions := diagnose(metrics, map[string]uint64{"500": 2, "503": 1, "404": 5, "abc": 9}, nil, []map[string]any{{}}, true)
	assert.Contains(t, diagnosis, "服务端错误（5xx）3 次：目标服务自身或下游依赖扛不住当前压力")
	assert.NotContains(t, diagnosis[1], "4xx")
	assert.Contains(t, suggestions[0], "更低并发复跑")

	diagnosis, suggestions = diagnose(metrics, map[string]uint64{"400": 1, "499": 2, "399": 7}, nil, []map[string]any{{}}, true)
	assert.Equal(t, "客户端错误（4xx）3 次：更像用例问题（参数、鉴权、变量未渲染）而非服务端容量", diagnosis[1])
	assert.Contains(t, suggestions[0], "鉴权 Token")
}

// TestDiagnoseErrorKinds 超时与连接层错误分别计数
func TestDiagnoseErrorKinds(t *testing.T) {
	metrics := map[string]any{"total_requests": 10.0, "success_rate": 50.0}
	errs := map[string]uint64{
		"Client.Timeout exceeded":   2,
		"context deadline exceeded": 3,
		"connection refused":        1,
		"connection reset by peer":  1,
		"unexpected EOF":            1,
		"no such host":              1,
		"write: broken pipe":        1,
		"other":                     9,
	}
	diagnosis, suggestions := diagnose(metrics, nil, errs, []map[string]any{{}}, true)
	assert.Contains(t, diagnosis, "超时 5 次：请求在超时时间内没有返回，可能是排队/慢查询/下游阻塞")
	assert.Contains(t, diagnosis, "连接层错误 5 次：连接被拒/被重置，常见于端口耗尽、网关限流或实例扩缩容")
	assert.Len(t, suggestions, 2)
}

// TestDiagnoseLongTail p99 超过 p50 的 5 倍报长尾
func TestDiagnoseLongTail(t *testing.T) {
	metrics := map[string]any{"total_requests": 10.0, "success_rate": 100.0, "p50_ms": 10.0, "p99_ms": 50.1}
	diagnosis, _ := diagnose(metrics, nil, nil, []map[string]any{{}}, true)
	assert.Contains(t, diagnosis, "长尾明显：p99 50ms 是 p50 10ms 的 5.0 倍")

	// p50 为 0 不判长尾
	metrics = map[string]any{"total_requests": 10.0, "success_rate": 100.0, "p50_ms": 0.0, "p99_ms": 50.0}
	diagnosis, _ = diagnose(metrics, nil, nil, []map[string]any{{}}, true)
	for _, line := range diagnosis {
		assert.NotContains(t, line, "长尾")
	}
}

// TestDiagnoseThresholds 未配置给出补充建议；未通过列出失败项
func TestDiagnoseThresholds(t *testing.T) {
	metrics := map[string]any{"total_requests": 10.0, "success_rate": 100.0}

	_, suggestions := diagnose(metrics, nil, nil, nil, true)
	assert.Equal(t, []string{"本轮没有配置 thresholds 达标线，无法自动判定是否达标；建议补充 p(95)、http_req_failed 两条"}, suggestions)

	thresholds := []map[string]any{
		{"metric": "p(95)", "condition": "<200", "actual": 321.456, "passed": false},
		{"metric": "http_req_failed", "condition": "<0.01", "actual": 0.0, "passed": true},
		{"metric": "qps", "condition": ">100", "actual": 80.0},
	}
	diagnosis, suggestions := diagnose(metrics, nil, nil, thresholds, false)
	assert.Equal(t, "达标线未通过: p(95) <200（实际 321.46）；qps >100（实际 80.00）", diagnosis[len(diagnosis)-1])
	assert.Equal(t, []string{"把未通过的指标作为回归基线，修复后复跑同一份配置对比"}, suggestions)
}

// TestTargetMetricsBriefFields 只保留白名单字段并跳过非对象
func TestTargetMetricsBriefFields(t *testing.T) {
	tm := map[string]any{"source": "prom", "suspect": "CPU", "series": []any{
		map[string]any{"name": "CPU", "unit": "%", "query": "q", "avg": 1.0, "max": 2.0, "corr_p95": 0.9,
			"corr_qps": 0.8, "knee_change": 10.0, "error": "", "points": []any{1}},
		"junk",
	}}
	out := targetMetricsBrief(tm)
	assert.Equal(t, "prom", out["source"])
	assert.Equal(t, "CPU", out["suspect"])
	series := out["series"].([]map[string]any)
	require.Len(t, series, 1)
	assert.Len(t, series[0], 9)
	assert.NotContains(t, series[0], "points")

	empty := targetMetricsBrief(map[string]any{})
	assert.Equal(t, []map[string]any{}, empty["series"])
}

// TestDiagnoseTargetMetricsNoKnee 嫌疑指标没有拐点变化时不带拐点描述；部分查询成功不报全失败
func TestDiagnoseTargetMetricsNoKnee(t *testing.T) {
	tm := map[string]any{"suspect": "conn", "series": []any{
		map[string]any{"name": "conn", "corr_p95": 0.75},
		map[string]any{"name": "cpu", "error": "timeout"},
	}}
	diagnosis, suggestions := diagnoseTargetMetrics(nil, nil, tm)
	assert.Equal(t, []string{"服务端指标「conn」与延迟同涨同落（相关度 0.75）"}, diagnosis)
	assert.Len(t, suggestions, 1)
}

// TestDiagnoseTxn 成功率低于 99 才给建议
func TestDiagnoseTxn(t *testing.T) {
	txn := map[string]any{"steps": 3.0, "tps": 12.5, "success_rate": 99.0, "p95_ms": 230.4, "failed": 2.0}
	diagnosis, suggestions := diagnoseTxn(nil, nil, txn)
	assert.Equal(t, []string{"业务事务（3 步一笔）每秒完成 12.50 笔，成功率 99.00%，耗时 P95 230ms（不含思考时间）"}, diagnosis)
	assert.Empty(t, suggestions, "恰好 99% 不建议")

	txn["success_rate"] = 98.99
	_, suggestions = diagnoseTxn(nil, nil, txn)
	require.Len(t, suggestions, 1)
	assert.Contains(t, suggestions[0], "有 2 笔事务没走完全链路")
}

// TestDiagnoseDriftMetrics QPS 与错误率漂移的文案；平稳时长恰好 300 秒也报平稳
func TestDiagnoseDriftMetrics(t *testing.T) {
	d := map[string]any{"findings": []any{
		map[string]any{"metric": "qps", "from": 1000.0, "to": 800.0, "change_pct": -20.0},
		map[string]any{"metric": "err", "from": 0.1, "to": 2.5},
	}}
	diagnosis, _ := diagnoseDrift(nil, nil, d)
	assert.Equal(t, "恒定负载下出现持续漂移（趋势检验 p<0.01）：QPS 从 1000 降到 800（-20%）；错误率从 0.10% 升到 2.50%", diagnosis[0])

	diagnosis, _ = diagnoseDrift(nil, nil, map[string]any{"from_sec": 0.0, "to_sec": 300.0})
	assert.Equal(t, []string{"恒定负载 5 分钟内延迟、吞吐、错误率都没有持续漂移，服务运行平稳"}, diagnosis)
	diagnosis, _ = diagnoseDrift(nil, nil, map[string]any{"from_sec": 0.0, "to_sec": 299.0})
	assert.Empty(t, diagnosis)
}

// TestDiagnoseScenarios 达成率低于 90% 的场景点名；无目标速率不算
func TestDiagnoseScenarios(t *testing.T) {
	list := []any{
		map[string]any{"name": "浏览", "qps": 100.0, "err_pct": 0.5, "achieved": 95.0, "target_qps": 105.0, "slow_api": "list", "slow_p95_ms": 88.0},
		map[string]any{"name": "下单", "qps": 40.0, "err_pct": 1.0, "achieved": 89.9, "target_qps": 50.0},
		map[string]any{"name": "后台", "qps": 5.0},
	}
	diagnosis, suggestions := diagnoseScenarios(nil, nil, list)
	assert.Equal(t, []string{"3 个场景并行：浏览 100.0 QPS、失败率 0.50%（目标 105.0，达成 95%），最慢接口 list P95 88ms；" +
		"下单 40.0 QPS、失败率 1.00%（目标 50.0，达成 90%）；后台 5.0 QPS、失败率 0.00%"}, diagnosis)
	require.Len(t, suggestions, 1)
	assert.Contains(t, suggestions[0], "场景 下单 没压到目标速率")

	_, suggestions = diagnoseScenarios(nil, nil, []any{map[string]any{"name": "a", "achieved": 90.0}})
	assert.Empty(t, suggestions, "恰好 90% 不点名")
}

// TestDiagnoseRendezvousNoWeak 全部到齐时不给建议
func TestDiagnoseRendezvousNoWeak(t *testing.T) {
	diagnosis, suggestions := diagnoseRendezvous(nil, nil, []any{map[string]any{"api": "a", "size": 10.0, "batches": 2.0, "full_rate": 100.0}})
	assert.Equal(t, []string{"集合点：a 每批 10 人、2 批、到齐率 100.0%、平均集合 0ms"}, diagnosis)
	assert.Empty(t, suggestions)
}

// TestDiagnoseNetworkUnlimited 只配时延时上下行显示不限；全空无输出
func TestDiagnoseNetworkUnlimited(t *testing.T) {
	diagnosis, suggestions := diagnoseNetwork(nil, nil, map[string]any{"latency_ms": 80.0})
	assert.Equal(t, []string{"网络环境模拟：每条连接下行 不限 / 上行 不限，往返另加 80ms"}, diagnosis)
	assert.Len(t, suggestions, 1)

	diagnosis, suggestions = diagnoseNetwork(nil, nil, map[string]any{})
	assert.Empty(t, diagnosis)
	assert.Empty(t, suggestions)
}

// TestDiagnoseBreakpoint 未崩、按错误率/P95/无响应崩溃以及吞吐提前到顶
func TestDiagnoseBreakpoint(t *testing.T) {
	// 未崩且有峰值
	diagnosis, suggestions := diagnoseBreakpoint(nil, nil, map[string]any{"broke": false,
		"peak_good": map[string]any{"qps": 1500.0, "vu": 200.0}})
	assert.Equal(t, []string{"破坏点测试压到结束也没有撑不住，最高健康吞吐 1500 QPS（并发 200）"}, diagnosis)
	assert.Len(t, suggestions, 1)

	// 未崩且无峰值不输出
	diagnosis, suggestions = diagnoseBreakpoint(nil, nil, map[string]any{})
	assert.Empty(t, diagnosis)
	assert.Empty(t, suggestions)

	cases := []struct {
		metric string
		at     map[string]any
		want   string
	}{
		{"error", map[string]any{"sec": 120.0, "vu": 300.0, "qps": 900.0, "err_rate": 0.123}, "错误率升到 12.3%"},
		{"p95", map[string]any{"sec": 120.0, "vu": 300.0, "qps": 900.0, "p95": 2100.0}, "P95 升到 2100ms"},
		{"", map[string]any{"sec": 120.0, "vu": 300.0, "qps": 0.0}, "有并发但没有请求完成（服务无响应）"},
	}
	for _, tc := range cases {
		t.Run(tc.metric, func(t *testing.T) {
			diagnosis, suggestions := diagnoseBreakpoint(nil, nil, map[string]any{"broke": true, "metric": tc.metric, "at": tc.at})
			require.Len(t, diagnosis, 1)
			assert.Contains(t, diagnosis[0], "破坏点：第 120 秒、并发 300")
			assert.Contains(t, diagnosis[0], tc.want)
			assert.Empty(t, suggestions, "无最后健康负载不给容量建议")
		})
	}
}

// TestDiagnoseBreakpointPeakEarly 峰值吞吐超过崩溃点 1.2 倍且并发更低时提示提前到顶
func TestDiagnoseBreakpointPeakEarly(t *testing.T) {
	bp := map[string]any{"broke": true, "metric": "p95",
		"at":        map[string]any{"sec": 60.0, "vu": 400.0, "qps": 1000.0, "p95": 900.0},
		"last_good": map[string]any{"vu": 350.0, "qps": 1100.0, "p95": 300.0},
		"peak_good": map[string]any{"vu": 200.0, "qps": 1201.0},
	}
	diagnosis, suggestions := diagnoseBreakpoint(nil, nil, bp)
	require.Len(t, diagnosis, 2)
	assert.Contains(t, diagnosis[0], "；此前最后健康负载为并发 350、1100 QPS、P95 300ms")
	assert.Equal(t, "吞吐在并发 200 时就到顶（1201 QPS），之后加并发只让延迟变长：系统在那之后已经过载排队", diagnosis[1])
	require.Len(t, suggestions, 1)
	assert.Contains(t, suggestions[0], "最后健康负载 1100 QPS")

	// 峰值恰为 1.2 倍不提示
	bp["peak_good"] = map[string]any{"vu": 200.0, "qps": 1200.0}
	diagnosis, _ = diagnoseBreakpoint(nil, nil, bp)
	assert.Len(t, diagnosis, 1)
}

// TestDiagnoseRunTrendQPS QPS 退化文案
func TestDiagnoseRunTrendQPS(t *testing.T) {
	tr := map[string]any{"baseline_runs": 4.0, "findings": []any{
		map[string]any{"metric": "qps", "baseline": 1000.0, "current": 700.0, "change_pct": -30.0, "worse": true},
	}}
	diagnosis, suggestions := diagnoseRunTrend(nil, nil, tr)
	assert.Equal(t, []string{"与同配置近 4 次运行的中位数相比退化：QPS 1000 → 700（-30%）"}, diagnosis)
	assert.Len(t, suggestions, 1)
}
