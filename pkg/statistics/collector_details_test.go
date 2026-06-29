/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\statistics\collector_details_test.go
 * @Description: 测试 collector_details.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failingDetailStorage 查询与计数恒失败的存储
type failingDetailStorage struct{}

func (failingDetailStorage) Write(*types.RequestResult) {}
func (failingDetailStorage) Query(int, int, StatusFilter, string, string) ([]*types.RequestResult, error) {
	return nil, errors.New("query boom")
}
func (failingDetailStorage) Count(StatusFilter, string, string) (int, error) {
	return 0, errors.New("count boom")
}
func (failingDetailStorage) Close() error      { return nil }
func (failingDetailStorage) GetNodeID() string { return "bad-node" }

// newDetailsCollector 带内存存储的收集器，写入 3 成功 2 失败 1 跳过
func newDetailsCollector(t *testing.T) *Collector {
	t.Helper()
	c := NewCollector(storage.NewMemoryStorage("node-a", logger.NewEmptyLogger()), logger.NewEmptyLogger())
	for i := 0; i < 3; i++ {
		c.Collect(&types.RequestResult{Success: true, StatusCode: 200, Duration: time.Duration(i+1) * time.Millisecond, TaskID: "t1"})
	}
	for i := 0; i < 2; i++ {
		c.Collect(&types.RequestResult{StatusCode: 500, Duration: time.Duration(10+i) * time.Millisecond, Error: fmt.Errorf("e%d", i), TaskID: "t2"})
	}
	c.Collect(&types.RequestResult{Skipped: true, Duration: time.Millisecond, TaskID: "t1"})
	return c
}

// TestCollectorGetStatusCodes 状态码按码值计数，跳过请求无状态码不计
func TestCollectorGetStatusCodes(t *testing.T) {
	c := newDetailsCollector(t)
	assert.Equal(t, map[int]uint64{200: 3, 500: 2}, c.GetStatusCodes())
}

// TestCollectorRequestDetailsQuery 两个查询入口结果一致，并按状态、任务、分页过滤
func TestCollectorRequestDetailsQuery(t *testing.T) {
	c := newDetailsCollector(t)
	tests := []struct {
		name   string
		offset int
		limit  int
		filter StatusFilter
		node   string
		task   string
		want   int
	}{
		{"全部", 0, 100, StatusFilterAll, "", "", 6},
		{"成功", 0, 100, StatusFilterSuccess, "", "", 3},
		{"失败", 0, 100, StatusFilterFailed, "", "", 2},
		{"跳过", 0, 100, StatusFilterSkipped, "", "", 1},
		{"分页", 4, 100, StatusFilterAll, "", "", 2},
		{"限条", 0, 2, StatusFilterAll, "", "", 2},
		{"按任务", 0, 100, StatusFilterAll, "", "t1", 4},
		{"按节点命中", 0, 100, StatusFilterAll, "node-a", "", 6},
		{"按节点未命中", 0, 100, StatusFilterAll, "node-b", "", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := c.GetRequestDetails(tt.offset, tt.limit, tt.filter, tt.node, tt.task)
			b := c.GetRequestDetailsWithFilter(tt.offset, tt.limit, tt.filter, tt.node, tt.task)
			assert.Len(t, a, tt.want)
			assert.Equal(t, a, b)
		})
	}
	// 失败明细带节点归属与错误文本
	failed := c.GetRequestDetails(0, 10, StatusFilterFailed, "", "")
	require.Len(t, failed, 2)
	for _, r := range failed {
		assert.Equal(t, "node-a", r.NodeID)
		assert.NotEmpty(t, r.ErrorMsg)
	}
}

// TestCollectorRequestDetailsCount 两个计数入口一致
func TestCollectorRequestDetailsCount(t *testing.T) {
	c := newDetailsCollector(t)
	tests := []struct {
		filter StatusFilter
		task   string
		want   int
	}{
		{StatusFilterAll, "", 6},
		{StatusFilterSuccess, "", 3},
		{StatusFilterFailed, "", 2},
		{StatusFilterSkipped, "", 1},
		{StatusFilterAll, "t2", 2},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, c.GetRequestDetailsCount(tt.filter, "", tt.task))
		assert.Equal(t, tt.want, c.GetRequestDetailsCountWithFilter(tt.filter, "", tt.task))
	}
}

// TestCollectorDetailsDegrade 无存储或存储报错时降级为空，关闭后依然可读
func TestCollectorDetailsDegrade(t *testing.T) {
	noStore := NewCollector(nil, logger.NewEmptyLogger())
	assert.Empty(t, noStore.GetRequestDetails(0, 10, StatusFilterAll, "", ""))
	assert.NotNil(t, noStore.GetRequestDetails(0, 10, StatusFilterAll, "", ""))
	assert.Zero(t, noStore.GetRequestDetailsCount(StatusFilterAll, "", ""))

	bad := NewCollector(failingDetailStorage{}, logger.NewEmptyLogger())
	assert.Empty(t, bad.GetRequestDetailsWithFilter(0, 10, StatusFilterAll, "", ""))
	assert.Zero(t, bad.GetRequestDetailsCountWithFilter(StatusFilterAll, "", ""))
	require.NoError(t, bad.Close())
	assert.Empty(t, bad.GetRequestDetails(0, 10, StatusFilterAll, "", ""))
	assert.Zero(t, bad.GetRequestDetailsCount(StatusFilterAll, "", ""))
}

// TestCollectorSlowAndFailureSamples 慢请求按耗时降序，失败样本按时间先后
func TestCollectorSlowAndFailureSamples(t *testing.T) {
	c := newDetailsCollector(t)
	slow := c.SlowSamples()
	require.NotEmpty(t, slow)
	for i := 1; i < len(slow); i++ {
		assert.GreaterOrEqual(t, slow[i-1].DurationMs, slow[i].DurationMs)
	}
	assert.InDelta(t, 11, slow[0].DurationMs, 0.001)

	failures := c.FailureSamples()
	require.Len(t, failures, 2)
	assert.Equal(t, "e0", failures[0].ErrorMsg)
	assert.Equal(t, "e1", failures[1].ErrorMsg)

	var nilCollector *Collector
	assert.Nil(t, nilCollector.FailureSamples())
}
