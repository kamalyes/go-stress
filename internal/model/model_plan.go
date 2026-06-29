/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_plan.go
 * @Description: 计划、阶段与阶段内用例模型（ops.plans / ops.plan_stages / ops.plan_stage_cases / ops.plan_runs）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// PlanModel 计划主表（ops.plans）
//
// 只放「一个计划一份」的字段；阶段与阶段内用例拆到子表，
// 这样报表可以直接 join 出「计划 → 阶段 → 用例」的关系，不必在 JSON 里翻结构
type PlanModel struct {
	ID                     string     `gorm:"column:id;type:text;primaryKey;comment:计划ID" json:"id"`
	Name                   string     `gorm:"column:name;type:text;not null;comment:计划名称" json:"name"`
	Description            string     `gorm:"column:description;type:text;comment:计划描述" json:"description"`
	FolderID               string     `gorm:"column:folder_id;type:text;index;comment:所属目录ID" json:"folder_id"`
	Enabled                bool       `gorm:"column:enabled;not null;default:true;comment:是否启用" json:"enabled"`
	TriggerMode            string     `gorm:"column:trigger_mode;type:text;not null;default:manual;comment:触发方式（manual/interval/cron）" json:"trigger_mode"`
	TriggerIntervalSeconds int        `gorm:"column:trigger_interval_seconds;not null;default:0;comment:间隔触发秒数" json:"trigger_interval_seconds"`
	TriggerCron            string     `gorm:"column:trigger_cron;type:text;comment:定时触发 cron 表达式" json:"trigger_cron"`
	Running                bool       `gorm:"column:running;not null;default:false;comment:是否运行中" json:"running"`
	CurrentStage           string     `gorm:"column:current_stage;type:text;comment:当前阶段名称" json:"current_stage"`
	CurrentCase            string     `gorm:"column:current_case;type:text;comment:当前用例ID" json:"current_case"`
	LastError              string     `gorm:"column:last_error;type:text;comment:最近一次错误" json:"last_error"`
	LastRunAt              *time.Time `gorm:"column:last_run_at;comment:最近运行时间" json:"last_run_at"`
	GoalText               string     `gorm:"column:goal;type:text;comment:计划目标（JSON：描述、标准与最近判定）" json:"goal"`
	AuditFields            `gorm:"embedded"`
}

// TableName 指定表名 | [EN] Table name
func (PlanModel) TableName() string { return SchemaOps + ".plans" }

// TableComment 指定表注释 | [EN] Table comment
func (PlanModel) TableComment() string { return "测试计划" }

// PlanStageModel 计划阶段（ops.plan_stages）
type PlanStageModel struct {
	ID              uint64 `gorm:"column:id;primaryKey;autoIncrement;comment:阶段ID" json:"id"`
	PlanID          string `gorm:"column:plan_id;type:text;not null;index;comment:所属计划ID" json:"plan_id"`
	Seq             int    `gorm:"column:seq;not null;comment:阶段序号" json:"seq"`
	Name            string `gorm:"column:name;type:text;not null;comment:阶段名称" json:"name"`
	Concurrency     uint64 `gorm:"column:concurrency;not null;default:0;comment:并发数" json:"concurrency"`
	DurationSeconds int    `gorm:"column:duration_seconds;not null;default:0;comment:持续时间（秒）" json:"duration_seconds"`
	Requests        uint64 `gorm:"column:requests;not null;default:0;comment:目标请求数" json:"requests"`
	ContinueOnError bool   `gorm:"column:continue_on_error;not null;default:false;comment:失败后是否继续" json:"continue_on_error"`
	PauseSeconds    int    `gorm:"column:pause_seconds;not null;default:0;comment:阶段间暂停（秒）" json:"pause_seconds"`
}

// TableName 指定表名 | [EN] Table name
func (PlanStageModel) TableName() string { return SchemaOps + ".plan_stages" }

// TableComment 指定表注释 | [EN] Table comment
func (PlanStageModel) TableComment() string { return "计划阶段" }

// PlanStageCaseModel 阶段内的用例（ops.plan_stage_cases）：seq 决定串行顺序
type PlanStageCaseModel struct {
	ID      uint64 `gorm:"column:id;primaryKey;autoIncrement;comment:主键ID" json:"id"`
	StageID uint64 `gorm:"column:stage_id;not null;index;comment:所属阶段ID" json:"stage_id"`
	PlanID  string `gorm:"column:plan_id;type:text;not null;index;comment:所属计划ID" json:"plan_id"`
	Seq     int    `gorm:"column:seq;not null;comment:用例序号" json:"seq"`
	CaseID  string `gorm:"column:case_id;type:text;not null;comment:用例ID" json:"case_id"`
}

// TableName 指定表名 | [EN] Table name
func (PlanStageCaseModel) TableName() string { return SchemaOps + ".plan_stage_cases" }

// TableComment 指定表注释 | [EN] Table comment
func (PlanStageCaseModel) TableComment() string { return "计划阶段内用例" }

// PlanRunModel 计划最近运行的任务 ID（ops.plan_runs）
//
// 单独一张表而不是数组字段：既能保留先后顺序，也方便报表按时间 join
type PlanRunModel struct {
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement;comment:主键ID" json:"id"`
	PlanID    string    `gorm:"column:plan_id;type:text;not null;index;comment:所属计划ID" json:"plan_id"`
	TaskID    string    `gorm:"column:task_id;type:text;not null;comment:任务ID" json:"task_id"`
	Seq       int       `gorm:"column:seq;not null;comment:运行序号" json:"seq"`
	CreatedAt time.Time `gorm:"column:created_at;not null;comment:创建时间" json:"created_at"`
}

// TableName 指定表名 | [EN] Table name
func (PlanRunModel) TableName() string { return SchemaOps + ".plan_runs" }

// TableComment 指定表注释 | [EN] Table comment
func (PlanRunModel) TableComment() string { return "计划运行任务" }
