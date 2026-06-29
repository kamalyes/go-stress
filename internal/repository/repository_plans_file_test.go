/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_plans_file_test.go
 * @Description: 计划文件仓储测试：计划读写、派生时间不入盘与删除
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// TestFilePlanRepositoryCRUD 计划写入后可完整读回，派生字段 NextRunAt 不落盘
func TestFilePlanRepositoryCRUD(t *testing.T) {
	dir := t.TempDir()
	repo := NewFilePlanRepository(dir, nil)
	if repo.Location() != dir {
		t.Fatalf("计划目录位置不符: %s", repo.Location())
	}

	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	p := &model.Plan{
		ID:          "plan-1",
		Name:        "每日回归",
		Description: "核心链路",
		FolderID:    "folder-1",
		Enabled:     true,
		Stages: []model.PlanStage{
			{Name: "阶段一", Cases: []string{"case-1", "case-2"}, Concurrency: 10},
		},
		Trigger:    model.PlanTrigger{Mode: "cron", Cron: "0 2 * * *"},
		CreatedAt:  now,
		UpdatedAt:  now,
		NextRunAt:  now.Add(24 * time.Hour),
		LastRunIDs: []string{"task-1"},
	}
	if err := repo.Save(p); err != nil {
		t.Fatalf("保存计划失败: %v", err)
	}

	rows, err := repo.Load()
	if err != nil {
		t.Fatalf("载入计划失败: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("计划数量不符: %d", len(rows))
	}
	got := rows[0]
	if got.ID != p.ID || got.Name != p.Name || len(got.Stages) != 1 || len(got.Stages[0].Cases) != 2 {
		t.Fatalf("计划内容不符: %+v", got)
	}
	if got.Trigger.Mode != "cron" || got.Trigger.Cron != "0 2 * * *" {
		t.Fatalf("触发配置不符: %+v", got.Trigger)
	}
	if !got.NextRunAt.IsZero() {
		t.Fatalf("派生字段 NextRunAt 不应落盘: %v", got.NextRunAt)
	}

	if err := repo.Remove(p.ID); err != nil {
		t.Fatalf("删除计划失败: %v", err)
	}
	rows, err = repo.Load()
	if err != nil || len(rows) != 0 {
		t.Fatalf("删除后仍能载入计划: %+v err=%v", rows, err)
	}
}
