/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\distributed\master\pg\cases.go
 * @Description: 用例库的 PostgreSQL 读写：元数据、正文与版本历史
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/persist"
)

// CaseStore 用例仓库
type CaseStore struct {
	repo      *persist.Repository[model.CaseModel]
	revisions *persist.Repository[model.CaseRevisionModel]
}

// NewCaseStore 创建用例仓库
func NewCaseStore(db *DB) *CaseStore {
	return &CaseStore{
		repo:      persist.NewRepository[model.CaseModel](db.DB),
		revisions: persist.NewRepository[model.CaseRevisionModel](db.DB),
	}
}

// List 载入全部用例（含正文）
//
// [EN] Loads every case including its content, ordered by folder and name.
func (s *CaseStore) List(ctx context.Context) ([]model.CaseModel, error) {
	rows, err := s.repo.ListAll(ctx, "folder ASC, name ASC")
	if err != nil {
		return nil, fmt.Errorf("查询用例失败: %w", err)
	}
	return rows, nil
}

// Save 覆盖写入一个用例
//
// 正文留空表示「本次不改内容」（例如只标记一次试跑）：用 COALESCE 保住库里的旧正文，
// 避免调用方漏带内容时把用例清空
//
// [EN] Replaces one case on conflict; an empty content keeps the stored value via COALESCE.
func (s *CaseStore) Save(ctx context.Context, row *model.CaseModel) error {
	if row == nil || row.ID == "" {
		return fmt.Errorf("用例 ID 为空")
	}
	table := model.CaseModel{}.TableName()
	_, err := s.repo.Upsert(ctx, row, persist.UpsertOptions{
		Target: []string{"id"},
		Updates: map[string]any{
			"name":         row.Name,
			"folder":       row.Folder,
			"folder_id":    row.FolderID,
			"tags":         row.TagsText,
			"description":  row.Description,
			"source":       row.Source,
			"format":       row.Format,
			"workspace":    row.Workspace,
			"entry":        row.Entry,
			"size":         row.Size,
			"content":      gorm.Expr("COALESCE(NULLIF(EXCLUDED.content, ''), " + table + ".content)"),
			"last_task_id": row.LastTaskID,
			"last_run_at":  row.LastRunAt,
			"updated_at":   row.UpdatedAt,
		},
	})
	if err != nil {
		return fmt.Errorf("写入用例失败: %w", err)
	}
	return nil
}

// Delete 删除用例及其版本历史
//
// [EN] Deletes a case together with its revision history in one transaction.
func (s *CaseStore) Delete(ctx context.Context, id string) error {
	err := s.repo.WithTx(ctx, func(ctx context.Context) error {
		if _, err := s.revisions.DeleteWhere(ctx, persist.Eq("case_id", id)); err != nil {
			return err
		}
		_, err := s.repo.DeleteWhere(ctx, persist.Eq("id", id))
		return err
	})
	if err != nil {
		return fmt.Errorf("删除用例失败: %w", err)
	}
	return nil
}

// Revisions 返回某个用例的版本列表（旧 → 新），不含正文
//
// [EN] Lists revisions of a case from oldest to newest without content.
func (s *CaseStore) Revisions(ctx context.Context, caseID string) ([]model.CaseRevisionModel, error) {
	var rows []model.CaseRevisionModel
	if err := s.repo.DB(ctx).
		Select("case_id", "seq", "message", "size", "revert_of", "created_at").
		Where("case_id = ?", caseID).
		Order("seq ASC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("查询用例版本失败: %w", err)
	}
	return rows, nil
}

// RevisionContent 读取某个版本的正文
//
// [EN] Loads the content of one revision.
func (s *CaseStore) RevisionContent(ctx context.Context, caseID string, seq int) (string, error) {
	var row model.CaseRevisionModel
	err := s.repo.DB(ctx).
		Select("content").
		Where("case_id = ? AND seq = ?", caseID, seq).
		Take(&row).Error
	if err != nil {
		if persist.IsNotFound(err) {
			return "", fmt.Errorf("版本不存在: v%d", seq)
		}
		return "", fmt.Errorf("查询用例版本失败: %w", err)
	}
	return row.Content, nil
}

// AppendRevision 追加一个版本
//
// 冲突时跳过：迁移脚本或重试可能重复提交同一个版本号，
// 版本正文是不可变快照，已存在即视为成功
//
// [EN] Appends an immutable revision; duplicate (case_id, seq) is skipped as success.
func (s *CaseStore) AppendRevision(ctx context.Context, row *model.CaseRevisionModel) error {
	if row == nil || row.CaseID == "" {
		return fmt.Errorf("用例 ID 为空")
	}
	_, err := s.revisions.Upsert(ctx, row, persist.UpsertOptions{
		Target: []string{"case_id", "seq"},
	})
	if err != nil {
		return fmt.Errorf("写入用例版本失败: %w", err)
	}
	return nil
}

// Count 用例总数，供迁移判断「库是否为空」
//
// [EN] Counts all cases to detect an empty database during migration.
func (s *CaseStore) Count(ctx context.Context) (int64, error) {
	total, err := s.repo.CountAll(ctx)
	if err != nil {
		return 0, fmt.Errorf("统计用例失败: %w", err)
	}
	return total, nil
}
