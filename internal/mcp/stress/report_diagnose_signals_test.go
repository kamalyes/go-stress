/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\mcp\stress\report_diagnose_signals_test.go
 * @Description: 测试 report_diagnose_signals.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDiagnoseSlowPhases 每个阶段都有对应说法与建议，未知阶段不给建议
func TestDiagnoseSlowPhases(t *testing.T) {
	samples := []map[string]any{{"api": "a", "duration_ms": 10.0}}
	for phase, adv := range slowPhaseAdvice {
		diagnosis, suggestions := diagnoseSlow(nil, nil, samples, map[string]any{"phase": phase, "total": 10.0, "phase_count": 6.0})
		assert.Equal(t, "最慢一条 10ms（a）；最慢的 10 条里 6 条主要耗在"+adv[0], diagnosis[0], phase)
		assert.Equal(t, []string{adv[1]}, suggestions, phase)
	}
	_, suggestions := diagnoseSlow(nil, nil, samples, map[string]any{"phase": "unknown"})
	assert.Empty(t, suggestions)
}

// TestDiagnoseErrTimelineLimits 最多列 3 条，example 优先于 pattern，late 无并发不写并发
func TestDiagnoseErrTimelineLimits(t *testing.T) {
	lanes := []map[string]any{
		{"pattern": "p1", "example": "e1", "kind": "continuous", "first_sec": 0.0, "last_sec": 10.0, "peak_per_sec": 1.0},
		{"pattern": "p2", "kind": "late", "first_sec": 5.0, "last_sec": 10.0, "peak_per_sec": 2.0},
		{"pattern": "p3", "kind": "startup"},
		{"pattern": "p4", "kind": "intermittent"},
	}
	diagnosis, suggestions := diagnoseErrTimeline(nil, nil, lanes)
	require.Len(t, diagnosis, 1)
	assert.Equal(t, "错误时段：「e1」大部分时间都在出（第 0～10 秒，峰值 1.0/秒）；"+
		"「p2」中途出现后持续到结束（第 5～10 秒，峰值 2.0/秒）；"+
		"「p3」只在开头出现（第 0～0 秒，峰值 0.0/秒）", diagnosis[0])
	assert.Len(t, suggestions, 4, "超出 3 条的形态仍给建议")
	assert.Equal(t, errKindAdvice["intermittent"][1], suggestions[3])
}

// TestDiagnoseCapacityDefault 接近峰值的默认结论；sigma 刚超 0.1 才提示争用
func TestDiagnoseCapacityDefault(t *testing.T) {
	diagnosis, suggestions := diagnoseCapacity(nil, nil, map[string]any{"peak_vu": 50.0, "peak_qps": 1200.0, "sigma": 0.1})
	assert.Equal(t, []string{"约 50 并发时吞吐到顶（约 1200 QPS），再加并发收益很小"}, diagnosis)
	assert.Empty(t, suggestions)

	_, suggestions = diagnoseCapacity(nil, nil, map[string]any{"sigma": 0.11})
	require.Len(t, suggestions, 1)
	assert.Contains(t, suggestions[0], "争用（σ）")

	// 有 kappa 但未越过峰值，按 sigma 判断
	_, suggestions = diagnoseCapacity(nil, nil, map[string]any{"kappa": 0.01, "sigma": 0.2})
	assert.Contains(t, suggestions[0], "争用（σ）")
}

// TestDiagnoseNodesErrorsOnly 仅失败偏多或发压偏少时给连通性建议
func TestDiagnoseNodesErrorsOnly(t *testing.T) {
	nodes := []any{map[string]any{"id": "s1", "issues": []any{"errors", "light"}}}
	diagnosis, suggestions := diagnoseNodes(nil, nil, nodes)
	assert.Equal(t, []string{"压测节点异常：s1（失败率明显高于其他节点、发出的请求明显少于平均）"}, diagnosis)
	require.Len(t, suggestions, 1)
	assert.Contains(t, suggestions[0], "连通性")

	_, suggestions = diagnoseNodes(nil, nil, []any{map[string]any{"id": "s2", "issues": []any{"overloaded"}}})
	assert.Contains(t, suggestions[0], "延迟偏高或过载")
}

