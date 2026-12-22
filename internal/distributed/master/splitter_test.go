/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-22 16:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-22 16:10:00
 * @FilePath: \go-stress\distributed\master\splitter_test.go
 * @Description: 任务均分片数值正确性测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"fmt"
	"testing"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/stretchr/testify/assert"
)

func makeTestSlaves(n int) []*pb.SlaveInfo {
	slaves := make([]*pb.SlaveInfo, 0, n)
	for i := 0; i < n; i++ {
		slaves = append(slaves, &pb.SlaveInfo{Id: fmt.Sprintf("slave-%d", i)})
	}
	return slaves
}

// TestEqualSplitterWorkerSum 验证分片后各节点 worker 之和严格等于总并发且余数分配正确
// [EN] TestEqualSplitterWorkerSum verifies workers across slaves sum exactly to total
// workers and the remainder is distributed to the leading slaves
func TestEqualSplitterWorkerSum(t *testing.T) {
	tests := []struct {
		name         string
		totalWorkers int32
		slaveCount   int
		wantWorkers  []int32
	}{
		{name: "3500 并发均分到 35 个节点", totalWorkers: 3500, slaveCount: 35, wantWorkers: repeatInt32(100, 35)},
		{name: "3500 并发均分到 33 个节点余数给前 2 个", totalWorkers: 3500, slaveCount: 33, wantWorkers: append([]int32{107, 107}, repeatInt32(106, 31)...)},
		{name: "5 并发分到 3 个节点", totalWorkers: 5, slaveCount: 3, wantWorkers: []int32{2, 2, 1}},
		{name: "2 并发分到 5 个节点只有前 2 个有分片", totalWorkers: 2, slaveCount: 5, wantWorkers: []int32{1, 1}},
		{name: "0 并发不产生任何分片", totalWorkers: 0, slaveCount: 5, wantWorkers: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slaves := makeTestSlaves(tt.slaveCount)
			task := &pb.Task{
				Id:           "task-1",
				TotalWorkers: tt.totalWorkers,
				ConfigData:   []byte(`{"protocol":"http"}`),
			}

			subTasks, err := NewEqualSplitter().Split(task, slaves)
			assert.NoError(t, err)
			assert.Len(t, subTasks, len(tt.wantWorkers))

			var sum int32
			for i, subTask := range subTasks {
				assert.Equal(t, task.Id, subTask.TaskId)
				assert.Equal(t, slaves[i].Id, subTask.SlaveId)
				assert.EqualValues(t, tt.wantWorkers[i], subTask.WorkerCount)
				assert.Equal(t, task.ConfigData, subTask.Config)
				assert.Equal(t, fmt.Sprintf("task-1-part-%d", i), subTask.SubTaskId)
				sum += subTask.WorkerCount
			}
			assert.EqualValues(t, tt.totalWorkers, sum, "各分片 worker 数之和必须等于总并发")
		})
	}
}

// TestEqualSplitterNoSlaves 没有可用节点时返回错误
// [EN] TestEqualSplitterNoSlaves returns an error when no slaves are available
func TestEqualSplitterNoSlaves(t *testing.T) {
	subTasks, err := NewEqualSplitter().Split(&pb.Task{Id: "task-1", TotalWorkers: 100}, nil)
	assert.Error(t, err)
	assert.Nil(t, subTasks)
}

func repeatInt32(v int32, n int) []int32 {
	out := make([]int32, n)
	for i := range out {
		out[i] = v
	}
	return out
}
