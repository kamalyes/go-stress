/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\model\model_plan_domain.go
 * @Description: 计划领域投影：阶段、触发方式与最近运行摘要（仓储与领域共用同一表示）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// PlanStage 计划中的一个阶段
//
// 阶段内的用例按顺序串行执行；并发、时长、请求数是这一阶段的覆盖值，
// 留空表示沿用用例自身的配置
type PlanStage struct {
	Name            string   `json:"name"`
	Cases           []string `json:"cases"`                       // case_id 列表，按顺序执行
	Concurrency     uint64   `json:"concurrency,omitempty"`       // 覆盖用例并发
	DurationSeconds int      `json:"duration_seconds,omitempty"`  // 覆盖用例时长（秒）
	Requests        uint64   `json:"requests,omitempty"`          // 覆盖用例请求数，优先于时长
	ContinueOnError bool     `json:"continue_on_error,omitempty"` // 用例失败后是否继续
	PauseSeconds    int      `json:"pause_seconds,omitempty"`     // 阶段结束后等待多久再进入下一阶段
}

// PlanTrigger 计划触发方式
//
// 支持手动、固定间隔、cron、一次性、每小时、每天与每周；
// Retry 控制失败重试次数、间隔与是否指数退避
//
// [EN] Trigger rule supporting manual, interval, cron, once, hourly, daily and weekly modes
// [EN] plus failure retry policy.
type PlanTrigger struct {
	Mode            string     `json:"mode"`                       // manual / interval / cron / once / hourly / daily / weekly
	IntervalSeconds int        `json:"interval_seconds,omitempty"` // interval 模式的间隔（秒）
	Cron            string     `json:"cron,omitempty"`             // cron 模式的 5 段表达式（分 时 日 月 周）
	RunAt           *time.Time `json:"run_at,omitempty"`           // once 模式的触发时刻；daily/weekly 可指定时分
	Retry           PlanRetry  `json:"retry,omitempty"`            // 失败重试策略
}

// PlanRetry 计划失败重试策略
type PlanRetry struct {
	MaxRetries           int  `json:"max_retries,omitempty"`            // 失败后最多重试次数（0 表示不重试）
	RetryIntervalSeconds int  `json:"retry_interval_seconds,omitempty"` // 重试基础间隔（秒）
	Backoff              bool `json:"backoff,omitempty"`                // 是否指数退避（间隔逐次翻倍）
}

// PlanGoal 计划目标：可验收的达标标准
//
// Criteria 复用 thresholds 的「指标 → 表达式列表」语法，执行时并入每个用例的达标线；
// Status 记录最近一次计划的判定结果，供列表与详情页展示目标闸门状态
//
// [EN] Plan goal: acceptance criteria reusing the thresholds expression dialect. Criteria are merged
// [EN] into each case's thresholds at execution time; Status stores the latest gate verdict.
type PlanGoal struct {
	Description string              `json:"description,omitempty"`
	Criteria    map[string][]string `json:"criteria,omitempty"`
	Status      string              `json:"status,omitempty"`       // met / unmet / skipped
	Summary     string              `json:"summary,omitempty"`      // 判定摘要 | [EN] verdict summary
	EvaluatedAt *time.Time          `json:"evaluated_at,omitempty"` // 最近判定时间 | [EN] last evaluated time
}

// Clone 复制一份目标，避免调用方改动内部 map
//
// [EN] Deep-copies a plan goal so callers cannot mutate the stored criteria map.
func (g *PlanGoal) Clone() *PlanGoal {
	if g == nil {
		return nil
	}
	cp := *g
	if g.Criteria != nil {
		cp.Criteria = make(map[string][]string, len(g.Criteria))
		for metric, exprs := range g.Criteria {
			cp.Criteria[metric] = append([]string(nil), exprs...)
		}
	}
	if g.EvaluatedAt != nil {
		at := *g.EvaluatedAt
		cp.EvaluatedAt = &at
	}
	return &cp
}

