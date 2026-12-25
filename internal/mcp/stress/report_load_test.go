package stress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDiagnoseLoad 发压不足排在结论最前；耗时拆解指出占比最大的阶段
func TestDiagnoseLoad(t *testing.T) {
	pacing := map[string]any{
		"target_qps": 500.0, "achieved_qps": 160.0, "late_rate": 20.37,
		"max_lag_ms": 900.0, "dropped": 1601.0, "insufficient": true,
	}
	phases := map[string]any{
		"samples": 800.0, "conn_reuse_rate": 99.5,
		"connect_ms": 0.1, "send_ms": 0.02, "wait_ms": 31.2, "receive_ms": 0.05,
	}
	diag, sugg := diagnoseLoad([]string{"成功率 100.00%"}, nil, phases, pacing)
	assert.Contains(t, diag[0], "发压不足")
	assert.Contains(t, diag[0], "少发约 1601 个")
	assert.Contains(t, sugg[0], "加大并发")
	assert.Contains(t, diag[len(diag)-1], "等待首字节")
	assert.Contains(t, sugg[len(sugg)-1], "被测服务")

	diag, _ = diagnoseLoad(nil, nil, nil, map[string]any{"omission": true, "intended_p99_ms": 230.0, "hidden_p99_ms": 180.0})
	assert.Contains(t, diag[0], "协调遗漏")
	assert.Contains(t, diag[0], "230.00ms")
	assert.Contains(t, diag[0], "180.00ms")

	diag, sugg = diagnoseLoad([]string{"ok"}, nil, nil, map[string]any{"insufficient": false})
	assert.Equal(t, []string{"ok"}, diag)
	assert.Empty(t, sugg)
}

// TestDiagnoseKnee 拐点给出时刻、原因与承载吞吐；没有拐点时说明峰值
func TestDiagnoseKnee(t *testing.T) {
	diag, sugg := diagnoseKnee(nil, nil, map[string]any{
		"found": true, "at_sec": 42.0, "reason": "latency", "baseline_p95": 20.0, "p95": 260.0, "qps": 800.0,
	})
	assert.Contains(t, diag[0], "第 42 秒出现拐点")
	assert.Contains(t, diag[0], "P95 从 20ms 升到 260ms")
	assert.Contains(t, diag[0], "800.00 QPS")
	assert.Len(t, sugg, 1)

	diag, sugg = diagnoseKnee(nil, nil, map[string]any{"found": false, "baseline_p95": 30.0, "peak_qps": 500.0})
	assert.Contains(t, diag[0], "没有出现拐点")
	assert.Empty(t, sugg)
}

// TestDiagnoseGenerator 压测机过载排在结论最前；未过载不加结论
func TestDiagnoseGenerator(t *testing.T) {
	diag, sugg := diagnoseGenerator([]string{"成功率 100.00%"}, nil, map[string]any{
		"overloaded": true, "cpu_avg": 88.0, "cpu_max": 99.0, "hot_rate": 70.0, "mem_max": 60.0,
	})
	assert.Contains(t, diag[0], "压测机过载")
	assert.Contains(t, diag[0], "70.0% 的时间高于 85%")
	assert.Contains(t, sugg[0], "增加 Slave")

	diag, sugg = diagnoseGenerator([]string{"ok"}, nil, map[string]any{"overloaded": false})
	assert.Equal(t, []string{"ok"}, diag)
	assert.Empty(t, sugg)
}

// TestDiagnoseTargetMetrics 点名嫌疑指标；全部查询失败时提示检查配置
func TestDiagnoseTargetMetrics(t *testing.T) {
	tm := map[string]any{"suspect": "CPU", "series": []any{
		map[string]any{"name": "CPU", "corr_p95": 0.93, "knee_change": 250.0, "points": []any{1, 2}},
		map[string]any{"name": "内存", "corr_p95": 0.1},
	}}
	diag, sugg := diagnoseTargetMetrics(nil, nil, tm)
	assert.Contains(t, diag[0], "「CPU」与延迟同涨同落（相关度 0.93），拐点后变化 +250.0%")
	assert.Len(t, sugg, 1)
	brief := targetMetricsBrief(tm)["series"].([]map[string]any)
	assert.NotContains(t, brief[0], "points", "逐点曲线不交给模型")

	diag, sugg = diagnoseTargetMetrics(nil, nil, map[string]any{"series": []any{map[string]any{"name": "CPU", "error": "x"}}})
	assert.Contains(t, diag[0], "全部没有查到数据")
	assert.Contains(t, sugg[0], "monitor.prometheus")
}

// TestDiagnoseRendezvous 集合点逐个报批次与到齐率，凑不齐的给出建议
func TestDiagnoseRendezvous(t *testing.T) {
	diag, sugg := diagnoseRendezvous(nil, nil, []any{
		map[string]any{"api": "buy", "size": 200.0, "batches": 12.0, "full_rate": 100.0, "avg_gather_ms": 35.0},
		map[string]any{"api": "pay", "size": 50.0, "batches": 10.0, "full_rate": 60.0, "weak": true},
	})
	assert.Contains(t, diag[0], "buy 每批 200 人、12 批、到齐率 100.0%")
	require.Len(t, sugg, 1)
	assert.Contains(t, sugg[0], "集合点 pay")
}

// TestDiagnoseNetwork 开了网络模拟要提醒延迟含模拟部分；只配出口 IP 时不给对照建议
func TestDiagnoseNetwork(t *testing.T) {
	diag, sugg := diagnoseNetwork(nil, nil, map[string]any{"profile": "3g", "download_kbps": 1600.0, "upload_kbps": 768.0, "latency_ms": 300.0, "source_ips": 2.0})
	require.Len(t, diag, 2)
	assert.Contains(t, diag[0], "3G 档，每条连接下行 1600 kbps / 上行 768 kbps，往返另加 300ms")
	assert.Contains(t, diag[1], "配置 2 个，按新建连接轮流")
	require.Len(t, sugg, 1)

	diag, sugg = diagnoseNetwork(nil, nil, map[string]any{"source_ips": 3.0})
	assert.Len(t, diag, 1)
	assert.Empty(t, sugg)
}
