/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\distributed\master\pg\plans.go
 * @Description: 计划的 PostgreSQL 读写：主表 + 阶段 + 阶段用例 + 最近运行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"fmt"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/persist"
)

// PlanStageRecord 阶段及其用例顺序
type PlanStageRecord struct {
	Stage   model.PlanStageModel
	CaseIDs []string
}

// PlanRecord 一个计划的完整快照：主表一行 + 阶段子表 + 最近运行任务
type PlanRecord struct {
	Plan   model.PlanModel
	Stages []PlanStageRecord
	RunIDs []string
}

// PlanStore 计划仓库
type PlanStore struct {
	plans      *persist.Repository[model.PlanModel]
	stages     *persist.Repository[model.PlanStageModel]
	stageCases *persist.Repository[model.PlanStageCaseModel]
	runs       *persist.Repository[model.PlanRunModel]
}

// NewPlanStore 创建计划仓库
func NewPlanStore(db *DB) *PlanStore {
	return &PlanStore{
		plans:      persist.NewRepository[model.PlanModel](db.DB),
		stages:     persist.NewRepository[model.PlanStageModel](db.DB),
		stageCases: persist.NewRepository[model.PlanStageCaseModel](db.DB),
		runs:       persist.NewRepository[model.PlanRunModel](db.DB),
	}
}

// LoadAll 载入全部计划及其阶段、用例与最近运行
//
// 四条查询各取一层再在内存里拼装：计划总量是几十到几百，一次取完比按计划逐个查省得多
//
// [EN] Loads every plan with its stages, stage cases and recent runs assembled in memory.
func (s *PlanStore) LoadAll(ctx context.Context) ([]*PlanRecord, error) {
	plans, err := s.plans.ListAll(ctx, "name ASC")
	if err != nil {
		return nil, fmt.Errorf("查询计划失败: %w", err)
	}
	if len(plans) == 0 {
		return nil, nil
	}

	stages, err := s.stages.ListAll(ctx, "plan_id ASC, seq ASC")
	if err != nil {
		return nil, fmt.Errorf("查询计划阶段失败: %w", err)
	}
	stageCases, err := s.stageCases.ListAll(ctx, "stage_id ASC, seq ASC")
	if err != nil {
		return nil, fmt.Errorf("查询阶段用例失败: %w", err)
	}
	runs, err := s.runs.ListAll(ctx, "plan_id ASC, seq ASC")
	if err != nil {
		return nil, fmt.Errorf("查询计划运行记录失败: %w", err)
	}

	casesByStage := make(map[uint64][]string, len(stages))
	for _, item := range stageCases {
		casesByStage[item.StageID] = append(casesByStage[item.StageID], item.CaseID)
	}
	stagesByPlan := make(map[string][]PlanStageRecord, len(plans))
	for _, stage := range stages {
		stagesByPlan[stage.PlanID] = append(stagesByPlan[stage.PlanID], PlanStageRecord{
			Stage:   stage,
			CaseIDs: casesByStage[stage.ID],
		})
	}
	runsByPlan := make(map[string][]string, len(plans))
	for _, run := range runs {
		runsByPlan[run.PlanID] = append(runsByPlan[run.PlanID], run.TaskID)
	}

	out := make([]*PlanRecord, 0, len(plans))
	for _, plan := range plans {
		out = append(out, &PlanRecord{
			Plan:   plan,
			Stages: stagesByPlan[plan.ID],
			RunIDs: runsByPlan[plan.ID],
		})
	}
	return out, nil
}