// Plan 压测计划领域投影
type Plan struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	Description   string              `json:"description,omitempty"`
	FolderID      string              `json:"folder_id,omitempty"` // 所属目录：空串表示未分组
	Enabled       bool                `json:"enabled"`
	Environment   string              `json:"environment,omitempty"`    // 执行时套用的环境名（全局环境或用例内环境）
	ExecutionMode string              `json:"execution_mode,omitempty"` // sequential（阶段串行，默认）/ parallel（阶段并行）
	SlaveIDs      []string            `json:"slave_ids,omitempty"`      // 指定执行节点
	SlaveRegion   string              `json:"slave_region,omitempty"`   // 指定区域节点
	Stages        []PlanStage         `json:"stages"`
	Trigger       PlanTrigger         `json:"trigger"`
	Goal          *PlanGoal           `json:"goal,omitempty"` // 目标闸门：可验收标准与最近判定
	CreatedAt     time.Time           `json:"created_at"`
	UpdatedAt     time.Time           `json:"updated_at"`
	LastRunAt     time.Time           `json:"last_run_at,omitempty"`
	NextRunAt     time.Time           `json:"next_run_at,omitempty"`
	LastRunIDs    []string            `json:"last_run_ids,omitempty"`
	Running       bool                `json:"running"`
	CurrentStage  string              `json:"current_stage,omitempty"`
	CurrentCase   string              `json:"current_case,omitempty"`
	LastError     string              `json:"last_error,omitempty"`
	StageProgress []PlanStageProgress `json:"stage_progress,omitempty"`
	// ConsecutiveFailures 连续失败次数：成功后清零，达到阈值自动暂停定时计划
	ConsecutiveFailures int `json:"consecutive_failures,omitempty"`
	// PausedReason 暂停原因：自动暂停时写明连续失败次数
	PausedReason string `json:"paused_reason,omitempty"`
}

// Clone 复制一份计划，避免把内部状态直接交给调用方
func (p *Plan) Clone() *Plan {
	if p == nil {
		return nil
	}
	cp := *p
	cp.Stages = make([]PlanStage, len(p.Stages))
	for i, stage := range p.Stages {
		cp.Stages[i] = stage
		if len(stage.Cases) > 0 {
			cp.Stages[i].Cases = append([]string(nil), stage.Cases...)
		}
	}
	if len(p.LastRunIDs) > 0 {
		cp.LastRunIDs = append([]string(nil), p.LastRunIDs...)
	}
	if len(p.SlaveIDs) > 0 {
		cp.SlaveIDs = append([]string(nil), p.SlaveIDs...)
	}
	if len(p.StageProgress) > 0 {
		cp.StageProgress = make([]PlanStageProgress, len(p.StageProgress))
		for i, progress := range p.StageProgress {
			cp.StageProgress[i] = progress
			if len(progress.TaskIDs) > 0 {
				cp.StageProgress[i].TaskIDs = append([]string(nil), progress.TaskIDs...)
			}
			if progress.StartedAt != nil {
				at := *progress.StartedAt
				cp.StageProgress[i].StartedAt = &at
			}
			if progress.FinishedAt != nil {
				at := *progress.FinishedAt
				cp.StageProgress[i].FinishedAt = &at
			}
		}
	}
	cp.Goal = p.Goal.Clone()
	if p.Trigger.RunAt != nil {
		at := *p.Trigger.RunAt
		cp.Trigger.RunAt = &at
	}
	return &cp
}

// RunBrief 计划历史任务摘要
type RunBrief struct {
	TaskID    string `json:"task_id"`
	State     string `json:"state"`
	Target    string `json:"target,omitempty"`
	ReportURL string `json:"report_url,omitempty"`
}

// 阶段执行状态
//
// [EN] Stage execution states.
const (
	StageStatePending = "pending"
	StageStateRunning = "running"
	StageStateDone    = "done"
	StageStateFailed  = "failed"
	StageStateSkipped = "skipped"
)

// PlanStageProgress 单个阶段的执行进度与失败原因
//
// [EN] Execution progress and failure reason of one plan stage.
type PlanStageProgress struct {
	Index       int        `json:"index"`
	Name        string     `json:"name"`
	State       string     `json:"state"`
	CaseTotal   int        `json:"case_total,omitempty"`
	CaseDone    int        `json:"case_done,omitempty"`
	CaseFailed  int        `json:"case_failed,omitempty"`
	CurrentCase string     `json:"current_case,omitempty"`
	TaskIDs     []string   `json:"task_ids,omitempty"`
	Error       string     `json:"error,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}
