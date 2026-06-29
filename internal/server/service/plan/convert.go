/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\plan\convert.go
 * @Description: 计划领域模型与 proto 之间的显式类型转换（枚举逐项映射，不做反射桥接）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreplan "github.com/kamalyes/go-stress/internal/core/plan"
	"github.com/kamalyes/go-stress/internal/model"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// planToPB 计划领域模型转协议
//
// [EN] Converts a plan domain value into its proto message.
func planToPB(p *coreplan.Plan) *consolepb.Plan {
	if p == nil {
		return nil
	}
	out := &consolepb.Plan{
		Id:                  p.ID,
		Name:                p.Name,
		Description:         p.Description,
		FolderId:            p.FolderID,
		Enabled:             p.Enabled,
		Trigger:             planTriggerToPB(p.Trigger),
		CreatedAt:           timeToPB(p.CreatedAt),
		UpdatedAt:           timeToPB(p.UpdatedAt),
		LastRunAt:           timeToPB(p.LastRunAt),
		NextRunAt:           timeToPB(p.NextRunAt),
		LastRunIds:          append([]string(nil), p.LastRunIDs...),
		Running:             p.Running,
		CurrentStage:        p.CurrentStage,
		CurrentCase:         p.CurrentCase,
		LastError:           p.LastError,
		Environment:         p.Environment,
		ExecutionMode:       p.ExecutionMode,
		SlaveIds:            append([]string(nil), p.SlaveIDs...),
		SlaveRegion:         p.SlaveRegion,
		Goal:                planGoalToPB(p.Goal),
		ConsecutiveFailures: clampInt32(int64(p.ConsecutiveFailures)),
		PausedReason:        p.PausedReason,
	}
	if len(p.StageProgress) > 0 {
		out.StageProgress = make([]*consolepb.PlanStageProgress, 0, len(p.StageProgress))
		for i := range p.StageProgress {
			out.StageProgress = append(out.StageProgress, planStageProgressToPB(p.StageProgress[i]))
		}
	}
	if len(p.Stages) > 0 {
		out.Stages = make([]*consolepb.PlanStage, 0, len(p.Stages))
		for i := range p.Stages {
			out.Stages = append(out.Stages, planStageToPB(p.Stages[i]))
		}
	}
	return out
}

// plansToPB 计划列表转协议
//
// [EN] Converts a plan slice into proto messages.
func plansToPB(items []*coreplan.Plan) []*consolepb.Plan {
	out := make([]*consolepb.Plan, 0, len(items))
	for _, item := range items {
		out = append(out, planToPB(item))
	}
	return out
}

// planGoalToPB 计划目标转协议
//
// [EN] Converts a plan goal into its proto message.
func planGoalToPB(goal *coreplan.PlanGoal) *consolepb.PlanGoal {
	if goal == nil {
		return nil
	}
	out := &consolepb.PlanGoal{
		Description: goal.Description,
		Status:      goal.Status,
		Summary:     goal.Summary,
	}
	if len(goal.Criteria) > 0 {
		out.Criteria = make(map[string]*consolepb.StringList, len(goal.Criteria))
		for metric, exprs := range goal.Criteria {
			out.Criteria[metric] = &consolepb.StringList{Values: append([]string(nil), exprs...)}
		}
	}
	if goal.EvaluatedAt != nil {
		out.EvaluatedAt = timeToPB(*goal.EvaluatedAt)
	}
	return out
}

// planGoalFromPB 计划目标协议转领域
//
// [EN] Converts a proto plan goal into the domain type.
func planGoalFromPB(goal *consolepb.PlanGoal) *coreplan.PlanGoal {
	if goal == nil {
		return nil
	}
	out := &coreplan.PlanGoal{
		Description: goal.GetDescription(),
	}
	if len(goal.GetCriteria()) > 0 {
		out.Criteria = make(map[string][]string, len(goal.GetCriteria()))
		for metric, list := range goal.GetCriteria() {
			if list == nil {
				continue
			}
			out.Criteria[metric] = append([]string(nil), list.GetValues()...)
		}
	}
	return out
}

// planStageToPB 计划阶段转协议
//
// [EN] Converts one plan stage into its proto message.
func planStageToPB(stage coreplan.PlanStage) *consolepb.PlanStage {
	return &consolepb.PlanStage{
		Name:            stage.Name,
		Cases:           append([]string(nil), stage.Cases...),
		Concurrency:     float64(stage.Concurrency),
		DurationSeconds: clampInt32(int64(stage.DurationSeconds)),
		Requests:        float64(stage.Requests),
		ContinueOnError: stage.ContinueOnError,
		PauseSeconds:    clampInt32(int64(stage.PauseSeconds)),
	}
}

