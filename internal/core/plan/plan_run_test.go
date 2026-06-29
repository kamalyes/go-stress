/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\plan\plan_run_test.go
 * @Description: 测试 plan_run.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubRuntime 可编排的调度端口假实现，记录调用
type stubRuntime struct {
	mu        sync.Mutex
	buildErr  error
	submitErr error
	startErr  error
	task      *proto.Task
	runs      map[string]*proto.RunRecord
	built     *config.Config
	started   []string
	cancelled []string
	stopped   []string
	observed  int
}

func (s *stubRuntime) BuildTask(cfg *config.Config) (*proto.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.built = cfg
	if s.buildErr != nil {
		return nil, s.buildErr
	}
	return &proto.Task{Id: "task-stub"}, nil
}

func (s *stubRuntime) SubmitTask(*proto.Task) error { return s.submitErr }

func (s *stubRuntime) GetTask(taskID string) (*proto.Task, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.task == nil {
		return nil, false
	}
	return s.task, true
}

func (s *stubRuntime) CancelTask(taskID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancelled = append(s.cancelled, taskID)
	return nil
}

func (s *stubRuntime) StartTask(taskID string, _ []string, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.started = append(s.started, taskID)
	return s.startErr
}

func (s *stubRuntime) StopTask(taskID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = append(s.stopped, taskID)
	return nil
}

func (s *stubRuntime) ObserveRun(*proto.Task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observed++
}

func (s *stubRuntime) GetRun(taskID string) (*proto.RunRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.runs[taskID]
	return rec, ok
}

// waitPlanIdle 等异步执行的计划退出运行态
func waitPlanIdle(t *testing.T, r *PlanRunner, planID string) {
	t.Helper()
	require.Eventually(t, func() bool {
		r.mu.Lock()
		_, running := r.cancels[planID]
		r.mu.Unlock()
		return !running
	}, 2*time.Second, 5*time.Millisecond)
}

func newStubRunner(t *testing.T, plan *Plan, fn PlanCaseRunner) (*PlanRunner, *Plan) {
	t.Helper()
	store := newScheduleStore(t)
	created, err := store.Create(plan)
	require.NoError(t, err)
	runner := NewPlanRunner(nil, store, nil)
	runner.runCase = fn
	return runner, created
}

// TestRunBriefs 解析运行摘要，未知任务只带 ID
func TestRunBriefs(t *testing.T) {
	rt := &stubRuntime{runs: map[string]*proto.RunRecord{
		"t1": {State: proto.TaskState_TASK_STATE_COMPLETED, Target: "http://x", ReportUrl: "/r/t1"},
	}}
	r := NewPlanRunner(rt, nil, logger.NewEmptyLogger())
	assert.Equal(t, []RunBrief{
		{TaskID: "t1", State: "TASK_STATE_COMPLETED", Target: "http://x", ReportURL: "/r/t1"},
		{TaskID: "t2"},
	}, r.RunBriefs([]string{"t1", "t2"}))

	assert.Nil(t, r.RunBriefs(nil))
	assert.Nil(t, NewPlanRunner(nil, nil, nil).RunBriefs([]string{"t1"}))
	var nilRunner *PlanRunner
	assert.Nil(t, nilRunner.RunBriefs([]string{"t1"}))
}

// TestPlanRunnerRunAsync 异步执行：同步置运行中、重复触发拒绝、结束后清理
func TestPlanRunnerRunAsync(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	runner, p := newStubRunner(t, basePlan(PlanTrigger{Mode: planTriggerManual}),
		func(ctx context.Context, _ *Plan, _ PlanStage, _ string) (string, error) {
			close(entered)
			<-release
			return "task-1", nil
		})
	runner.store.mutate(p.ID, func(cur *Plan) { cur.LastError = "旧错误" })

	require.NoError(t, runner.Run(p.ID))
	<-entered
	got, _ := runner.store.Get(p.ID)
	assert.True(t, got.Running)
	assert.Empty(t, got.LastError)
	assert.Equal(t, StageStateRunning, got.StageProgress[0].State)
	assert.ErrorContains(t, runner.Run(p.ID), "正在运行中")

	close(release)
	waitPlanIdle(t, runner, p.ID)
	got, _ = runner.store.Get(p.ID)
	assert.False(t, got.Running)
	assert.Equal(t, []string{"task-1"}, got.LastRunIDs)
	assert.ErrorContains(t, runner.Run("missing"), "计划不存在")
}

