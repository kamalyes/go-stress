/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\goal.go
 * @Description: 目标闸门判定：把达标线结果收敛为 met / unmet / skipped 三态，供任务、会话与报告统一口径
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"fmt"
	"strconv"
	"strings"
)

// GoalStatus 目标判定状态
//
// [EN] Goal gate status.
type GoalStatus string

const (
	// GoalStatusMet 全部目标项达成 | [EN] every criterion is met
	GoalStatusMet GoalStatus = "met"
	// GoalStatusUnmet 存在未达成的目标项 | [EN] at least one criterion is unmet
	GoalStatusUnmet GoalStatus = "unmet"
	// GoalStatusSkipped 未配置目标项，不做判定 | [EN] no criteria configured, gate skipped
	GoalStatusSkipped GoalStatus = "skipped"
)

// GoalResult 目标闸门判定结果
//
// 与 ThresholdResult 复用同一套表达式与评估结果：目标不是另一套指标口径，
// 而是「这些达标线是否全部达成」的结论
//
// [EN] Goal gate result. It reuses ThresholdResult so the goal never becomes a second metric dialect.
type GoalResult struct {
	Status   GoalStatus        `json:"status"`             // met / unmet / skipped
	Summary  string            `json:"summary,omitempty"`  // 人类可读结论 | [EN] human readable summary
	Criteria []ThresholdResult `json:"criteria,omitempty"` // 逐条目标项结果 | [EN] per-criterion results
}

// BuildGoalResult 由达标线结果构建目标判定
//
// 没有目标项时返回 skipped 而不是 met：没配目标不等于目标达成，
// 否则「空跑也是绿的」会误导使用方
//
// [EN] Builds a goal result from threshold results. Empty criteria yield skipped rather than met.
func BuildGoalResult(criteria []ThresholdResult) *GoalResult {
	result := &GoalResult{Status: GoalStatusSkipped, Criteria: criteria}
	if len(criteria) == 0 {
		result.Summary = "未配置目标标准"
		return result
	}
	failed := FailedThresholds(criteria)
	if len(failed) == 0 {
		result.Status = GoalStatusMet
		result.Summary = fmt.Sprintf("全部 %d 项目标达成", len(criteria))
		return result
	}
	result.Status = GoalStatusUnmet
	result.Summary = fmt.Sprintf("%d/%d 项目标未达成", len(failed), len(criteria))
	return result
}

// Passed 目标是否未被判定为未达成
//
// skipped 视为通过：未配置目标的运行不应被门禁拦住
//
// [EN] Reports whether the gate is not unmet; skipped counts as passed.
func (g *GoalResult) Passed() bool {
	if g == nil {
		return true
	}
	return g.Status != GoalStatusUnmet
}

// ValidateThresholdCondition 校验指标与达标线表达式是否可解析
//
// 供配置校验与计划目标编辑使用：写错表达式在保存阶段就报错，而不是跑完才发现判红
//
// [EN] Validates a metric/expression pair so typos are caught at save time instead of after a run.
func ValidateThresholdCondition(metric, expr string) error {
	cond := strings.TrimSpace(expr)
	m := thresholdExpr.FindStringSubmatch(cond)
	if m == nil {
		return fmt.Errorf("达标线表达式格式非法: %s（示例 p(95)<300）", expr)
	}
	// 只校验指标写法与子项是否受支持：按接口拆分的指标在跑之前还没有数据，不能因此被判非法
	base, key, value, selErr := parseThresholdSelector(metric)
	if selErr != nil {
		return fmt.Errorf("达标线指标写法非法: %s（%v）", metric, selErr)
	}
	switch key {
	case selectorMetric:
		if err := validateServerSpec(m[1]); err != nil {
			return fmt.Errorf("不支持的指标或子指标: %s %s（%v）", metric, m[1], err)
		}
	case selectorAPI:
		if _, err := apiMetricValue(base, m[1], &APIStat{Name: value}); err != nil {
			return fmt.Errorf("不支持的指标或子指标: %s %s（%v）", metric, m[1], err)
		}
	default:
		if err := validateMetricSpec(base, m[1]); err != nil {
			return fmt.Errorf("不支持的指标或子指标: %s %s（%v）", metric, m[1], err)
		}
	}
	if _, err := strconv.ParseFloat(m[3], 64); err != nil {
		return fmt.Errorf("达标线阈值非法: %s", m[3])
	}
	return nil
}
