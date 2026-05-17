/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:00:00
 * @FilePath: \go-stress\distributed\master\aggregator_test.go
 * @Description: 聚合数据保留期清理测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"testing"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/stretchr/testify/assert"
)

// TestDataAggregatorCleanup 过期任务聚合被回收，近期任务保留
//
// taskData 此前只增不减：Master 常驻、任务频繁创建时聚合 map 会一直变大
func TestDataAggregatorCleanup(t *testing.T) {
	aggregator := NewDataAggregator()
	aggregator.Add(&proto.SlaveStats{TaskId: "old-task", SlaveId: "s1", TotalRequests: 10})
	aggregator.Add(&proto.SlaveStats{TaskId: "new-task", SlaveId: "s1", TotalRequests: 20})

	// 把旧任务的时间往前挪，模拟早已结束的任务
	aggregator.mu.Lock()
	aggregator.taskData["old-task"].LastUpdate = time.Now().Add(-2 * time.Hour)
	aggregator.mu.Unlock()

	removed := aggregator.Cleanup(time.Now().Add(-time.Hour))
	assert.Equal(t, 1, removed)

	_, oldExists := aggregator.GetAggregation("old-task")
	_, newExists := aggregator.GetAggregation("new-task")
	assert.False(t, oldExists, "过期任务的聚合应被清理")
	assert.True(t, newExists, "近期任务的聚合必须保留")
}

// TestDataAggregatorCleanupSkipsZeroTime LastUpdate 为零值的聚合不参与回收
func TestDataAggregatorCleanupSkipsZeroTime(t *testing.T) {
	aggregator := NewDataAggregator()
	aggregator.Add(&proto.SlaveStats{TaskId: "task", SlaveId: "s1"})
	aggregator.mu.Lock()
	aggregator.taskData["task"].LastUpdate = time.Time{}
	aggregator.mu.Unlock()

	assert.Equal(t, 0, aggregator.Cleanup(time.Now()))
}

// TestAggregationSnapshotIsolated 聚合快照与内部状态互不影响
//
// 快照此前把内部 map 与 *SlaveStats 直接交出去，调用方（HTTP 响应序列化）
// 遍历它们的同时新的上报仍在写入，会触发 fatal 的并发 map 读写
// 这里验证「改了快照不会影响聚合表」与「后续上报不会改到已取出的快照」
func TestAggregationSnapshotIsolated(t *testing.T) {
	aggregator := NewDataAggregator()
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s1", TotalRequests: 10, SuccessRequests: 10,
		StatusCodes: map[int32]int64{200: 10},
		ErrorTypes:  map[string]int64{"boom": 1},
		ApiStats: []*proto.APIStatsData{{
			Name: "login", Requests: 10, Success: 10,
			StatusCodes: map[string]int64{"200": 10},
			Errors:      map[string]int64{"boom": 1},
		}},
	})

	first, ok := aggregator.GetAggregation("task")
	assert.True(t, ok)

	// 篡改快照，聚合表不应被写穿
	first.BySlave["s1"].TotalRequests = 999
	first.StatusCodes[200] = 999
	first.ErrorTypes["boom"] = 999
	first.ApiStats[0].StatusCodes["200"] = 999
	first.ApiStats[0].Errors["boom"] = 999

	second, ok := aggregator.GetAggregation("task")
	assert.True(t, ok)
	assert.EqualValues(t, 10, second.BySlave["s1"].TotalRequests, "快照修改不得写回聚合表")
	assert.EqualValues(t, 10, second.StatusCodes[200])
	assert.EqualValues(t, 1, second.ErrorTypes["boom"])
	assert.EqualValues(t, 10, second.ApiStats[0].StatusCodes["200"])
	assert.EqualValues(t, 1, second.ApiStats[0].Errors["boom"])

	// 后续上报不得改动已取出的快照
	aggregator.Add(&proto.SlaveStats{
		TaskId: "task", SlaveId: "s1", TotalRequests: 5, SuccessRequests: 5,
		StatusCodes: map[int32]int64{200: 5},
	})
	assert.EqualValues(t, 10, second.BySlave["s1"].TotalRequests, "新上报不得改写已取出的快照")
	assert.EqualValues(t, 10, second.StatusCodes[200])
}