// TestDiagnoseBimodalOpenRange 上界缺失显示为开区间
func TestDiagnoseBimodalOpenRange(t *testing.T) {
	diagnosis, _ := diagnoseBimodal(nil, nil, map[string]any{"low_share": 70.0, "low_from_ms": 1.0, "low_to_ms": 2.5,
		"high_share": 30.0, "high_from_ms": 800.0})
	assert.Contains(t, diagnosis[0], "70.0% 的请求在 1~2.5ms，30.0% 在 > 800ms")
}

// TestCodeOnsetsOrderAndLimit 按出现时间再按状态码排序，最多 5 个；峰值按点内秒数折算
func TestCodeOnsetsOrderAndLimit(t *testing.T) {
	assert.Nil(t, codeOnsets(map[string]any{}))

	report := map[string]any{"timeseries": map[string]any{"interval_sec": 2.0, "points": []any{
		map[string]any{"t": 10.0, "codes": map[string]any{"503": 4.0, "500": 2.0, "200": 9.0, "bad": 1.0}},
		map[string]any{"t": 12.0, "req": 10.0, "qps": 20.0, "codes": map[string]any{"500": 3.0, "404": 1.0, "429": 0.0}},
		map[string]any{"t": 14.0, "codes": map[string]any{"401": 1.0, "403": 1.0, "502": 1.0}},
	}}}
	out := codeOnsets(report)
	require.Len(t, out, 5)
	codes := make([]int, 0, len(out))
	for _, o := range out {
		codes = append(codes, o["code"].(int))
	}
	assert.Equal(t, []int{500, 503, 404, 401, 403}, codes)

	assert.EqualValues(t, 0, out[0]["at_sec"])
	assert.Equal(t, uint64(5), out[0]["total"])
	// 第一个点按 interval 2 秒折算 1/秒；第二个点 req/qps=0.5 秒折算 6/秒
	assert.Equal(t, 6.0, out[0]["peak_per_sec"])
	assert.EqualValues(t, 2, out[2]["at_sec"])
}

// TestDiagnoseCodesFromStart 开头就出现的状态码不给“压力上来后才触发”的建议
func TestDiagnoseCodesFromStart(t *testing.T) {
	onsets := []map[string]any{{"code": 500, "at_sec": int64(0), "total": uint64(3), "peak_per_sec": 1.5}}
	diagnosis, suggestions := diagnoseCodes(nil, nil, onsets)
	assert.Equal(t, []string{"错误状态码：500 自第 0 秒起出现（共 3 次，峰值 1.5/秒）"}, diagnosis)
	assert.Empty(t, suggestions)
}

// TestChecksBriefTopFive 失败项按失败次数降序且最多 5 条
func TestChecksBriefTopFive(t *testing.T) {
	checks := make([]any, 0, 7)
	for i := 1; i <= 7; i++ {
		checks = append(checks, map[string]any{"description": "c", "pass": 1.0, "fail": float64(i), "pass_rate": 12.345})
	}
	checks = append(checks, nil)
	brief := checksBrief(map[string]any{"api_stats": []any{map[string]any{"name": "a", "checks": checks}}})
	require.NotNil(t, brief)
	assert.Equal(t, 7, brief["rules"], "nil 断言不计")
	failed := brief["failed"].([]map[string]any)
	require.Len(t, failed, 5)
	assert.Equal(t, uint64(7), failed[0]["fail"])
	assert.Equal(t, uint64(3), failed[4]["fail"])
	assert.Equal(t, 12.35, failed[0]["pass_rate"])
}

