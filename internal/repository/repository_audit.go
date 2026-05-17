/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\distributed\master\pg\audit.go
 * @Description: 管理操作审计的 PostgreSQL 存储
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/persist"
)

// AuditStore 审计仓库
type AuditStore struct {
	repo *persist.Repository[model.AuditLogModel]
}

// NewAuditStore 创建审计仓库
func NewAuditStore(db *DB) *AuditStore {
	return &AuditStore{repo: persist.NewRepository[model.AuditLogModel](db.DB)}
}

// Append 追加一条审计
//
// [EN] Appends one audit log entry.
func (s *AuditStore) Append(ctx context.Context, row *model.AuditLogModel) error {
	if row == nil {
		return fmt.Errorf("审计记录为空")
	}
	if row.Time.IsZero() {
		row.Time = time.Now()
	}
	if _, err := s.repo.Create(ctx, row); err != nil {
		return fmt.Errorf("写入审计失败: %w", err)
	}
	return nil
}

// List 按时间倒序取最近 limit 条
//
// [EN] Lists the latest limit audit entries ordered by time descending.
func (s *AuditStore) List(ctx context.Context, limit int) ([]model.AuditLogModel, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.repo.ListLimit(ctx, nil, limit, "occurred_at DESC, id DESC")
	if err != nil {
		return nil, fmt.Errorf("查询审计失败: %w", err)
	}
	return rows, nil
}
