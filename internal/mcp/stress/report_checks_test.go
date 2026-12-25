/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 18:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 18:50:00
 * @FilePath: \go-stress\internal\mcp\stress\report_checks_test.go
 * @Description: 报告解读：断言通过率汇总与最慢接口按毫秒字段排序
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChecksBrief(t *testing.T) {
	report := map[string]any{"api_stats": []any{
		map[string]any{"name": "login", "checks": []any{
			map[string]any{"type": "STATUS_CODE", "pass": float64(100), "fail": float64(0), "pass_rate": float64(100)},
		}},
		map[string]any{"name": "pay", "checks": []any{
			map[string]any{"type": "JSONPATH", "field": "$.code", "operator": "eq", "pass": float64(90), "fail": float64(10), "pass_rate": float64(90)},
		}},
	}}
	brief := checksBrief(report)
	require.NotNil(t, brief)
	assert.Equal(t, 2, brief["rules"])
	assert.EqualValues(t, 200, brief["total"])
	assert.InDelta(t, 95, brief["pass_rate"], 0.001)
	failed := brief["failed"].([]map[string]any)
	require.Len(t, failed, 1)
	assert.Equal(t, "JSONPATH $.code eq", failed[0]["check"])

	diagnosis, suggestions := diagnoseChecks(nil, nil, brief)
	assert.Contains(t, diagnosis[0], "通过率 95.00%")
	assert.Contains(t, suggestions[0], "pay")

	assert.Nil(t, checksBrief(map[string]any{"api_stats": []any{map[string]any{"name": "x"}}}))
}

func TestSlowestAPIsReadsMillis(t *testing.T) {
	report := map[string]any{"api_stats": []any{
		map[string]any{"name": "fast", "avg_ms": 5.0, "p95_ms": 8.0},
		map[string]any{"name": "slow", "avg_ms": 120.0, "p95_ms": 300.0},
	}}
	list := slowestAPIs(report)
	require.Len(t, list, 2)
	assert.Equal(t, "slow", list[0]["name"])
	assert.EqualValues(t, 300, list[0]["p95_ms"])
}

func TestCodeOnsetsAndDiagnosis(t *testing.T) {
	report := map[string]any{"timeseries": map[string]any{"interval_sec": 1.0, "points": []any{
		map[string]any{"t": 100.0, "req": 10.0, "qps": 10.0, "codes": map[string]any{"200": 10.0}},
		map[string]any{"t": 101.0, "req": 10.0, "qps": 10.0, "codes": map[string]any{"200": 6.0, "502": 4.0}},
	}}}
	on := codeOnsets(report)
	require.Len(t, on, 1)
	assert.Equal(t, 502, on[0]["code"])
	assert.EqualValues(t, 1, on[0]["at_sec"])
	assert.EqualValues(t, 4, on[0]["total"])

	diagnosis, suggestions := diagnoseCodes(nil, nil, on)
	assert.Contains(t, diagnosis[0], "502 自第 1 秒起出现")
	assert.Contains(t, suggestions[0], "第 1 秒才出现")
}

func TestDiagnoseBimodal(t *testing.T) {
	bm := map[string]any{"low_share": 80.0, "low_from_ms": 3.0, "low_to_ms": 5.0, "high_share": 20.0, "high_from_ms": 100.0, "high_to_ms": 200.0}
	diagnosis, suggestions := diagnoseBimodal(nil, nil, bm)
	assert.Contains(t, diagnosis[0], "80.0% 的请求在 3~5ms")
	assert.Contains(t, diagnosis[0], "20.0% 在 100~200ms")
	assert.NotEmpty(t, suggestions)
}

func TestDiagnoseNodes(t *testing.T) {
	nodes := []any{
		map[string]any{"id": "s1"},
		map[string]any{"id": "s2", "issues": []any{"slow"}},
	}
	diagnosis, suggestions := diagnoseNodes(nil, nil, nodes)
	assert.Contains(t, diagnosis[0], "s2（延迟明显高于其他节点）")
	assert.Contains(t, suggestions[0], "网络")

	diagnosis, suggestions = diagnoseNodes(nil, nil, []any{map[string]any{"id": "s1"}, map[string]any{"id": "s2"}})
	assert.Contains(t, diagnosis[0], "2 个压测节点表现一致")
	assert.Empty(t, suggestions)
}

func TestDiagnoseCapacity(t *testing.T) {
	c := map[string]any{"peak_vu": 16.0, "peak_qps": 900.0, "max_vu": 40.0, "retrograde": true, "kappa": 0.002, "sigma": 0.03}
	diagnosis, suggestions := diagnoseCapacity(nil, nil, c)
	assert.Contains(t, diagnosis[0], "约 16 并发时吞吐最高")
	assert.Contains(t, suggestions[0], "一致性开销")

	c = map[string]any{"peak_qps": 2000.0, "max_vu": 16.0, "max_qps": 800.0, "extrapolated": true, "sigma": 0.05}
	diagnosis, _ = diagnoseCapacity(nil, nil, c)
	assert.Contains(t, diagnosis[0], "仍在上升段")
}

