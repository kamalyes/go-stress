/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\config\scenario.go
 * @Description: 多场景：一份配置里并行跑几种独立控速的流量
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// ScenarioConfig 一个场景：一组接口 + 独立的并发、速率与起止时间
//
// [EN] One scenario: a set of APIs with its own concurrency, rate and timing.
type ScenarioConfig struct {
	// Name 场景名，报告里按它分行 | [EN] scenario name
	Name string `json:"name" yaml:"name"`
	// APIs 场景包含的接口名（apis[].name）；同一接口只能属于一个场景 | [EN] API names owned by this scenario
	APIs []string `json:"apis" yaml:"apis"`
	// Concurrency 并发数 | [EN] concurrency
	Concurrency uint64 `json:"concurrency" yaml:"concurrency"`
	// TargetQPS 固定到达率，0 表示不限速 | [EN] fixed arrival rate, 0 = unlimited
	TargetQPS float64 `json:"target_qps,omitempty" yaml:"target_qps,omitempty"`
	// Stages 分阶段到达率，优先于 TargetQPS | [EN] staged arrival rate, takes precedence over TargetQPS
	Stages []Stage `json:"stages,omitempty" yaml:"stages,omitempty"`
	// RampUp 并发爬升时长 | [EN] concurrency ramp-up
	RampUp time.Duration `json:"ramp_up,omitempty" yaml:"ramp_up,omitempty"`
	// StartTime 起压后多久开始，默认 0 | [EN] delay after the run starts
	StartTime time.Duration `json:"start_time,omitempty" yaml:"start_time,omitempty"`
	// Duration 持续多久；不写时取阶段之和，再不写则跑到整轮结束 | [EN] how long it runs
	Duration time.Duration `json:"duration,omitempty" yaml:"duration,omitempty"`
}

// PeakQPS 场景的峰值目标速率：分阶段取最高阶段，否则取固定速率
func (s ScenarioConfig) PeakQPS() float64 {
	if len(s.Stages) > 0 {
		return (&AdvancedConfig{Stages: s.Stages}).StagesPeakQPS()
	}
	return s.TargetQPS
}

// ApplyScenarios 校验场景并把整轮的并发、时长落到顶层
//
// 顶层并发取各场景之和（分布式按它切分节点份额），时长取最晚结束的场景；
// 各场景未写的时长在这里定下来并写回，下发给节点的配置不必再推导一遍
func (c *Config) ApplyScenarios() error {
	if len(c.Scenarios) == 0 {
		return nil
	}
	if len(c.APIs) == 0 {
		return fmt.Errorf("scenarios 需要配合 apis 使用：每个场景按接口名挑选自己的接口")
	}
	if c.Advanced != nil && (c.Advanced.TargetQPS > 0 || len(c.Advanced.Stages) > 0 || c.Advanced.RampUp > 0) {
		return fmt.Errorf("配置了 scenarios 时，target_qps / stages / ramp_up 请写在各场景里，不要写在 advanced")
	}
	known := make(map[string]bool, len(c.APIs))
	for _, api := range c.APIs {
		known[api.Name] = true
	}
	owner := make(map[string]string, len(c.APIs))
	names := make(map[string]bool, len(c.Scenarios))
	var total uint64
	var end time.Duration
	for i := range c.Scenarios {
		s := &c.Scenarios[i]
		s.Name = strings.TrimSpace(s.Name)
		if s.Name == "" {
			s.Name = fmt.Sprintf("scenario-%d", i+1)
		}
		if names[s.Name] {
			return fmt.Errorf("场景名重复: %s", s.Name)
		}
		names[s.Name] = true
		if s.Concurrency == 0 {
			return fmt.Errorf("场景 %s 的并发数必须大于 0", s.Name)
		}
		if s.TargetQPS < 0 || s.StartTime < 0 || s.Duration < 0 {
			return fmt.Errorf("场景 %s 的 target_qps / start_time / duration 不能为负数", s.Name)
		}
		if len(s.Stages) > 0 && s.PeakQPS() <= 0 {
			return fmt.Errorf("场景 %s 的 stages 中没有任何有效阶段（每个阶段都需要 duration > 0 且 target_qps > 0）", s.Name)
		}
		if len(s.APIs) == 0 {
			return fmt.Errorf("场景 %s 没有指定接口（apis 写接口名）", s.Name)
		}
		for _, name := range s.APIs {
			if !known[name] {
				return fmt.Errorf("场景 %s 引用了不存在的接口: %s", s.Name, name)
			}
			if prev, ok := owner[name]; ok {
				return fmt.Errorf("接口 %s 同时属于场景 %s 和 %s：每个接口只能属于一个场景，报告才能按场景分清", name, prev, s.Name)
			}
			owner[name] = s.Name
		}
		if s.Duration == 0 {
			s.Duration = (&AdvancedConfig{Stages: s.Stages}).StagesDuration()
		}
		if s.Duration == 0 {
			if c.Duration <= s.StartTime {
				return fmt.Errorf("场景 %s 没有时长：写 duration、stages，或给整轮写 duration", s.Name)
			}
			s.Duration = c.Duration - s.StartTime
		}
		total += s.Concurrency
		end = max(end, s.StartTime+s.Duration)
	}
	// 依赖只能在场景内部：跨场景的依赖链两边各自控速，提取的变量对不上
	for _, api := range c.APIs {
		for _, dep := range api.DependsOn {
			if owner[api.Name] != owner[dep] {
				return fmt.Errorf("接口 %s 依赖的 %s 不在同一个场景里", api.Name, dep)
			}
		}
	}
	c.Concurrency = total
	c.Duration = end
	c.Requests = 0
	return nil
}

// ScenarioAPIs 场景包含的接口配置，按 apis 里的原始顺序
func (c *Config) ScenarioAPIs(s ScenarioConfig) []APIConfig {
	want := make(map[string]bool, len(s.APIs))
	for _, name := range s.APIs {
		want[name] = true
	}
	out := make([]APIConfig, 0, len(s.APIs))
	for _, api := range c.APIs {
		if want[api.Name] {
			out = append(out, api)
		}
	}
	return out
}

// ScenarioSpecs 转成报告用的场景口径
func (c *Config) ScenarioSpecs() []statistics.ScenarioSpec {
	if c == nil || len(c.Scenarios) == 0 {
		return nil
	}
	out := make([]statistics.ScenarioSpec, 0, len(c.Scenarios))
	for _, s := range c.Scenarios {
		out = append(out, statistics.ScenarioSpec{
			Name: s.Name, APIs: s.APIs, Concurrency: s.Concurrency,
			PeakQPS: s.PeakQPS(), Staged: len(s.Stages) > 0,
			StartSec: s.StartTime.Seconds(), DurationSec: s.Duration.Seconds(),
		})
	}
	return out
}
