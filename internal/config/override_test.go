/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\internal\config\override_test.go
 * @Description: 用例配置覆盖：时长/请求数覆盖与 advanced.stages 的联动
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"
	"time"
)

func TestApplyStageOverrideConcurrencyOnly(t *testing.T) {
	cfg := &Config{
		Concurrency: 100,
		Duration:    900 * time.Second,
		Advanced: &AdvancedConfig{Stages: []Stage{
			{Duration: 300 * time.Second, TargetQPS: 200},
			{Duration: 300 * time.Second, TargetQPS: 500},
		}},
	}
	ApplyStageOverride(cfg, 2, 0, 0)
	if cfg.Concurrency != 2 {
		t.Fatalf("并发覆盖未生效: %d", cfg.Concurrency)
	}
	if cfg.Duration != 900*time.Second || len(cfg.Advanced.Stages) != 2 {
		t.Fatalf("只覆盖并发时不应改动时长/阶梯: duration=%v stages=%d", cfg.Duration, len(cfg.Advanced.Stages))
	}
}

func TestApplyStageOverrideDurationFitsStages(t *testing.T) {
	cfg := &Config{
		Concurrency: 100,
		Duration:    900 * time.Second,
		Requests:    10,
		Advanced: &AdvancedConfig{Stages: []Stage{
			{Duration: 300 * time.Second, TargetQPS: 200},
			{Duration: 300 * time.Second, TargetQPS: 500},
			{Duration: 300 * time.Second, TargetQPS: 1000},
		}},
	}
	ApplyStageOverride(cfg, 2, 5, 0)
	if cfg.Concurrency != 2 || cfg.Duration != 5*time.Second || cfg.Requests != 0 {
		t.Fatalf("时长覆盖结果不符: concurrency=%d duration=%v requests=%d",
			cfg.Concurrency, cfg.Duration, cfg.Requests)
	}
	if len(cfg.Advanced.Stages) != 1 || cfg.Advanced.Stages[0].Duration != 5*time.Second {
		t.Fatalf("stages 未截断到覆盖时长: %+v", cfg.Advanced.Stages)
	}
	if cfg.Advanced.Stages[0].TargetQPS != 200 {
		t.Fatalf("截断后应保留第一段目标 QPS: %+v", cfg.Advanced.Stages[0])
	}
	if got := cfg.Advanced.StagesDuration(); got != 5*time.Second {
		t.Fatalf("执行器折算总时长应与覆盖一致: %v", got)
	}
}

func TestApplyStageOverrideDurationExtendsStages(t *testing.T) {
	cfg := &Config{
		Concurrency: 10,
		Advanced: &AdvancedConfig{Stages: []Stage{
			{Duration: 10 * time.Second, TargetQPS: 100},
			{Duration: 20 * time.Second, TargetQPS: 200},
		}},
	}
	ApplyStageOverride(cfg, 0, 45, 0)
	if cfg.Duration != 45*time.Second {
		t.Fatalf("时长覆盖未生效: %v", cfg.Duration)
	}
	if got := cfg.Advanced.StagesDuration(); got != 45*time.Second {
		t.Fatalf("stages 未延长到覆盖时长: %v", got)
	}
	if len(cfg.Advanced.Stages) != 2 || cfg.Advanced.Stages[1].Duration != 35*time.Second {
		t.Fatalf("应延长最后一个阶段: %+v", cfg.Advanced.Stages)
	}
}

func TestApplyStageOverrideRequestsClearsStages(t *testing.T) {
	cfg := &Config{
		Concurrency: 100,
		Duration:    900 * time.Second,
		Advanced: &AdvancedConfig{Stages: []Stage{
			{Duration: 300 * time.Second, TargetQPS: 200},
		}},
	}
	// 请求数优先于时长
	ApplyStageOverride(cfg, 2, 30, 5)
	if cfg.Requests != 5 || cfg.Duration != 0 {
		t.Fatalf("请求数覆盖结果不符: requests=%d duration=%v", cfg.Requests, cfg.Duration)
	}
	if len(cfg.Advanced.Stages) != 0 {
		t.Fatalf("请求数模式应清空 stages: %+v", cfg.Advanced.Stages)
	}
}

func TestApplyStageOverrideWithoutStages(t *testing.T) {
	cfg := &Config{Concurrency: 10, Duration: time.Minute}
	ApplyStageOverride(cfg, 0, 5, 0)
	if cfg.Duration != 5*time.Second {
		t.Fatalf("无 stages 时覆盖时长未生效: %v", cfg.Duration)
	}
}

func TestStagesDurationIgnoresInvalidStages(t *testing.T) {
	adv := &AdvancedConfig{Stages: []Stage{
		{Duration: 10 * time.Second, TargetQPS: 100},
		{Duration: 20 * time.Second, TargetQPS: 0},
		{Duration: 0, TargetQPS: 500},
	}}
	if got := adv.StagesDuration(); got != 10*time.Second {
		t.Fatalf("应只累计有效阶段: %v", got)
	}
	if got := adv.StagesPeakQPS(); got != 100 {
		t.Fatalf("峰值 QPS 应只统计有效阶段: %v", got)
	}
}

func TestApplyStageOverrideKeepsInvalidStages(t *testing.T) {
	cfg := &Config{Advanced: &AdvancedConfig{Stages: []Stage{{Duration: 0, TargetQPS: 0}}}}
	ApplyStageOverride(cfg, 0, 5, 0)
	if cfg.Duration != 5*time.Second {
		t.Fatalf("覆盖时长未生效: %v", cfg.Duration)
	}
	if len(cfg.Advanced.Stages) != 1 {
		t.Fatalf("无有效阶段时应保留原配置供校验报错: %+v", cfg.Advanced.Stages)
	}
}

func TestApplyStageOverrideDropsInvalidStagesWhenFitting(t *testing.T) {
	cfg := &Config{
		Concurrency: 10,
		Advanced: &AdvancedConfig{Stages: []Stage{
			{Duration: 20 * time.Second, TargetQPS: 0},
			{Duration: 10 * time.Second, TargetQPS: 100},
		}},
	}
	ApplyStageOverride(cfg, 0, 5, 0)
	if len(cfg.Advanced.Stages) != 1 || cfg.Advanced.Stages[0].TargetQPS != 100 {
		t.Fatalf("无效阶段应在拟合时丢弃: %+v", cfg.Advanced.Stages)
	}
	if got := cfg.Advanced.StagesDuration(); got != 5*time.Second {
		t.Fatalf("拟合后总时长应与覆盖一致: %v", got)
	}
}

func TestLoaderAcceptsStagesOnlyConfig(t *testing.T) {
	yaml := `
protocol: http
concurrency: 10
url: https://example.com/ping
advanced:
  stages:
    - { duration: 2m, target_qps: 100 }
    - { duration: 5m, target_qps: 1000 }
`
	cfg, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	if err != nil {
		t.Fatalf("只配置 stages 的用例应可加载: %v", err)
	}
	if got := cfg.Advanced.StagesDuration(); got != 7*time.Minute {
		t.Fatalf("阶段总时长不符: %v", got)
	}
}

func TestLoaderRejectsConfigWithoutRequestsDurationOrStages(t *testing.T) {
	yaml := `
protocol: http
concurrency: 10
url: https://example.com/ping
requests: 0
`
	if _, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml"); err == nil {
		t.Fatal("缺少 requests/duration 且没有 stages 时应报错")
	}
}
