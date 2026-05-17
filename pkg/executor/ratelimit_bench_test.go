/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-01 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-01 00:00:00
 * @FilePath: \go-stress\executor\ratelimit_bench_test.go
 * @Description: 限流器在 5,000 QPS 下的发号成本与并发正确性
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestRateLimiterConcurrentIssueUnique 高并发下每张号只能发一次
//
// 发号在锁内推进游标，若锁的范围不对，多个 Worker 会拿到同一个时刻，
// 表现为「压测实际速率低于目标速率」——这是单机冲高 QPS 时最隐蔽的失真
func TestRateLimiterConcurrentIssueUnique(t *testing.T) {
	const (
		qps     = 5000.0
		workers = 64
		each    = 500
		total   = workers * each
	)

	limiter := NewRateLimiter(qps)
	now := time.Now()

	var mu sync.Mutex
	slots := make([]time.Time, 0, total)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]time.Time, 0, each)
			for j := 0; j < each; j++ {
				limiter.mu.Lock()
				limiter.scheduleLocked(now)
				slot := limiter.next.Add(-limiter.interval)
				limiter.mu.Unlock()
				local = append(local, slot)
			}
			mu.Lock()
			slots = append(slots, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()

	seen := make(map[time.Time]struct{}, total)
	for _, slot := range slots {
		_, dup := seen[slot]
		assert.False(t, dup, "同一发号时刻被领取了两次: %s", slot)
		seen[slot] = struct{}{}
	}
	assert.Len(t, seen, total, "应发出 %d 张互不相同的号", total)
}

// BenchmarkRateLimiterSchedule5000QPS 量发号路径本身的成本
//
// Wait 会真的睡到号点，这里只压「持锁 + 计算下一个时刻」这段热路径：
// 5,000 QPS 对应 200µs 一个号，单次发号耗时只要远小于它，限流器就不会成为瓶颈
func BenchmarkRateLimiterSchedule5000QPS(b *testing.B) {
	limiter := NewRateLimiter(5000)
	now := time.Now()

	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			limiter.mu.Lock()
			limiter.scheduleLocked(now)
			limiter.mu.Unlock()
		}
	})
}
