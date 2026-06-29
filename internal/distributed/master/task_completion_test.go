/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\distributed\master\task_completion_test.go
 * @Description: 测试 task_completion.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"context"
	"sync"
	"testing"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeRunRecorder 记录 FinalizeAsync / Cleanup 调用
type fakeRunRecorder struct {
	mu        sync.Mutex
	finalized []string
	task      *pb.Task
	taskOK    bool
	stats     *pb.AggregatedStats
	statsOK   bool
	cleanups  int
}

func (f *fakeRunRecorder) Observe(*pb.Task) *pb.RunRecord { return nil }

func (f *fakeRunRecorder) FinalizeAsync(taskID string, getTask func(string) (*pb.Task, bool),
	getStats func(string) (*pb.AggregatedStats, bool)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finalized = append(f.finalized, taskID)
	f.task, f.taskOK = getTask(taskID)
	f.stats, f.statsOK = getStats(taskID)
}

func (f *fakeRunRecorder) Get(string) (*pb.RunRecord, bool) { return nil, false }

func (f *fakeRunRecorder) Cleanup() {
	f.mu.Lock()
	f.cleanups++
	f.mu.Unlock()
}

// newCompletionMaster 构造只带队列与收集器的 Master
func newCompletionMaster() *Master {
	return &Master{
		taskQueue: NewTaskQueue(&MockTaskSplitter{}, logger.New()),
		collector: NewStatsCollector(8, logger.New()),
		logger:    logger.New(),
		config:    &common.MasterConfig{},
	}
}

// TestExpectTaskSlaves 首次登记初始化 map，重复登记覆盖旧状态
func TestExpectTaskSlaves(t *testing.T) {
	m := &Master{}
	m.expectTaskSlaves("t1", []string{"a", "b"})
	require.Contains(t, m.completions, "t1")
	assert.Len(t, m.completions["t1"].pending, 2)
	assert.Empty(t, m.completions["t1"].succeeded)
	assert.False(t, m.completions["t1"].failed)

	m.expectTaskSlaves("t1", []string{"c"})
	assert.Equal(t, map[string]struct{}{"c": {}}, m.completions["t1"].pending)

	// 空列表也登记
	m.expectTaskSlaves("t2", nil)
	assert.Empty(t, m.completions["t2"].pending)
}

// TestResolveTaskSlaveDecisions 各种上报序列的终态决策
func TestResolveTaskSlaveDecisions(t *testing.T) {
	type step struct {
		slave    string
		outcome  int
		decision int
	}
	cases := []struct {
		name   string
		slaves []string
		steps  []step
	}{
		{"单节点成功", []string{"a"}, []step{{"a", 1, 1}}},
		{"单节点失败", []string{"a"}, []step{{"a", -1, -1}}},
		{"单节点失联无成功", []string{"a"}, []step{{"a", 0, 0}}},
		{"两节点全部成功", []string{"a", "b"}, []step{{"a", 1, 0}, {"b", 1, 1}}},
		{"一成功一失联仍完成", []string{"a", "b"}, []step{{"a", 0, 0}, {"b", 1, 1}}},
		{"首个失败立即失败", []string{"a", "b"}, []step{{"a", -1, -1}}},
		{"未登记节点上报成功不影响等待", []string{"a"}, []step{{"x", 1, 0}, {"a", 0, 1}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &Master{}
			m.expectTaskSlaves("t", tc.slaves)
			for i, s := range tc.steps {
				decision, tracked := m.resolveTaskSlave("t", s.slave, s.outcome)
				assert.True(t, tracked, "step %d", i)
				assert.Equal(t, s.decision, decision, "step %d", i)
			}
			// 终态后登记被移除
			_, exists := m.completions["t"]
			assert.False(t, exists)
		})
	}
}

// TestResolveTaskSlaveUntracked 未登记任务返回 tracked=false
func TestResolveTaskSlaveUntracked(t *testing.T) {
	m := &Master{}
	decision, tracked := m.resolveTaskSlave("none", "a", 1)
	assert.Equal(t, 0, decision)
	assert.False(t, tracked)
}

// TestForgetTaskCompletion 清理后再上报视为未登记
func TestForgetTaskCompletion(t *testing.T) {
	m := &Master{}
	m.expectTaskSlaves("t", []string{"a"})
	m.forgetTaskCompletion("t")
	_, tracked := m.resolveTaskSlave("t", "a", 1)
	assert.False(t, tracked)
	// 清理不存在的任务不报错
	m.forgetTaskCompletion("missing")
}

