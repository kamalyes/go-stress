/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\internal\core\plan\plan_stage.go
 * @Description: 计划阶段执行、进度与等待任务结束
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"context"
	"fmt"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
)

// stageFailureError 阶段内有用例失败，但已按 continue_on_error 跑完本阶段
//
// 调用方据此把本次计划记为失败（目标闸门、重试与连续失败统计），同时继续后续阶段
//
// [EN] Marks a stage that finished with failed cases under continue_on_error: the plan run still
// counts as failed while later stages keep running.
type stageFailureError struct {
	Stage  string
	Failed int
}

func (e *stageFailureError) Error() string {
	return fmt.Sprintf("阶段 %s 有 %d 个用例失败", e.Stage, e.Failed)
}

// runStage 执行一个阶段：阶段内用例按顺序跑完，再按需等待后返回
//
// 同步写入阶段进度与失败原因，前端阶段状态条与失败卡片直接读取
//
// [EN] Runs one stage in order, updating stage progress and failure reasons as it goes.
func (r *PlanRunner) runStage(ctx context.Context, plan *Plan, stage PlanStage, stageIndex int) error {
	planID := plan.ID
	r.store.mutate(planID, func(p *Plan) {
		p.CurrentStage = stage.Name
		now := time.Now()
		updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
			item.Name = stage.Name
			item.State = StageStateRunning
			item.CaseTotal = len(stage.Cases)
			item.CaseDone = 0
			item.CaseFailed = 0
			item.CurrentCase = ""
			item.Error = ""
			item.TaskIDs = nil
			item.StartedAt = &now
			item.FinishedAt = nil
		})
	})

	failedCount := 0
	for _, caseID := range stage.Cases {
		if ctx.Err() != nil {
			r.store.mutate(planID, func(p *Plan) {
				updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
					item.State = StageStateSkipped
					item.Error = "计划已停止"
					item.CurrentCase = ""
					now := time.Now()
					item.FinishedAt = &now
				})
			})
			return ctx.Err()
		}
		r.store.mutate(planID, func(p *Plan) {
			p.CurrentCase = caseID
			updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
				item.CurrentCase = caseID
			})
		})

		taskID, err := r.runCase(ctx, plan, stage, caseID)
		if taskID != "" {
			r.store.mutate(planID, func(p *Plan) {
				p.LastRunIDs = appendPlanRunID(p.LastRunIDs, taskID)
				updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
					item.TaskIDs = append(item.TaskIDs, taskID)
				})
			})
		}
		if err != nil {
			// 并行阶段被兄弟阶段取消时不覆盖真正的失败原因
			if ctx.Err() == nil {
				failedCount++
				r.store.mutate(planID, func(p *Plan) {
					p.LastError = err.Error()
					updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
						item.CaseFailed++
						item.Error = err.Error()
						item.CurrentCase = ""
						if !stage.ContinueOnError {
							item.State = StageStateFailed
							now := time.Now()
							item.FinishedAt = &now
						}
					})
				})
			}
			r.logger.WarnKV("计划用例执行失败",
				"plan_id", planID, "stage", stage.Name, "case_id", caseID, "error", err)
			if !stage.ContinueOnError {
				return err
			}
			continue
		}
		r.store.mutate(planID, func(p *Plan) {
			updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
				item.CaseDone++
				item.CurrentCase = ""
			})
		})
	}

	r.store.mutate(planID, func(p *Plan) {
		updateStageProgress(p, stageIndex, func(item *PlanStageProgress) {
			item.CurrentCase = ""
			if item.CaseFailed > 0 {
				item.State = StageStateFailed
			} else {
				item.State = StageStateDone
			}
			now := time.Now()
			item.FinishedAt = &now
		})
	})

	// 阶段间隔只在串行模式且后面还有阶段时生效：并行模式没有先后关系，
	// 最后一个阶段结束后也不需要再等待
	// [EN] Inter-stage pause applies only to sequential plans with a following stage.
	if stage.PauseSeconds > 0 && ctx.Err() == nil &&
		plan.ExecutionMode != planExecParallel && stageIndex < len(plan.Stages)-1 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(stage.PauseSeconds) * time.Second):
		}
	}
	if failedCount > 0 {
		return &stageFailureError{Stage: stage.Name, Failed: failedCount}
	}
	return nil
}

// initStageProgress 按当前阶段清单重置进度
func initStageProgress(p *Plan) {
	if p == nil {
		return
	}
	p.StageProgress = make([]PlanStageProgress, 0, len(p.Stages))
	for index, stage := range p.Stages {
		p.StageProgress = append(p.StageProgress, PlanStageProgress{
			Index:     index,
			Name:      stage.Name,
			State:     StageStatePending,
			CaseTotal: len(stage.Cases),
		})
	}
}

// updateStageProgress 按阶段下标更新进度；缺失时补齐
func updateStageProgress(p *Plan, index int, fn func(*PlanStageProgress)) {
	if p == nil || fn == nil || index < 0 {
		return
	}
	for len(p.StageProgress) <= index {
		p.StageProgress = append(p.StageProgress, PlanStageProgress{
			Index: len(p.StageProgress),
			State: StageStatePending,
		})
	}
	fn(&p.StageProgress[index])
}

