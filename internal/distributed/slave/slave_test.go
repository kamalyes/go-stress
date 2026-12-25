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
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/stretchr/testify/require"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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

	t.Run("多场景按同一份额缩放并发与速率", func(t *testing.T) {
		cfg := &config.Config{Concurrency: 25, Scenarios: []config.ScenarioConfig{
			{Name: "a", Concurrency: 20, TargetQPS: 200},
			{Name: "b", Concurrency: 5, Stages: []config.Stage{{Duration: time.Minute, TargetQPS: 50}}},
		}}
		stages := cfg.Scenarios[1].Stages
		applyDistributedConcurrency(cfg, 10) // 份额 0.4
		assert.Equal(t, uint64(8), cfg.Scenarios[0].Concurrency)
		assert.InDelta(t, 80, cfg.Scenarios[0].TargetQPS, 1e-9)
		assert.Equal(t, uint64(2), cfg.Scenarios[1].Concurrency)
		assert.InDelta(t, 20, cfg.Scenarios[1].Stages[0].TargetQPS, 1e-9)
		assert.Equal(t, 50.0, stages[0].TargetQPS, "不改调用方的阶段数组")
		assert.Equal(t, uint64(10), cfg.Concurrency, "取整后之和即本节点 worker 数")

		tiny := &config.Config{Concurrency: 100, Scenarios: []config.ScenarioConfig{{Concurrency: 1, TargetQPS: 10}, {Concurrency: 99}}}
		applyDistributedConcurrency(tiny, 10)
		assert.Equal(t, uint64(1), tiny.Scenarios[0].Concurrency, "每个场景至少 1 个 worker")
	})

	t.Run("并发上限按并发份额分给节点", func(t *testing.T) {
		cfg := &config.Config{Concurrency: 10, Advanced: &config.AdvancedConfig{TargetQPS: 100, MaxConcurrency: 100}}
		applyDistributedConcurrency(cfg, 4)
		assert.Equal(t, uint64(40), cfg.Advanced.MaxConcurrency)

		small := &config.Config{Concurrency: 10, Advanced: &config.AdvancedConfig{TargetQPS: 100, MaxConcurrency: 12}}
		applyDistributedConcurrency(small, 3)
		assert.Equal(t, uint64(3), small.Advanced.MaxConcurrency, "份额向下取整后不小于本节点起始并发")
	})

	t.Run("target_qps 与阶段速率按并发份额缩放", func(t *testing.T) {
		stages := []config.Stage{
			{Duration: time.Minute, TargetQPS: 100},
			{Duration: time.Minute, TargetQPS: 300, Mode: config.StageModeStep},
		}
		cfg := &config.Config{
			Concurrency: 1000,
			Advanced:    &config.AdvancedConfig{TargetQPS: 100, Stages: stages},
		}

		applyDistributedConcurrency(cfg, 50)

		assert.Equal(t, uint64(50), cfg.Concurrency)
		assert.InDelta(t, 5.0, cfg.Advanced.TargetQPS, 1e-9)
		assert.InDelta(t, 5.0, cfg.Advanced.Stages[0].TargetQPS, 1e-9)
		assert.InDelta(t, 15.0, cfg.Advanced.Stages[1].TargetQPS, 1e-9)
		assert.Equal(t, time.Minute, cfg.Advanced.Stages[1].Duration)
		assert.Equal(t, config.StageModeStep, cfg.Advanced.Stages[1].Mode)
		// 不改动调用方持有的原切片
		assert.Equal(t, 100.0, stages[0].TargetQPS)
	})

	t.Run("各节点速率之和等于全局速率", func(t *testing.T) {
		// 1000 并发分给 3 个节点：334 / 333 / 333
		var sum float64
		for _, wc := range []int32{334, 333, 333} {
			cfg := &config.Config{Concurrency: 1000, Advanced: &config.AdvancedConfig{TargetQPS: 100}}
			applyDistributedConcurrency(cfg, wc)
			sum += cfg.Advanced.TargetQPS
		}
		assert.InDelta(t, 100.0, sum, 1e-9)
	})

	t.Run("份额不小于原始总并发时速率不变", func(t *testing.T) {
		cfg := &config.Config{Concurrency: 100, Advanced: &config.AdvancedConfig{TargetQPS: 100}}
		applyDistributedConcurrency(cfg, 100)
		assert.Equal(t, 100.0, cfg.Advanced.TargetQPS)

		cfg = &config.Config{Concurrency: 0, Advanced: &config.AdvancedConfig{TargetQPS: 100}}
		applyDistributedConcurrency(cfg, 50)
		assert.Equal(t, 100.0, cfg.Advanced.TargetQPS)
	})

	t.Run("无 Advanced 配置不 panic", func(t *testing.T) {
		cfg := &config.Config{Concurrency: 1000}
		assert.NotPanics(t, func() { applyDistributedConcurrency(cfg, 50) })
		assert.Equal(t, uint64(50), cfg.Concurrency)
	})

	t.Run("nil 配置不 panic", func(t *testing.T) {
		assert.NotPanics(t, func() {
			applyDistributedConcurrency(nil, 100)
		})
	})
}

