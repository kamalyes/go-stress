/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\distributed\master\runs_test.go
 * @Description: Run 报告转换与达标线评估测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package run

import (
	"encoding/json"
	"fmt"
	"path/filepath"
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

// TestRunStoreReloadsFromArtifacts 未配置数据库时，重启后运行记录由产物目录重建，跨运行趋势接得上
func TestRunStoreReloadsFromArtifacts(t *testing.T) {
	dir := t.TempDir()
	cfg := []byte(`{"concurrency":8}`)
	finalize := func(store *RunStore, id string, p95 time.Duration, qps float64, at time.Time) *proto.RunRecord {
		h := statistics.NewLatencyHistogram()
		for i := 0; i < 1000; i++ {
			h.Record(p95)
		}
		store.SetHistogramSource(func(string) []uint64 { return h.Snapshot() })
		task := &proto.Task{
			Id: id, ConfigData: cfg, State: proto.TaskState_TASK_STATE_COMPLETED,
			StartedAt: timestamppb.New(at), CompletedAt: timestamppb.New(at.Add(10 * time.Second)),
			Metadata: map[string]string{"case_id": "c1", "case_name": "下单"},
		}
		stats := &proto.AggregatedStats{
			TotalRequests: 1000, SuccessRequests: 1000, TotalQps: qps, P95Latency: float64(p95) / float64(time.Millisecond),
			TimeRange: &proto.TimeRange{Start: timestamppb.New(at), End: timestamppb.New(at.Add(10 * time.Second))},
		}
		rec, err := store.Finalize(task, stats)
		require.NoError(t, err)
		return rec
	}

	base := time.Now().Add(-time.Hour)
	store := NewRunStore(dir, 24*time.Hour, nil)
	for i := 0; i < 3; i++ {
		finalize(store, fmt.Sprintf("r%d", i), 10*time.Millisecond, 1000, base.Add(time.Duration(i)*time.Minute))
	}

	// 重启：新的存储从同一目录载入
	reloaded := NewRunStore(dir, 24*time.Hour, nil)
	assert.Equal(t, dir, reloaded.Location())
	runs := reloaded.List()
	require.Len(t, runs, 3)
	r0, ok := reloaded.Get("r0")
	require.True(t, ok)
	assert.Equal(t, "c1", r0.CaseId)
	assert.Equal(t, "下单", r0.CaseName)
	assert.Equal(t, proto.TaskState_TASK_STATE_COMPLETED, r0.State)
	require.NotNil(t, r0.Summary)
	assert.EqualValues(t, 1000, r0.Summary.TotalRequests)
	assert.Equal(t, "/runs/r0/index.html", r0.ReportUrl)

	// 重启后的第 4 次运行变慢：与前 3 次比判为退化
	finalize(reloaded, "r3", 40*time.Millisecond, 1000, base.Add(3*time.Minute))
	report, err := statistics.LoadReportFile(filepath.Join(dir, "r3", statistics.ArtifactJSON))
	require.NoError(t, err)
	require.NotNil(t, report.RunTrend)
	assert.Equal(t, 3, report.RunTrend.BaselineRuns)
	assert.True(t, report.RunTrend.Regressed())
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