// TestPlanRunnerStop 停止运行中的计划，未运行时报错
func TestPlanRunnerStop(t *testing.T) {
	entered := make(chan struct{})
	runner, p := newStubRunner(t, basePlan(PlanTrigger{Mode: planTriggerManual}),
		func(ctx context.Context, _ *Plan, _ PlanStage, _ string) (string, error) {
			close(entered)
			<-ctx.Done()
			return "", ctx.Err()
		})
	assert.ErrorContains(t, runner.Stop(p.ID), "未在运行")

	require.NoError(t, runner.Run(p.ID))
	<-entered
	require.NoError(t, runner.Stop(p.ID))
	waitPlanIdle(t, runner, p.ID)
	got, _ := runner.store.Get(p.ID)
	assert.False(t, got.Running)
	assert.Equal(t, 0, got.ConsecutiveFailures, "被停止不计入连续失败")
	assert.Equal(t, StageStateSkipped, got.StageProgress[0].State)
	assert.Equal(t, "计划已停止", got.StageProgress[0].Error)
}

// TestPlanRunnerRunUsesBaseContext 调度器基上下文取消后，手动触发的计划也随之停止
func TestPlanRunnerRunUsesBaseContext(t *testing.T) {
	runner, p := newStubRunner(t, basePlan(PlanTrigger{Mode: planTriggerManual}),
		func(ctx context.Context, _ *Plan, _ PlanStage, _ string) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		})
	base, cancel := context.WithCancel(context.Background())
	runner.mu.Lock()
	runner.baseCtx = base
	runner.mu.Unlock()

	require.NoError(t, runner.Run(p.ID))
	cancel()
	waitPlanIdle(t, runner, p.ID)
}

// TestPlanRunnerExecuteMissing 同步执行不存在的计划报错
func TestPlanRunnerExecuteMissing(t *testing.T) {
	runner := NewPlanRunner(nil, newScheduleStore(t), nil)
	assert.ErrorContains(t, runner.Execute(context.Background(), "nope"), "计划不存在")
}

// TestPlanRunnerExecuteRetrySucceeds 失败后按间隔重试，成功即清零连续失败
func TestPlanRunnerExecuteRetrySucceeds(t *testing.T) {
	var calls atomic.Int32
	plan := basePlan(PlanTrigger{Mode: planTriggerManual, Retry: PlanRetry{MaxRetries: 2, RetryIntervalSeconds: 1}})
	runner, p := newStubRunner(t, plan, func(context.Context, *Plan, PlanStage, string) (string, error) {
		if calls.Add(1) == 1 {
			return "", errors.New("首次失败")
		}
		return "task-ok", nil
	})
	runner.store.mutate(p.ID, func(cur *Plan) {
		cur.ConsecutiveFailures = 2
		cur.PausedReason = "旧原因"
	})

	require.NoError(t, runner.Execute(context.Background(), p.ID))
	assert.Equal(t, int32(2), calls.Load())
	got, _ := runner.store.Get(p.ID)
	assert.Equal(t, 0, got.ConsecutiveFailures)
	assert.Empty(t, got.PausedReason)
	assert.Empty(t, got.LastError)
}

// TestPlanRunnerExecuteRetryCancelled 重试等待期间取消则立即返回且不计连续失败
func TestPlanRunnerExecuteRetryCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	plan := basePlan(PlanTrigger{Mode: planTriggerManual, Retry: PlanRetry{MaxRetries: 1, RetryIntervalSeconds: 60}})
	runner, p := newStubRunner(t, plan, func(context.Context, *Plan, PlanStage, string) (string, error) {
		time.AfterFunc(20*time.Millisecond, cancel)
		return "", errors.New("失败")
	})

	start := time.Now()
	require.NoError(t, runner.Execute(ctx, p.ID))
	assert.Less(t, time.Since(start), time.Second)
	got, _ := runner.store.Get(p.ID)
	assert.Equal(t, 0, got.ConsecutiveFailures)
	assert.Contains(t, got.LastError, "第 1 次执行失败，1m0s 后重试")
}

// TestPlanRunnerExecuteAutoPause 定时计划连续失败达到阈值自动暂停，手动计划不暂停
func TestPlanRunnerExecuteAutoPause(t *testing.T) {
	fail := func(context.Context, *Plan, PlanStage, string) (string, error) { return "", errors.New("失败") }
	cases := []struct {
		name      string
		trigger   PlanTrigger
		wantPause bool
	}{
		{"定时计划", PlanTrigger{Mode: planTriggerHourly}, true},
		{"手动计划", PlanTrigger{Mode: planTriggerManual}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner, p := newStubRunner(t, basePlan(tc.trigger), fail)
			runner.store.mutate(p.ID, func(cur *Plan) { cur.ConsecutiveFailures = planAutoPauseFailures - 1 })
			require.NoError(t, runner.Execute(context.Background(), p.ID))
			got, _ := runner.store.Get(p.ID)
			assert.Equal(t, planAutoPauseFailures, got.ConsecutiveFailures)
			assert.Equal(t, !tc.wantPause, got.Enabled)
			if tc.wantPause {
				assert.Equal(t, "连续失败 3 次，已自动暂停", got.PausedReason)
			} else {
				assert.Empty(t, got.PausedReason)
			}
		})
	}
}