// TestIsMasterUnreachable 只有「连不上」类错误才重试注册，明确拒绝照常失败
func TestIsMasterUnreachable(t *testing.T) {
	unavailable := status.Error(codes.Unavailable, "connection refused")
	assert.True(t, isMasterUnreachable(fmt.Errorf("failed to register: %w", unavailable)))
	assert.True(t, isMasterUnreachable(status.Error(codes.DeadlineExceeded, "timeout")))
	assert.False(t, isMasterUnreachable(fmt.Errorf("failed to register: %w", status.Error(codes.PermissionDenied, "bad secret"))))
	assert.False(t, isMasterUnreachable(errors.New("registration rejected: blocked")))
}

// stubListenRetry 缩短退避并替换 listenFunc，返回还原函数
func stubListenRetry(t *testing.T, fn func(addr string) (net.Listener, error), window time.Duration) {
	t.Helper()
	origFn, origFirst, origMax, origWindow := listenFunc, listenRetryFirst, listenRetryMax, listenRetryWindow
	listenFunc, listenRetryFirst, listenRetryMax, listenRetryWindow = fn, time.Millisecond, 2*time.Millisecond, window
	t.Cleanup(func() {
		listenFunc, listenRetryFirst, listenRetryMax, listenRetryWindow = origFn, origFirst, origMax, origWindow
	})
}

func TestListenWithRetryWaitsForBusyPort(t *testing.T) {
	calls := 0
	stubListenRetry(t, func(addr string) (net.Listener, error) {
		calls++
		if calls < 3 {
			return nil, &net.OpError{Op: "listen", Err: os.NewSyscallError("bind", syscall.EADDRINUSE)}
		}
		return net.Listen("tcp", "127.0.0.1:0")
	}, time.Second)

	s := &Slave{config: &common.SlaveConfig{GRPCPort: 19091}, info: &pb.SlaveInfo{Id: "t"}, logger: logger.NewEmptyLogger()}
	lis, err := s.listenWithRetry(context.Background())
	require.NoError(t, err)
	defer lis.Close()
	assert.Equal(t, 3, calls, "端口被占用时应重试直到成功")
}

func TestListenWithRetryGivesUp(t *testing.T) {
	busy := &net.OpError{Op: "listen", Err: os.NewSyscallError("bind", syscall.EADDRINUSE)}
	stubListenRetry(t, func(string) (net.Listener, error) { return nil, busy }, 20*time.Millisecond)
	s := &Slave{config: &common.SlaveConfig{GRPCPort: 19091}, info: &pb.SlaveInfo{Id: "t"}, logger: logger.NewEmptyLogger()}
	_, err := s.listenWithRetry(context.Background())
	require.Error(t, err)
	assert.ErrorIs(t, err, syscall.EADDRINUSE, "超过等待窗口应返回原始错误")
}

func TestListenWithRetryNoRetryOnOtherErrors(t *testing.T) {
	calls := 0
	stubListenRetry(t, func(string) (net.Listener, error) {
		calls++
		return nil, &net.OpError{Op: "listen", Err: os.NewSyscallError("bind", syscall.EACCES)}
	}, time.Second)
	s := &Slave{config: &common.SlaveConfig{GRPCPort: 80}, info: &pb.SlaveInfo{Id: "t"}, logger: logger.NewEmptyLogger()}
	_, err := s.listenWithRetry(context.Background())
	require.Error(t, err)
	assert.Equal(t, 1, calls, "权限不足等错误不应重试")
}

// TestApplyDistributedConcurrencyRendezvous 集合点人数按并发份额分到节点，至少 1 人，不改动调用方的配置
func TestApplyDistributedConcurrencyRendezvous(t *testing.T) {
	shared := &config.RendezvousConfig{Size: 50, Timeout: 5 * time.Second}
	apis := []config.APIConfig{{Name: "buy", Rendezvous: shared}, {Name: "browse"}}

	cfg := &config.Config{Concurrency: 50, APIs: apis}
	applyDistributedConcurrency(cfg, 30)
	assert.Equal(t, 30, cfg.APIs[0].Rendezvous.Size)
	assert.Equal(t, 5*time.Second, cfg.APIs[0].Rendezvous.Timeout)
	assert.Nil(t, cfg.APIs[1].Rendezvous)
	assert.Equal(t, 50, shared.Size, "共享的集合点配置不能被改写")
	assert.Same(t, shared, apis[0].Rendezvous, "调用方的接口切片不能被改写")

	tiny := &config.Config{Concurrency: 1000, APIs: []config.APIConfig{{Name: "buy", Rendezvous: &config.RendezvousConfig{Size: 2}}}}
	applyDistributedConcurrency(tiny, 10)
	assert.Equal(t, 1, tiny.APIs[0].Rendezvous.Size)
}
