/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\distributed\master\pool_ops_test.go
 * @Description: 节点驱逐、强制下线与资源快照测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"fmt"
	"sync"
	"testing"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestPool() *SlavePool {
	return NewSlavePool(nil, time.Minute, 5*time.Second, 3, logger.New())
}

func registerTestSlave(t *testing.T, pool *SlavePool, id string) {
	t.Helper()
	require.NoError(t, pool.Register(&proto.SlaveInfo{
		Id:             id,
		Ip:             "127.0.0.1",
		GrpcPort:       9090,
		Memory:         1 << 30,
		MaxConcurrency: 4,
	}))
}

// 被驱逐的节点必须从所有调度入口消失，取消驱逐后立刻回来
func TestDrainingExcludedFromScheduling(t *testing.T) {
	pool := newTestPool()
	registerTestSlave(t, pool, "slave-a")
	registerTestSlave(t, pool, "slave-b")

	require.NoError(t, pool.SetDraining("slave-a", true))

	healthy := pool.GetHealthy()
	require.Len(t, healthy, 1)
	assert.Equal(t, "slave-b", healthy[0].Id)

	selected := pool.Select(10)
	require.Len(t, selected, 1)
	assert.Equal(t, "slave-b", selected[0].Id)

	filtered := pool.SelectWithFilter(10, &common.SlaveFilter{PreferIdle: true})
	require.Len(t, filtered, 1)
	assert.Equal(t, "slave-b", filtered[0].Id)

	slave, ok := pool.Get("slave-a")
	require.True(t, ok)
	assert.True(t, slave.Draining)
	assert.NotNil(t, slave.DrainingAt)

	require.NoError(t, pool.SetDraining("slave-a", false))
	assert.Len(t, pool.GetHealthy(), 2)
}

// 任务完成后节点应立即恢复空闲，不能等下一次心跳才可被再次调度
func TestRemoveTaskRestoresSlaveIdle(t *testing.T) {
	pool := newTestPool()
	registerTestSlave(t, pool, "slave-a")
	require.NoError(t, pool.AddTask("slave-a", "task-1"))

	slave, ok := pool.Get("slave-a")
	require.True(t, ok)
	require.Equal(t, proto.AgentState_AGENT_STATE_BUSY, slave.State)

	require.NoError(t, pool.RemoveTask("slave-a", "task-1"))
	slave, ok = pool.Get("slave-a")
	require.True(t, ok)
	assert.Equal(t, proto.AgentState_AGENT_STATE_IDLE, slave.State)
	assert.Empty(t, slave.RunningTasks)
	assert.Empty(t, slave.CurrentTaskId)
}

// 并发多任务时移除一个：仍有剩余任务回到 BUSY，满额保持 OVERLOADED
func TestRemoveTaskKeepsBusyOrOverloaded(t *testing.T) {
	pool := newTestPool()
	registerTestSlave(t, pool, "slave-a")
	for _, id := range []string{"task-1", "task-2", "task-3", "task-4"} {
		require.NoError(t, pool.AddTask("slave-a", id))
	}
	slave, ok := pool.Get("slave-a")
	require.True(t, ok)
	require.Equal(t, proto.AgentState_AGENT_STATE_OVERLOADED, slave.State)

	require.NoError(t, pool.RemoveTask("slave-a", "task-4"))
	slave, _ = pool.Get("slave-a")
	assert.Equal(t, proto.AgentState_AGENT_STATE_BUSY, slave.State)
	assert.Equal(t, "task-1", slave.CurrentTaskId)

	require.NoError(t, pool.RemoveTask("slave-a", "task-1"))
	slave, _ = pool.Get("slave-a")
	assert.Equal(t, proto.AgentState_AGENT_STATE_BUSY, slave.State)
	assert.Equal(t, "task-2", slave.CurrentTaskId)

	require.NoError(t, pool.RemoveTask("slave-a", "task-2"))
	require.NoError(t, pool.RemoveTask("slave-a", "task-3"))
	slave, _ = pool.Get("slave-a")
	assert.Equal(t, proto.AgentState_AGENT_STATE_IDLE, slave.State)
}

