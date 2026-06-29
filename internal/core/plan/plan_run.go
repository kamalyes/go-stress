/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\internal\core\plan\plan_run.go
 * @Description: 计划执行、重试、并行与达标判定
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// RunBriefs 把最近任务 ID 解析成可点击的运行摘要
func (r *PlanRunner) RunBriefs(taskIDs []string) []RunBrief {
	if len(taskIDs) == 0 || r == nil || r.runtime == nil {
		return nil
	}
	out := make([]RunBrief, 0, len(taskIDs))
	for _, taskID := range taskIDs {
		brief := RunBrief{TaskID: taskID}
		if rec, ok := r.runtime.GetRun(taskID); ok && rec != nil {
			// 状态直接输出 proto 枚举的字面量，与已迁移页面共用同一套前端状态常量
			brief.State = rec.State.String()
			brief.Target = rec.Target
			brief.ReportURL = rec.ReportUrl
		}
		out = append(out, brief)
	}
	return out
}

// PlanCaseRunner 执行计划中的单个用例并等待任务进入终态
//
// 抽成函数类型是为了单测能替换成假执行器，验证阶段顺序与失败中断，
// 不必为了跑一个计划去起 Slave
type PlanCaseRunner func(ctx context.Context, plan *Plan, stage PlanStage, caseID string) (taskID string, err error)

// PlanRunner 计划执行器
type PlanRunner struct {
	store   *PlanStore
	runtime TaskRuntime
	logger  logger.ILogger
	runCase PlanCaseRunner

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	baseCtx context.Context
}

// NewPlanRunner 创建计划执行器
func NewPlanRunner(runtime TaskRuntime, store *PlanStore, log logger.ILogger) *PlanRunner {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	r := &PlanRunner{
		store:   store,
		runtime: runtime,
		logger:  log,
		cancels: make(map[string]context.CancelFunc),
	}
	r.runCase = r.runCaseDefault
	return r
}

// Run 异步执行计划；同一计划同时只允许一个实例
//
// 手动触发不受 Enabled 影响：Enabled 只约束定时调度，
// 停掉定时任务不代表不能再手动跑一次
func (r *PlanRunner) Run(planID string) error {
	plan, ok := r.store.Get(planID)
	if !ok {
		return fmt.Errorf("计划不存在: %s", planID)
	}

	r.mu.Lock()
	if _, running := r.cancels[planID]; running {
		r.mu.Unlock()
		return fmt.Errorf("计划正在运行中: %s", planID)
	}
	base := r.baseCtx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	r.cancels[planID] = cancel
	r.mu.Unlock()

	// 先同步置为运行中：Run 返回后控制台与删除校验应立即看到状态，
	// 不必等后台协程被调度
	r.store.mutate(planID, func(p *Plan) {
		p.Running = true
		p.LastError = ""
		p.CurrentStage = ""
		p.CurrentCase = ""
	})
	// 置位后再取一次定义：期间若计划被删除则中止，若被更新则以最新定义为执行快照
	// [EN] Re-read after marking running: abort if deleted, otherwise use the latest definition.
	current, ok := r.store.Get(planID)
	if !ok {
		r.mu.Lock()
		delete(r.cancels, planID)
		r.mu.Unlock()
		cancel()
		return fmt.Errorf("计划不存在: %s", planID)
	}
	plan = current

	go func() {
		defer func() {
			r.mu.Lock()
			delete(r.cancels, planID)
			r.mu.Unlock()
			cancel()
		}()
		r.execute(ctx, plan)
	}()
	return nil
}

// Execute 同步执行计划（供单测与需要阻塞等待的调用方使用）
func (r *PlanRunner) Execute(ctx context.Context, planID string) error {
	plan, ok := r.store.Get(planID)
	if !ok {
		return fmt.Errorf("计划不存在: %s", planID)
	}
	r.execute(ctx, plan)
	return nil
}

// Stop 停止正在运行的计划
func (r *PlanRunner) Stop(planID string) error {
	r.mu.Lock()
	cancel, ok := r.cancels[planID]
	r.mu.Unlock()
	if !ok {
		return fmt.Errorf("计划未在运行: %s", planID)
	}
	cancel()
	return nil
}