// TestPlanRunnerExecuteParallel 并行模式：非容错阶段失败取消兄弟阶段
func TestPlanRunnerExecuteParallel(t *testing.T) {
	plan := basePlan(PlanTrigger{Mode: planTriggerManual})
	plan.ExecutionMode = planExecParallel
	plan.Stages = []PlanStage{{Name: "fail", Cases: []string{"c1"}}, {Name: "slow", Cases: []string{"c2"}}}
	var slowCancelled atomic.Bool
	slowEntered := make(chan struct{})
	runner, p := newStubRunner(t, plan, func(ctx context.Context, _ *Plan, stage PlanStage, _ string) (string, error) {
		if stage.Name == "fail" {
			<-slowEntered
			return "", errors.New("失败")
		}
		close(slowEntered)
		select {
		case <-ctx.Done():
			slowCancelled.Store(true)
			return "", ctx.Err()
		case <-time.After(time.Second):
			return "task-slow", nil
		}
	})
	require.NoError(t, runner.Execute(context.Background(), p.ID))
	assert.True(t, slowCancelled.Load())
	got, _ := runner.store.Get(p.ID)
	assert.Equal(t, 1, got.ConsecutiveFailures)
	assert.Equal(t, StageStateFailed, got.StageProgress[0].State)
}

// TestPlanRunnerExecuteParallelSuccess 并行模式全部成功不计失败
func TestPlanRunnerExecuteParallelSuccess(t *testing.T) {
	plan := basePlan(PlanTrigger{Mode: planTriggerManual})
	plan.ExecutionMode = planExecParallel
	plan.Stages = []PlanStage{{Name: "a", Cases: []string{"c1"}}, {Name: "b", Cases: []string{"c2"}}}
	plan.Goal = &PlanGoal{Criteria: map[string][]string{"http_req_failed": {"rate<0.01"}}}
	runner, p := newStubRunner(t, plan, func(_ context.Context, _ *Plan, _ PlanStage, caseID string) (string, error) {
		return "task-" + caseID, nil
	})
	require.NoError(t, runner.Execute(context.Background(), p.ID))
	got, _ := runner.store.Get(p.ID)
	assert.Equal(t, StageStateDone, got.StageProgress[0].State)
	assert.Equal(t, StageStateDone, got.StageProgress[1].State)
	assert.ElementsMatch(t, []string{"task-c1", "task-c2"}, got.LastRunIDs)
	assert.Equal(t, "met", got.Goal.Status)
	assert.Equal(t, "全部目标达成", got.Goal.Summary)
}

// TestApplyGoalVerdictSummary 三态判定的摘要文案与 nil 安全
func TestApplyGoalVerdictSummary(t *testing.T) {
	cases := []struct {
		failed, stopped bool
		status, summary string
	}{
		{false, false, "met", "全部目标达成"},
		{true, false, "unmet", "计划执行未通过目标闸门"},
		{true, true, "unmet", "计划已停止，目标未完成"},
	}
	for _, tc := range cases {
		p := &Plan{Goal: &PlanGoal{Criteria: map[string][]string{"m": {"x"}}}}
		applyGoalVerdict(p, tc.failed, tc.stopped)
		assert.Equal(t, tc.status, p.Goal.Status)
		assert.Equal(t, tc.summary, p.Goal.Summary)
	}
	applyGoalVerdict(nil, true, false)
	empty := &Plan{Goal: &PlanGoal{}}
	applyGoalVerdict(empty, true, false)
	assert.Nil(t, empty.Goal.EvaluatedAt)
}

// TestMergePlanGoalCriteriaEdges 空表达式跳过，nil 达标线自动创建
func TestMergePlanGoalCriteriaEdges(t *testing.T) {
	cfg := &config.Config{}
	mergePlanGoalCriteria(cfg, &PlanGoal{Criteria: map[string][]string{"a": {"x<1"}, "b": nil}})
	assert.Equal(t, map[string][]string{"a": {"x<1"}}, cfg.Thresholds)

	untouched := &config.Config{}
	mergePlanGoalCriteria(untouched, &PlanGoal{})
	assert.Nil(t, untouched.Thresholds)
}
