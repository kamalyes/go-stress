/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\control\ports.go
 * @Description: 控制面依赖的调度窄端口与领域错误：由装配层用 master 适配，控制面不直接持有 master
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"errors"

	proto "github.com/kamalyes/go-stress/apis"
)

// 调度端口返回的领域错误：控制面按它映射 gRPC 状态码
//
// [EN] Domain errors returned by the scheduling port, mapped to gRPC status codes here.
var (
	ErrTaskConfigInvalid = errors.New("task config invalid")
	ErrTaskNotFound      = errors.New("task not found")
	ErrTaskNotRetryable  = errors.New("task not retryable")
)

// Scheduling 调度层窄端口：节点池、任务队列与统计聚合的读写摘要
//
// 控制面只通过这些方法取数与转发运维动作，不依赖调度层的具体类型；
// 装配层负责用 master 实例适配实现。
//
// [EN] Narrow scheduling port covering slave pool, task queue and stats aggregation. The control plane
// [EN] only reads and forwards operations through it; the assembly layer adapts the master instance.
type Scheduling interface {
	Slaves() []*proto.SlaveInfo
	BlockedSlaves() []*proto.BlockedSlave
	GetSlave(id string) *proto.SlaveInfo
	ResourceHistory(id string, limit int) []*proto.ResourceUsage
	SetDraining(id string, draining bool) error
	Evict(id string) error
	Unblock(id string) error

	Tasks() []*proto.Task
	RunningTasks() []*proto.Task
	GetTask(id string) (*proto.Task, bool)
	CreateTaskFromConfig(configFile string) (*proto.Task, error)
	StartTask(id string, slaveIDs []string, region string) error
	StopTask(id string) error
	RetryTask(id string) (*proto.Task, error)

	Aggregation(taskID string) (*proto.AggregatedStats, bool)
	AggregatedStats() *proto.AggregatedStats
	// TimeSeries 任务（slaveID 为空）或任务内某节点的秒级时序，没有数据时返回 nil
	TimeSeries(taskID, slaveID string) *proto.TimeSeriesData
}
