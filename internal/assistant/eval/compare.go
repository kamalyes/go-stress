/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\eval\compare.go
 * @Description: 评测 A/B 对比：模型、提示词或工具变更前后的逐场景得分与回归清单
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package eval

import (
	"fmt"
	"strings"
)

// 对比状态
//
// [EN] Comparison statuses.
const (
	StatusImproved  = "improved"
	StatusRegressed = "regressed"
	StatusSame      = "same"
	StatusAdded     = "added"
	StatusRemoved   = "removed"
)

// ScenarioDelta 单场景前后对比
type ScenarioDelta struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Category        string `json:"category"`
	BaselineScore   int    `json:"baseline_score"`
	CandidateScore  int    `json:"candidate_score"`
	MaxScore        int    `json:"max_score"`
	BaselinePassed  bool   `json:"baseline_passed"`
	CandidatePassed bool   `json:"candidate_passed"`
	ScoreDelta      int    `json:"score_delta"`
	Status          string `json:"status"`
}

// Comparison 两次评测的对比结果
type Comparison struct {
	BaselineID        string          `json:"baseline_id"`
	CandidateID       string          `json:"candidate_id"`
	BaselineModel     string          `json:"baseline_model,omitempty"`
	CandidateModel    string          `json:"candidate_model,omitempty"`
	PromptChanged     bool            `json:"prompt_changed"`
	ToolsChanged      bool            `json:"tools_changed"`
	BaselinePassRate  float64         `json:"baseline_pass_rate"`
	CandidatePassRate float64         `json:"candidate_pass_rate"`
	PassRateDelta     float64         `json:"pass_rate_delta"`
	BaselineScore     int             `json:"baseline_score"`
	CandidateScore    int             `json:"candidate_score"`
	ScoreDelta        int             `json:"score_delta"`
	Deltas            []ScenarioDelta `json:"deltas"`
	Regressions       []string        `json:"regressions,omitempty"`
	Improvements      []string        `json:"improvements,omitempty"`
}

// Compare 对比基线（baseline）与候选（candidate）两次评测
func Compare(baseline, candidate *Run) Comparison {
	comparison := Comparison{
		BaselineID:        baseline.ID,
		CandidateID:       candidate.ID,
		BaselineModel:     baseline.Model,
		CandidateModel:    candidate.Model,
		PromptChanged:     baseline.PromptVersion != candidate.PromptVersion,
		ToolsChanged:      baseline.ToolSetVersion != candidate.ToolSetVersion,
		BaselinePassRate:  baseline.PassRate,
		CandidatePassRate: candidate.PassRate,
		PassRateDelta:     candidate.PassRate - baseline.PassRate,
		BaselineScore:     baseline.TotalScore,
		CandidateScore:    candidate.TotalScore,
		ScoreDelta:        candidate.TotalScore - baseline.TotalScore,
	}
	baseMap := make(map[string]ScenarioResult, len(baseline.Results))
	for _, item := range baseline.Results {
		baseMap[item.ID] = item
	}
	seen := make(map[string]bool, len(candidate.Results))
	for _, current := range candidate.Results {
		seen[current.ID] = true
		delta := ScenarioDelta{
			ID:              current.ID,
			Name:            current.Name,
			Category:        current.Category,
			CandidateScore:  current.Score,
			MaxScore:        current.MaxScore,
			CandidatePassed: current.Passed,
		}
		previous, ok := baseMap[current.ID]
		if !ok {
			delta.Status = StatusAdded
			delta.ScoreDelta = current.Score
			comparison.Deltas = append(comparison.Deltas, delta)
			continue
		}
		delta.BaselineScore = previous.Score
		delta.BaselinePassed = previous.Passed
		delta.ScoreDelta = current.Score - previous.Score
		switch {
		case current.Passed && !previous.Passed:
			delta.Status = StatusImproved
			comparison.Improvements = append(comparison.Improvements, current.ID)
		case !current.Passed && previous.Passed:
			delta.Status = StatusRegressed
			comparison.Regressions = append(comparison.Regressions, current.ID)
		case delta.ScoreDelta > 0:
			delta.Status = StatusImproved
			comparison.Improvements = append(comparison.Improvements, current.ID)
		case delta.ScoreDelta < 0:
			delta.Status = StatusRegressed
			comparison.Regressions = append(comparison.Regressions, current.ID)
		default:
			delta.Status = StatusSame
		}
		comparison.Deltas = append(comparison.Deltas, delta)
	}
	for _, previous := range baseline.Results {
		if seen[previous.ID] {
			continue
		}
		comparison.Deltas = append(comparison.Deltas, ScenarioDelta{
			ID:             previous.ID,
			Name:           previous.Name,
			Category:       previous.Category,
			BaselineScore:  previous.Score,
			MaxScore:       previous.MaxScore,
			BaselinePassed: previous.Passed,
			ScoreDelta:     -previous.Score,
			Status:         StatusRemoved,
		})
		comparison.Regressions = append(comparison.Regressions, previous.ID)
	}
	return comparison
}