// 未设置最大并发时，移除一个任务后仍有剩余任务应保持 BUSY
func TestRemoveTaskWithoutMaxConcurrencyKeepsBusy(t *testing.T) {
	pool := newTestPool()
	require.NoError(t, pool.Register(&proto.SlaveInfo{Id: "slave-b", Ip: "127.0.0.1", GrpcPort: 9090}))
	require.NoError(t, pool.AddTask("slave-b", "task-1"))
	require.NoError(t, pool.AddTask("slave-b", "task-2"))
	require.NoError(t, pool.RemoveTask("slave-b", "task-1"))
	slave, ok := pool.Get("slave-b")
	require.True(t, ok)
	assert.Equal(t, proto.AgentState_AGENT_STATE_BUSY, slave.State)
}

// 驱逐只影响调度，心跳与资源上报照常更新
func TestDrainingKeepsHeartbeatAndResources(t *testing.T) {
	pool := newTestPool()
	registerTestSlave(t, pool, "slave-a")
	require.NoError(t, pool.SetDraining("slave-a", true))

	require.NoError(t, pool.UpdateHeartbeat("slave-a"))
	require.NoError(t, pool.UpdateRuntime("slave-a", &proto.ResourceUsage{
		CpuPercent:    42,
		MemoryPercent: 30,
		ActiveTasks:   2,
	}, 100))

	slave, ok := pool.Get("slave-a")
	require.True(t, ok)
	assert.True(t, slave.Draining)
	require.NotNil(t, slave.ResourceUsage)
	assert.Equal(t, 42.0, slave.ResourceUsage.CpuPercent)
	assert.Equal(t, int64(100), slave.TotalRequests)
	// 任务占用 2/4 = 0.5，高于 CPU 的 0.42
	assert.InDelta(t, 0.5, slave.CurrentLoad, 1e-9)
}

// 强制下线要能挡住 Slave 的自动重注册，恢复后才放行
func TestEvictBlocksReRegister(t *testing.T) {
	pool := newTestPool()
	registerTestSlave(t, pool, "slave-a")

	require.NoError(t, pool.Evict("slave-a"))
	_, ok := pool.Get("slave-a")
	assert.False(t, ok)

	blocked := pool.BlockedSlaves()
	require.Len(t, blocked, 1)
	assert.Equal(t, "slave-a", blocked[0].Id)

	err := pool.Register(&proto.SlaveInfo{Id: "slave-a"})
	require.Error(t, err)

	require.NoError(t, pool.Unblock("slave-a"))
	assert.Empty(t, pool.BlockedSlaves())
	assert.NoError(t, pool.Register(&proto.SlaveInfo{Id: "slave-a"}))
}

// 同名 Slave 重启：旧条目失联后允许新实例顶掉，在线时仍拒绝重复注册
func TestRegisterReplacesStaleEntry(t *testing.T) {
	pool := newTestPool()
	registerTestSlave(t, pool, "slave-a")

	// 旧实例心跳还新鲜，重复注册必须拒绝
	require.Error(t, pool.Register(&proto.SlaveInfo{Id: "slave-a"}))

	// 心跳超时被判故障后，重启的实例可以接管同一个 ID
	require.NoError(t, pool.MarkUnhealthy("slave-a"))
	require.NoError(t, pool.Register(&proto.SlaveInfo{Id: "slave-a"}))

	slave, ok := pool.Get("slave-a")
	require.True(t, ok)
	assert.Equal(t, proto.AgentState_AGENT_STATE_IDLE, slave.State)
}

// 资源采样按时间滚动保存，支持按 limit 截取，节点注销后清理
func TestResourceHistory(t *testing.T) {
	pool := newTestPool()
	registerTestSlave(t, pool, "slave-a")

	for i := 1; i <= 3; i++ {
		require.NoError(t, pool.UpdateRuntime("slave-a", &proto.ResourceUsage{CpuPercent: float64(i)}, 0))
	}

	points := pool.ResourceHistory("slave-a", 0)
	require.Len(t, points, 3)
	assert.Equal(t, 3.0, points[2].CpuPercent)

	last := pool.ResourceHistory("slave-a", 1)
	require.Len(t, last, 1)
	assert.Equal(t, 3.0, last[0].CpuPercent)

	// 超过上限后只保留最新 resourceHistoryLimit 条
	for i := 4; i <= resourceHistoryLimit+10; i++ {
		require.NoError(t, pool.UpdateRuntime("slave-a", &proto.ResourceUsage{CpuPercent: float64(i)}, 0))
	}
	points = pool.ResourceHistory("slave-a", 0)
	require.Len(t, points, resourceHistoryLimit)
	assert.Equal(t, float64(resourceHistoryLimit+10), points[len(points)-1].CpuPercent)

	require.NoError(t, pool.Unregister("slave-a"))
	assert.Empty(t, pool.ResourceHistory("slave-a", 0))
}