// execute 执行计划并按重试策略重试；最终失败累计连续失败次数，达到阈值自动暂停定时计划
//
// 被用户停止不计入连续失败；重试间隔按 Backoff 决定是否指数退避，上限 5 分钟
//
// [EN] Executes a plan with the configured retry policy and tracks consecutive failures.
func (r *PlanRunner) execute(ctx context.Context, plan *Plan) {
	retry := plan.Trigger.Retry
	attempts := 1
	if retry.MaxRetries > 0 {
		attempts += retry.MaxRetries
	}
	for attempt := 0; attempt < attempts; attempt++ {
		failed, stopped := r.executeOnce(ctx, plan)
		if !failed || stopped || ctx.Err() != nil {
			if !failed && !stopped {
				// 成功：清零连续失败与暂停原因
				r.store.mutate(plan.ID, func(p *Plan) {
					p.ConsecutiveFailures = 0
					p.PausedReason = ""
				})
			}
			return
		}
		if attempt >= attempts-1 {
			break
		}
		delay := planRetryDelay(retry, attempt)
		r.store.mutate(plan.ID, func(p *Plan) {
			p.LastError = fmt.Sprintf("第 %d 次执行失败，%s 后重试", attempt+1, delay)
		})
		r.logger.WarnKV("计划执行失败，准备重试",
			"plan_id", plan.ID, "attempt", attempt+1, "delay", delay.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
	// 最终失败：累计连续失败，定时计划达到阈值后自动暂停并写明原因
	r.store.mutate(plan.ID, func(p *Plan) {
		p.ConsecutiveFailures++
		if p.Trigger.Mode != planTriggerManual && p.ConsecutiveFailures >= planAutoPauseFailures {
			p.Enabled = false
			p.PausedReason = fmt.Sprintf("连续失败 %d 次，已自动暂停", p.ConsecutiveFailures)
		}
	})
}

// planRetryDelay 计算重试等待时长：基础间隔默认 30 秒，开启退避时逐次翻倍并封顶
func planRetryDelay(retry PlanRetry, attempt int) time.Duration {
	base := retry.RetryIntervalSeconds
	if base <= 0 {
		base = planDefaultRetryInterval
	}
	seconds := base
	if retry.Backoff {
		for i := 0; i < attempt; i++ {
			seconds *= 2
			if seconds >= planMaxRetryBackoffSecs {
				seconds = planMaxRetryBackoffSecs
				break
			}
		}
	}
	if seconds > planMaxRetryBackoffSecs {
		seconds = planMaxRetryBackoffSecs
	}
	return time.Duration(seconds) * time.Second
}

// executeOnce 按阶段顺序执行一次计划，返回是否失败与是否被停止
func (r *PlanRunner) executeOnce(ctx context.Context, plan *Plan) (bool, bool) {
	planID := plan.ID
	r.store.mutate(planID, func(p *Plan) {
		p.Running = true
		p.LastRunAt = time.Now()
		p.LastRunIDs = nil
		p.LastError = ""
		p.CurrentStage = ""
		p.CurrentCase = ""
		initStageProgress(p)
	})
	failed := false
	stopped := false
	defer func() {
		stopped = stopped || ctx.Err() != nil
		lastErr := ""
		r.store.mutate(planID, func(p *Plan) {
			p.Running = false
			p.CurrentStage = ""
			p.CurrentCase = ""
			finalizeStageProgress(p, stopped)
			applyGoalVerdict(p, failed, stopped)
			lastErr = p.LastError
		})
		notifyPlanResult(planID, plan.Name, failed, stopped, lastErr)
	}()

	r.logger.InfoKV("计划开始执行",
		"plan_id", planID, "name", plan.Name, "stages", len(plan.Stages), "mode", plan.ExecutionMode)

	if plan.ExecutionMode == planExecParallel {
		failed = r.executeParallel(ctx, plan)
		stopped = ctx.Err() != nil
		if !stopped && !failed {
			r.logger.InfoKV("计划执行完成", "plan_id", planID, "name", plan.Name)
		}
		return failed, stopped
	}

	for index, stage := range plan.Stages {
		if ctx.Err() != nil {
			return false, true
		}
		if err := r.runStage(ctx, plan, stage, index); err != nil {
			if ctx.Err() != nil {
				return false, true
			}
			failed = true
			// continue_on_error 只是不中断后续阶段，失败仍要向上传导到目标闸门、重试与连续失败统计
			// [EN] continue_on_error only keeps later stages running; the failure still propagates upward.
			var stageErr *stageFailureError
			if errors.As(err, &stageErr) {
				r.logger.WarnKV("阶段有用例失败，继续执行后续阶段",
					"plan_id", planID, "stage", stage.Name, "failed", stageErr.Failed)
				continue
			}
			r.logger.WarnKV("计划已中止", "plan_id", planID, "stage", stage.Name)
			return failed, false
		}
	}

	if ctx.Err() != nil {
		return failed, true
	}
	if !failed {
		r.logger.InfoKV("计划执行完成", "plan_id", planID, "name", plan.Name)
	}
	return failed, false
}

// executeParallel 阶段并行执行：任一阶段失败且不允许继续时取消其余阶段
//
// 返回是否出现过阶段失败，供目标闸门判定
//
// [EN] Runs stages in parallel and reports whether any stage failed.
func (r *PlanRunner) executeParallel(ctx context.Context, plan *Plan) bool {
	stageCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	failed := false
	var failMu sync.Mutex
	var wg sync.WaitGroup
	for index, stage := range plan.Stages {
		stage := stage
		stageIndex := index
		if stageCtx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.runStage(stageCtx, plan, stage, stageIndex); err != nil && stageCtx.Err() == nil {
				failMu.Lock()
				failed = true
				failMu.Unlock()
				// continue_on_error 的阶段已跑完自身用例，不取消并行执行的兄弟阶段
				// [EN] A continue_on_error stage finished its own cases; don't cancel sibling stages.
				var stageErr *stageFailureError
				if !errors.As(err, &stageErr) {
					cancel()
				}
			}
		}()
	}
	wg.Wait()
	return failed
}

// applyGoalVerdict 按本次执行结果写入计划目标判定
//
// 未配置目标时不写任何字段；被停止的计划记为未达成，避免「中途停掉也算达标」
//
// [EN] Writes the goal verdict after execution; stopped runs are marked unmet instead of met.
func applyGoalVerdict(p *Plan, failed, stopped bool) {
	if p == nil || p.Goal == nil || len(p.Goal.Criteria) == 0 {
		return
	}
	now := time.Now()
	p.Goal.EvaluatedAt = &now
	switch {
	case stopped:
		p.Goal.Status = string(statistics.GoalStatusUnmet)
		p.Goal.Summary = "计划已停止，目标未完成"
	case failed:
		p.Goal.Status = string(statistics.GoalStatusUnmet)
		p.Goal.Summary = "计划执行未通过目标闸门"
	default:
		p.Goal.Status = string(statistics.GoalStatusMet)
		p.Goal.Summary = "全部目标达成"
	}
}

// mergePlanGoalCriteria 把计划目标并入用例达标线
//
// 目标不是独立指标，而是加在每条用例上的验收标准：用例跑完即按达标线判定，
// 失败会沿任务状态向上传导，计划层无需重复计算指标
//
// [EN] Merges plan goal criteria into the case thresholds so task verdicts propagate upward.
func mergePlanGoalCriteria(cfg *config.Config, goal *PlanGoal) {
	if cfg == nil || goal == nil || len(goal.Criteria) == 0 {
		return
	}
	if cfg.Thresholds == nil {
		cfg.Thresholds = make(map[string][]string, len(goal.Criteria))
	}
	for metric, exprs := range goal.Criteria {
		if len(exprs) == 0 {
			continue
		}
		cfg.Thresholds[metric] = append(cfg.Thresholds[metric], exprs...)
	}
}