// planTriggerToPB 触发方式转协议
//
// [EN] Converts a plan trigger into its proto message.
func planTriggerToPB(trigger coreplan.PlanTrigger) *consolepb.PlanTrigger {
	out := &consolepb.PlanTrigger{
		Mode:            planTriggerModeToPB(trigger.Mode),
		IntervalSeconds: clampInt32(int64(trigger.IntervalSeconds)),
		Cron:            trigger.Cron,
		Retry: &consolepb.PlanRetry{
			MaxRetries:           clampInt32(int64(trigger.Retry.MaxRetries)),
			RetryIntervalSeconds: clampInt32(int64(trigger.Retry.RetryIntervalSeconds)),
			Backoff:              trigger.Retry.Backoff,
		},
	}
	if trigger.RunAt != nil {
		out.RunAt = timeToPB(*trigger.RunAt)
	}
	return out
}

// planTriggerModeToPB 触发模式字面量转枚举
//
// [EN] Maps the trigger mode literal onto its proto enum.
func planTriggerModeToPB(mode string) consolepb.PlanTriggerMode {
	switch mode {
	case "manual":
		return consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_MANUAL
	case "interval":
		return consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_INTERVAL
	case "cron":
		return consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_CRON
	case "once":
		return consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_ONCE
	case "hourly":
		return consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_HOURLY
	case "daily":
		return consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_DAILY
	case "weekly":
		return consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_WEEKLY
	default:
		return consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_UNSPECIFIED
	}
}

// planTriggerModeFromPB 触发模式枚举转字面量；未设置返回空串，由领域层补默认值
//
// [EN] Maps the proto enum back to the domain literal; unset becomes an empty string.
func planTriggerModeFromPB(mode consolepb.PlanTriggerMode) string {
	switch mode {
	case consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_MANUAL:
		return "manual"
	case consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_INTERVAL:
		return "interval"
	case consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_CRON:
		return "cron"
	case consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_ONCE:
		return "once"
	case consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_HOURLY:
		return "hourly"
	case consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_DAILY:
		return "daily"
	case consolepb.PlanTriggerMode_PLAN_TRIGGER_MODE_WEEKLY:
		return "weekly"
	default:
		return ""
	}
}

// planFromCreatePB 新建请求转领域入参
//
// [EN] Converts a create request into a domain plan input.
func planFromCreatePB(req *consolepb.CreatePlanRequest) coreplan.Plan {
	return coreplan.Plan{
		Name:          req.GetName(),
		Description:   req.GetDescription(),
		FolderID:      req.GetFolderId(),
		Enabled:       req.GetEnabled(),
		Environment:   req.GetEnvironment(),
		ExecutionMode: req.GetExecutionMode(),
		SlaveIDs:      append([]string(nil), req.GetSlaveIds()...),
		SlaveRegion:   req.GetSlaveRegion(),
		Stages:        planStagesFromPB(req.GetStages()),
		Trigger:       planTriggerFromPB(req.GetTrigger()),
		Goal:          planGoalFromPB(req.GetGoal()),
	}
}

// planFromUpdatePB 更新请求转领域入参
//
// [EN] Converts an update request into a domain plan input.
func planFromUpdatePB(req *consolepb.UpdatePlanRequest) coreplan.Plan {
	return coreplan.Plan{
		Name:          req.GetName(),
		Description:   req.GetDescription(),
		FolderID:      req.GetFolderId(),
		Enabled:       req.GetEnabled(),
		Environment:   req.GetEnvironment(),
		ExecutionMode: req.GetExecutionMode(),
		SlaveIDs:      append([]string(nil), req.GetSlaveIds()...),
		SlaveRegion:   req.GetSlaveRegion(),
		Stages:        planStagesFromPB(req.GetStages()),
		Trigger:       planTriggerFromPB(req.GetTrigger()),
		Goal:          planGoalFromPB(req.GetGoal()),
	}
}

// planStagesFromPB 阶段列表转领域
//
// [EN] Converts proto stages into domain stages.
func planStagesFromPB(items []*consolepb.PlanStage) []coreplan.PlanStage {
	if len(items) == 0 {
		return nil
	}
	out := make([]coreplan.PlanStage, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, coreplan.PlanStage{
			Name:            item.GetName(),
			Cases:           append([]string(nil), item.GetCases()...),
			Concurrency:     nonNegativeUint64(item.GetConcurrency()),
			DurationSeconds: int(item.GetDurationSeconds()),
			Requests:        nonNegativeUint64(item.GetRequests()),
			ContinueOnError: item.GetContinueOnError(),
			PauseSeconds:    int(item.GetPauseSeconds()),
		})
	}
	return out
}

