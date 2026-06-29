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
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// TestPlanStoreGetListConcurrentWithMutate Get/List 与运行器 mutate 并发时克隆不与写交错（-race 下验证）
func TestPlanStoreGetListConcurrentWithMutate(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())
	p, err := store.Create(&Plan{Name: "并发", Stages: []PlanStage{{Name: "s", Cases: ids}}})
	require.NoError(t, err)

	const rounds = 200
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			store.mutate(p.ID, func(cur *Plan) {
				cur.CurrentStage = fmt.Sprintf("s%d", i)
				cur.LastRunIDs = append(cur.LastRunIDs, fmt.Sprintf("run-%d", i))
				cur.StageProgress = append(cur.StageProgress, PlanStageProgress{})
			})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			got, ok := store.Get(p.ID)
			assert.True(t, ok)
			assert.Equal(t, len(got.LastRunIDs), len(got.StageProgress))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < rounds; i++ {
			assert.Len(t, store.List(), 1)
		}
	}()
	wg.Wait()

	got, ok := store.Get(p.ID)
	require.True(t, ok)
	assert.Len(t, got.LastRunIDs, rounds)
}

// TestPlanStoreRejectsUpdateAndDeleteWhileRunning 运行中的计划不允许编辑或删除，失败操作不能改动定义与运行态
func TestPlanStoreRejectsUpdateAndDeleteWhileRunning(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())
	p, err := store.Create(&Plan{
		Name:   "运行中",
		Stages: []PlanStage{{Name: "S1", Cases: ids[:1]}},
	})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}
	store.mutate(p.ID, func(cur *Plan) {
		cur.Running = true
		cur.LastError = "running"
		cur.StageProgress = []PlanStageProgress{{Index: 0, Name: "S1", State: StageStateRunning}}
	})

	if _, err := store.Update(p.ID, &Plan{
		Name:   "改名",
		Stages: []PlanStage{{Name: "S2", Cases: ids[:2]}},
	}); err == nil {
		t.Fatal("运行中的计划应拒绝更新")
	}
	if err := store.Delete(p.ID); err == nil {
		t.Fatal("运行中的计划应拒绝删除")
	}

	got, ok := store.Get(p.ID)
	if !ok {
		t.Fatal("拒绝操作后计划不应被删除")
	}
	if got.Name != "运行中" || len(got.Stages) != 1 || len(got.StageProgress) != 1 || got.LastError != "running" {
		t.Fatalf("拒绝操作改动了计划状态: %+v", got)
	}

	// 停止后应恢复可编辑、可删除
	store.mutate(p.ID, func(cur *Plan) { cur.Running = false })
	if _, err := store.Update(p.ID, &Plan{
		Name:   "改名",
		Stages: []PlanStage{{Name: "S2", Cases: ids[:2]}},
	}); err != nil {
		t.Fatalf("停止后应允许更新: %v", err)
	}
	if err := store.Delete(p.ID); err != nil {
		t.Fatalf("停止后应允许删除: %v", err)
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

// TestPlanRunnerContinueOnErrorStillFailsPlan continue_on_error 只跳过中断，失败仍要传导到目标判定与连续失败统计
func TestPlanRunnerContinueOnErrorStillFailsPlan(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())
	p, err := store.Create(&Plan{
		Name: "容错失败判定",
		Stages: []PlanStage{
			{Name: "S1", Cases: ids[:2], ContinueOnError: true},
			{Name: "S2", Cases: ids[2:]},
		},
		Goal: &PlanGoal{
			Description: "失败用例不算达标",
			Criteria:    map[string][]string{"http_req_failed": {"rate<0.01"}},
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
	if got.StageProgress[0].State != StageStateFailed || got.StageProgress[0].CaseFailed != 1 {
		t.Fatalf("失败阶段进度不符: %+v", got.StageProgress[0])
	}
	if got.StageProgress[1].State != StageStateDone {
		t.Fatalf("后续阶段应继续完成: %+v", got.StageProgress[1])
	}
	if got.Goal == nil || got.Goal.Status != "unmet" {
		t.Fatalf("含失败用例的计划目标应判为未达成: %+v", got.Goal)
	}
	if got.ConsecutiveFailures != 1 {
		t.Fatalf("连续失败次数应累计: %d", got.ConsecutiveFailures)
	}
}

// TestPlanRunnerParallelContinueOnError 并行模式下 continue_on_error 阶段失败不取消兄弟阶段
func TestPlanRunnerParallelContinueOnError(t *testing.T) {
	store, ids := newPlanTestStore(t, t.TempDir())
	p, err := store.Create(&Plan{
		Name:          "并行容错",
		ExecutionMode: planExecParallel,
		Stages: []PlanStage{
			{Name: "S1", Cases: ids[:1], ContinueOnError: true},
			{Name: "S2", Cases: ids[1:]},
		},
	})
	if err != nil {
		t.Fatalf("新建计划失败: %v", err)
	}

	var mu sync.Mutex
	executed := map[string]bool{}
	runner := NewPlanRunner(nil, store, logger.NewEmptyLogger())
	runner.runCase = func(ctx context.Context, _ *Plan, _ PlanStage, caseID string) (string, error) {
		if caseID == ids[0] {
			return "task-failed", fmt.Errorf("模拟失败")
		}
		select {
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			return "", ctx.Err()
		}
		mu.Lock()
		executed[caseID] = true
		mu.Unlock()
		return "task-" + caseID, nil
	}

	if err := runner.Execute(context.Background(), p.ID); err != nil {
		t.Fatalf("执行计划失败: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if !executed[ids[1]] || !executed[ids[2]] {
		t.Fatalf("并行兄弟阶段被误取消: %v", executed)
	}
	got, _ := store.Get(p.ID)
	if got.StageProgress[1].State != StageStateDone {
		t.Fatalf("兄弟阶段应正常完成: %+v", got.StageProgress[1])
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

const stagedPlanCaseConfig = `protocol: http
host: https://example.com
concurrency: 100
duration: 900s
apis:
  - name: ping
    path: /ping
    method: GET
advanced:
  stages:
    - duration: 300s
      target_qps: 200
    - duration: 300s
      target_qps: 500
`

// captureTaskRuntime 记录 BuildTask 收到的配置，并立即返回已完成任务
type captureTaskRuntime struct {
	cfg *config.Config
}

func (f *captureTaskRuntime) BuildTask(cfg *config.Config) (*proto.Task, error) {
	f.cfg = cfg
	return &proto.Task{Id: "task-capture"}, nil
}

func (f *captureTaskRuntime) SubmitTask(*proto.Task) error { return nil }

func (f *captureTaskRuntime) GetTask(taskID string) (*proto.Task, bool) {
	return &proto.Task{Id: taskID, State: proto.TaskState_TASK_STATE_COMPLETED}, true
}

func (f *captureTaskRuntime) CancelTask(string) error                  { return nil }
func (f *captureTaskRuntime) StartTask(string, []string, string) error { return nil }
func (f *captureTaskRuntime) StopTask(string) error                    { return nil }
func (f *captureTaskRuntime) ObserveRun(*proto.Task)                   {}
func (f *captureTaskRuntime) GetRun(string) (*proto.RunRecord, bool) {
	return nil, false
}

// TestPlanStageOverrideBeatsCaseStages 计划阶段的时长/请求数覆盖必须压过用例自身的 advanced.stages
func TestPlanStageOverrideBeatsCaseStages(t *testing.T) {
	cases := testcase.NewStore(t.TempDir(), logger.NewEmptyLogger())
	created, err := cases.Create(&consolepb.CreateCaseRequest{Name: "staged", Content: stagedPlanCaseConfig})
	if err != nil {
		t.Fatalf("新建阶梯用例失败: %v", err)
	}
	caseID := created.GetCase().GetId()
	store := NewPlanStore(t.TempDir(), cases, logger.NewEmptyLogger())

	t.Run("duration", func(t *testing.T) {
		runtime := &captureTaskRuntime{}
		runner := NewPlanRunner(runtime, store, logger.NewEmptyLogger())
		stage := PlanStage{Name: "S1", Cases: []string{caseID}, Concurrency: 2, DurationSeconds: 5}
		plan := &Plan{ID: "plan-duration", Name: "时长覆盖", Stages: []PlanStage{stage}}
		if _, err := runner.runCaseDefault(context.Background(), plan, stage, caseID); err != nil {
			t.Fatalf("执行用例失败: %v", err)
		}
		if runtime.cfg == nil {
			t.Fatal("未捕获到任务配置")
		}
		if runtime.cfg.Concurrency != 2 || runtime.cfg.Duration != 5*time.Second || runtime.cfg.Requests != 0 {
			t.Fatalf("时长覆盖未生效: concurrency=%d duration=%v requests=%d",
				runtime.cfg.Concurrency, runtime.cfg.Duration, runtime.cfg.Requests)
		}
		if got := runtime.cfg.Advanced.StagesDuration(); got != 5*time.Second {
			t.Fatalf("stages 总时长应与覆盖一致: %v", got)
		}
	})

	t.Run("requests", func(t *testing.T) {
		runtime := &captureTaskRuntime{}
		runner := NewPlanRunner(runtime, store, logger.NewEmptyLogger())
		stage := PlanStage{Name: "S2", Cases: []string{caseID}, Concurrency: 2, Requests: 5, DurationSeconds: 30}
		plan := &Plan{ID: "plan-requests", Name: "请求数覆盖", Stages: []PlanStage{stage}}
		if _, err := runner.runCaseDefault(context.Background(), plan, stage, caseID); err != nil {
			t.Fatalf("执行用例失败: %v", err)
		}
		if runtime.cfg == nil {
			t.Fatal("未捕获到任务配置")
		}
		if runtime.cfg.Requests != 5 || runtime.cfg.Duration != 0 {
			t.Fatalf("请求数覆盖未生效: requests=%d duration=%v", runtime.cfg.Requests, runtime.cfg.Duration)
		}
		if len(runtime.cfg.Advanced.Stages) != 0 {
			t.Fatalf("请求数模式应清空 stages: %+v", runtime.cfg.Advanced.Stages)
		}
	})
}
