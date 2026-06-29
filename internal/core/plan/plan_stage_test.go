/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\plan\plan_stage_test.go
 * @Description: 测试 plan_stage.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// TestStageFailureErrorMessage 错误文案带阶段名与失败数
func TestStageFailureErrorMessage(t *testing.T) {
	var err error = &stageFailureError{Stage: "S1", Failed: 2}
	assert.Equal(t, "阶段 S1 有 2 个用例失败", err.Error())
	var target *stageFailureError
	assert.True(t, errors.As(fmt.Errorf("包装: %w", err), &target))
}

// TestRunStageContinueOnError 容错阶段跑完全部用例后返回 stageFailureError
func TestRunStageContinueOnError(t *testing.T) {
	plan := basePlan(PlanTrigger{Mode: planTriggerManual})
	plan.Stages = []PlanStage{{Name: "S1", Cases: []string{"c1", "c2", "c3"}, ContinueOnError: true}}
	runner, p := newStubRunner(t, plan, func(_ context.Context, _ *Plan, _ PlanStage, caseID string) (string, error) {
		if caseID == "c2" {
			return "", errors.New("坏了")
		}
		return "task-" + caseID, nil
	})
	err := runner.runStage(context.Background(), p, p.Stages[0], 0)
	var stageErr *stageFailureError
	require.ErrorAs(t, err, &stageErr)
	assert.Equal(t, 1, stageErr.Failed)

	got, _ := runner.store.Get(p.ID)
	item := got.StageProgress[0]
	assert.Equal(t, StageStateFailed, item.State)
	assert.Equal(t, 2, item.CaseDone)
	assert.Equal(t, 1, item.CaseFailed)
	assert.Equal(t, 3, item.CaseTotal)
	assert.Equal(t, []string{"task-c1", "task-c3"}, item.TaskIDs)
	assert.Equal(t, "坏了", item.Error)
	assert.Equal(t, "c3", got.CurrentCase)
}

