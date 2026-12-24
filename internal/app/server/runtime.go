/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\app\server\runtime.go
 * @Description: 装配层调度适配：用 master 实现核心域与控制面需要的窄端口
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"errors"
	"fmt"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	coreplan "github.com/kamalyes/go-stress/internal/core/plan"
	corerun "github.com/kamalyes/go-stress/internal/core/run"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/distributed/master"
	controlservice "github.com/kamalyes/go-stress/internal/server/service/control"
)

// masterRuntime 把 *master.Master 适配成各核心域与控制面声明的窄端口
//
// 装配层是唯一允许同时认识 master 与 core 的地方：核心域不依赖 master 的具体类型，
// master 也不依赖 core 的具体实现。
//
// [EN] Adapts *master.Master to the narrow ports declared by core domains and the control plane.
// [EN] The assembly layer is the only place that knows both master and core.
type masterRuntime struct {
	m    *master.Master
	runs *corerun.RunStore
}

// 编译期校验适配实现覆盖全部端口
//
// [EN] Compile-time checks that the adapter satisfies every port.
var (
	_ coretestcase.TaskRuntime  = masterRuntime{}
	_ coreplan.TaskRuntime      = masterRuntime{}
	_ controlservice.Scheduling = masterRuntime{}
)

// BuildTask 构建任务 | [EN] builds a task from config
func (r masterRuntime) BuildTask(cfg *config.Config) (*proto.Task, error) {
	return r.m.BuildTask(cfg)
}

// SubmitTask 任务入队 | [EN] enqueues a task
func (r masterRuntime) SubmitTask(task *proto.Task) error {
	queue := r.m.GetTaskQueue()
	if queue == nil {
		return fmt.Errorf("任务队列不可用")
	}
	return queue.Submit(task)
}

// ObserveRun 记录任务状态变化 | [EN] records a task state change
func (r masterRuntime) ObserveRun(task *proto.Task) {
	if r.runs != nil {
		r.runs.Observe(task)
	}
}

// StartTask 按选点启动任务 | [EN] starts a task with optional slave selection
func (r masterRuntime) StartTask(taskID string, slaveIDs []string, region string) error {
	var options *master.TaskStartOptions
	if len(slaveIDs) > 0 || region != "" {
		options = &master.TaskStartOptions{SlaveIDs: slaveIDs, SlaveRegion: region}
	}
	return r.m.StartTaskWithOptions(taskID, options)
}

// GetTask 查询任务 | [EN] looks up a task
func (r masterRuntime) GetTask(taskID string) (*proto.Task, bool) {
	return r.m.GetTaskQueue().Get(taskID)
}

// Get 查询任务（用例领域 TaskLookup 端口） | [EN] looks up a task for the case domain lookup port
func (r masterRuntime) Get(taskID string) (*proto.Task, bool) {
	return r.m.GetTaskQueue().Get(taskID)
}

// CancelTask 取消排队中的任务 | [EN] cancels a queued task
func (r masterRuntime) CancelTask(taskID string) error {
	return r.m.GetTaskQueue().Cancel(taskID)
}

// StopTask 停止运行中的任务 | [EN] stops a running task
func (r masterRuntime) StopTask(taskID string) error {
	return r.m.StopTask(taskID)
}

// GetRun 查询运行记录 | [EN] looks up a run record
func (r masterRuntime) GetRun(taskID string) (*proto.RunRecord, bool) {
	if r.runs == nil {
		return nil, false
	}
	return r.runs.Get(taskID)
}

// Slaves 节点列表 | [EN] slave list
func (r masterRuntime) Slaves() []*proto.SlaveInfo {
	return r.m.GetSlavePool().GetAllSlaves()
}

// BlockedSlaves 拉黑节点列表 | [EN] blocked slave list
func (r masterRuntime) BlockedSlaves() []*proto.BlockedSlave {
	return r.m.GetSlavePool().BlockedSlaves()
}

// GetSlave 单节点信息 | [EN] single slave info
func (r masterRuntime) GetSlave(id string) *proto.SlaveInfo {
	return r.m.GetSlavePool().GetSlave(id)
}

// ResourceHistory 节点资源采样历史 | [EN] slave resource history
func (r masterRuntime) ResourceHistory(id string, limit int) []*proto.ResourceUsage {
	return r.m.GetSlavePool().ResourceHistory(id, limit)
}

// SetDraining 设置节点驱逐状态 | [EN] sets slave draining state
func (r masterRuntime) SetDraining(id string, draining bool) error {
	return r.m.GetSlavePool().SetDraining(id, draining)
}

// Evict 强制下线并拉黑节点 | [EN] evicts a slave
func (r masterRuntime) Evict(id string) error {
	return r.m.GetSlavePool().Evict(id)
}

// Unblock 解除拉黑 | [EN] unblocks a slave
func (r masterRuntime) Unblock(id string) error {
	return r.m.GetSlavePool().Unblock(id)
}

// Tasks 任务列表 | [EN] task list
func (r masterRuntime) Tasks() []*proto.Task {
	return r.m.GetTaskQueue().GetAllTasks()
}

// RunningTasks 运行中任务列表 | [EN] running task list
func (r masterRuntime) RunningTasks() []*proto.Task {
	return r.m.GetTaskQueue().GetRunning()
}

// CreateTaskFromConfig 从配置文件建任务 | [EN] creates a task from a config file
func (r masterRuntime) CreateTaskFromConfig(configFile string) (*proto.Task, error) {
	task, err := r.m.CreateTaskFromConfig(configFile)
	if errors.Is(err, master.ErrTaskConfigInvalid) {
		return nil, controlservice.ErrTaskConfigInvalid
	}
	return task, err
}

// RetryTask 重试任务 | [EN] retries a task
func (r masterRuntime) RetryTask(taskID string) (*proto.Task, error) {
	task, err := r.m.RetryTask(taskID)
	switch {
	case errors.Is(err, master.ErrTaskNotFound):
		return nil, controlservice.ErrTaskNotFound
	case errors.Is(err, master.ErrTaskNotRetryable):
		return nil, controlservice.ErrTaskNotRetryable
	default:
		return task, err
	}
}

// Aggregation 单任务聚合统计 | [EN] aggregated stats of one task
func (r masterRuntime) Aggregation(taskID string) (*proto.AggregatedStats, bool) {
	return r.m.GetCollector().GetAggregator().GetAggregation(taskID)
}

// TimeSeries 任务或节点的秒级时序 | [EN] per-second series of a task or slave
func (r masterRuntime) TimeSeries(taskID, slaveID string) *proto.TimeSeriesData {
	return r.m.GetCollector().GetAggregator().GetTimeSeries(taskID, slaveID)
}

// AggregatedStats 全部任务聚合统计 | [EN] aggregated stats across tasks
func (r masterRuntime) AggregatedStats() *proto.AggregatedStats {
	return r.m.GetCollector().GetAggregatedStats()
}
