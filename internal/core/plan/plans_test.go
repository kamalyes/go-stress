/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\distributed\master\plans_test.go
 * @Description: 计划库：落盘、校验与按阶段顺序执行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/core/testcase"
)

const testCaseConfig = `protocol: http
host: https://example.com
concurrency: 2
requests: 1
script:
  engine: lua
  file: ../../scripts/sign.lua
apis:
  - name: ping
    path: /ping
    method: GET
`

// newPlanTestStore 构造一份带真实用例的计划库
func newPlanTestStore(t *testing.T, dir string) (*PlanStore, []string) {
	t.Helper()
	cases := testcase.NewStore(t.TempDir(), logger.NewEmptyLogger())
	var ids []string
	for _, name := range []string{"a", "b", "c"} {
		c, err := cases.Create(&consolepb.CreateCaseRequest{Name: name, Content: testCaseConfig})
		if err != nil {
			t.Fatalf("新建用例失败: %v", err)
		}
		ids = append(ids, c.GetCase().GetId())
	}
	return NewPlanStore(dir, cases, logger.NewEmptyLogger()), ids
}

// TestPlanStoreCRUD 计划新建、更新、读取与删除
func TestPlanStoreCRUD(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())

	p, err := store.Create(&Plan{
		Name:    "冒烟",
		Enabled: true,
		Stages: []PlanStage{
			{Name: "阶段一", Cases: ids[:2]},
			{Name: "阶段二", Cases: ids[2:]},
		},
		Trigger: PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 60},
	})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}
	if p.ID == "" || p.Trigger.Mode != planTriggerInterval {
		t.Fatalf("计划字段未补齐: %+v", p)
	}

	updated, err := store.Update(p.ID, &Plan{
		Name:    "冒烟-改",
		Enabled: false,
		Stages:  []PlanStage{{Name: "合并", Cases: ids}},
		Trigger: PlanTrigger{Mode: planTriggerManual},
	})
	if err != nil {
		t.Fatalf("更新计划失败: %v", err)
	}
	if updated.Name != "冒烟-改" || len(updated.Stages) != 1 || updated.Trigger.IntervalSeconds != 0 {
		t.Fatalf("计划未按预期更新: %+v", updated)
	}

	if err := store.Delete(p.ID); err != nil {
		t.Fatalf("删除计划失败: %v", err)
	}
	if _, ok := store.Get(p.ID); ok {
		t.Fatal("删除后仍能查到计划")
	}
}

// TestPlanStoreValidate 校验：引用不存在的用例、空阶段、非法触发方式都要拒绝
func TestPlanStoreValidate(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())

	cases := []struct {
		name string
		plan *Plan
	}{
		{"名称为空", &Plan{Stages: []PlanStage{{Cases: ids[:1]}}}},
		{"没有阶段", &Plan{Name: "空计划"}},
		{"阶段没有用例", &Plan{Name: "空阶段", Stages: []PlanStage{{Name: "s"}}}},
		{"用例不存在", &Plan{Name: "坏引用", Stages: []PlanStage{{Cases: []string{"case_missing"}}}}},
		{"触发方式非法", &Plan{Name: "坏触发", Stages: []PlanStage{{Cases: ids[:1]}}, Trigger: PlanTrigger{Mode: "yearly"}}},
		{"间隔过小", &Plan{Name: "太频繁", Stages: []PlanStage{{Cases: ids[:1]}}, Trigger: PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 1}}},
	}
	for _, tc := range cases {
		if _, err := store.Create(tc.plan); err == nil {
			t.Fatalf("应当校验失败: %s", tc.name)
		}
	}

	// 阶段名为空时自动补默认名，用例去重后仍可创建
	p, err := store.Create(&Plan{
		Name:   "默认阶段名",
		Stages: []PlanStage{{Cases: []string{ids[0], ids[0]}}},
	})
	if err != nil {
		t.Fatalf("合法计划创建失败: %v", err)
	}
	if p.ExecutionMode != planExecSequential {
		t.Fatalf("默认应按阶段串行执行: %s", p.ExecutionMode)
	}

	// 环境 / 执行方式 / 节点选择：清洗后保存，指定节点优先于区域
	configured, err := store.Create(&Plan{
		Name:          "带执行配置",
		Environment:   " staging ",
		ExecutionMode: "parallel",
		SlaveIDs:      []string{"slave-1", " slave-1 ", "slave-2"},
		SlaveRegion:   "east",
		Stages:        []PlanStage{{Cases: ids[:1]}},
	})
	if err != nil {
		t.Fatalf("带执行配置的计划创建失败: %v", err)
	}
	if configured.Environment != "staging" || configured.ExecutionMode != planExecParallel {
		t.Fatalf("环境或执行方式未生效: %+v", configured)
	}
	if len(configured.SlaveIDs) != 2 || configured.SlaveRegion != "" {
		t.Fatalf("节点选择未清洗: %+v", configured)
	}
	if _, err := store.Create(&Plan{
		Name:          "坏执行方式",
		ExecutionMode: "random",
		Stages:        []PlanStage{{Cases: ids[:1]}},
	}); err == nil {
		t.Fatal("非法执行方式应当报错")
	}
	if p.Stages[0].Name == "" || len(p.Stages[0].Cases) != 1 {
		t.Fatalf("阶段未规范化: %+v", p.Stages[0])
	}
}

