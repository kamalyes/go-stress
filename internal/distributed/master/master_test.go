/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 16:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 16:10:00
 * @FilePath: \go-stress\distributed\master\master_test.go
 * @Description: Master 任务分发节点数计算测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"fmt"
	"testing"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"github.com/stretchr/testify/assert"
)

// TestGetRequiredSlaveCount 验证按总并发计算所需节点数的公式
// 节点数 = max(总并发 / 每节点 worker 数, 最小节点数)，且不超过可用节点数
// [EN] TestGetRequiredSlaveCount verifies required slave count:
// max(totalWorkers / workersPerSlave, minSlaveCount), capped by available slaves
func TestGetRequiredSlaveCount(t *testing.T) {
	tests := []struct {
		name            string
		totalWorkers    int32
		workersPerSlave int
		minSlaveCount   int
		available       int
		want            int
	}{
		{name: "3500 并发按每节点 100 需要 35 个节点", totalWorkers: 3500, workersPerSlave: 100, minSlaveCount: 1, available: 35, want: 35},
		{name: "2400 并发按每节点 100 需要 24 个节点", totalWorkers: 2400, workersPerSlave: 100, minSlaveCount: 1, available: 35, want: 24},
		{name: "不足一个节点时取最小节点数 1", totalWorkers: 150, workersPerSlave: 100, minSlaveCount: 1, available: 35, want: 1},
		{name: "并发为 0 时取最小节点数 1", totalWorkers: 0, workersPerSlave: 100, minSlaveCount: 1, available: 35, want: 1},
		{name: "所需节点数超过可用节点数时被可用数截断", totalWorkers: 5000, workersPerSlave: 100, minSlaveCount: 1, available: 35, want: 35},
		{name: "最小节点数大于按并发计算的节点数时取最小节点数", totalWorkers: 500, workersPerSlave: 100, minSlaveCount: 5, available: 35, want: 5},
		{name: "最小节点数超过可用节点数时仍被可用数截断", totalWorkers: 500, workersPerSlave: 100, minSlaveCount: 5, available: 3, want: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool := &SlavePool{slaves: syncx.NewMap[string, *pb.SlaveInfo]()}
			for i := 0; i < tt.available; i++ {
				id := fmt.Sprintf("slave-%d", i)
				pool.slaves.Store(id, &pb.SlaveInfo{Id: id})
			}
			m := &Master{
				config:    &common.MasterConfig{WorkersPerSlave: tt.workersPerSlave, MinSlaveCount: tt.minSlaveCount},
				slavePool: pool,
			}

			got := m.getRequiredSlaveCount(&pb.Task{TotalWorkers: tt.totalWorkers})
			assert.Equal(t, tt.want, got)
		})
	}
}
