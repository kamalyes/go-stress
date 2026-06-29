/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\control\feed_test.go
 * @Description: 控制台取数测试：快照装配、任务选择与终态事件游标
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"testing"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// newTestFeed 建一个带独立内存调度端口的取数通道
func newTestFeed(t *testing.T) (*ConsoleFeed, *fakeScheduling) {
	t.Helper()
	sched := newFakeScheduling()
	sched.registerSlave(&proto.SlaveInfo{
		Id:            "slave-a",
		Ip:            "127.0.0.1",
		GrpcPort:      9090,
		CpuCores:      4,
		State:         proto.AgentState_AGENT_STATE_IDLE,
		RegisteredAt:  timestamppb.Now(),
		LastHeartbeat: timestamppb.Now(),
	})
	return NewConsoleFeed(sched, nil), sched
}

// 快照要把节点、任务与运行历史一起带上，节点详情还要额外的单节点数据
func TestBuildFrameIncludesClusterState(t *testing.T) {
	feed, sched := newTestFeed(t)
	sched.addTask(&proto.Task{
		Id:       "task-1",
		Protocol: "http",
		Target:   "http://example.com",
	})

	cluster := feed.BuildFrame("", "", false)
	require.NotNil(t, cluster.Realtime)
	require.Len(t, cluster.Slaves, 1)
	assert.EqualValues(t, 1, cluster.SlaveStats.GetIdle())
	assert.EqualValues(t, 1, cluster.SlaveStats.GetOnline())
	require.Len(t, cluster.Tasks, 1)

	// 节点详情页要能拿到资源采样
	sched.updateRuntime("slave-a", &proto.ResourceUsage{CpuPercent: 12})

	detail := feed.BuildFrame("slave-a", "task-1", false)
	require.NotNil(t, detail.Slave)
	assert.Equal(t, "slave-a", detail.Slave.Id)
	require.NotNil(t, detail.Task)
	assert.Equal(t, "task-1", detail.Task.Id)
	assert.NotEmpty(t, detail.History)

	// 只订阅事件时不该带整份集群快照
	eventsOnly := feed.BuildFrame("", "", true)
	assert.Nil(t, eventsOnly.Realtime)
	assert.Empty(t, eventsOnly.Slaves)
	assert.Empty(t, eventsOnly.Tasks)
}

// 显式 task_id 必须只取该任务的数据，不能把所有任务的累计值加在一起
func TestRealtimePayloadSelectsExplicitTask(t *testing.T) {
	feed, sched := newTestFeed(t)

	sched.addStats(&proto.SlaveStats{TaskId: "task-a", SlaveId: "s1", TotalRequests: 100, AvgLatency: 10, P99Latency: 30})
	sched.addStats(&proto.SlaveStats{TaskId: "task-b", SlaveId: "s1", TotalRequests: 7, AvgLatency: 50, P99Latency: 70})

	payload, ok := feed.RealtimePayloadFor("", "task-b")
	require.True(t, ok)
	assert.EqualValues(t, 7, payload.TotalRequests)
	assert.Equal(t, "task-b", payload.TaskId)
}

// 未指定 task_id 时聚焦正在运行的任务
func TestRealtimePayloadDefaultsToRunningTask(t *testing.T) {
	feed, sched := newTestFeed(t)

	sched.addTask(&proto.Task{Id: "task-a", Protocol: "http"})
	sched.addTask(&proto.Task{Id: "task-b", Protocol: "http"})
	sched.moveToRunning("task-b")

	sched.addStats(&proto.SlaveStats{TaskId: "task-b", SlaveId: "s1", TotalRequests: 5})

	payload, ok := feed.RealtimePayloadFor("", "")
	require.True(t, ok)
	assert.Equal(t, "task-b", payload.TaskId)
	assert.EqualValues(t, 5, payload.TotalRequests)
}

// 首次见到只记基线，历史终态不应补弹通知
func TestTaskEventLogSeedsHistoricalTerminalState(t *testing.T) {
	log := newTaskEventLog()
	log.observe([]*proto.Task{{Id: "old", State: proto.TaskState_TASK_STATE_COMPLETED}})
	assert.Equal(t, int64(0), log.cursor())
}

