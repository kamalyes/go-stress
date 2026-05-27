/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\core\plan\goal_test.go
 * @Description: 计划目标闸门：校验、达标线合并与判定落库
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"testing"

	"github.com/kamalyes/go-stress/internal/config"
)

// TestPlanGoalNormalizeAndPersist 目标校验通过后随计划持久化，并清空历史判定
func TestPlanGoalNormalizeAndPersist(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())
	p, err := store.Create(&Plan{
		Name:    "带目标的计划",
		Enabled: true,
		Stages:  []PlanStage{{Name: "阶段一", Cases: ids[:1]}},
		Trigger: PlanTrigger{Mode: planTriggerManual},
		Goal: &PlanGoal{
			Description: "验收标准",
			Criteria: map[string][]string{
				"http_req_duration": {" p(95)<300 "},
				"http_req_failed":   {"rate<0.01"},
			},
			Status:  "unmet",
			Summary: "旧结论",
		},
	})
	if err != nil {
		t.Fatalf("新建带目标计划失败: %v", err)
	}
	if p.Goal == nil {
		t.Fatal("目标未持久化")
	}
	if p.Goal.Status != "" || p.Goal.Summary != "" || p.Goal.EvaluatedAt != nil {
		t.Fatalf("新建计划应清空历史判定: %+v", p.Goal)
	}
	if got := p.Goal.Criteria["http_req_duration"][0]; got != "p(95)<300" {
		t.Fatalf("表达式未去除空白: %q", got)
	}

	reloaded, ok := store.Get(p.ID)
	if !ok || reloaded.Goal == nil || len(reloaded.Goal.Criteria) != 2 {
		t.Fatalf("重新读取后目标丢失: %+v", reloaded)
	}
}

// TestPlanGoalRejectInvalidExpr 非法表达式在保存阶段就报错
func TestPlanGoalRejectInvalidExpr(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())
	_, err := store.Create(&Plan{
		Name:    "非法目标",
		Enabled: true,
		Stages:  []PlanStage{{Name: "阶段一", Cases: ids[:1]}},
		Trigger: PlanTrigger{Mode: planTriggerManual},
		Goal: &PlanGoal{
			Criteria: map[string][]string{"http_req_duration": {"p95 小于 300"}},
		},
	})
	if err == nil {
		t.Fatal("非法表达式应被拒绝")
	}
}

// TestPlanGoalEmptyCriteriaClearsGoal 只有空白标准时视为未配置目标
func TestPlanGoalEmptyCriteriaClearsGoal(t *testing.T) {
	p := &Plan{Goal: &PlanGoal{Criteria: map[string][]string{"http_req_duration": {"  "}}}}
	if err := normalizePlanGoal(p); err != nil {
		t.Fatalf("空标准不应报错: %v", err)
	}
	if p.Goal != nil {
		t.Fatalf("空标准应清空目标: %+v", p.Goal)
	}
}

// TestMergePlanGoalCriteria 目标并入用例达标线且不覆盖原有用例阈值
func TestMergePlanGoalCriteria(t *testing.T) {
	cfg := &config.Config{Thresholds: map[string][]string{"http_req_failed": {"rate<0.05"}}}
	mergePlanGoalCriteria(cfg, &PlanGoal{Criteria: map[string][]string{
		"http_req_failed":   {"rate<0.01"},
		"http_req_duration": {"p(95)<300"},
	}})
	if len(cfg.Thresholds["http_req_failed"]) != 2 {
		t.Fatalf("同指标表达式应追加: %+v", cfg.Thresholds)
	}
	if len(cfg.Thresholds["http_req_duration"]) != 1 {
		t.Fatalf("新指标表达式应写入: %+v", cfg.Thresholds)
	}

	mergePlanGoalCriteria(nil, &PlanGoal{Criteria: map[string][]string{"http_req_failed": {"rate<0.01"}}})
	mergePlanGoalCriteria(cfg, nil)
}

// TestApplyGoalVerdict 执行结果写入三态判定
func TestApplyGoalVerdict(t *testing.T) {
	goalPlan := func() *Plan {
		return &Plan{Goal: &PlanGoal{Criteria: map[string][]string{"http_req_failed": {"rate<0.01"}}}}
	}

	met := goalPlan()
	applyGoalVerdict(met, false, false)
	if met.Goal.Status != "met" || met.Goal.EvaluatedAt == nil {
		t.Fatalf("成功执行应判 met: %+v", met.Goal)
	}

	unmet := goalPlan()
	applyGoalVerdict(unmet, true, false)
	if unmet.Goal.Status != "unmet" {
		t.Fatalf("失败执行应判 unmet: %+v", unmet.Goal)
	}

	stopped := goalPlan()
	applyGoalVerdict(stopped, false, true)
	if stopped.Goal.Status != "unmet" {
		t.Fatalf("被停止的计划应判 unmet: %+v", stopped.Goal)
	}

	noGoal := &Plan{}
	applyGoalVerdict(noGoal, false, false)
	if noGoal.Goal != nil {
		t.Fatal("未配置目标不应写入判定")
	}
}