// RenderMarkdown 渲染对比报告：先给结论，再列逐场景明细
func (c Comparison) RenderMarkdown() string {
	var b strings.Builder
	b.WriteString("# 助手评测 A/B 对比报告\n\n")
	b.WriteString("## 结论\n\n")
	verdict := "持平"
	switch {
	case len(c.Regressions) > 0:
		verdict = "存在回归"
	case c.ScoreDelta > 0 || c.PassRateDelta > 0:
		verdict = "整体提升"
	}
	fmt.Fprintf(&b, "- 结论：**%s**（得分 %d → %d，Δ%+d；通过率 %.1f%% → %.1f%%，Δ%+.1f%%）\n",
		verdict, c.BaselineScore, c.CandidateScore, c.ScoreDelta,
		c.BaselinePassRate, c.CandidatePassRate, c.PassRateDelta)
	fmt.Fprintf(&b, "- 基线：`%s`（模型 %s）\n", c.BaselineID, firstNonEmpty(c.BaselineModel, "—"))
	fmt.Fprintf(&b, "- 候选：`%s`（模型 %s）\n", c.CandidateID, firstNonEmpty(c.CandidateModel, "—"))
	fmt.Fprintf(&b, "- 变更项：提示词%s，工具集%s\n", changedLabel(c.PromptChanged), changedLabel(c.ToolsChanged))
	if len(c.Regressions) > 0 {
		fmt.Fprintf(&b, "- 回归场景：%s\n", strings.Join(c.Regressions, ", "))
	}
	if len(c.Improvements) > 0 {
		fmt.Fprintf(&b, "- 提升场景：%s\n", strings.Join(c.Improvements, ", "))
	}
	b.WriteString("\n## 逐场景明细\n\n")
	b.WriteString("| 场景 | 分类 | 基线得分 | 候选得分 | 变化 | 基线通过 | 候选通过 | 状态 |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|\n")
	for _, delta := range c.Deltas {
		fmt.Fprintf(&b, "| %s (%s) | %s | %d/%d | %d/%d | %+d | %s | %s | %s |\n",
			delta.Name, delta.ID, delta.Category,
			delta.BaselineScore, delta.MaxScore, delta.CandidateScore, delta.MaxScore,
			delta.ScoreDelta, passLabel(delta.BaselinePassed), passLabel(delta.CandidatePassed), delta.Status)
	}
	return b.String()
}

// changedLabel 是否变更的可读文案
func changedLabel(changed bool) string {
	if changed {
		return "有变更"
	}
	return "无变更"
}

// passLabel 通过状态文案
func passLabel(passed bool) string {
	if passed {
		return "通过"
	}
	return "未通过"
}

// firstNonEmpty 取第一个非空字符串
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
