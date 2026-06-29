/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\distributed\master\pg_audit.go
 * @Description: 管理操作审计的 PostgreSQL 存储实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package audit

import (
	"context"

	"github.com/kamalyes/go-stress/internal/model"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

// pgAuditRepo 审计的 PostgreSQL 存储实现
type pgAuditRepo struct {
	store *repo.AuditStore
}

// NewPGAuditLog 创建入库的审计：内存留最近若干条，库里可回溯
func NewPGAuditLog(db *repo.DB, capacity int) *AuditLog {
	return newAuditLog(capacity, &pgAuditRepo{store: repo.NewAuditStore(db)})
}

// append 追加一条审计
func (r *pgAuditRepo) append(e model.AuditEntry) error {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()

	return r.store.Append(ctx, e.ToModel())
}

// list 按时间倒序取最近若干条
func (r *pgAuditRepo) list(limit int) ([]model.AuditEntry, error) {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()

	rows, err := r.store.List(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]model.AuditEntry, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].ToEntry())
	}
	return out, nil
}

// 保证 pgAuditRepo 实现审计仓库接口
var _ auditRepository = (*pgAuditRepo)(nil)
