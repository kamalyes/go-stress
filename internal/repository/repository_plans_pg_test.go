/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_plans_pg_test.go
 * @Description: 计划 PostgreSQL 仓储测试：领域模型与主从表记录的映射
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// TestPlanRecordMapping 领域模型与主从表记录往返一致
func TestPlanRecordMapping(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	p := &model.Plan{
		ID:          "plan-1",
		Name:        "回归计划",
		Description: "desc",
		FolderID:    "folder-1",
		Enabled:     true,
		Stages: []model.PlanStage{
			{Name: "一", Cases: []string{"case-1"}, Concurrency: 5, DurationSeconds: 30, Requests: 100, ContinueOnError: true, PauseSeconds: 2},
			{Name: "二", Cases: []string{"case-2", "case-3"}},
		},
		Trigger:    model.PlanTrigger{Mode: "interval", IntervalSeconds: 60},
		CreatedAt:  now,
		UpdatedAt:  now,
		LastRunAt:  now,
		LastRunIDs: []string{"task-1", "task-2"},
	}

	record := planToRecord(p)
	if record.Plan.ID != p.ID || len(record.Stages) != 2 || record.Stages[0].Stage.Seq != 0 || record.Stages[1].Stage.Seq != 1 {
		t.Fatalf("记录映射错误: %+v", record)
	}
	if record.Plan.LastRunAt == nil || !record.Plan.LastRunAt.Equal(now) {
		t.Fatalf("最近运行时间未映射: %+v", record.Plan.LastRunAt)
	}
	if len(record.Stages[1].CaseIDs) != 2 {
		t.Fatalf("阶段用例未映射: %+v", record.Stages[1].CaseIDs)
	}

	back := planFromRecord(record)
	if back == nil || back.ID != p.ID || back.Name != p.Name || back.FolderID != p.FolderID {
		t.Fatalf("回转计划不符: %+v", back)
	}
	if len(back.Stages) != 2 || back.Stages[0].Concurrency != 5 || !back.Stages[0].ContinueOnError || back.Stages[1].Name != "二" {
		t.Fatalf("回转阶段不符: %+v", back.Stages)
	}
	if back.Trigger.Mode != "interval" || back.Trigger.IntervalSeconds != 60 {
		t.Fatalf("回转触发配置不符: %+v", back.Trigger)
	}
	if !back.LastRunAt.Equal(now) || len(back.LastRunIDs) != 2 {
		t.Fatalf("回转运行信息不符: %+v", back)
	}

	if planFromRecord(nil) != nil {
		t.Fatal("空记录应返回 nil")
	}
	emptyTrigger := planToRecord(&model.Plan{ID: "plan-2"})
	if emptyTrigger.Plan.TriggerMode != "manual" {
		t.Fatalf("空触发模式应默认 manual，实际: %s", emptyTrigger.Plan.TriggerMode)
	}
}

// TestPGPlanRepositoryMeta 计划 PostgreSQL 仓储元信息
func TestPGPlanRepositoryMeta(t *testing.T) {
	repo := NewPGPlanRepository(newTestDB(t))
	if repo.Location() != "postgres://ops.plans" {
		t.Fatalf("位置不符: %s", repo.Location())
	}
}