// TestPlanStoreCronTrigger cron 触发：表达式合法才保存，并能算出下次运行时间
func TestPlanStoreCronTrigger(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())

	plan, err := store.Create(&Plan{
		Name:    "每天两点",
		Enabled: true,
		Stages:  []PlanStage{{Name: "全量", Cases: ids[:1]}},
		Trigger: PlanTrigger{Mode: planTriggerCron, Cron: "0 2 * * *", IntervalSeconds: 600},
	})
	if err != nil {
		t.Fatalf("cron 计划创建失败: %v", err)
	}
	if plan.Trigger.Mode != planTriggerCron || plan.Trigger.Cron != "0 2 * * *" {
		t.Fatalf("cron 触发未按预期保存: %+v", plan.Trigger)
	}
	// 两种触发方式互斥：cron 模式不应残留 interval 秒数
	if plan.Trigger.IntervalSeconds != 0 {
		t.Fatalf("cron 模式不应保留 interval_seconds: %+v", plan.Trigger)
	}

	got, ok := store.Get(plan.ID)
	if !ok || got.NextRunAt.IsZero() {
		t.Fatalf("cron 计划应能算出下次运行时间: %+v", got)
	}
	if got.NextRunAt.Minute() != 0 || got.NextRunAt.Hour() != 2 {
		t.Fatalf("下次运行时间应为 02:00，实际 %v", got.NextRunAt)
	}

	bad := []string{"", "0 2 * *", "0 25 * * *", "61 2 * * *", "0 0 30 2 *"}
	for _, expr := range bad {
		if _, err := store.Create(&Plan{
			Name:    "坏表达式",
			Stages:  []PlanStage{{Cases: ids[:1]}},
			Trigger: PlanTrigger{Mode: planTriggerCron, Cron: expr},
		}); err == nil {
			t.Fatalf("非法 cron 表达式应被拒绝: %q", expr)
		}
	}
}

// TestPlanStorePersist 重启后计划仍在，且运行状态归零
func TestPlanStorePersist(t *testing.T) {
	dir := t.TempDir()
	store, ids := newPlanTestStore(t, dir)

	p, err := store.Create(&Plan{
		Name:    "持久化",
		Enabled: true,
		Stages:  []PlanStage{{Name: "全量", Cases: ids}},
		Trigger: PlanTrigger{Mode: planTriggerInterval, IntervalSeconds: 300},
	})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}
	// 模拟运行状态落盘后进程重启
	store.mutate(p.ID, func(cur *Plan) {
		cur.Running = true
		cur.CurrentStage = "全量"
	})

	reloaded := NewPlanStore(dir, store.Cases(), logger.NewEmptyLogger())
	got, ok := reloaded.Get(p.ID)
	if !ok {
		t.Fatal("重启后计划丢失")
	}
	if got.Name != "持久化" || got.Trigger.IntervalSeconds != 300 {
		t.Fatalf("重启后计划内容不一致: %+v", got)
	}
	if got.Running || got.CurrentStage != "" {
		t.Fatalf("重启后运行状态应归零: %+v", got)
	}
}

// TestPlanRunnerOrderAndAbort 阶段内按顺序执行，失败且不继续时中止后续阶段
func TestPlanRunnerOrderAndAbort(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())
	p, err := store.Create(&Plan{
		Name: "顺序",
		Stages: []PlanStage{
			{Name: "S1", Cases: ids[:2]},
			{Name: "S2", Cases: ids[2:]},
		},
	})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}

	var mu sync.Mutex
	var calls []string
	runner := NewPlanRunner(nil, store, logger.NewEmptyLogger())
	runner.runCase = func(_ context.Context, _ *Plan, stage PlanStage, caseID string) (string, error) {
		mu.Lock()
		calls = append(calls, stage.Name+":"+caseID)
		mu.Unlock()
		// 第二个用例失败，且阶段未配置继续
		if caseID == ids[1] {
			return "task-failed", fmt.Errorf("模拟失败")
		}
		return "task-" + caseID, nil
	}

	if err := runner.Execute(context.Background(), p.ID); err != nil {
		t.Fatalf("执行计划失败: %v", err)
	}

	want := []string{"S1:" + ids[0], "S1:" + ids[1]}
	if len(calls) != len(want) {
		t.Fatalf("执行顺序不符: got=%v want=%v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("执行顺序不符: got=%v want=%v", calls, want)
		}
	}

	got, _ := store.Get(p.ID)
	if got.Running {
		t.Fatal("失败中止后仍标记为运行中")
	}
	if got.LastError == "" {
		t.Fatal("失败未记录 LastError")
	}
	// 失败用例的任务 ID 也要留下，便于回看它为什么失败
	if len(got.LastRunIDs) != 2 || got.LastRunIDs[1] != "task-failed" {
		t.Fatalf("最近任务记录不符: %+v", got.LastRunIDs)
	}
}