// TestFinalizeTaskReport 无记录器时跳过，有记录器时传入队列与聚合查询
func TestFinalizeTaskReport(t *testing.T) {
	m := newCompletionMaster()
	m.finalizeTaskReport("t") // runRecorder 为 nil 不 panic

	rec := &fakeRunRecorder{}
	m.runRecorder = rec
	require.NoError(t, m.taskQueue.Submit(&pb.Task{Id: "t"}))
	m.collector.GetAggregator().Add(&pb.SlaveStats{TaskId: "t", SlaveId: "s1", TotalRequests: 7})

	m.finalizeTaskReport("t")
	assert.Equal(t, []string{"t"}, rec.finalized)
	require.True(t, rec.taskOK)
	assert.Equal(t, "t", rec.task.Id)
	require.True(t, rec.statsOK)
	assert.Equal(t, int64(7), rec.stats.TotalRequests)
}

// TestCheckAbort 仅判定为熔断且有聚合数据的运行中任务被停止
func TestCheckAbort(t *testing.T) {
	m := newCompletionMaster()
	for _, id := range []string{"abort", "keep", "nostats"} {
		require.NoError(t, m.taskQueue.Submit(&pb.Task{Id: id}))
		require.NoError(t, m.taskQueue.MoveToRunning(id))
	}
	m.collector.GetAggregator().Add(&pb.SlaveStats{TaskId: "abort", SlaveId: "s1"})
	m.collector.GetAggregator().Add(&pb.SlaveStats{TaskId: "keep", SlaveId: "s1"})

	var judged []string
	m.abortJudge = func(task *pb.Task, _ *pb.AggregatedStats) (string, bool) {
		judged = append(judged, task.Id)
		return "超阈值", task.Id == "abort"
	}
	m.checkAbort()

	assert.ElementsMatch(t, []string{"abort", "keep"}, judged, "无聚合数据的任务不参与判定")
	states := map[string]pb.TaskState{}
	for _, id := range []string{"abort", "keep", "nostats"} {
		task, ok := m.taskQueue.Get(id)
		require.True(t, ok)
		states[id] = task.State
	}
	assert.Equal(t, pb.TaskState_TASK_STATE_STOPPED, states["abort"])
	assert.Equal(t, pb.TaskState_TASK_STATE_RUNNING, states["keep"])
	assert.Equal(t, pb.TaskState_TASK_STATE_RUNNING, states["nostats"])
}

// TestStartAbortWatch 未注入判定立即返回；注入后按间隔巡检并随 ctx 退出
func TestStartAbortWatch(t *testing.T) {
	m := newCompletionMaster()
	done := make(chan struct{})
	go func() { m.startAbortWatch(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("未注入判定时应立即返回")
	}

	old := abortWatchInterval
	abortWatchInterval = 10 * time.Millisecond
	t.Cleanup(func() { abortWatchInterval = old })

	require.NoError(t, m.taskQueue.Submit(&pb.Task{Id: "t"}))
	require.NoError(t, m.taskQueue.MoveToRunning("t"))
	m.collector.GetAggregator().Add(&pb.SlaveStats{TaskId: "t", SlaveId: "s1"})
	called := make(chan struct{}, 8)
	m.abortJudge = func(*pb.Task, *pb.AggregatedStats) (string, bool) {
		select {
		case called <- struct{}{}:
		default:
		}
		return "", false
	}
	ctx, cancel := context.WithCancel(context.Background())
	done = make(chan struct{})
	go func() { m.startAbortWatch(ctx); close(done) }()
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("巡检未触发")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("ctx 取消后应退出")
	}
}

// TestStartRunCleanupStopsOnCancel ctx 取消后清理循环退出
func TestStartRunCleanupStopsOnCancel(t *testing.T) {
	m := newCompletionMaster()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() { m.startRunCleanup(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("ctx 已取消应立即退出")
	}
}

// TestAggregationRetention 未配置或非正数按 24h 兜底
func TestAggregationRetention(t *testing.T) {
	cases := []struct {
		name string
		in   time.Duration
		want time.Duration
	}{
		{"未配置", 0, 24 * time.Hour},
		{"负数", -time.Hour, 24 * time.Hour},
		{"已配置", 2 * time.Hour, 2 * time.Hour},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &Master{config: &common.MasterConfig{ReportRetention: tc.in}}
			assert.Equal(t, tc.want, m.aggregationRetention())
		})
	}
}
