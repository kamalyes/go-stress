/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\distributed\master\splitter.go
 * @Description: 任务分片策略实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"fmt"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
)

// TaskSplitter 任务分片器接口
type TaskSplitter interface {
	Split(task *proto.Task, slaves []*proto.SlaveInfo) ([]*proto.SubTask, error)
}

// EqualSplitter 平均分片器
type EqualSplitter struct{}

// NewEqualSplitter 创建平均分片器
func NewEqualSplitter() *EqualSplitter {
	return &EqualSplitter{}
}

// newSubTask 构造一个分片
//
// 平均分配与权重分配写的是同一组字段，抽出来后可避免新增字段时只补一种策略
func newSubTask(task *proto.Task, slave *proto.SlaveInfo, workerCount int32, subTaskID string) *proto.SubTask {
	return &proto.SubTask{
		TaskId:      task.Id,
		SubTaskId:   subTaskID,
		SlaveId:     slave.Id,
		WorkerCount: workerCount,
		Config:      task.ConfigData,
	}
}

// Split 平均分配任务
func (s *EqualSplitter) Split(task *proto.Task, slaves []*proto.SlaveInfo) ([]*proto.SubTask, error) {
	if len(slaves) == 0 {
		return nil, fmt.Errorf("no slaves available")
	}

	slaveCount := len(slaves)
	totalWorkers := task.TotalWorkers
	workersPerSlave := totalWorkers / int32(slaveCount)
	remainder := totalWorkers % int32(slaveCount)

	subTasks := make([]*proto.SubTask, 0, slaveCount)

	for i, slave := range slaves {
		workerCount := workersPerSlave
		// 将余数分配给前面的 Slave
		if int32(i) < remainder {
			workerCount++
		}

		if workerCount == 0 {
			continue
		}

		subTasks = append(subTasks, newSubTask(task, slave, workerCount,
			fmt.Sprintf("%s-part-%d", task.Id, i)))
	}

	return subTasks, nil
}

// WeightedSplitter 权重分片器
type WeightedSplitter struct {
	weights map[string]float64 // slave_id -> weight
}

// NewWeightedSplitter 创建权重分片器
func NewWeightedSplitter() *WeightedSplitter {
	return &WeightedSplitter{
		weights: make(map[string]float64),
	}
}

// SetWeight 设置 Slave 权重
func (s *WeightedSplitter) SetWeight(slaveID string, weight float64) {
	s.weights[slaveID] = weight
}

// Split 按权重分配任务
func (s *WeightedSplitter) Split(task *proto.Task, slaves []*proto.SlaveInfo) ([]*proto.SubTask, error) {
	if len(slaves) == 0 {
		return nil, fmt.Errorf("no slaves available")
	}

	// 计算总权重
	totalWeight := 0.0
	for _, slave := range slaves {
		weight := s.getWeight(slave)
		totalWeight += weight
	}

	if totalWeight == 0 {
		return nil, fmt.Errorf("total weight is zero")
	}

	subTasks := make([]*proto.SubTask, 0, len(slaves))
	allocatedWorkers := int32(0)

	for i, slave := range slaves {
		weight := s.getWeight(slave)
		var workerCount int32

		// 最后一个 Slave 分配剩余的所有 Worker
		if i == len(slaves)-1 {
			workerCount = task.TotalWorkers - allocatedWorkers
		} else {
			workerCount = int32(float64(task.TotalWorkers) * weight / totalWeight)
		}

		if workerCount == 0 {
			continue
		}

		subTasks = append(subTasks, newSubTask(task, slave, workerCount,
			fmt.Sprintf("%s-%s", task.Id, slave.Id)))
		allocatedWorkers += workerCount
	}

	return subTasks, nil
}

// getWeight 获取 Slave 的权重
func (s *WeightedSplitter) getWeight(slave *proto.SlaveInfo) float64 {
	if w, ok := s.weights[slave.Id]; ok {
		return w
	}
	// 默认按 CPU 核心数作为权重
	return float64(slave.CpuCores)
}

// CustomSplitter 自定义分片器
type CustomSplitter struct {
	splitFunc func(*proto.Task, []*proto.SlaveInfo) ([]*proto.SubTask, error)
}

// NewCustomSplitter 创建自定义分片器
func NewCustomSplitter(fn func(*proto.Task, []*proto.SlaveInfo) ([]*proto.SubTask, error)) *CustomSplitter {
	return &CustomSplitter{
		splitFunc: fn,
	}
}

// Split 使用自定义函数分配任务
func (s *CustomSplitter) Split(task *proto.Task, slaves []*proto.SlaveInfo) ([]*proto.SubTask, error) {
	if s.splitFunc == nil {
		return nil, fmt.Errorf("split function not set")
	}
	return s.splitFunc(task, slaves)
}

// GetSplitter 根据策略获取分片器
func GetSplitter(strategy common.SplitStrategy) TaskSplitter {
	switch strategy {
	case common.SplitStrategyEqual:
		return NewEqualSplitter()
	case common.SplitStrategyWeighted:
		return NewWeightedSplitter()
	default:
		return NewEqualSplitter()
	}
}