// TestCheckLabel 描述优先，否则拼接类型、字段与操作符
func TestCheckLabel(t *testing.T) {
	cases := []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"description": "订单号非空", "type": "JSONPATH"}, "订单号非空"},
		{map[string]any{"type": "JSONPATH", "field": "$.id", "operator": "eq"}, "JSONPATH $.id eq"},
		{map[string]any{"type": "STATUS_CODE", "operator": "="}, "STATUS_CODE ="},
		{map[string]any{}, ""},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, checkLabel(tc.in))
	}
}

// TestDiagnoseChecksAllPass 无失败项只给通过率
func TestDiagnoseChecksAllPass(t *testing.T) {
	diagnosis, suggestions := diagnoseChecks(nil, nil, map[string]any{"rules": 2, "total": uint64(10), "pass_rate": 100.0})
	assert.Equal(t, []string{"断言 2 条规则共执行 10 次，通过率 100.00%"}, diagnosis)
	assert.Empty(t, suggestions)
}

// TestDiagnoseNet 任一方向峰值达到 800 Mbps 提示带宽瓶颈
func TestDiagnoseNet(t *testing.T) {
	// 100e6 字节/秒 = 800 Mbps
	diagnosis, suggestions := diagnoseNet(nil, nil, map[string]any{"peak_rx_bps": 100e6, "peak_tx_bps": 1e6, "avg_rx_per_req": 2048.0})
	assert.Equal(t, []string{"网络带宽峰值接收 800 Mbps、发送 8 Mbps，已接近千兆网卡上限；QPS 上不去或延迟上涨可能是带宽打满，而不是服务端处理能力不足"}, diagnosis)
	require.Len(t, suggestions, 1)
	assert.Contains(t, suggestions[0], "每请求平均接收 2048 字节")

	_, suggestions = diagnoseNet(nil, nil, map[string]any{"peak_tx_bps": 100e6})
	assert.Len(t, suggestions, 1, "发送方向同样判定")

	diagnosis, suggestions = diagnoseNet(nil, nil, map[string]any{"peak_rx_bps": 99.9e6})
	assert.Empty(t, diagnosis)
	assert.Empty(t, suggestions)
}

// TestDiagnoseKneeErrorsWithAPI 错误率拐点带并发与接口；延迟拐点带接口 P95
func TestDiagnoseKneeErrorsWithAPI(t *testing.T) {
	diagnosis, _ := diagnoseKnee(nil, nil, map[string]any{"found": true, "at_sec": 30.0, "vu": 120.0, "reason": "errors",
		"err_rate": 5.5, "api": "pay", "api_from": 0.1, "api_to": 9.9, "qps": 600.0})
	assert.Equal(t, "第 30 秒（120 并发）出现拐点：错误率升到 5.50%，劣化最明显的接口是 pay（错误率 0.10% → 9.90%），拐点前稳定承载约 600.00 QPS", diagnosis[0])

	diagnosis, _ = diagnoseKnee(nil, nil, map[string]any{"found": true, "at_sec": 30.0, "reason": "latency",
		"baseline_p95": 20.0, "p95": 90.0, "api": "list", "api_from": 15.0, "api_to": 120.0})
	assert.Contains(t, diagnosis[0], "，劣化最明显的接口是 list（P95 15ms → 120ms）")
}

// TestDiagnoseLoadScaled 自动加并发：追上时追加说明，未追上时改用加节点建议
func TestDiagnoseLoadScaled(t *testing.T) {
	diagnosis, suggestions := diagnoseLoad(nil, nil, nil, map[string]any{"scaled": 8.0, "warm_late": 12.0})
	assert.Equal(t, []string{"定速压测自动加并发 8 个后追上了目标速率；追赶期迟发 12 个，已排除在判定之外"}, diagnosis)
	assert.Empty(t, suggestions)

	diagnosis, suggestions = diagnoseLoad([]string{"x"}, []string{"y"}, nil, map[string]any{"insufficient": true, "scaled": 4.0,
		"target_qps": 100.0, "achieved_qps": 50.0, "dropped": 30.0, "warm_dropped": 10.0})
	assert.Contains(t, diagnosis[0], "少发约 20 个，已自动加并发 4 个仍未追上；")
	assert.Equal(t, "x", diagnosis[1])
	assert.Contains(t, suggestions[0], "调高 advanced.max_concurrency")
	assert.Equal(t, "y", suggestions[1])
}

