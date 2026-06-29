/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 15:30:22
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 16:05:17
 * @FilePath: \go-stress\statistics\collector_test.go
 * @Description: 统计收集器测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
)

// TestCounterMapConcurrent 并发自增不丢计数
//
// 回归用：计数器曾写成 LoadOrStore + Store，读-改-写三步非原子，并发下后写覆盖先写，
// 表现为"失败请求 N 条，但错误表里次数之和小于 N"的自相矛盾报告
func TestCounterMapConcurrent(t *testing.T) {
	const (
		goroutines = 50
		perG       = 200
	)

	t.Run("单键并发自增", func(t *testing.T) {
		m := newCounterMap[string]()

		var wg sync.WaitGroup
		wg.Add(goroutines)
		for i := 0; i < goroutines; i++ {
			go func() {
				defer wg.Done()
				for j := 0; j < perG; j++ {
					m.Inc("boom")
				}
			}()
		}
		wg.Wait()

		assert.Equal(t, uint64(goroutines*perG), m.ToMap()["boom"], "计数不应被并发覆盖吞掉")
	})

	t.Run("多键并发自增", func(t *testing.T) {
		m := newCounterMap[int]()

		var wg sync.WaitGroup
		wg.Add(goroutines)
		for i := 0; i < goroutines; i++ {
			go func(id int) {
				defer wg.Done()
				for j := 0; j < perG; j++ {
					m.Inc(j % 5) // 5 个键上制造争用
				}
			}(i)
		}
		wg.Wait()

		var total uint64
		for _, v := range m.ToMap() {
			total += v
		}
		assert.Equal(t, uint64(goroutines*perG), total, "各键计数之和应等于自增总次数")
	})

	t.Run("空表与未出现的键", func(t *testing.T) {
		m := newCounterMap[int]()
		assert.Empty(t, m.ToMap(), "空表快照应为空")
		assert.NotContains(t, m.ToMap(), 1, "未出现的键不应被凭空造出来")
	})
}

// TestRequestIDGenerator 请求 ID 必须唯一、并发安全且格式可解析
func TestRequestIDGenerator(t *testing.T) {
	g := newRequestIDGenerator()

	// 串行：ID 单调递增，且每一条都带 -序号
	prev := ""
	for i := 0; i < 100; i++ {
		id := g.next()
		assert.Greater(t, id, prev, "ID 应保持单调递增")
		prev = id
	}

	// 并发：所有 ID 互不重复
	const goroutines = 20
	const perG = 500
	var mu sync.Mutex
	seen := make(map[string]struct{}, goroutines*perG)
	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]string, 0, perG)
			for j := 0; j < perG; j++ {
				local = append(local, g.next())
			}
			mu.Lock()
			for _, id := range local {
				seen[id] = struct{}{}
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	assert.Len(t, seen, goroutines*perG, "并发生成的 ID 不应重复")
}

// BenchmarkCollectorCollect 热路径单次结果收集的耗时与分配
//
// 覆盖外部上报钩子之外的完整采集链路：计数、状态码、直方图、按 API 聚合、
// 请求 ID 生成与内存存储写入
func BenchmarkCollectorCollect(b *testing.B) {
	store := storage.NewMemoryStorage("bench", logger.NewEmptyLogger())
	c := NewCollector(store, logger.NewEmptyLogger())
	c.SetConfig("http", 100, 0)
	// 预先建好状态码与 API 聚合项，基准测的是稳定态而非首次建表
	warm := &types.RequestResult{Success: true, StatusCode: 200, APIName: "/ping", Method: "GET", URL: "http://x/ping", Duration: 2 * time.Millisecond}
	c.Collect(warm)

	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		c.Collect(&types.RequestResult{
			Success:    true,
			StatusCode: 200,
			APIName:    "/ping",
			Method:     "GET",
			URL:        "http://x/ping",
			Duration:   2 * time.Millisecond,
			Timestamp:  time.Now(),
		})
	}
}