// Save 覆盖写入一个计划
//
// 阶段与用例整体替换：阶段数量少、改动频繁，删了重建比逐条 diff 简单，
// 事务保证「主表已更新、子表还是旧的」这种半截状态不会出现
//
// [EN] Replaces a plan together with its stages, stage cases and run list inside one transaction.
func (s *PlanStore) Save(ctx context.Context, record *PlanRecord) error {
	if record == nil {
		return fmt.Errorf("计划不能为空")
	}
	plan := record.Plan
	if plan.ID == "" {
		return fmt.Errorf("计划 ID 不能为空")
	}

	return s.plans.WithTx(ctx, func(ctx context.Context) error {
		if err := s.plans.Save(ctx, &plan); err != nil {
			return fmt.Errorf("保存计划失败: %w", err)
		}
		if _, err := s.stageCases.DeleteWhere(ctx, persist.Eq("plan_id", plan.ID)); err != nil {
			return fmt.Errorf("清理阶段用例失败: %w", err)
		}
		if _, err := s.stages.DeleteWhere(ctx, persist.Eq("plan_id", plan.ID)); err != nil {
			return fmt.Errorf("清理计划阶段失败: %w", err)
		}

		for index, item := range record.Stages {
			stage := item.Stage
			stage.ID = 0
			stage.PlanID = plan.ID
			stage.Seq = index
			if _, err := s.stages.Create(ctx, &stage); err != nil {
				return fmt.Errorf("保存计划阶段失败: %w", err)
			}
			if len(item.CaseIDs) == 0 {
				continue
			}
			rows := make([]*model.PlanStageCaseModel, 0, len(item.CaseIDs))
			for caseIndex, caseID := range item.CaseIDs {
				rows = append(rows, &model.PlanStageCaseModel{
					StageID: stage.ID,
					PlanID:  plan.ID,
					Seq:     caseIndex,
					CaseID:  caseID,
				})
			}
			if err := s.stageCases.CreateBatch(ctx, rows); err != nil {
				return fmt.Errorf("保存阶段用例失败: %w", err)
			}
		}

		if _, err := s.runs.DeleteWhere(ctx, persist.Eq("plan_id", plan.ID)); err != nil {
			return fmt.Errorf("清理计划运行记录失败: %w", err)
		}
		if len(record.RunIDs) > 0 {
			rows := make([]*model.PlanRunModel, 0, len(record.RunIDs))
			for index, taskID := range record.RunIDs {
				rows = append(rows, &model.PlanRunModel{PlanID: plan.ID, TaskID: taskID, Seq: index})
			}
			if err := s.runs.CreateBatch(ctx, rows); err != nil {
				return fmt.Errorf("保存计划运行记录失败: %w", err)
			}
		}
		return nil
	})
}

// Delete 删除计划及其阶段、用例与运行记录
//
// [EN] Deletes a plan and its stages, stage cases and run records inside one transaction.
func (s *PlanStore) Delete(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("计划 ID 不能为空")
	}
	return s.plans.WithTx(ctx, func(ctx context.Context) error {
		if _, err := s.stageCases.DeleteWhere(ctx, persist.Eq("plan_id", id)); err != nil {
			return fmt.Errorf("删除阶段用例失败: %w", err)
		}
		if _, err := s.stages.DeleteWhere(ctx, persist.Eq("plan_id", id)); err != nil {
			return fmt.Errorf("删除计划阶段失败: %w", err)
		}
		if _, err := s.runs.DeleteWhere(ctx, persist.Eq("plan_id", id)); err != nil {
			return fmt.Errorf("删除计划运行记录失败: %w", err)
		}
		if _, err := s.plans.DeleteWhere(ctx, persist.Eq("id", id)); err != nil {
			return fmt.Errorf("删除计划失败: %w", err)
		}
		return nil
	})
}

// UpdateFolder 批量改目录：目录改名/合并时把计划整体挂到新目录下
//
// [EN] Moves every plan under fromFolderID to toFolderID and returns affected rows.
func (s *PlanStore) UpdateFolder(ctx context.Context, fromFolderID, toFolderID string) (int64, error) {
	affected, err := s.plans.UpdateWhere(ctx, map[string]any{"folder_id": toFolderID}, persist.Eq("folder_id", fromFolderID))
	if err != nil {
		return 0, fmt.Errorf("更新计划目录失败: %w", err)
	}
	return affected, nil
}