// planTriggerFromPB 触发方式转领域
//
// [EN] Converts a proto trigger into the domain trigger.
func planTriggerFromPB(item *consolepb.PlanTrigger) coreplan.PlanTrigger {
	if item == nil {
		return coreplan.PlanTrigger{}
	}
	out := coreplan.PlanTrigger{
		Mode:            planTriggerModeFromPB(item.GetMode()),
		IntervalSeconds: int(item.GetIntervalSeconds()),
		Cron:            item.GetCron(),
	}
	if item.GetRunAt() != nil {
		at := item.GetRunAt().AsTime()
		out.RunAt = &at
	}
	if retry := item.GetRetry(); retry != nil {
		out.Retry = coreplan.PlanRetry{
			MaxRetries:           int(retry.GetMaxRetries()),
			RetryIntervalSeconds: int(retry.GetRetryIntervalSeconds()),
			Backoff:              retry.GetBackoff(),
		}
	}
	return out
}

// runBriefsToPB 运行摘要列表转协议
//
// [EN] Converts recent run briefs into proto messages.
func runBriefsToPB(items []coreplan.RunBrief) []*consolepb.PlanRunBrief {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.PlanRunBrief, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.PlanRunBrief{
			TaskId:    item.TaskID,
			State:     taskStateFromString(item.State),
			Target:    item.Target,
			ReportUrl: item.ReportURL,
		})
	}
	return out
}

// taskStateFromString 任务状态字面量转枚举：领域侧来自运行记录枚举的 String()
//
// [EN] Maps the task state literal (from RunRecord.State.String()) back to the enum.
func taskStateFromString(state string) proto.TaskState {
	if value, ok := proto.TaskState_value[state]; ok {
		return proto.TaskState(value)
	}
	return proto.TaskState_TASK_STATE_UNSPECIFIED
}

// timeToPB 时间转 proto 时间戳；零值返回 nil 以便省略
//
// [EN] Converts a time into a proto timestamp; zero values are omitted.
func timeToPB(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// nonNegativeUint64 浮点转无符号整数，负数按 0 处理
//
// [EN] Converts a float64 into uint64, clamping negatives to zero.
func nonNegativeUint64(v float64) uint64 {
	if v <= 0 {
		return 0
	}
	return uint64(v)
}

// clampInt32 int64 转 int32，截断到合法范围
//
// [EN] Clamps an int64 into the int32 range.
func clampInt32(v int64) int32 {
	switch {
	case v > int64(^uint32(0)>>1):
		return int32(^uint32(0) >> 1)
	case v < -int64(^uint32(0)>>1)-1:
		return -int32(^uint32(0)>>1) - 1
	default:
		return int32(v)
	}
}

// planStageProgressToPB 阶段执行进度转协议
func planStageProgressToPB(item coreplan.PlanStageProgress) *consolepb.PlanStageProgress {
	out := &consolepb.PlanStageProgress{
		Index:       clampInt32(int64(item.Index)),
		Name:        item.Name,
		State:       planStageStateToPB(item.State),
		CaseTotal:   clampInt32(int64(item.CaseTotal)),
		CaseDone:    clampInt32(int64(item.CaseDone)),
		CaseFailed:  clampInt32(int64(item.CaseFailed)),
		CurrentCase: item.CurrentCase,
		TaskIds:     append([]string(nil), item.TaskIDs...),
		Error:       item.Error,
	}
	if item.StartedAt != nil {
		out.StartedAt = timeToPB(*item.StartedAt)
	}
	if item.FinishedAt != nil {
		out.FinishedAt = timeToPB(*item.FinishedAt)
	}
	return out
}

// planStageStateToPB 阶段状态枚举映射
func planStageStateToPB(state string) consolepb.PlanStageState {
	switch state {
	case model.StageStatePending:
		return consolepb.PlanStageState_PLAN_STAGE_STATE_PENDING
	case model.StageStateRunning:
		return consolepb.PlanStageState_PLAN_STAGE_STATE_RUNNING
	case model.StageStateDone:
		return consolepb.PlanStageState_PLAN_STAGE_STATE_DONE
	case model.StageStateFailed:
		return consolepb.PlanStageState_PLAN_STAGE_STATE_FAILED
	case model.StageStateSkipped:
		return consolepb.PlanStageState_PLAN_STAGE_STATE_SKIPPED
	default:
		return consolepb.PlanStageState_PLAN_STAGE_STATE_UNSPECIFIED
	}
}