// 运行中转为终态时推一次事件，游标之后不再重复
func TestTaskEventLogEmitsOnTerminalTransition(t *testing.T) {
	log := newTaskEventLog()
	task := &proto.Task{
		Id:       "task-1",
		Protocol: "http",
		Target:   "http://example.com",
		State:    proto.TaskState_TASK_STATE_RUNNING,
	}

	log.observe([]*proto.Task{task})
	require.Equal(t, int64(0), log.cursor())

	log.observe([]*proto.Task{task})
	require.Equal(t, int64(0), log.cursor())

	task.State = proto.TaskState_TASK_STATE_COMPLETED
	task.CompletedAt = timestamppb.Now()
	log.observe([]*proto.Task{task})
	require.Equal(t, int64(1), log.cursor())

	events, cursor := log.since(0)
	require.Len(t, events, 1)
	assert.Equal(t, "task-1", events[0].TaskId)
	assert.Equal(t, proto.TaskState_TASK_STATE_COMPLETED, events[0].State)
	assert.Equal(t, proto.TaskState_TASK_STATE_RUNNING, events[0].PreviousState)
	assert.Equal(t, "http", events[0].Protocol)
	assert.Equal(t, int64(1), cursor)

	again, _ := log.since(cursor)
	assert.Empty(t, again)
}

// 报告页的已完成/已停止与已用时必须随任务状态一起推
func TestRealtimePayloadFillsRealtimeStatus(t *testing.T) {
	feed, sched := newTestFeed(t)

	sched.addTask(&proto.Task{Id: "task-1", Protocol: "http"})
	sched.moveToRunning("task-1")
	sched.addStats(&proto.SlaveStats{TaskId: "task-1", SlaveId: "s1", TotalRequests: 1})

	running, ok := feed.RealtimePayloadFor("", "task-1")
	require.True(t, ok)
	assert.False(t, running.IsCompleted)
	assert.False(t, running.IsStopped)

	sched.moveToComplete("task-1")
	done, ok := feed.RealtimePayloadFor("", "task-1")
	require.True(t, ok)
	assert.True(t, done.IsCompleted)
	assert.GreaterOrEqual(t, done.ElapsedSeconds, int64(0))
}

// 已用时优先任务起止时间，其次退回聚合时间窗
func TestElapsedSecondsOf(t *testing.T) {
	start := time.Now().Add(-30 * time.Second)
	task := &proto.Task{StartedAt: timestamppb.New(start), CompletedAt: timestamppb.Now()}
	assert.InDelta(t, 30, elapsedSecondsOf(task, nil), 2)

	stats := &proto.AggregatedStats{TimeRange: &proto.TimeRange{
		Start: timestamppb.New(start),
		End:   timestamppb.Now(),
	}}
	assert.InDelta(t, 30, elapsedSecondsOf(nil, stats), 2)
}

// 有任务时趋势取调度端的按秒时序，不再由推帧差分生成
//
// 推帧差分的第一帧只记基线，页面打开前的请求全部丢失；这里第一帧就要带上完整时序
func TestRealtimePayloadUsesTaskSeries(t *testing.T) {
	feed, sched := newTestFeed(t)
	sched.addStats(&proto.SlaveStats{TaskId: "task-a", SlaveId: "s1", TotalRequests: 30})
	series := &proto.TimeSeriesData{IntervalSec: 1, Points: []*proto.TimeSeriesPoint{
		{T: 1, Req: 10, Qps: 10}, {T: 2, Req: 20, Qps: 20},
	}}
	sched.mu.Lock()
	sched.series["task-a"] = series
	sched.series["task-a/s1"] = &proto.TimeSeriesData{IntervalSec: 1, Points: series.Points[:1]}
	sched.mu.Unlock()

	payload, ok := feed.RealtimePayloadFor("", "task-a")
	require.True(t, ok)
	assert.Equal(t, series, payload.Timeseries)

	slavePayload, ok := feed.RealtimePayloadFor("s1", "task-a")
	require.True(t, ok)
	require.NotNil(t, slavePayload.Timeseries)
	assert.Len(t, slavePayload.Timeseries.Points, 1)

	// 有任务时推帧差分不再采样
	assert.Nil(t, feed.trend.snapshot("all@task-a"))
}
