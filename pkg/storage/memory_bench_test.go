/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 09:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 09:10:00
 * @FilePath: \go-stress\storage\memory_bench_test.go
 * @Description: 内存明细存储写入基准
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package storage

import (
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
)

// BenchmarkMemoryWrite 明细写入：热路径上每条请求一次
func BenchmarkMemoryWrite(b *testing.B) {
	store := NewMemoryStorage("bench", logger.NewEmptyLogger())
	detail := &RequestResult{
		Success:    true,
		StatusCode: 200,
		Duration:   2 * time.Millisecond,
		Size:       128,
		Timestamp:  time.Now(),
		URL:        "http://localhost:3000/api/v1/users",
		Method:     "GET",
	}

	b.ReportAllocs()
	for b.Loop() {
		store.Write(detail)
	}
}
