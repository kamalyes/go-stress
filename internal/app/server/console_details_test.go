/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-01 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-01 00:00:00
 * @FilePath: \go-stress\internal\app\server\console_details_test.go
 * @Description: 聚合实时视图明细扇出与分页拼接测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestPlanDetailSegments(t *testing.T) {
	tests := []struct {
		name   string
		totals []int
		offset int
		limit  int
		want   []detailSegment
	}{
		{name: "首页落在第一个节点内", totals: []int{30, 30}, offset: 0, limit: 20,
			want: []detailSegment{{index: 0, offset: 0, limit: 20}}},
		{name: "跨两个节点", totals: []int{30, 30}, offset: 20, limit: 20,
			want: []detailSegment{{index: 0, offset: 20, limit: 10}, {index: 1, offset: 0, limit: 10}}},
		{name: "跳过空节点", totals: []int{10, 0, 10}, offset: 5, limit: 10,
			want: []detailSegment{{index: 0, offset: 5, limit: 5}, {index: 2, offset: 0, limit: 5}}},
		{name: "落在最后一个节点", totals: []int{10, 10, 10}, offset: 25, limit: 20,
			want: []detailSegment{{index: 2, offset: 5, limit: 5}}},
		{name: "超出总数", totals: []int{10, 10}, offset: 30, limit: 20, want: nil},
		{name: "limit 非正", totals: []int{10}, offset: 0, limit: 0, want: nil},
		{name: "负 offset 按 0 处理", totals: []int{10}, offset: -5, limit: 3,
			want: []detailSegment{{index: 0, offset: 0, limit: 3}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, planDetailSegments(tt.totals, tt.offset, tt.limit))
		})
	}
}

// TestPlanDetailSegmentsCoversAll 逐页翻完应恰好覆盖全部记录，不重不漏
func TestPlanDetailSegmentsCoversAll(t *testing.T) {
	totals := []int{7, 0, 13, 1, 9}
	seen := map[string]int{}
	for offset := 0; offset < 40; offset += 6 {
		for _, seg := range planDetailSegments(totals, offset, 6) {
			for i := seg.offset; i < seg.offset+seg.limit; i++ {
				seen[fmt.Sprintf("%d-%d", seg.index, i)]++
			}
		}
	}
	assert.Len(t, seen, 30)
	for k, n := range seen {
		assert.Equal(t, 1, n, k)
	}
}

func TestDetailSlavesForTask(t *testing.T) {
	base := time.Date(2026, 12, 24, 6, 0, 0, 0, time.UTC)
	task := &pb.Task{Id: "t1", StartedAt: timestamppb.New(base), AssignedSlaves: []string{"s1", "s2", "s3"}}
	all := []*pb.Task{
		task,
		// 更早的任务不影响
		{Id: "t0", StartedAt: timestamppb.New(base.Add(-time.Hour)), AssignedSlaves: []string{"s1"}},
		// 之后的任务覆盖了 s2 的明细
		{Id: "t2", StartedAt: timestamppb.New(base.Add(time.Minute)), AssignedSlaves: []string{"s2", "s9"}},
		// 未开始的任务按创建时间比较
		{Id: "t3", CreatedAt: timestamppb.New(base.Add(2 * time.Minute)), AssignedSlaves: []string{"s3"}},
	}

	kept, overwritten := detailSlavesForTask(task, all)

	assert.Equal(t, []string{"s1"}, kept)
	assert.Equal(t, []string{"s2", "s3"}, overwritten)
}

// fakeSlaves 每个节点按 totals 生成 ID 为 "<slave>-<i>" 的明细
func fakeSlaves(totals map[string]int, broken map[string]bool) slaveDetailsFetcher {
	return func(_ context.Context, slaveID string, offset, limit int32, _ string) (*pb.GetRequestDetailsResponse, error) {
		if broken[slaveID] {
			return nil, errors.New("unavailable")
		}
		total := int32(totals[slaveID])
		var details []*pb.RequestDetail
		for i := offset; i < offset+limit && i < total; i++ {
			details = append(details, &pb.RequestDetail{Id: fmt.Sprintf("%s-%d", slaveID, i)})
		}
		return &pb.GetRequestDetailsResponse{
			Total: total, Details: details,
			TotalRequests: int64(total), SuccessCount: int64(total) - 1, FailedCount: 1,
		}, nil
	}
}

func TestAggregateTaskDetails(t *testing.T) {
	fetch := fakeSlaves(map[string]int{"a": 3, "b": 4}, nil)

	resp := aggregateTaskDetails(context.Background(), fetch, []string{"a", "b"}, 2, 3, "all")

	assert.EqualValues(t, 7, resp["total"])
	assert.EqualValues(t, 7, resp["total_requests"])
	assert.EqualValues(t, 5, resp["success_count"])
	assert.EqualValues(t, 2, resp["failed_count"])
	details := resp["details"].([]*pb.RequestDetail)
	require.Len(t, details, 3)
	assert.Equal(t, []string{"a-2", "b-0", "b-1"}, []string{details[0].Id, details[1].Id, details[2].Id})
	// 聚合视图要标明每条明细来自哪个节点
	assert.Equal(t, "a", details[0].SlaveId)
	assert.Equal(t, "b", details[1].SlaveId)
	assert.Empty(t, resp["unavailable"])
}

func TestAggregateTaskDetailsSkipsUnavailableSlave(t *testing.T) {
	fetch := fakeSlaves(map[string]int{"a": 2, "b": 2}, map[string]bool{"a": true})

	resp := aggregateTaskDetails(context.Background(), fetch, []string{"a", "b"}, 0, 10, "all")

	assert.EqualValues(t, 2, resp["total"])
	assert.Len(t, resp["details"], 2)
	assert.Equal(t, []string{"a"}, resp["unavailable"])
}
