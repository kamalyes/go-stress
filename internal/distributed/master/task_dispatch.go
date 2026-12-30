/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\internal\distributed\master\task_dispatch.go
 * @Description: 任务分发：挑选节点、下发子任务、节点连接与停止
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"context"
	"fmt"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	_ "github.com/kamalyes/go-stress/pkg/output/all"
	"github.com/kamalyes/go-toolbox/pkg/errorx"
	"github.com/kamalyes/go-toolbox/pkg/mathx"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// processTask 处理任务（使用默认 Slave 选择策略）
func (m *Master) processTask(task *pb.Task) {
	requiredCount := m.getRequiredSlaveCount(task)
	// 自动启动与手动启动共用原子选点，避免并行任务挑中同一节点
	// [EN] Auto-start and manual start share atomic reservation so parallel tasks never pick the same slave.
	slaves := m.slavePool.ReserveIdle(task.Id, requiredCount, nil)
	m.processTaskWithSlaves(task, slaves)
}

// processTaskWithSlaves 处理任务（使用指定的 Slave 列表）
func (m *Master) processTaskWithSlaves(task *pb.Task, slaves []*pb.SlaveInfo) {
	m.logger.InfoKV("Processing task",
		"task_id", task.Id,
		"slave_count", len(slaves),
		"total_workers", task.TotalWorkers)

	// 检查 Slave 列表
	if len(slaves) == 0 {
		m.logger.ErrorKV("No available slaves", "task_id", task.Id)
		m.taskQueue.MoveToFailed(task.Id, "no available slaves")
		return
	}

	// 分片任务
	subTasks, err := m.taskQueue.Split(task, slaves)
	if err != nil {
		m.releaseReservedSlaves(task, slaves)
		errMsg := errorx.WrapError("failed to split task", err).Error()
		m.logger.ErrorKV(errMsg, "task_id", task.Id)
		m.taskQueue.MoveToFailed(task.Id, errMsg)
		return
	}

	// 没分到 worker 的节点不会下发任务，预占必须立即归还，否则节点会一直停在 BUSY
	// [EN] Slaves without subtasks must release their reservation immediately.
	dispatched := make(map[string]struct{}, len(subTasks))
	for _, st := range subTasks {
		dispatched[st.SlaveId] = struct{}{}
	}
	for _, slave := range slaves {
		if _, ok := dispatched[slave.Id]; !ok {
			m.releaseReservedSlave(task.Id, slave.Id)
		}
	}

	// 记录任务分配的 Slave 列表（走队列锁写，避免与 Cancel/查询协程
	// 裸读 task.AssignedSlaves 产生数据竞争）
	slaveIDs := make([]string, len(slaves))
	for i, slave := range slaves {
		slaveIDs[i] = slave.Id
	}
	if err := m.taskQueue.AssignSlaves(task.Id, slaveIDs); err != nil {
		m.releaseReservedSlaves(task, slaves)
		m.logger.ErrorKV("Failed to assign slaves", "task_id", task.Id, "error", err)
		m.taskQueue.MoveToFailed(task.Id, err.Error())
		return
	}

	m.logger.InfoKV("Task assigned slaves updated",
		"task_id", task.Id,
		"assigned_slaves", slaveIDs)

	if err := m.taskQueue.MoveToRunning(task.Id); err != nil {
		// 任务在派发前被停止或已不在 pending：不能再下发到 Slave，否则会留下无人追踪的运行任务
		// 预占节点也要同步归还，避免一次取消把空闲节点永久占成 BUSY
		// [EN] The task was stopped or is no longer pending before dispatch; release the reservations too.
		m.releaseReservedSlaves(task, slaves)
		m.logger.ErrorKV("Failed to move task to running", "task_id", task.Id, "error", err)
		return
	}

	// 登记完成等待集合：多节点任务必须等全部已派发 Slave 上报后再归档，
	// 且要在派发前登记，短任务可能在派发返回前就上报完成
	// [EN] Register the completion barrier before dispatch so every dispatched slave is awaited.
	waitSlaves := make([]string, 0, len(subTasks))
	for _, st := range subTasks {
		waitSlaves = append(waitSlaves, st.SlaveId)
	}
	m.expectTaskSlaves(task.Id, waitSlaves)

	// 使用 syncx.Parallel 并发分发子任务到各个 Slave
	successCount := syncx.NewInt32(0)

	syncx.NewParallelSliceExecutor[*pb.SubTask, bool](subTasks).
		OnSuccess(func(idx int, st *pb.SubTask, result bool) {
			successCount.Add(1)
		}).
		OnError(func(idx int, st *pb.SubTask, err error) {
			m.logger.ErrorKV("Failed to dispatch subtask",
				"task_id", st.TaskId,
				"subtask_id", st.SubTaskId,
				"slave_id", st.SlaveId,
				"error", err)
		}).
		Execute(func(idx int, st *pb.SubTask) (bool, error) {
			// 先登记运行队列再派发：短任务可能在派发返回前就完成并上报完成，
			// 若等派发成功后才 AddTask，完成清理会先执行，节点上留下永不释放的任务
			// [EN] Register before dispatch: a fast task may report completion before dispatch returns,
			// and registering afterwards would leave a stale running task on the slave.
			if err := m.slavePool.AddTask(st.SlaveId, st.TaskId); err != nil {
				m.resolveDispatchFailure(st.TaskId, st.SlaveId)
				return false, fmt.Errorf("failed to register task on slave: %w", err)
			}
			if err := m.dispatchSubTask(st); err != nil {
				if rmErr := m.slavePool.RemoveTask(st.SlaveId, st.TaskId); rmErr != nil {
					m.logger.WarnKV("Failed to rollback task from slave",
						"task_id", st.TaskId,
						"slave_id", st.SlaveId,
						"error", rmErr)
				}
				m.resolveDispatchFailure(st.TaskId, st.SlaveId)
				return false, err
			}
			return true, nil
		})

	success := int(successCount.Load())
	if success == 0 {
		m.logger.ErrorKV("All subtasks failed", "task_id", task.Id)
		m.taskQueue.MoveToFailed(task.Id, "all subtasks failed")
	} else if success < len(subTasks) {
		m.logger.WarnKV("Some subtasks failed",
			"task_id", task.Id,
			"success", success,
			"total", len(subTasks))
	}

	m.logger.InfoKV("Task distributed",
		"task_id", task.Id,
		"slave_count", len(slaves),
		"subtask_count", len(subTasks),
		"success", success)
}