// TestPlanRunnerContinueOnError 配置继续执行时跨过失败用例，后续阶段照常进行
func TestPlanRunnerContinueOnError(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())
	p, err := store.Create(&Plan{
		Name: "容错",
		Stages: []PlanStage{
			{Name: "S1", Cases: ids[:2], ContinueOnError: true},
			{Name: "S2", Cases: ids[2:]},
		},
	})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}

	var mu sync.Mutex
	var stages []string
	runner := NewPlanRunner(nil, store, logger.NewEmptyLogger())
	runner.runCase = func(_ context.Context, _ *Plan, stage PlanStage, caseID string) (string, error) {
		mu.Lock()
		stages = append(stages, stage.Name)
		mu.Unlock()
		if caseID == ids[1] {
			return "", fmt.Errorf("模拟失败")
		}
		return "task-" + caseID, nil
	}

	if err := runner.Execute(context.Background(), p.ID); err != nil {
		t.Fatalf("执行计划失败: %v", err)
	}

	if len(stages) != 3 || stages[2] != "S2" {
		t.Fatalf("失败后未继续后续阶段: %v", stages)
	}
	got, _ := store.Get(p.ID)
	if got.LastError == "" || got.Running {
		t.Fatalf("状态记录异常: %+v", got)
	}
}

// TestPlanRunnerCancel 上下文取消后停止执行，且不再进入下一阶段
func TestPlanRunnerCancel(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())
	p, err := store.Create(&Plan{
		Name:   "取消",
		Stages: []PlanStage{{Name: "S1", Cases: ids}, {Name: "S2", Cases: ids[:1]}},
	})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	count := 0
	runner := NewPlanRunner(nil, store, logger.NewEmptyLogger())
	runner.runCase = func(_ context.Context, _ *Plan, _ PlanStage, caseID string) (string, error) {
		mu.Lock()
		count++
		mu.Unlock()
		cancel()
		return "task-" + caseID, nil
	}

	if err := runner.Execute(ctx, p.ID); err != nil {
		t.Fatalf("执行计划失败: %v", err)
	}
	if count != 1 {
		t.Fatalf("取消后仍在继续执行: count=%d", count)
	}
	got, _ := store.Get(p.ID)
	if got.Running {
		t.Fatal("取消后仍标记为运行中")
	}
}

// TestPlanRunnerStageProgress 阶段进度与失败原因：完成/失败用例数、任务 ID 与后续阶段保持等待
func TestPlanRunnerStageProgress(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())
	p, err := store.Create(&Plan{
		Name: "阶段进度",
		Stages: []PlanStage{
			{Name: "S1", Cases: ids[:2]},
			{Name: "S2", Cases: ids[2:]},
		},
	})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}
	runner := NewPlanRunner(nil, store, logger.NewEmptyLogger())
	runner.runCase = func(_ context.Context, _ *Plan, _ PlanStage, caseID string) (string, error) {
		if caseID == ids[1] {
			return "task-failed", fmt.Errorf("模拟失败")
		}
		return "task-" + caseID, nil
	}
	if err := runner.Execute(context.Background(), p.ID); err != nil {
		t.Fatalf("执行计划失败: %v", err)
	}
	got, _ := store.Get(p.ID)
	if len(got.StageProgress) != 2 {
		t.Fatalf("阶段进度数量不符: %+v", got.StageProgress)
	}
	first := got.StageProgress[0]
	if first.State != StageStateFailed || first.CaseTotal != 2 || first.CaseDone != 1 || first.CaseFailed != 1 {
		t.Fatalf("失败阶段进度不符: %+v", first)
	}
	if first.Error != "模拟失败" || first.CurrentCase != "" {
		t.Fatalf("失败原因或当前用例不符: %+v", first)
	}
	if len(first.TaskIDs) != 2 || first.TaskIDs[1] != "task-failed" {
		t.Fatalf("阶段任务记录不符: %+v", first.TaskIDs)
	}
	if first.StartedAt == nil || first.FinishedAt == nil {
		t.Fatalf("阶段起止时间未记录: %+v", first)
	}
	second := got.StageProgress[1]
	if second.State != StageStatePending || second.CaseTotal != 1 || second.CaseDone != 0 {
		t.Fatalf("后续阶段应保持等待: %+v", second)
	}
}