// finalizeStageProgress 计划结束时收尾：仍未结束的阶段按停止标记
func finalizeStageProgress(p *Plan, stopped bool) {
	if p == nil {
		return
	}
	now := time.Now()
	for i := range p.StageProgress {
		item := &p.StageProgress[i]
		if item.State != StageStateRunning {
			continue
		}
		item.CurrentCase = ""
		item.FinishedAt = &now
		if stopped {
			item.State = StageStateSkipped
			if item.Error == "" {
				item.Error = "计划已停止"
			}
		} else if item.CaseFailed > 0 {
			item.State = StageStateFailed
		} else {
			item.State = StageStateDone
		}
	}
}

// runCaseDefault 加载用例、应用阶段覆盖、建任务并等待结束
func (r *PlanRunner) runCaseDefault(ctx context.Context, plan *Plan, stage PlanStage, caseID string) (string, error) {
	store := r.store.Cases()
	if store == nil {
		return "", fmt.Errorf("用例库不可用")
	}
	caseName, ok := store.CaseName(caseID)
	if !ok {
		return "", fmt.Errorf("用例不存在: %s", caseID)
	}
	entry, err := store.CaseEntryPath(caseID)
	if err != nil {
		return "", err
	}
	cfg, err := config.NewLoader().WithLogger(r.logger).LoadFromFile(entry)
	if err != nil {
		return "", fmt.Errorf("用例 %s 加载失败: %w", caseName, err)
	}
	// 计划指定的环境覆盖用例默认环境：本地环境优先，其次读取全局环境配置
	if plan.Environment != "" {
		if err := config.ApplyEnvironment(cfg, plan.Environment); err != nil {
			return "", fmt.Errorf("用例 %s 套用环境 %s 失败: %w", caseName, plan.Environment, err)
		}
	}

	// 阶段覆盖：请求数优先，其次时长；两者都没填就沿用用例自身配置
	// 覆盖时长/请求数时同步处理 advanced.stages，避免执行器按用例阶梯时长重新折算
	// [EN] Apply stage overrides; duration/requests also adjust advanced.stages so the
	// executor does not recompute the case's original staged duration.
	config.ApplyStageOverride(cfg, stage.Concurrency, stage.DurationSeconds, stage.Requests)
	// 计划目标并入用例达标线：用例层判定、计划层汇总
	mergePlanGoalCriteria(cfg, plan.Goal)

	if r.runtime == nil {
		return "", fmt.Errorf("调度器不可用")
	}
	task, err := r.runtime.BuildTask(cfg)
	if err != nil {
		return "", err
	}
	if task.Metadata == nil {
		task.Metadata = map[string]string{}
	}
	task.Metadata["case_id"] = caseID
	task.Metadata["case_name"] = caseName
	task.Metadata["plan_id"] = plan.ID
	task.Metadata["plan_name"] = plan.Name
	task.Metadata["plan_stage"] = stage.Name

	if err := r.runtime.SubmitTask(task); err != nil {
		return "", fmt.Errorf("创建任务失败: %w", err)
	}
	r.runtime.ObserveRun(task)
	store.MarkCaseRun(caseID, task.Id)

	if err := r.runtime.StartTask(task.Id, plan.SlaveIDs, plan.SlaveRegion); err != nil {
		// 启动失败的任务留在队列里只会变成永远待执行的僵尸，直接取消
		_ = r.runtime.CancelTask(task.Id)
		return task.Id, fmt.Errorf("启动任务失败: %w", err)
	}
	r.logger.InfoKV("计划用例已启动",
		"plan_id", plan.ID, "stage", stage.Name, "case_id", caseID, "task_id", task.Id)

	return task.Id, r.waitTask(ctx, task.Id)
}

// planVerdictWait 任务完成后等终态报告判定达标线的最长时间（报告在完成后约 8 秒生成）
const planVerdictWait = 40 * time.Second

// waitTask 轮询任务直到终态；计划被停止时顺带停掉在跑的任务
func (r *PlanRunner) waitTask(ctx context.Context, taskID string) error {
	ticker := time.NewTicker(planPollInterval)
	defer ticker.Stop()
	// 执行完成后还要等终态报告：达标线由 Master 汇总后判定，不达标会把任务改判失败
	var completedAt time.Time
	for {
		select {
		case <-ctx.Done():
			if err := r.runtime.StopTask(taskID); err != nil {
				r.logger.WarnKV("停止计划内任务失败", "task_id", taskID, "error", err)
			}
			return fmt.Errorf("计划已停止")
		case <-ticker.C:
			task, ok := r.runtime.GetTask(taskID)
			if !ok || task == nil {
				return fmt.Errorf("任务状态丢失: %s", taskID)
			}
			switch task.State {
			case proto.TaskState_TASK_STATE_COMPLETED:
				if completedAt.IsZero() {
					completedAt = time.Now()
				}
				// 没有运行记录（未启用记录）就没有终态报告可等
				if rec, ok := r.runtime.GetRun(taskID); !ok || rec.GetGeneratedAt() != nil || time.Since(completedAt) > planVerdictWait {
					return nil
				}
			case proto.TaskState_TASK_STATE_FAILED:
				if reason := task.Metadata["failure_reason"]; reason != "" {
					return fmt.Errorf("任务执行失败: %s（%s）", taskID, reason)
				}
				return fmt.Errorf("任务执行失败: %s", taskID)
			case proto.TaskState_TASK_STATE_STOPPED:
				return fmt.Errorf("任务已停止: %s", taskID)
			}
		}
	}
}

// appendPlanRunID 追加任务 ID 并保留最近 planMaxRunIDs 条
func appendPlanRunID(ids []string, taskID string) []string {
	ids = append(ids, taskID)
	if len(ids) > planMaxRunIDs {
		ids = ids[len(ids)-planMaxRunIDs:]
	}
	return ids
}
