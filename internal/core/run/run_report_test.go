/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\internal\core\run\run_report_test.go
 * @Description: 测试 run_report.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package run

import (
	"encoding/json"
	"testing"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// TestBuildReportFromStats 校验 ms -> Duration 与状态码/错误分布转换
func TestBuildReportFromStats(t *testing.T) {
	start := time.Now().Add(-2 * time.Minute)
	stats := &proto.AggregatedStats{
		TotalRequests:   2000,
		SuccessRequests: 1990,
		FailedRequests:  10,
		SuccessRate:     99.5,
		MinLatency:      1.5,
		MaxLatency:      900,
		AvgLatency:      42.5,
		P50Latency:      30,
		P90Latency:      80,
		P95Latency:      120,
		P99Latency:      300,
		TotalQps:        16.6,
		StatusCodes:     map[int32]int64{200: 1990, 500: 10},
		ErrorTypes:      map[string]int64{"timeout": 10},
		TimeRange:       &proto.TimeRange{Start: timestamppb.New(start), End: timestamppb.New(start.Add(2 * time.Minute))},
	}
	task := &proto.Task{
		Id:           "run-1",
		Protocol:     "http",
		Target:       "http://example.com",
		TotalWorkers: 50,
		State:        proto.TaskState_TASK_STATE_COMPLETED,
	}

	report := buildReportFromStats(stats, task)

	assert.Equal(t, uint64(2000), report.TotalRequests)
	assert.Equal(t, 120*time.Millisecond, report.P95Latency)
	assert.Equal(t, 300*time.Millisecond, report.P99Latency)
	assert.Equal(t, 2*time.Minute, report.TotalTime)
	assert.Equal(t, uint64(10), report.StatusCodes[500])
	assert.Equal(t, uint64(10), report.Errors["timeout"])
	assert.Equal(t, uint64(50), report.Concurrency)
	assert.True(t, report.IsCompleted)
}

// TestEvaluateTaskThresholds 校验从任务配置里读取 thresholds 并评估
func TestEvaluateTaskThresholds(t *testing.T) {
	cfg := config.Config{
		Thresholds: map[string][]string{
			"http_req_duration": {"p(95)<100"},
			"http_req_failed":   {"rate<0.001"},
		},
	}
	data, err := json.Marshal(cfg)
	require.NoError(t, err)

	task := &proto.Task{ConfigData: data}
	report := buildReportFromStats(&proto.AggregatedStats{
		TotalRequests:   100,
		SuccessRequests: 100,
		P95Latency:      120,
		TimeRange:       &proto.TimeRange{Start: timestamppb.Now()},
	}, task)

	results := statistics.EvaluateThresholds(taskConfigOf(task).Thresholds, report)
	require.Len(t, results, 2)

	// p95=120ms 不满足 <100，失败率 0 满足
	assert.False(t, results[0].Passed)
	assert.True(t, results[1].Passed)
}

// TestSpecHash 同一份配置指纹稳定，不同配置不同指纹
func TestSpecHash(t *testing.T) {
	a := specHash([]byte(`{"url":"http://a"}`))
	b := specHash([]byte(`{"url":"http://a"}`))
	c := specHash([]byte(`{"url":"http://b"}`))

	assert.Equal(t, a, b)
	assert.NotEqual(t, a, c)
	assert.Len(t, a, 16)
	assert.Empty(t, specHash(nil))
}
