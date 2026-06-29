/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_plans_pg.go
 * @Description: 计划的 PostgreSQL 仓储实现：领域模型与主从表记录之间的映射
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/kamalyes/go-stress/internal/model"
)

// PGPlanRepository 计划的 PostgreSQL 存储实现
type PGPlanRepository struct {
	store *PlanStore
}

// NewPGPlanRepository 创建 PostgreSQL 存储的计划仓库
//
// [EN] Creates the PostgreSQL-backed plan repository.
func NewPGPlanRepository(db *DB) *PGPlanRepository {
	return &PGPlanRepository{store: NewPlanStore(db)}
}

// Location 存储位置
//
// [EN] Reports the storage location.
func (r *PGPlanRepository) Location() string { return "postgres://ops.plans" }

// Load 载入全部计划
//
// [EN] Loads every plan.
func (r *PGPlanRepository) Load() ([]*model.Plan, error) {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()

	records, err := r.store.LoadAll(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*model.Plan, 0, len(records))
	for _, record := range records {
		out = append(out, planFromRecord(record))
	}
	return out, nil
}

// Save 覆盖写入一个计划
//
// [EN] Saves one plan.
func (r *PGPlanRepository) Save(p *model.Plan) error {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()
	return r.store.Save(ctx, planToRecord(p))
}

// Remove 删除一个计划
//
// [EN] Deletes one plan.
func (r *PGPlanRepository) Remove(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()
	return r.store.Delete(ctx, id)
}

// planToRecord 领域模型 → 数据库行
func planToRecord(p *model.Plan) *PlanRecord {
	row := model.PlanModel{
		ID:                     p.ID,
		Name:                   p.Name,
		Description:            p.Description,
		FolderID:               p.FolderID,
		Enabled:                p.Enabled,
		TriggerMode:            p.Trigger.Mode,
		TriggerIntervalSeconds: p.Trigger.IntervalSeconds,
		TriggerCron:            p.Trigger.Cron,
		Running:                p.Running,
		CurrentStage:           p.CurrentStage,
		CurrentCase:            p.CurrentCase,
		LastError:              p.LastError,
		AuditFields: model.AuditFields{
			CreatedAt: p.CreatedAt,
			UpdatedAt: p.UpdatedAt,
		},
	}
	if row.TriggerMode == "" {
		row.TriggerMode = "manual"
	}
	if !p.LastRunAt.IsZero() {
		lastRunAt := p.LastRunAt
		row.LastRunAt = &lastRunAt
	}
	// 目标闸门整体以 JSON 落一列：描述、标准与最近判定总是一起读写，拆列只会增加映射噪音
	// [EN] The goal is persisted as one JSON column: description, criteria and verdict are always read/written together.
	if p.Goal != nil {
		if data, err := json.Marshal(p.Goal); err == nil {
			row.GoalText = string(data)
		}
	}

	stages := make([]PlanStageRecord, 0, len(p.Stages))
	for index, stage := range p.Stages {
		stages = append(stages, PlanStageRecord{
			Stage: model.PlanStageModel{
				PlanID:          p.ID,
				Seq:             index,
				Name:            stage.Name,
				Concurrency:     stage.Concurrency,
				DurationSeconds: stage.DurationSeconds,
				Requests:        stage.Requests,
				ContinueOnError: stage.ContinueOnError,
				PauseSeconds:    stage.PauseSeconds,
			},
			CaseIDs: append([]string(nil), stage.Cases...),
		})
	}
	return &PlanRecord{
		Plan:   row,
		Stages: stages,
		RunIDs: append([]string(nil), p.LastRunIDs...),
	}
}

// planFromRecord 数据库行 → 领域模型
func planFromRecord(record *PlanRecord) *model.Plan {
	if record == nil {
		return nil
	}
	row := record.Plan
	p := &model.Plan{
		ID:          row.ID,
		Name:        row.Name,
		Description: row.Description,
		FolderID:    row.FolderID,
		Enabled:     row.Enabled,
		Trigger:     model.PlanTrigger{Mode: row.TriggerMode, IntervalSeconds: row.TriggerIntervalSeconds, Cron: row.TriggerCron},
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
		LastError:   row.LastError,
	}
	if row.LastRunAt != nil {
		p.LastRunAt = *row.LastRunAt
	}
	if len(record.Stages) > 0 {
		p.Stages = make([]model.PlanStage, 0, len(record.Stages))
		for _, item := range record.Stages {
			p.Stages = append(p.Stages, model.PlanStage{
				Name:            item.Stage.Name,
				Cases:           append([]string(nil), item.CaseIDs...),
				Concurrency:     item.Stage.Concurrency,
				DurationSeconds: item.Stage.DurationSeconds,
				Requests:        item.Stage.Requests,
				ContinueOnError: item.Stage.ContinueOnError,
				PauseSeconds:    item.Stage.PauseSeconds,
			})
		}
	}
	if len(record.RunIDs) > 0 {
		p.LastRunIDs = append([]string(nil), record.RunIDs...)
	}
	if strings.TrimSpace(row.GoalText) != "" {
		var goal model.PlanGoal
		if err := json.Unmarshal([]byte(row.GoalText), &goal); err == nil {
			p.Goal = &goal
		}
	}
	return p
}
