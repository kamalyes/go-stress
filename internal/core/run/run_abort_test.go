/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\internal\core\run\run_abort_test.go
 * @Description: 测试 run_abort.go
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

// TestJudgeAbortAndFinalize 分布式熔断：过了预热与样本门槛才判定，只触发一次，
// 原因写进终态报告；Apdex 达标线依赖合并直方图
func TestJudgeAbortAndFinalize(t *testing.T) {
	cfg := config.Config{
		Thresholds:  map[string][]string{"http_req_failed": {"rate<0.01"}, "apdex": {"score>0.9"}},
		AbortOnFail: &config.AbortOnFailConfig{Enabled: true, Delay: time.Second, MinRequests: 50},
		ApdexT:      200 * time.Millisecond,
	}
	data, err := json.Marshal(cfg)
	require.NoError(t, err)

	store := NewRunStore(t.TempDir(), time.Hour, nil)
	h := statistics.NewLatencyHistogram()
	for i := 0; i < 100; i++ {
		h.Record(50 * time.Millisecond)
	}
	store.SetHistogramSource(func(string) []uint64 { return h.Snapshot() })

	stats := &proto.AggregatedStats{
		TotalRequests: 100, SuccessRequests: 80, FailedRequests: 20,
		TimeRange: &proto.TimeRange{Start: timestamppb.Now()},
	}

	// 预热期内不判定
	warm := &proto.Task{Id: "warm", ConfigData: data, StartedAt: timestamppb.Now()}
	_, abort := store.JudgeAbort(warm, stats)
	assert.False(t, abort)

	task := &proto.Task{Id: "hot", ConfigData: data, StartedAt: timestamppb.New(time.Now().Add(-5 * time.Second))}
	reason, abort := store.JudgeAbort(task, stats)
	require.True(t, abort)
	assert.Contains(t, reason, "http_req_failed")
	assert.Contains(t, reason, "apdex", "20% 失败按保守口径扣满意，Apdex 0.8 也未达标")

	_, again := store.JudgeAbort(task, stats)
	assert.False(t, again, "同一任务只熔断一次")

	// 未开启熔断的任务从不判定
	cfg.AbortOnFail = nil
	plain, _ := json.Marshal(cfg)
	_, abort = store.JudgeAbort(&proto.Task{Id: "plain", ConfigData: plain, StartedAt: task.StartedAt}, stats)
	assert.False(t, abort)
}

// TestJudgeBreakpointDistributed 按汇总时序判定破坏点；最后一个窗口还在等上报，不参与判定
func TestJudgeBreakpointDistributed(t *testing.T) {
	cfg := config.Config{Breakpoint: &config.BreakpointConfig{Enabled: true, P95: 500 * time.Millisecond, Sustain: 2 * time.Second, Delay: time.Second}}
	data, err := json.Marshal(cfg)
	require.NoError(t, err)

	store := NewRunStore(t.TempDir(), time.Hour, nil)
	series := &proto.TimeSeriesData{IntervalSec: 1}
	add := func(p95 float64) {
		n := int64(len(series.Points))
		series.Points = append(series.Points, &proto.TimeSeriesPoint{T: 1000 + n, Req: 100, Qps: 100, P95: p95, Vu: uint64(10 * (n + 1))})
	}
	store.SetSeriesSource(func(string) *proto.TimeSeriesData { return series })
	task := &proto.Task{Id: "bp", ConfigData: data, StartedAt: timestamppb.Now()}
	stats := &proto.AggregatedStats{TotalRequests: 1}

	for i := 0; i < 5; i++ {
		add(50)
	}
	add(900)
	add(900) // 最后一个窗口：不完整，只算前一个越线
	_, stop := store.JudgeAbort(task, stats)
	assert.False(t, stop)

	add(900)
	reason, stop := store.JudgeAbort(task, stats)
	require.True(t, stop)
	assert.Contains(t, reason, "破坏点")
	assert.Contains(t, reason, "第 5 秒")

	_, again := store.JudgeAbort(task, stats)
	assert.False(t, again, "同一任务只判定一次")
}