// TestRunStageCancelledBeforeCase 上下文已取消时阶段标记为跳过
func TestRunStageCancelledBeforeCase(t *testing.T) {
	runner, p := newStubRunner(t, basePlan(PlanTrigger{Mode: planTriggerManual}), func(context.Context, *Plan, PlanStage, string) (string, error) {
		t.Fatal("取消后不应再执行用例")
		return "", nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.ErrorIs(t, runner.runStage(ctx, p, p.Stages[0], 0), context.Canceled)
	got, _ := runner.store.Get(p.ID)
	assert.Equal(t, StageStateSkipped, got.StageProgress[0].State)
	assert.Equal(t, "计划已停止", got.StageProgress[0].Error)
	assert.NotNil(t, got.StageProgress[0].FinishedAt)
}

// TestRunStagePause 串行且后面还有阶段时等待间隔，等待中取消立即返回；最后一个阶段不等待
func TestRunStagePause(t *testing.T) {
	plan := basePlan(PlanTrigger{Mode: planTriggerManual})
	plan.Stages = []PlanStage{{Name: "S1", Cases: []string{"c1"}, PauseSeconds: 60}, {Name: "S2", Cases: []string{"c2"}, PauseSeconds: 60}}
	runner, p := newStubRunner(t, plan, func(context.Context, *Plan, PlanStage, string) (string, error) { return "t", nil })

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	start := time.Now()
	assert.ErrorIs(t, runner.runStage(ctx, p, p.Stages[0], 0), context.Canceled)
	assert.Less(t, time.Since(start), time.Second)

	start = time.Now()
	require.NoError(t, runner.runStage(context.Background(), p, p.Stages[1], 1))
	assert.Less(t, time.Since(start), time.Second, "最后一个阶段不等待")

	p.ExecutionMode = planExecParallel
	start = time.Now()
	require.NoError(t, runner.runStage(context.Background(), p, p.Stages[0], 0))
	assert.Less(t, time.Since(start), time.Second, "并行模式不等待")
}

// TestInitStageProgress 按阶段清单重置为等待
func TestInitStageProgress(t *testing.T) {
	initStageProgress(nil)
	p := &Plan{
		Stages:        []PlanStage{{Name: "A", Cases: []string{"1", "2"}}, {Name: "B"}},
		StageProgress: []PlanStageProgress{{Name: "旧", State: StageStateDone}},
	}
	initStageProgress(p)
	assert.Equal(t, []PlanStageProgress{
		{Index: 0, Name: "A", State: StageStatePending, CaseTotal: 2},
		{Index: 1, Name: "B", State: StageStatePending},
	}, p.StageProgress)
}

// TestUpdateStageProgress 下标越界时补齐等待项，非法参数忽略
func TestUpdateStageProgress(t *testing.T) {
	p := &Plan{}
	updateStageProgress(p, 2, func(item *PlanStageProgress) { item.Name = "third" })
	require.Len(t, p.StageProgress, 3)
	assert.Equal(t, PlanStageProgress{Index: 1, State: StageStatePending}, p.StageProgress[1])
	assert.Equal(t, PlanStageProgress{Index: 2, Name: "third", State: StageStatePending}, p.StageProgress[2])

	updateStageProgress(p, -1, func(item *PlanStageProgress) { t.Fatal("负下标不应回调") })
	updateStageProgress(p, 0, nil)
	updateStageProgress(nil, 0, func(*PlanStageProgress) { t.Fatal("nil 计划不应回调") })
	assert.Len(t, p.StageProgress, 3)
}

// TestFinalizeStageProgress 只收尾仍在运行的阶段
func TestFinalizeStageProgress(t *testing.T) {
	finalizeStageProgress(nil, true)
	build := func() *Plan {
		return &Plan{StageProgress: []PlanStageProgress{
			{State: StageStateRunning, CurrentCase: "c"},
			{State: StageStateRunning, CaseFailed: 1, Error: "原因"},
			{State: StageStateDone},
		}}
	}
	stopped := build()
	finalizeStageProgress(stopped, true)
	assert.Equal(t, StageStateSkipped, stopped.StageProgress[0].State)
	assert.Equal(t, "计划已停止", stopped.StageProgress[0].Error)
	assert.Empty(t, stopped.StageProgress[0].CurrentCase)
	assert.NotNil(t, stopped.StageProgress[0].FinishedAt)
	assert.Equal(t, "原因", stopped.StageProgress[1].Error, "已有原因不覆盖")
	assert.Nil(t, stopped.StageProgress[2].FinishedAt)

	normal := build()
	finalizeStageProgress(normal, false)
	assert.Equal(t, StageStateDone, normal.StageProgress[0].State)
	assert.Equal(t, StageStateFailed, normal.StageProgress[1].State)
}

const plainStageCaseConfig = `protocol: http
host: https://example.com
concurrency: 1
requests: 1
apis:
  - name: ping
    path: /ping
    method: GET
`

// newStageCaseStore 构造带一份可加载用例的计划库
func newStageCaseStore(t *testing.T) (*PlanStore, string) {
	t.Helper()
	cases := testcase.NewStore(t.TempDir(), logger.NewEmptyLogger())
	created, err := cases.Create(&consolepb.CreateCaseRequest{Name: "plain", Content: plainStageCaseConfig})
	require.NoError(t, err)
	return NewPlanStore(t.TempDir(), cases, logger.NewEmptyLogger()), created.GetCase().GetId()
}

// TestRunCaseDefaultErrors 用例库、用例、调度器与任务创建各环节失败
func TestRunCaseDefaultErrors(t *testing.T) {
	plan := &Plan{ID: "p1", Name: "计划"}
	stage := PlanStage{Name: "S1"}

	noCases := NewPlanRunner(&stubRuntime{}, newScheduleStore(t), nil)
	_, err := noCases.runCaseDefault(context.Background(), plan, stage, "c")
	assert.ErrorContains(t, err, "用例库不可用")

	broken, brokenIDs := newPlanTestStore(t, t.TempDir())
	_, err = NewPlanRunner(&stubRuntime{}, broken, nil).runCaseDefault(context.Background(), plan, stage, "missing")
	assert.ErrorContains(t, err, "用例不存在: missing")
	_, err = NewPlanRunner(&stubRuntime{}, broken, nil).runCaseDefault(context.Background(), plan, stage, brokenIDs[0])
	assert.ErrorContains(t, err, "用例 a 加载失败")

	store, caseID := newStageCaseStore(t)
	ids := []string{caseID}

	_, err = NewPlanRunner(nil, store, nil).runCaseDefault(context.Background(), plan, stage, ids[0])
	assert.ErrorContains(t, err, "调度器不可用")

	_, err = NewPlanRunner(&stubRuntime{buildErr: errors.New("建任务失败")}, store, nil).runCaseDefault(context.Background(), plan, stage, ids[0])
	assert.ErrorContains(t, err, "建任务失败")

	_, err = NewPlanRunner(&stubRuntime{submitErr: errors.New("队列满")}, store, nil).runCaseDefault(context.Background(), plan, stage, ids[0])
	assert.ErrorContains(t, err, "创建任务失败: 队列满")

	rt := &stubRuntime{startErr: errors.New("无可用节点")}
	taskID, err := NewPlanRunner(rt, store, nil).runCaseDefault(context.Background(), plan, stage, ids[0])
	assert.ErrorContains(t, err, "启动任务失败: 无可用节点")
	assert.Equal(t, "task-stub", taskID)
	assert.Equal(t, []string{"task-stub"}, rt.cancelled, "启动失败的任务被取消")
	assert.Equal(t, 1, rt.observed)
}

// TestRunCaseDefaultSuccess 写入任务元数据、合并目标达标线并等待完成
func TestRunCaseDefaultSuccess(t *testing.T) {
	store, caseID := newStageCaseStore(t)
	ids := []string{caseID}
	rt := &stubRuntime{task: &proto.Task{Id: "task-stub", State: proto.TaskState_TASK_STATE_COMPLETED}}
	plan := &Plan{ID: "p1", Name: "计划", Goal: &PlanGoal{Criteria: map[string][]string{"http_req_failed": {"rate<0.01"}}}}
	stage := PlanStage{Name: "S1", Concurrency: 3}

	taskID, err := NewPlanRunner(rt, store, nil).runCaseDefault(context.Background(), plan, stage, ids[0])
	require.NoError(t, err)
	assert.Equal(t, "task-stub", taskID)
	assert.Equal(t, []string{"task-stub"}, rt.started)
	require.NotNil(t, rt.built)
	assert.Equal(t, uint64(3), rt.built.Concurrency)
	assert.Equal(t, []string{"rate<0.01"}, rt.built.Thresholds["http_req_failed"])
}

// TestWaitTask 终态映射：完成返回 nil，失败 / 停止 / 丢失返回错误
func TestWaitTask(t *testing.T) {
	cases := []struct {
		name string
		rt   *stubRuntime
		want string
	}{
		{"完成且无运行记录", &stubRuntime{task: &proto.Task{State: proto.TaskState_TASK_STATE_COMPLETED}}, ""},
		{"完成且报告已生成", &stubRuntime{task: &proto.Task{State: proto.TaskState_TASK_STATE_COMPLETED},
			runs: map[string]*proto.RunRecord{"t": {GeneratedAt: timestamppb.Now()}}}, ""},
		{"失败带原因", &stubRuntime{task: &proto.Task{State: proto.TaskState_TASK_STATE_FAILED,
			Metadata: map[string]string{"failure_reason": "达标线未通过"}}}, "任务执行失败: t（达标线未通过）"},
		{"失败无原因", &stubRuntime{task: &proto.Task{State: proto.TaskState_TASK_STATE_FAILED}}, "任务执行失败: t"},
		{"已停止", &stubRuntime{task: &proto.Task{State: proto.TaskState_TASK_STATE_STOPPED}}, "任务已停止: t"},
		{"状态丢失", &stubRuntime{}, "任务状态丢失: t"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := NewPlanRunner(tc.rt, nil, nil).waitTask(context.Background(), "t")
			if tc.want == "" {
				assert.NoError(t, err)
				return
			}
			assert.EqualError(t, err, tc.want)
		})
	}
}

// TestWaitTaskStopped 计划停止时顺带停掉在跑的任务
func TestWaitTaskStopped(t *testing.T) {
	rt := &stubRuntime{task: &proto.Task{State: proto.TaskState_TASK_STATE_RUNNING}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := NewPlanRunner(rt, nil, nil).waitTask(ctx, "t")
	assert.EqualError(t, err, "计划已停止")
	assert.Equal(t, []string{"t"}, rt.stopped)
}

// TestAppendPlanRunID 超过上限只保留最近记录
func TestAppendPlanRunID(t *testing.T) {
	var ids []string
	for i := 0; i < planMaxRunIDs+3; i++ {
		ids = appendPlanRunID(ids, fmt.Sprintf("t%d", i))
	}
	require.Len(t, ids, planMaxRunIDs)
	assert.Equal(t, "t3", ids[0])
	assert.Equal(t, fmt.Sprintf("t%d", planMaxRunIDs+2), ids[len(ids)-1])
	assert.Equal(t, []string{"a"}, appendPlanRunID(nil, "a"))
}
