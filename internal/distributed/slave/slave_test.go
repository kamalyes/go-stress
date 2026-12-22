/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-22 15:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-22 15:50:00
 * @FilePath: \go-stress\distributed\slave\slave_test.go
 * @Description: Slave 分布式并发覆盖逻辑测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"testing"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
)

// TestApplyDistributedConcurrency 验证 Master 均分后的 WorkerCount 会正确覆盖原始总并发
// [EN] TestApplyDistributedConcurrency verifies the per-node WorkerCount split by Master
// correctly overrides the original total concurrency
func TestApplyDistributedConcurrency(t *testing.T) {
	tests := []struct {
		name        string
		concurrency uint64
		workerCount int32
		want        uint64
	}{
		{name: "WorkerCount 覆盖原始总并发", concurrency: 3500, workerCount: 100, want: 100},
		{name: "WorkerCount 为 0 保持原配置", concurrency: 3500, workerCount: 0, want: 3500},
		{name: "WorkerCount 为负保持原配置", concurrency: 3500, workerCount: -1, want: 3500},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.Config{Concurrency: tt.concurrency}

			applyDistributedConcurrency(cfg, tt.workerCount)

			assert.Equal(t, tt.want, cfg.Concurrency)
		})
	}

	t.Run("nil 配置不 panic", func(t *testing.T) {
		assert.NotPanics(t, func() {
			applyDistributedConcurrency(nil, 100)
		})
	})
}
