/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-22 16:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-22 16:10:00
 * @FilePath: \go-stress\distributed\master\service_test.go
 * @Description: Master 统计上报转换测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"testing"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/stretchr/testify/assert"
)

// TestSlaveStatsFromReportPreservesAllMetrics 验证 Slave 上报转换到聚合统计时所有指标不丢失
// 延迟维度（avg/min/max/p50/p90/p95/p99）少转换一个都会让报告失真
// [EN] TestSlaveStatsFromReportPreservesAllMetrics verifies no metric is lost when converting
// Slave reports; missing any latency dimension distorts the final report
func TestSlaveStatsFromReportPreservesAllMetrics(t *testing.T) {
	report := &pb.ReportStatsRequest{
		SlaveId:         "slave-1",
		TaskId:          "task-1",
		TotalRequests:   100,
		SuccessRequests: 90,
		FailedRequests:  10,
		AvgLatency:      12.5,
		MinLatency:      1.2,
		MaxLatency:      999.9,
		P50Latency:      10.5,
		P90Latency:      50.5,
		P95Latency:      80.5,
		P99Latency:      95.5,
		Qps:             1234.5,
		StatusCodes:     map[string]int64{"200": 90, "500": 10},
		ErrorTypes:      map[string]int64{"timeout": 10},
		ApiStats:        []*pb.APIStatsData{{Name: "login", Requests: 100}},
		LatencyBuckets:  []uint64{1, 2, 3},
	}

	got := slaveStatsFromReport(report)

	assert.Equal(t, "slave-1", got.SlaveId)
	assert.Equal(t, "task-1", got.TaskId)
	assert.EqualValues(t, 100, got.TotalRequests)
	assert.EqualValues(t, 90, got.SuccessRequests)
	assert.EqualValues(t, 10, got.FailedRequests)
	assert.InDelta(t, 90.0, got.SuccessRate, 0)
	assert.InDelta(t, 12.5, got.AvgLatency, 0)
	assert.InDelta(t, 1.2, got.MinLatency, 0, "min_latency 必须转换")
	assert.InDelta(t, 999.9, got.MaxLatency, 0, "max_latency 必须转换")
	assert.InDelta(t, 10.5, got.P50Latency, 0, "p50_latency 必须转换")
	assert.InDelta(t, 50.5, got.P90Latency, 0, "p90_latency 必须转换")
	assert.InDelta(t, 80.5, got.P95Latency, 0, "p95_latency 必须转换")
	assert.InDelta(t, 95.5, got.P99Latency, 0, "p99_latency 必须转换")
	assert.InDelta(t, 1234.5, got.Qps, 0)
	assert.Equal(t, map[int32]int64{200: 90, 500: 10}, got.StatusCodes)
	assert.Equal(t, map[string]int64{"timeout": 10}, got.ErrorTypes)
	assert.Len(t, got.ApiStats, 1)
	assert.Equal(t, "login", got.ApiStats[0].Name)
	assert.Equal(t, []uint64{1, 2, 3}, got.LatencyBuckets, "延迟直方图必须转换")
}

// TestSlaveStatsFromReportNil 空上报返回 nil，避免空指针解引用
// [EN] TestSlaveStatsFromReportNil returns nil for nil input to avoid nil dereference
func TestSlaveStatsFromReportNil(t *testing.T) {
	assert.Nil(t, slaveStatsFromReport(nil))
}
