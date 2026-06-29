/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\control\scheduling_test.go
 * @Description: 测试用调度端口：内存实现，用于验证控制台取数与事件游标
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"fmt"
	"sync"

	proto "github.com/kamalyes/go-stress/apis"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// fakeScheduling 内存版调度端口，覆盖控制台取数所需的最小状态
//
// [EN] In-memory scheduling port covering the minimal state needed by console feeds.
type fakeScheduling struct {
	mu       sync.Mutex
	slaves   map[string]*proto.SlaveInfo
	order    []string
	blocked  []*proto.BlockedSlave
	history  map[string][]*proto.ResourceUsage
	tasks    map[string]*proto.Task
	taskSeq  []string
	running  []string
	stats    map[string]*proto.AggregatedStats
	series   map[string]*proto.TimeSeriesData // key: taskID 或 taskID/slaveID
	draining map[string]bool
}

func newFakeScheduling() *fakeScheduling {
	return &fakeScheduling{
		slaves:   make(map[string]*proto.SlaveInfo),
		history:  make(map[string][]*proto.ResourceUsage),
		tasks:    make(map[string]*proto.Task),
		stats:    make(map[string]*proto.AggregatedStats),
		series:   make(map[string]*proto.TimeSeriesData),
		draining: make(map[string]bool),
	}
}

func (f *fakeScheduling) registerSlave(info *proto.SlaveInfo) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.slaves[info.Id]; !ok {
		f.order = append(f.order, info.Id)
	}
	f.slaves[info.Id] = info
}

func (f *fakeScheduling) updateRuntime(id string, usage *proto.ResourceUsage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.history[id] = append(f.history[id], usage)
}

func (f *fakeScheduling) addTask(task *proto.Task) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.tasks[task.Id]; !ok {
		f.taskSeq = append(f.taskSeq, task.Id)
	}
	f.tasks[task.Id] = task
}

func (f *fakeScheduling) moveToRunning(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if task := f.tasks[id]; task != nil {
		task.State = proto.TaskState_TASK_STATE_RUNNING
		task.StartedAt = timestamppb.Now()
	}
	for _, runningID := range f.running {
		if runningID == id {
			return
		}
	}
	f.running = append(f.running, id)
}

func (f *fakeScheduling) moveToComplete(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if task := f.tasks[id]; task != nil {
		task.State = proto.TaskState_TASK_STATE_COMPLETED
		task.CompletedAt = timestamppb.Now()
	}
	next := f.running[:0]
	for _, runningID := range f.running {
		if runningID != id {
			next = append(next, runningID)
		}
	}
	f.running = next
}

func (f *fakeScheduling) addStats(stats *proto.SlaveStats) {
	f.mu.Lock()
	defer f.mu.Unlock()
	agg := f.stats[stats.TaskId]
	if agg == nil {
		agg = &proto.AggregatedStats{TaskId: stats.TaskId, BySlave: map[string]*proto.SlaveStats{}}
		f.stats[stats.TaskId] = agg
	}
	agg.TotalRequests += stats.TotalRequests
	agg.TotalQps += stats.Qps
	agg.AvgLatency = stats.AvgLatency
	agg.P50Latency = stats.P50Latency
	agg.P95Latency = stats.P95Latency
	agg.P99Latency = stats.P99Latency
	if stats.SlaveId != "" {
		agg.BySlave[stats.SlaveId] = stats
	}
}

func (f *fakeScheduling) Slaves() []*proto.SlaveInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*proto.SlaveInfo, 0, len(f.order))
	for _, id := range f.order {
		if slave := f.slaves[id]; slave != nil {
			out = append(out, slave)
		}
	}
	return out
}

func (f *fakeScheduling) BlockedSlaves() []*proto.BlockedSlave {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*proto.BlockedSlave(nil), f.blocked...)
}

func (f *fakeScheduling) GetSlave(id string) *proto.SlaveInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.slaves[id]
}

func (f *fakeScheduling) ResourceHistory(id string, limit int) []*proto.ResourceUsage {
	f.mu.Lock()
	defer f.mu.Unlock()
	items := f.history[id]
	if limit > 0 && len(items) > limit {
		items = items[len(items)-limit:]
	}
	return append([]*proto.ResourceUsage(nil), items...)
}

func (f *fakeScheduling) SetDraining(id string, draining bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.slaves[id] == nil {
		return fmt.Errorf("slave %s not found", id)
	}
	f.draining[id] = draining
	return nil
}

func (f *fakeScheduling) Evict(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.slaves[id] == nil {
		return fmt.Errorf("slave %s not found", id)
	}
	delete(f.slaves, id)
	f.blocked = append(f.blocked, &proto.BlockedSlave{Id: id, BlockedAt: timestamppb.Now()})
	return nil
}

func (f *fakeScheduling) Unblock(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	next := f.blocked[:0]
	for _, item := range f.blocked {
		if item.Id != id {
			next = append(next, item)
		}
	}
	f.blocked = next
	return nil
}

func (f *fakeScheduling) Tasks() []*proto.Task {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*proto.Task, 0, len(f.taskSeq))
	for _, id := range f.taskSeq {
		if task := f.tasks[id]; task != nil {
			out = append(out, task)
		}
	}
	return out
}

func (f *fakeScheduling) RunningTasks() []*proto.Task {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*proto.Task, 0, len(f.running))
	for _, id := range f.running {
		if task := f.tasks[id]; task != nil {
			out = append(out, task)
		}
	}
	return out
}

func (f *fakeScheduling) GetTask(id string) (*proto.Task, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[id]
	return task, ok
}

func (f *fakeScheduling) CreateTaskFromConfig(string) (*proto.Task, error) {
	return nil, ErrTaskConfigInvalid
}

func (f *fakeScheduling) StartTask(string, []string, string) error {
	return nil
}

func (f *fakeScheduling) StopTask(string) error {
	return nil
}

func (f *fakeScheduling) RetryTask(id string) (*proto.Task, error) {
	if _, ok := f.GetTask(id); !ok {
		return nil, ErrTaskNotFound
	}
	return nil, ErrTaskNotRetryable
}

func (f *fakeScheduling) Aggregation(taskID string) (*proto.AggregatedStats, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	stats, ok := f.stats[taskID]
	return stats, ok
}

func (f *fakeScheduling) TimeSeries(taskID, slaveID string) *proto.TimeSeriesData {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := taskID
	if slaveID != "" {
		key += "/" + slaveID
	}
	return f.series[key]
}

func (f *fakeScheduling) AggregatedStats() *proto.AggregatedStats {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := &proto.AggregatedStats{BySlave: map[string]*proto.SlaveStats{}}
	for _, stats := range f.stats {
		all.TotalRequests += stats.TotalRequests
		all.TotalQps += stats.TotalQps
	}
	return all
}
