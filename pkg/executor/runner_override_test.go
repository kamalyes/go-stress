/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\pkg\executor\runner_override_test.go
 * @Description: 命令行覆盖与分阶段负载的优先级校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
)

func stagedConfig() *config.Config {
	return &config.Config{
		Concurrency: 10,
		Duration:    900 * time.Second,
		Advanced: &config.AdvancedConfig{Stages: []config.Stage{
			{Duration: 300 * time.Second, TargetQPS: 200},
			{Duration: 300 * time.Second, TargetQPS: 500},
		}},
	}
}

func TestApplyStagesDefaultUsesStagesTotal(t *testing.T) {
	cfg := stagedConfig()
	applyOverrides(cfg, RunOptions{})
	applyStages(cfg, RunOptions{})
	if cfg.Duration != 600*time.Second || cfg.Requests != 0 {
		t.Fatalf("默认应按 stages 折算总时长: duration=%v requests=%d", cfg.Duration, cfg.Requests)
	}
	if len(cfg.Advanced.Stages) != 2 {
		t.Fatalf("默认应保留 stages: %+v", cfg.Advanced.Stages)
	}
}

func TestApplyStagesExplicitDurationWins(t *testing.T) {
	cfg := stagedConfig()
	opts := RunOptions{Duration: 5 * time.Second}
	applyOverrides(cfg, opts)
	applyStages(cfg, opts)
	if cfg.Duration != 5*time.Second || cfg.Requests != 0 {
		t.Fatalf("显式 -duration 应生效: duration=%v requests=%d", cfg.Duration, cfg.Requests)
	}
	if len(cfg.Advanced.Stages) != 2 {
		t.Fatalf("显式 -duration 应保留 stages 供限速: %+v", cfg.Advanced.Stages)
	}
}

func TestApplyStagesExplicitRequestsWins(t *testing.T) {
	cfg := stagedConfig()
	opts := RunOptions{Requests: 5}
	applyOverrides(cfg, opts)
	applyStages(cfg, opts)
	if cfg.Requests != 5 || cfg.Duration != 0 {
		t.Fatalf("显式 -n 应生效: duration=%v requests=%d", cfg.Duration, cfg.Requests)
	}
	if len(cfg.Advanced.Stages) != 0 {
		t.Fatalf("请求数模式应清空 stages: %+v", cfg.Advanced.Stages)
	}
}

func TestApplyStagesOnlyStagesConfigDerivesDuration(t *testing.T) {
	cfg := &config.Config{
		Concurrency: 10,
		Advanced: &config.AdvancedConfig{Stages: []config.Stage{
			{Duration: 30 * time.Second, TargetQPS: 100},
			{Duration: 60 * time.Second, TargetQPS: 200},
		}},
	}
	applyOverrides(cfg, RunOptions{})
	applyStages(cfg, RunOptions{})
	if cfg.Duration != 90*time.Second || cfg.Requests != 0 {
		t.Fatalf("仅 stages 配置应折算总时长: duration=%v requests=%d", cfg.Duration, cfg.Requests)
	}
}

func TestApplyOverridesRequestsClearsDuration(t *testing.T) {
	cfg := &config.Config{Concurrency: 10, Duration: time.Minute}
	applyOverrides(cfg, RunOptions{Requests: 20})
	if cfg.Requests != 20 || cfg.Duration != 0 {
		t.Fatalf("请求数覆盖应清掉时长: duration=%v requests=%d", cfg.Duration, cfg.Requests)
	}
}

func TestApplyOverridesDisablesRealtimeOnSlave(t *testing.T) {
	cfg := &config.Config{Advanced: &config.AdvancedConfig{RealtimePort: 8088}}
	applyOverrides(cfg, RunOptions{IsDistributed: true})
	if cfg.Advanced == nil || !cfg.Advanced.DisableRealtime {
		t.Fatalf("分布式 Slave 应关闭本地实时报告服务: %+v", cfg.Advanced)
	}
	if cfg.Advanced.RealtimePort != 8088 {
		t.Fatalf("关闭实时报告不应改写端口配置: %+v", cfg.Advanced)
	}

	standalone := &config.Config{}
	applyOverrides(standalone, RunOptions{})
	if standalone.Advanced != nil && standalone.Advanced.DisableRealtime {
		t.Fatalf("独立模式不应关闭实时报告服务: %+v", standalone.Advanced)
	}
}