// TestDiagnoseLoadPhaseHotspots 各耗时阶段为最大项时的建议；全为 0 不输出
func TestDiagnoseLoadPhaseHotspots(t *testing.T) {
	cases := []struct {
		key, want string
	}{
		{"blocked_ms", "等空闲连接"},
		{"dns_ms", "建连"},
		{"connect_ms", "建连"},
		{"tls_ms", "建连"},
		{"receive_ms", "接收响应体"},
	}
	for _, tc := range cases {
		t.Run(tc.key, func(t *testing.T) {
			phases := map[string]any{"samples": 10.0, tc.key: 9.0, "send_ms": 1.0, "conn_reuse_rate": 50.0}
			diagnosis, suggestions := diagnoseLoad(nil, nil, phases, nil)
			require.Len(t, diagnosis, 1)
			assert.Contains(t, diagnosis[0], "占 90%（平均 9.00ms），连接复用率 50.00%")
			require.Len(t, suggestions, 1)
			assert.Contains(t, suggestions[0], tc.want)
		})
	}

	// send 为最大项时不给建议
	diagnosis, suggestions := diagnoseLoad(nil, nil, map[string]any{"samples": 1.0, "send_ms": 2.0}, nil)
	assert.Contains(t, diagnosis[0], "发送请求 占 100%")
	assert.Empty(t, suggestions)

	diagnosis, _ = diagnoseLoad(nil, nil, map[string]any{"samples": 5.0}, nil)
	assert.Empty(t, diagnosis)
}

// TestDiagnoseNodesUnknownIssue 未收录的异常类别原样显示名字；全是非字符串时不点名
func TestDiagnoseNodesUnknownIssue(t *testing.T) {
	nodes := []any{map[string]any{"id": "s1", "issues": []any{"jitter", "errors"}}}
	diagnosis, _ := diagnoseNodes(nil, nil, nodes)
	assert.Equal(t, []string{"压测节点异常：s1（jitter、失败率明显高于其他节点）"}, diagnosis)

	diagnosis, _ = diagnoseNodes(nil, nil, []any{map[string]any{"id": "s2", "issues": []any{1.0}}})
	assert.Equal(t, []string{"1 个压测节点表现一致，没有哪台压测机拖累整体结果"}, diagnosis)
}

// TestCodeOnsetsSkipsNonObjectPoints 非对象的点跳过，不 panic；起点取第一个有效点
func TestCodeOnsetsSkipsNonObjectPoints(t *testing.T) {
	assert.NotPanics(t, func() {
		assert.Nil(t, codeOnsets(map[string]any{"timeseries": map[string]any{"points": []any{1.0}}}))
		assert.Nil(t, codeOnsets(map[string]any{"timeseries": "bad"}))
	})
	out := codeOnsets(map[string]any{"timeseries": map[string]any{"points": []any{
		"x",
		map[string]any{"t": 5.0, "codes": "bad"},
		nil,
		map[string]any{"t": 8.0, "codes": map[string]any{"500": 2.0}},
	}}})
	require.Len(t, out, 1)
	assert.EqualValues(t, 3, out[0]["at_sec"])
}

// TestDiagnoseLoadWarmDroppedExceedsTotal 预热丢弃大于总数时不出少发句，不下溢
func TestDiagnoseLoadWarmDroppedExceedsTotal(t *testing.T) {
	diagnosis, _ := diagnoseLoad(nil, nil, nil, map[string]any{"insufficient": true, "dropped": 1.0, "warm_dropped": 2.0})
	require.Len(t, diagnosis, 1)
	assert.NotContains(t, diagnosis[0], "少发约")
	assert.NotContains(t, diagnosis[0], "18446744073709551615")
	assert.Contains(t, diagnosis[0], "最大滞后 0ms）；本轮延迟")
}
