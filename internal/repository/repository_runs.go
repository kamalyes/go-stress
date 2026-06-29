/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\distributed\master\pg\runs.go
 * @Description: 运行记录的 PostgreSQL 读写：元数据与摘要入库，产物目录留在磁盘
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

// RunStore 运行记录仓库
type RunStore struct {
	repo *persist.Repository[model.RunModel]
}

// NewRunStore 创建运行记录仓库
func NewRunStore(db *DB) *RunStore {
	return &RunStore{repo: persist.NewRepository[model.RunModel](db.DB)}
}

// List 载入全部运行记录，按开始时间倒序
//
// [EN] Loads every run record ordered by start time descending.
func (s *RunStore) List(ctx context.Context) ([]model.RunModel, error) {
	rows, err := s.repo.ListAll(ctx, "COALESCE(started_at, created_at) DESC")
	if err != nil {
		return nil, fmt.Errorf("查询运行记录失败: %w", err)
	}
	return rows, nil
}

// Save 覆盖写入一条运行记录
//
// [EN] Replaces one run record on task_id conflict.
func (s *RunStore) Save(ctx context.Context, row *model.RunModel) error {
	if row == nil || row.TaskID == "" {
		return fmt.Errorf("任务 ID 为空")
	}
	_, err := s.repo.Upsert(ctx, row, persist.UpsertOptions{
		Target: []string{"task_id"},
		Updates: persist.UpdateColumns(
			"state", "protocol", "target", "concurrency", "spec_hash",
			"slaves", "summary", "artifact_dir", "report_url",
			"created_at", "started_at", "completed_at", "generated_at",
		),
	})
	if err != nil {
		return fmt.Errorf("写入运行记录失败: %w", err)
	}
	return nil
}

// Delete 删除指定运行记录
//
// [EN] Deletes run records by task IDs.
func (s *RunStore) Delete(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := s.repo.DeleteWhere(ctx, persist.In("task_id", ids)); err != nil {
		return fmt.Errorf("删除运行记录失败: %w", err)
	}
	return nil
}
