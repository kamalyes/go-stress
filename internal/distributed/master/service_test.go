/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 16:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 16:10:00
 * @FilePath: \go-stress\distributed\master\service_test.go
 * @Description: Master 统计上报转换测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"context"
	"testing"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSlaveStatsFromReportPreservesAllMetrics 验证 Slave 上报转换到聚合统计时所有指标不丢失
// 延迟维度（avg/min/max/p50/p90/p95/p99）少转换一个都会让报告失真
// [EN] TestSlaveStatsFromReportPreservesAllMetrics verifies no metric is lost when converting
// Slave reports; missing any latency dimension distorts the final report
func TestReconcileHeartbeatState(t *testing.T) {
	idle := &pb.SlaveInfo{Id: "s1", State: pb.AgentState_AGENT_STATE_IDLE}
	assert.Equal(t, pb.AgentState_AGENT_STATE_IDLE,
		reconcileHeartbeatState(idle, pb.AgentState_AGENT_STATE_RUNNING))
	assert.Equal(t, pb.AgentState_AGENT_STATE_IDLE,
		reconcileHeartbeatState(idle, pb.AgentState_AGENT_STATE_BUSY))
	assert.Equal(t, pb.AgentState_AGENT_STATE_ERROR,
		reconcileHeartbeatState(idle, pb.AgentState_AGENT_STATE_ERROR))

	busy := &pb.SlaveInfo{
		Id:           "s2",
		State:        pb.AgentState_AGENT_STATE_BUSY,
		RunningTasks: []string{"task-1"},
	}
	assert.Equal(t, pb.AgentState_AGENT_STATE_BUSY,
		reconcileHeartbeatState(busy, pb.AgentState_AGENT_STATE_IDLE))
	assert.Equal(t, pb.AgentState_AGENT_STATE_RUNNING,
		reconcileHeartbeatState(busy, pb.AgentState_AGENT_STATE_RUNNING))
	assert.Equal(t, pb.AgentState_AGENT_STATE_ERROR,
		reconcileHeartbeatState(busy, pb.AgentState_AGENT_STATE_ERROR))
}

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

// newCompletionTestServer 构造一个带多节点运行中任务的 Master 服务
func newCompletionTestServer(t *testing.T, slaveIDs ...string) (*MasterServiceServer, *Master, string) {
	t.Helper()
	queue := NewTaskQueue(&MockTaskSplitter{}, logger.New())
	pool := newTestPool()
	for _, id := range slaveIDs {
		registerTestSlave(t, pool, id)
	}
	m := &Master{
		taskQueue: queue,
		slavePool: pool,
		logger:    logger.New(),
	}
	taskID := generateTaskID()
	require.NoError(t, queue.Submit(&pb.Task{Id: taskID, TotalWorkers: int32(len(slaveIDs))}))
	require.NoError(t, queue.MoveToRunning(taskID))
	for _, id := range slaveIDs {
		require.NoError(t, pool.AddTask(id, taskID))
	}
	m.expectTaskSlaves(taskID, slaveIDs)
	return NewMasterServiceServer(m, logger.New()), m, taskID
}

// TestReportTaskCompletionWaitsForAllSlaves 多节点任务要等全部 Slave 上报后再归档，先完成的不代表整个任务结束
func TestReportTaskCompletionWaitsForAllSlaves(t *testing.T) {
	server, master, taskID := newCompletionTestServer(t, "slave-a", "slave-b")

	resp, err := server.ReportTaskCompletion(context.Background(), &pb.ReportTaskCompletionRequest{
		SlaveId: "slave-a", TaskId: taskID, Success: true,
	})
	require.NoError(t, err)
	assert.True(t, resp.Acknowledged)

	task, ok := master.taskQueue.Get(taskID)
	require.True(t, ok)
	assert.Equal(t, pb.TaskState_TASK_STATE_RUNNING, task.State, "还有 Slave 未上报时任务应保持运行中")

	// 先完成的 Slave 立即释放，未完成的仍占用运行队列
	slaveA, ok := master.slavePool.Get("slave-a")
	require.True(t, ok)
	assert.Empty(t, slaveA.RunningTasks)
	slaveB, ok := master.slavePool.Get("slave-b")
	require.True(t, ok)
	assert.Contains(t, slaveB.RunningTasks, taskID)

	resp, err = server.ReportTaskCompletion(context.Background(), &pb.ReportTaskCompletionRequest{
		SlaveId: "slave-b", TaskId: taskID, Success: true,
	})
	require.NoError(t, err)
	assert.True(t, resp.Acknowledged)
	task, ok = master.taskQueue.Get(taskID)
	require.True(t, ok)
	assert.Equal(t, pb.TaskState_TASK_STATE_COMPLETED, task.State)
}

// TestReportTaskCompletionFailsTaskOnAnySlaveFailure 任一 Slave 失败即标记任务失败，其余 Slave 迟到上报宽容确认
func TestReportTaskCompletionFailsTaskOnAnySlaveFailure(t *testing.T) {
	server, master, taskID := newCompletionTestServer(t, "slave-a", "slave-b")

	_, err := server.ReportTaskCompletion(context.Background(), &pb.ReportTaskCompletionRequest{
		SlaveId: "slave-a", TaskId: taskID, Success: false, ErrorMessage: "boom",
	})
	require.NoError(t, err)
	task, ok := master.taskQueue.Get(taskID)
	require.True(t, ok)
	assert.Equal(t, pb.TaskState_TASK_STATE_FAILED, task.State)

	resp, err := server.ReportTaskCompletion(context.Background(), &pb.ReportTaskCompletionRequest{
		SlaveId: "slave-b", TaskId: taskID, Success: true,
	})
	require.NoError(t, err)
	assert.True(t, resp.Acknowledged)
	task, ok = master.taskQueue.Get(taskID)
	require.True(t, ok)
	assert.Equal(t, pb.TaskState_TASK_STATE_FAILED, task.State, "迟到的成功上报不能把失败任务改回完成")
}

// TestReportTaskCompletionSingleSlaveCompletes 单节点任务上报一次即可完成
func TestReportTaskCompletionSingleSlaveCompletes(t *testing.T) {
	server, master, taskID := newCompletionTestServer(t, "slave-a")
	_, err := server.ReportTaskCompletion(context.Background(), &pb.ReportTaskCompletionRequest{
		SlaveId: "slave-a", TaskId: taskID, Success: true,
	})
	require.NoError(t, err)
	task, ok := master.taskQueue.Get(taskID)
	require.True(t, ok)
	assert.Equal(t, pb.TaskState_TASK_STATE_COMPLETED, task.State)
}

// TestResolveTaskSlaveDropsLostSlave 失联节点按降级移除，剩余节点已成功时任务可归档
func TestResolveTaskSlaveDropsLostSlave(t *testing.T) {
	m := &Master{}
	m.expectTaskSlaves("task-x", []string{"slave-a", "slave-b"})

	decision, tracked := m.resolveTaskSlave("task-x", "slave-a", 1)
	assert.True(t, tracked)
	assert.Equal(t, 0, decision)

	decision, tracked = m.resolveTaskSlave("task-x", "slave-b", 0)
	assert.True(t, tracked)
	assert.Equal(t, 1, decision, "剩余 Slave 已成功且失联节点移除后应可完成")

	_, tracked = m.resolveTaskSlave("task-x", "slave-a", 1)
	assert.False(t, tracked, "归档后应清理等待登记")
}