// 资源快照为空时负载归零，不能出现 NaN
func TestComputeLoad(t *testing.T) {
	assert.Equal(t, 0.0, computeLoad(nil, 4))
	assert.InDelta(t, 0.8, computeLoad(&proto.ResourceUsage{CpuPercent: 80}, 0), 1e-9)
	assert.Equal(t, 1.0, computeLoad(&proto.ResourceUsage{CpuPercent: 120, ActiveTasks: 9}, 4))
	assert.Equal(t, 0.0, computeLoad(&proto.ResourceUsage{CpuPercent: -10}, 0))
}

// 并发启动的任务必须各自拿到不同节点，不能同时挑中同一个空闲节点
func TestReserveIdleConcurrentDistinctSlaves(t *testing.T) {
	pool := newTestPool()
	const slaveCount = 8
	for i := 0; i < slaveCount; i++ {
		registerTestSlave(t, pool, fmt.Sprintf("slave-%d", i))
	}

	const workers = 8
	results := make([][]*proto.SlaveInfo, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = pool.ReserveIdle(fmt.Sprintf("task-%d", idx), 1, nil)
		}(i)
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("并发选点超时")
	}

	seen := make(map[string]string, workers)
	for i, claimed := range results {
		require.Len(t, claimed, 1, "每个任务都应拿到一个节点")
		id := claimed[0].Id
		taskID := fmt.Sprintf("task-%d", i)
		if prev, dup := seen[id]; dup {
			t.Fatalf("节点 %s 被任务 %s 与 %s 重复占用", id, prev, taskID)
		}
		seen[id] = taskID
		slave, ok := pool.Get(id)
		require.True(t, ok)
		assert.Equal(t, proto.AgentState_AGENT_STATE_BUSY, slave.State)
		assert.Equal(t, taskID, slave.CurrentTaskId)
	}
	assert.Empty(t, pool.ReserveIdle("task-extra", 1, nil), "节点耗尽后不能再分配")
}

// 指定节点、指定区域与驱逐过滤都要在占位时生效
func TestReserveIdleFilters(t *testing.T) {
	pool := newTestPool()
	registerTestSlave(t, pool, "s-a")
	require.NoError(t, pool.Register(&proto.SlaveInfo{Id: "s-b", Region: "gz"}))
	require.NoError(t, pool.Register(&proto.SlaveInfo{Id: "s-c", Region: "gz"}))
	require.NoError(t, pool.SetDraining("s-c", true))

	claimed := pool.ReserveIdle("t1", 0, &TaskStartOptions{SlaveRegion: "gz"})
	require.Len(t, claimed, 1)
	assert.Equal(t, "s-b", claimed[0].Id)

	assert.Empty(t, pool.ReserveIdle("t2", 0, &TaskStartOptions{SlaveIDs: []string{"s-b"}}),
		"已占用的节点即使指定也不能重复分配")
	assert.Empty(t, pool.ReserveIdle("t3", 0, &TaskStartOptions{SlaveIDs: []string{"s-c"}}),
		"被驱逐的节点即使指定也不能分配")
	got := pool.ReserveIdle("t4", 1, nil)
	require.Len(t, got, 1)
	assert.Equal(t, "s-a", got[0].Id)
}

// 心跳把状态改回 IDLE 但运行队列仍非空时，节点仍不能参与调度
func TestReserveIdleExcludesSlaveWithRunningTask(t *testing.T) {
	pool := newTestPool()
	registerTestSlave(t, pool, "s1")
	require.NoError(t, pool.AddTask("s1", "t1"))
	require.NoError(t, pool.UpdateSlaveState("s1", proto.AgentState_AGENT_STATE_IDLE))

	assert.Empty(t, pool.ReserveIdle("t2", 1, nil))
}
