/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\internal\config\override.go
 * @Description: 用例配置覆盖：计划阶段与用例试跑统一走同一套并发/时长/请求数覆盖逻辑
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import "time"

// ApplyStageOverride 应用计划阶段或用例试跑对用例配置的覆盖
//
// 覆盖时长或请求数时，用例自身的 advanced.stages 与新负载形态互斥：
//   - 请求数模式：清空 stages，否则执行器会把 stages 折算成时长并清掉请求数
//   - 时长模式：把 stages 截断或延长到指定时长，保留限速曲线且总时长与覆盖一致
//
// 并发覆盖与时长/请求数相互独立，三者都为 0 时保持用例原配置不变
//
// [EN] Applies plan-stage or case-run overrides. Duration/requests replace the case's staged ramp:
// requests clears stages; duration fits stages to the requested duration so rate limiting is kept.
func ApplyStageOverride(cfg *Config, concurrency uint64, durationSeconds int, requests uint64) {
	if cfg == nil {
		return
	}
	if concurrency > 0 {
		cfg.Concurrency = concurrency
	}
	switch {
	case requests > 0:
		// 请求数优先于时长，与计划阶段「请求数覆盖」提示保持一致
		// [EN] Requests take precedence over duration, matching the plan stage hint.
		cfg.Requests = requests
		cfg.Duration = 0
		if cfg.Advanced != nil {
			cfg.Advanced.Stages = nil
		}
	case durationSeconds > 0:
		duration := time.Duration(durationSeconds) * time.Second
		cfg.Duration = duration
		cfg.Requests = 0
		if cfg.Advanced != nil && len(cfg.Advanced.Stages) > 0 {
			cfg.Advanced.Stages = fitStagesToDuration(cfg.Advanced.Stages, duration)
		}
	}
}

// fitStagesToDuration 把分阶段限速曲线拟合到指定总时长
//
// 超过目标时长的阶段直接丢弃，跨越边界的阶段截断到剩余时长；
// 目标时长比原曲线更长时延长最后一个阶段，保证执行器折算出的总时长与覆盖值一致
//
// [EN] Fits a staged rate-limit curve to the requested total duration: drops stages past the
// boundary, truncates the crossing stage, or extends the last stage when more time is requested.
func fitStagesToDuration(stages []Stage, target time.Duration) []Stage {
	if target <= 0 || len(stages) == 0 {
		return stages
	}
	out := make([]Stage, 0, len(stages))
	var used time.Duration
	for _, stage := range stages {
		if used >= target {
			break
		}
		// 与 StagesDuration 口径一致：缺少时长或目标 QPS 的阶段执行器会忽略
		// [EN] Same validity rule as StagesDuration: stages without duration or target QPS are ignored.
		if stage.Duration <= 0 || stage.TargetQPS <= 0 {
			continue
		}
		remaining := target - used
		if stage.Duration > remaining {
			stage.Duration = remaining
		}
		out = append(out, stage)
		used += stage.Duration
	}
	if len(out) == 0 {
		// 原配置没有有效阶段时保持原样，让执行器按原校验给出明确错误
		// [EN] Keep the original invalid stages so validation still reports the real problem.
		return stages
	}
	if used < target {
		out[len(out)-1].Duration += target - used
	}
	return out
}
