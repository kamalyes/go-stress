/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\statistics\scenarios.go
 * @Description: 多场景报告：按场景汇总请求、失败与实际速率，对照各自的目标速率
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import "math"

// ScenarioSpec 一个场景的配置口径（由配置层转换而来）
type ScenarioSpec struct {
	Name        string
	APIs        []string
	Concurrency uint64
	PeakQPS     float64 // 峰值目标速率，0 表示不限速
	Staged      bool    // 是否分阶段控速
	StartSec    float64 // 起压后第几秒开始
	DurationSec float64 // 计划持续秒数
}

// ScenarioResult 一个场景的结果
//
// 请求、失败按场景内各接口精确相加；延迟只给最慢接口的 P95 并点名接口，
// 不拿几个接口的分位数去估算合并分位数（那样得出的数不准）
//
// [EN] Per-scenario outcome summed exactly from its APIs' statistics.
type ScenarioResult struct {
	Name        string   `json:"name"`
	APIs        []string `json:"apis"`
	Concurrency uint64   `json:"concurrency"`
	TargetQPS   float64  `json:"target_qps,omitempty"` // 峰值目标速率
	Staged      bool     `json:"staged,omitempty"`
	StartSec    float64  `json:"start_sec"`
	ActiveSec   float64  `json:"active_sec"` // 实际施压秒数：计划时长被整轮提前结束截短时取实际
	Requests    uint64   `json:"requests"`
	Failed      uint64   `json:"failed"`
	ErrPct      float64  `json:"err_pct"`
	QPS         float64  `json:"qps"` // 请求数 ÷ 实际施压秒数
	// Achieved 固定速率场景的达成率（实际 ÷ 目标，%）；分阶段与不限速时为 0
	Achieved  float64 `json:"achieved,omitempty"`
	SlowAPI   string  `json:"slow_api,omitempty"` // P95 最高的接口
	SlowP95Ms float64 `json:"slow_p95_ms,omitempty"`
}

// BuildScenarioResults 按场景汇总接口统计；elapsedSec 为整轮实际时长
func BuildScenarioResults(specs []ScenarioSpec, apis []APIStat, elapsedSec float64) []ScenarioResult {
	if len(specs) == 0 {
		return nil
	}
	byName := make(map[string]*APIStat, len(apis))
	for i := range apis {
		byName[apis[i].Name] = &apis[i]
	}
	out := make([]ScenarioResult, 0, len(specs))
	for _, sp := range specs {
		r := ScenarioResult{
			Name: sp.Name, APIs: sp.APIs, Concurrency: sp.Concurrency,
			TargetQPS: sp.PeakQPS, Staged: sp.Staged, StartSec: sp.StartSec,
		}
		r.ActiveSec = math.Max(0, math.Min(sp.StartSec+sp.DurationSec, elapsedSec)-sp.StartSec)
		for _, name := range sp.APIs {
			st := byName[name]
			if st == nil {
				continue
			}
			r.Requests += st.Requests
			r.Failed += st.Failed
			if st.Requests > 0 && st.P95Ms > r.SlowP95Ms {
				r.SlowAPI, r.SlowP95Ms = st.Name, st.P95Ms
			}
		}
		if r.Requests > 0 {
			r.ErrPct = float64(r.Failed) / float64(r.Requests) * 100
		}
		if r.ActiveSec > 0 {
			r.QPS = float64(r.Requests) / r.ActiveSec
		}
		if !sp.Staged && sp.PeakQPS > 0 {
			r.Achieved = r.QPS / sp.PeakQPS * 100
		}
		out = append(out, r)
	}
	return out
}
