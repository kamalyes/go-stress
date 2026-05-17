/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\infra\metrics\metrics_test.go
 * @Description: 指标渲染测试：输出口径、顺序与转义
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package metrics

import (
	"strings"
	"testing"
)

// TestRenderSnapshot 快照渲染保持原有 Prometheus 文本口径
func TestRenderSnapshot(t *testing.T) {
	out := Render(Snapshot{
		Slaves: []Slave{
			{ID: "slave-1", Region: "gz", State: slaveStateIdle, HeartbeatAgeSeconds: 1.5},
			{ID: "slave-2", Region: "sh", State: slaveStateBusy, HeartbeatAgeSeconds: -1},
			{ID: "slave-3", Region: "bj", State: slaveStateError, HeartbeatAgeSeconds: 2},
		},
		Tasks: TaskStats{Pending: 1, Running: 2, Completed: 3, Failed: 4, Stopped: 5},
		Runs: []RunStats{
			{RunID: "run-b", Requests: 10, Success: 8, Failed: 2, QPS: 1.5, P50LatencyMs: 1000, P90LatencyMs: 2000, P95LatencyMs: 3000, P99LatencyMs: 4000},
			{RunID: "run-a", Requests: 5, Success: 5, Failed: 0, QPS: 0.5},
		},
		RunInfos:    []RunInfo{{RunID: "run-a", State: "TASK_STATE_RUNNING", Protocol: "http", Target: "http://a", SpecHash: "h1"}},
		ExpectedQPS: []ExpectedQPS{{RunID: "run-a", QPS: 100}},
		Output:      &OutputStats{Sink: "kafka", Produced: 9, Failed: 1, Dropped: 2},
	})

	checks := []string{
		`go_stress_slaves_total{state="AGENT_STATE_IDLE"} 1`,
		`go_stress_slaves_total{state="AGENT_STATE_RUNNING"} 1`,
		`go_stress_slaves_total{state="AGENT_STATE_OFFLINE"} 0`,
		`go_stress_slaves_total{state="AGENT_STATE_ERROR"} 1`,
		`go_stress_slave_heartbeat_age_seconds{slave_id="slave-1",region="gz"} 1.500`,
		`go_stress_tasks_total{state="completed"} 3`,
		`go_stress_run_requests_total{run_id="run-a"} 5`,
		`go_stress_run_latency_seconds{run_id="run-b",quantile="0.99"} 4.000000`,
		`go_stress_run_info{run_id="run-a",state="TASK_STATE_RUNNING",protocol="http",target="http://a",spec_hash="h1"} 1`,
		`go_stress_run_expected_qps{run_id="run-a"} 100.000`,
		`go_stress_output_produced_total{sink="kafka"} 9`,
		`go_stress_output_dropped_total{sink="kafka"} 2`,
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Fatalf("渲染结果缺少 %q\n%s", want, out)
		}
	}
	// run-a 应排在 run-b 之前，保证输出稳定
	if strings.Index(out, "run-a") > strings.Index(out, "run-b") {
		t.Fatal("run 指标应按 run_id 排序")
	}
}

// TestRenderWithoutOutput 未配置输出适配器时不渲染投递指标
func TestRenderWithoutOutput(t *testing.T) {
	out := Render(Snapshot{})
	if strings.Contains(out, "go_stress_output_") {
		t.Fatalf("无输出适配器不应渲染投递指标:\n%s", out)
	}
}