// getRequiredSlaveCount 计算所需的 Slave 数量
func (m *Master) getRequiredSlaveCount(task *pb.Task) int {
	// 配置值已在 NewMaster 中使用 mathx 工具函数做了兜底处理,直接使用
	count := mathx.Max(int(task.TotalWorkers)/m.config.WorkersPerSlave, m.config.MinSlaveCount) // 最多使用所有可用的 Slave
	available := m.slavePool.Count()
	if count > available {
		count = available
	}

	return count
}

// dispatchSubTask 分发子任务到指定 Slave
func (m *Master) dispatchSubTask(subTask *pb.SubTask) error {
	// 获取 Slave 客户端
	client, err := m.GetSlaveClient(subTask.SlaveId)
	if err != nil {
		return fmt.Errorf("failed to get slave client: %w", err)
	}

	// 构建任务配置
	taskConfig := &pb.ExecuteTaskRequest{
		TaskId:         subTask.TaskId,
		WorkerCount:    int32(subTask.WorkerCount),
		ConfigData:     subTask.Config,
		ReportInterval: 1, // 默认 1 秒上报一次
	}

	// 调用 Slave 的 ExecuteTask 方法
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	resp, err := client.ExecuteTask(ctx, taskConfig)
	if err != nil {
		return fmt.Errorf("failed to execute task on slave: %w", err)
	}

	if !resp.Accepted {
		return fmt.Errorf("task rejected by slave: %s", resp.Message)
	}

	m.logger.InfoKV("Subtask dispatched",
		"task_id", subTask.TaskId,
		"subtask_id", subTask.SubTaskId,
		"slave_id", subTask.SlaveId,
		"workers", subTask.WorkerCount)

	return nil
}

// slaveConn 缓存的 Slave 连接：记住拨号地址，才能发现 Slave 换了地址
type slaveConn struct {
	addr   string
	conn   *grpc.ClientConn
	client pb.SlaveServiceClient
}

// GetSlaveClient 获取或创建 Slave 客户端
//
// 连接按 slave_id 缓存。此前缓存永不失效：Slave 重启后换了 IP/端口（容器重建、
// 端口冲突后换端口）重新注册，Master 仍向旧地址派发，任务一直失败，旧连接也一直不释放
// 现在每次取用都核对注册信息里的当前地址，不一致就关掉旧连接重新拨号
//
// [EN] Returns a cached client per slave, redialing when the slave's registered address changed.
func (m *Master) GetSlaveClient(slaveID string) (pb.SlaveServiceClient, error) {
	slave, exists := m.slavePool.Get(slaveID)
	if !exists {
		m.DropSlaveClient(slaveID)
		return nil, fmt.Errorf("slave %s not found", slaveID)
	}
	addr := fmt.Sprintf("%s:%d", slave.Ip, slave.GrpcPort)

	if cached, ok := m.slaveClients.Load(slaveID); ok {
		if cached.addr == addr {
			return cached.client, nil
		}
		m.logger.InfoKV("Slave 地址已变化，重建连接", "slave_id", slaveID, "old", cached.addr, "new", addr)
		if m.slaveClients.CompareAndDelete(slaveID, cached) {
			_ = cached.conn.Close()
		}
	}

	conn, err := grpc.NewClient(
		addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create slave client: %w", err)
	}
	fresh := &slaveConn{addr: addr, conn: conn, client: pb.NewSlaveServiceClient(conn)}

	// 使用 LoadOrStore 避免并发创建
	actual, loaded := m.slaveClients.LoadOrStore(slaveID, fresh)
	if loaded {
		// 并发首建时被丢弃的那一份连接必须关掉：
		// grpc.NewClient 已经起了连接与后台协程，不关就是每次并发只建留一条泄漏
		_ = conn.Close()
	}
	return actual.client, nil
}

