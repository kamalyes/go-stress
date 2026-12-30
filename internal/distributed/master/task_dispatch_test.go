/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 16:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 16:10:00
 * @FilePath: \go-stress\internal\distributed\master\task_dispatch_test.go
 * @Description: 测试 task_dispatch.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"testing"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/connectivity"
)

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

// 任务在派发前被停止时，启动阶段预占的节点必须归还，不能一直停在 BUSY
func TestProcessTaskReleasesReservationWhenStoppedBeforeDispatch(t *testing.T) {
	queue := NewTaskQueue(NewEqualSplitter(), logger.NewEmptyLogger())
	pool := newTestPool()
	registerTestSlave(t, pool, "s1")
	m := &Master{
		taskQueue:    queue,
		slavePool:    pool,
		slaveClients: syncx.NewMap[string, *slaveConn](),
		logger:       logger.NewEmptyLogger(),
		config:       &common.MasterConfig{WorkersPerSlave: 1, MinSlaveCount: 1},
	}

	task := &pb.Task{Id: "task-1", TotalWorkers: 1}
	require.NoError(t, queue.Submit(task))
	require.NoError(t, queue.Cancel("task-1"))
	slaves := pool.ReserveIdle("task-1", 1, nil)
	require.Len(t, slaves, 1)

	m.processTaskWithSlaves(task, slaves)

	slave, ok := pool.Get("s1")
	require.True(t, ok)
	assert.Empty(t, slave.RunningTasks)
	assert.Equal(t, pb.AgentState_AGENT_STATE_IDLE, slave.State)
}
