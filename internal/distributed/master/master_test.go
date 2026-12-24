/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-22 16:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-22 16:10:00
 * @FilePath: \go-stress\distributed\master\master_test.go
 * @Description: Master 任务分发节点数计算测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"fmt"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/connectivity"
)

// TestGetRequiredSlaveCount 验证按总并发计算所需节点数的公式
// 节点数 = max(总并发 / 每节点 worker 数, 最小节点数)，且不超过可用节点数
// [EN] TestGetRequiredSlaveCount verifies required slave count:
// max(totalWorkers / workersPerSlave, minSlaveCount), capped by available slaves
func TestGetRequiredSlaveCount(t *testing.T) {
	tests := []struct {
		name            string
		totalWorkers    int32
		workersPerSlave int
		minSlaveCount   int
		available       int
		want            int
	}{
		{name: "3500 并发按每节点 100 需要 35 个节点", totalWorkers: 3500, workersPerSlave: 100, minSlaveCount: 1, available: 35, want: 35},
		{name: "2400 并发按每节点 100 需要 24 个节点", totalWorkers: 2400, workersPerSlave: 100, minSlaveCount: 1, available: 35, want: 24},
		{name: "不足一个节点时取最小节点数 1", totalWorkers: 150, workersPerSlave: 100, minSlaveCount: 1, available: 35, want: 1},
		{name: "并发为 0 时取最小节点数 1", totalWorkers: 0, workersPerSlave: 100, minSlaveCount: 1, available: 35, want: 1},
		{name: "所需节点数超过可用节点数时被可用数截断", totalWorkers: 5000, workersPerSlave: 100, minSlaveCount: 1, available: 35, want: 35},
		{name: "最小节点数大于按并发计算的节点数时取最小节点数", totalWorkers: 500, workersPerSlave: 100, minSlaveCount: 5, available: 35, want: 5},
		{name: "最小节点数超过可用节点数时仍被可用数截断", totalWorkers: 500, workersPerSlave: 100, minSlaveCount: 5, available: 3, want: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool := &SlavePool{slaves: syncx.NewMap[string, *pb.SlaveInfo]()}
			for i := 0; i < tt.available; i++ {
				id := fmt.Sprintf("slave-%d", i)
				pool.slaves.Store(id, &pb.SlaveInfo{Id: id})
			}
			m := &Master{
				config:    &common.MasterConfig{WorkersPerSlave: tt.workersPerSlave, MinSlaveCount: tt.minSlaveCount},
				slavePool: pool,
			}

			got := m.getRequiredSlaveCount(&pb.Task{TotalWorkers: tt.totalWorkers})
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestTaskDurationSeconds 任务时长优先取显式 duration，其次 stages 总时长，最后按请求数估算
func TestTaskDurationSeconds(t *testing.T) {
	stages := &config.AdvancedConfig{Stages: []config.Stage{
		{Duration: 2 * time.Minute, TargetQPS: 100},
		{Duration: 5 * time.Minute, TargetQPS: 1000},
	}}
	assert.Equal(t, 420, taskDurationSeconds(&config.Config{
		Concurrency: 10,
		Advanced:    stages,
	}), "仅 stages 时应取各有效阶段之和")

	assert.Equal(t, 30, taskDurationSeconds(&config.Config{
		Duration: 30 * time.Second,
		Advanced: stages,
	}), "显式 duration 优先于 stages")

	assert.Equal(t, 5, taskDurationSeconds(&config.Config{
		Concurrency: 10,
		Requests:    50,
	}), "按请求数估算时长")

	assert.Equal(t, 0, taskDurationSeconds(nil))
}

// TestGetSlaveClientRedialsOnAddressChange Slave 换了地址重新注册后，Master 不能继续用旧连接
func TestGetSlaveClientRedialsOnAddressChange(t *testing.T) {
	pool := &SlavePool{slaves: syncx.NewMap[string, *pb.SlaveInfo]()}
	pool.slaves.Store("s1", &pb.SlaveInfo{Id: "s1", Ip: "127.0.0.1", GrpcPort: 19001})
	m := &Master{slavePool: pool, slaveClients: syncx.NewMap[string, *slaveConn](), logger: logger.NewEmptyLogger()}

	first, err := m.GetSlaveClient("s1")
	require.NoError(t, err)
	again, err := m.GetSlaveClient("s1")
	require.NoError(t, err)
	assert.Same(t, first, again, "地址不变时复用缓存连接")
	old, _ := m.slaveClients.Load("s1")

	pool.slaves.Store("s1", &pb.SlaveInfo{Id: "s1", Ip: "127.0.0.1", GrpcPort: 19002})
	moved, err := m.GetSlaveClient("s1")
	require.NoError(t, err)
	assert.NotSame(t, first, moved, "地址变化后应重建连接")
	cur, _ := m.slaveClients.Load("s1")
	assert.Equal(t, "127.0.0.1:19002", cur.addr)
	assert.Equal(t, connectivity.Shutdown, old.conn.GetState(), "旧连接应被关闭")

	m.DropSlaveClient("s1")
	_, ok := m.slaveClients.Load("s1")
	assert.False(t, ok, "注销后应移除缓存")
	assert.Equal(t, connectivity.Shutdown, cur.conn.GetState())

	pool.slaves.Delete("s1")
	_, err = m.GetSlaveClient("s1")
	assert.Error(t, err, "未注册的 Slave 应返回错误")
}

// TestStopTaskReleasesSlave 停止任务后必须把任务从节点运行队列移除，
// 否则节点会一直 BUSY，指定节点的重跑/新任务都会被过滤掉
func TestStopTaskReleasesSlave(t *testing.T) {
	queue := NewTaskQueue(nil, logger.NewEmptyLogger())
	pool := &SlavePool{slaves: syncx.NewMap[string, *pb.SlaveInfo]()}
	pool.slaves.Store("s1", &pb.SlaveInfo{Id: "s1", Ip: "127.0.0.1", GrpcPort: 1, State: pb.AgentState_AGENT_STATE_IDLE})
	m := &Master{
		taskQueue:    queue,
		slavePool:    pool,
		slaveClients: syncx.NewMap[string, *slaveConn](),
		logger:       logger.NewEmptyLogger(),
	}

	task := &pb.Task{Id: "task-1", TotalWorkers: 1}
	require.NoError(t, queue.Submit(task))
	require.NoError(t, queue.AssignSlaves("task-1", []string{"s1"}))
	require.NoError(t, queue.MoveToRunning("task-1"))
	require.NoError(t, pool.AddTask("s1", "task-1"))

	slave, ok := pool.Get("s1")
	require.True(t, ok)
	require.Contains(t, slave.RunningTasks, "task-1")

	require.NoError(t, m.StopTask("task-1"))

	slave, ok = pool.Get("s1")
	require.True(t, ok)
	assert.Empty(t, slave.RunningTasks)
	assert.Equal(t, pb.AgentState_AGENT_STATE_IDLE, slave.State)
}