func TestDiagnoseDrift(t *testing.T) {
	d := map[string]any{"from_sec": 30.0, "to_sec": 600.0, "findings": []any{
		map[string]any{"metric": "p95", "from": 50.0, "to": 80.0, "change_pct": 60.0, "per_hour": 189.0},
	}}
	diagnosis, suggestions := diagnoseDrift(nil, nil, d)
	assert.Contains(t, diagnosis[0], "P95 从 50ms 爬到 80ms（+60%")
	assert.Contains(t, suggestions[0], "内存泄漏")

	diagnosis, _ = diagnoseDrift(nil, nil, map[string]any{"from_sec": 30.0, "to_sec": 630.0})
	assert.Contains(t, diagnosis[0], "10 分钟内")
	diagnosis, _ = diagnoseDrift(nil, nil, map[string]any{"from_sec": 3.0, "to_sec": 60.0})
	assert.Empty(t, diagnosis, "短压测平稳不值得单独说")
}

func TestDiagnoseErrTimeline(t *testing.T) {
	lanes := []map[string]any{
		{"pattern": "context deadline exceeded", "kind": "late", "first_sec": 60.0, "last_sec": 99.0, "peak_per_sec": 7.0, "first_vu": 70.0},
		{"pattern": "HTTP <n>", "kind": "burst", "first_sec": 30.0, "last_sec": 34.0, "peak_per_sec": 20.0},
		{"pattern": "EOF", "kind": "burst", "first_sec": 50.0, "last_sec": 52.0, "peak_per_sec": 1.0},
		{"pattern": "short", "kind": ""},
	}
	diagnosis, suggestions := diagnoseErrTimeline(nil, nil, lanes)
	require.Len(t, diagnosis, 1)
	assert.Contains(t, diagnosis[0], "「context deadline exceeded」中途出现后持续到结束（第 60～99 秒，峰值 7.0/秒，首次出现时并发 70）")
	assert.Contains(t, diagnosis[0], "「HTTP <n>」集中突发")
	assert.Len(t, suggestions, 2, "同一种形态只建议一次")

	diagnosis, suggestions = diagnoseErrTimeline(nil, nil, []map[string]any{{"pattern": "x"}})
	assert.Empty(t, diagnosis)
	assert.Empty(t, suggestions)
}

func TestDiagnoseSlow(t *testing.T) {
	samples := []map[string]any{{"api": "order", "duration_ms": 2300.0, "trace_id": "abc"}}
	v := map[string]any{"phase": "wait", "phase_count": 8.0, "total": 10.0, "api": "order", "api_count": 7.0}
	diagnosis, suggestions := diagnoseSlow(nil, nil, samples, v)
	require.Len(t, diagnosis, 1)
	assert.Equal(t, "最慢一条 2300ms（order，追踪 ID abc）；最慢的 10 条里 8 条主要耗在等待首字节；7 条来自接口 order", diagnosis[0])
	assert.Contains(t, suggestions[0], "追踪 ID")

	diagnosis, suggestions = diagnoseSlow(nil, nil, []map[string]any{{"url": "http://x", "duration_ms": 5.0}}, nil)
	assert.Equal(t, "最慢一条 5ms（http://x）", diagnosis[0])
	assert.Empty(t, suggestions)
}

func TestDiagnoseRunTrend(t *testing.T) {
	tr := map[string]any{"baseline_runs": 5.0, "findings": []any{
		map[string]any{"metric": "p95", "baseline": 50.0, "current": 72.0, "change_pct": 44.0, "worse": true},
		map[string]any{"metric": "err", "baseline": 0.0, "current": 1.6, "change_pct": 1.6, "worse": true},
		map[string]any{"metric": "qps", "baseline": 1000.0, "current": 1200.0, "change_pct": 20.0, "worse": false},
	}}
	diagnosis, suggestions := diagnoseRunTrend(nil, nil, tr)
	assert.Equal(t, "与同配置近 5 次运行的中位数相比退化：P95 50ms → 72ms（+44%）；失败率 0.00% → 1.60%", diagnosis[0])
	assert.Contains(t, suggestions[0], "发布")

	diagnosis, suggestions = diagnoseRunTrend(nil, nil, map[string]any{"baseline_runs": 3.0})
	assert.Equal(t, "与同配置近 3 次运行相比没有退化", diagnosis[0])
	assert.Empty(t, suggestions)
	diagnosis, _ = diagnoseRunTrend(nil, nil, map[string]any{"baseline_runs": 2.0})
	assert.Empty(t, diagnosis)
}
