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
	"fmt"
	"path/filepath"
	"testing"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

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