// DropSlaveClient 关闭并移除某个 Slave 的缓存连接（注销、下线时调用）
func (m *Master) DropSlaveClient(slaveID string) {
	if cached, ok := m.slaveClients.LoadAndDelete(slaveID); ok {
		_ = cached.conn.Close()
	}
}

// releaseReservedSlaves 归还任务预占的所有节点
//
// 启动时已同步占位，派发前的任何失败都必须显式释放，节点才能重新参与调度
// [EN] Releases every reservation held for the task when setup fails before dispatch.
func (m *Master) releaseReservedSlaves(task *pb.Task, slaves []*pb.SlaveInfo) {
	if task == nil {
		return
	}
	for _, slave := range slaves {
		m.releaseReservedSlave(task.Id, slave.Id)
	}
}

// releaseReservedSlave 归还单个节点上为该任务做的预占
func (m *Master) releaseReservedSlave(taskID, slaveID string) {
	if err := m.slavePool.RemoveTask(slaveID, taskID); err != nil {
		m.logger.WarnKV("Failed to release reserved task from slave",
			"task_id", taskID,
			"slave_id", slaveID,
			"error", err)
	}
}

// resolveDispatchFailure 子任务派发失败时从完成等待集合移除该 Slave
//
// 其余 Slave 若已全部成功完成，需要在这里补上归档，否则任务会一直停在 Running
// [EN] Drops a slave whose dispatch failed; if that was the last awaited slave and others already
// succeeded, completes the task here so it does not stay Running forever.
func (m *Master) resolveDispatchFailure(taskID, slaveID string) {
	decision, tracked := m.resolveTaskSlave(taskID, slaveID, 0)
	if !tracked || decision != 1 {
		return
	}
	if err := m.taskQueue.MoveToComplete(taskID); err != nil {
		m.logger.WarnKV("Failed to complete task after dispatch failure",
			"task_id", taskID, "slave_id", slaveID, "error", err)
		return
	}
	m.finalizeTaskReport(taskID)
}

// StopTask 停止任务 - 使用 syncx.Parallel
func (m *Master) StopTask(taskID string) error {
	task, exists := m.taskQueue.Get(taskID)
	if !exists {
		return fmt.Errorf("task %s not found", taskID)
	}

	// 仅运行中的任务需要通知 Slave 停止；
	// pending 任务的 AssignedSlaves 为空，走队列状态机直接取消
	assignedSlaves := append([]string(nil), task.AssignedSlaves...)
	if len(assignedSlaves) > 0 {
		// 使用 syncx.Parallel 并发向所有分配的 Slave 发送停止指令
		syncx.NewParallelSliceExecutor[string, bool](assignedSlaves).
			OnError(func(idx int, slaveID string, err error) {
				m.logger.ErrorKV("Failed to stop task on slave", "slave_id", slaveID, "error", err)
			}).
			Execute(func(idx int, slaveID string) (bool, error) {
				client, err := m.GetSlaveClient(slaveID)
				if err != nil {
					return false, err
				}

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				_, err = client.StopTask(ctx, &pb.SlaveServiceStopTaskRequest{
					SlaveId: slaveID,
					TaskId:  taskID,
					Force:   false,
				})
				return err == nil, err
			})
	}

	// 更新任务状态；取消失败（如任务已终态）必须把错误抛给调用方，
	// 旧实现直接吞掉，调用方以为停止成功实际任务还在跑
	if err := m.taskQueue.Cancel(taskID); err != nil {
		return fmt.Errorf("failed to cancel task %s: %w", taskID, err)
	}
	// 被停止的 Slave 不会上报完成通知，必须主动把这些任务从节点运行队列移除：
	// 否则节点一直占用 RunningTasks 处于 BUSY，之后指定节点的重跑/新任务会被过滤掉
	for _, slaveID := range assignedSlaves {
		if err := m.slavePool.RemoveTask(slaveID, taskID); err != nil {
			m.logger.WarnKV("Failed to release stopped task from slave",
				"slave_id", slaveID, "task_id", taskID, "error", err)
		}
	}
	// 任务已停止，清理完成等待登记；被停止的 Slave 不会再上报完成
	m.forgetTaskCompletion(taskID)

	// 停止的任务同样要留下报告：已产生的数据是排查「为什么停」的唯一证据
	if latest, ok := m.taskQueue.Get(taskID); ok && latest != nil && m.runRecorder != nil {
		m.runRecorder.Observe(latest)
		m.runRecorder.FinalizeAsync(taskID,
			func(id string) (*pb.Task, bool) { return m.taskQueue.Get(id) },
			func(id string) (*pb.AggregatedStats, bool) {
				return m.collector.GetAggregator().GetAggregation(id)
			})
	}

	return nil
}
