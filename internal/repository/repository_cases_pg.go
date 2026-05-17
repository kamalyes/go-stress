/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_cases_pg.go
 * @Description: 用例库的 PostgreSQL 仓储实现：领域模型与数据库行的适配
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// pgOpTimeout 单次数据库操作的超时：控制台请求不能因为慢查询一直挂着
//
// [EN] Timeout for one database operation so slow queries never hang the console request.
const pgOpTimeout = 8 * time.Second

// PGCaseRepository 用例的 PostgreSQL 存储实现
type PGCaseRepository struct {
	store *CaseStore
}

// NewPGCaseRepository 创建 PostgreSQL 存储的用例仓库
//
// [EN] Creates the PostgreSQL-backed case repository.
func NewPGCaseRepository(db *DB) *PGCaseRepository {
	return &PGCaseRepository{store: NewCaseStore(db)}
}

// Location 存储位置
//
// [EN] Reports the storage location.
func (r *PGCaseRepository) Location() string { return "postgres://ops.cases" }

// FileBacked 数据库模式不做文件快照
//
// [EN] Database storage cannot be snapshotted as files.
func (r *PGCaseRepository) FileBacked() bool { return false }

// Load 载入全部用例
//
// [EN] Loads every case.
func (r *PGCaseRepository) Load() ([]*model.Case, error) {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()

	rows, err := r.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*model.Case, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].ToCase())
	}
	return out, nil
}

// Save 覆盖写入一个用例
//
// [EN] Saves one case.
func (r *PGCaseRepository) Save(c *model.Case) error {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()
	return r.store.Save(ctx, c.ToModel())
}

// Remove 删除一个用例
//
// [EN] Deletes one case.
func (r *PGCaseRepository) Remove(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()
	return r.store.Delete(ctx, id)
}

// Revisions 读取版本列表
//
// [EN] Lists revisions of one case.
func (r *PGCaseRepository) Revisions(caseID string) ([]model.CaseRevision, error) {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()

	rows, err := r.store.Revisions(ctx, caseID)
	if err != nil {
		return nil, err
	}
	out := make([]model.CaseRevision, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].ToRevision())
	}
	return out, nil
}

// AppendRevision 追加一个版本
//
// [EN] Appends one revision.
func (r *PGCaseRepository) AppendRevision(caseID string, rev model.CaseRevision, content string) error {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()

	return r.store.AppendRevision(ctx, rev.ToModel(caseID, content))
}

// RevisionContent 读取某个版本的正文
//
// [EN] Loads the content of one revision.
func (r *PGCaseRepository) RevisionContent(caseID string, seq int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()
	return r.store.RevisionContent(ctx, caseID, seq)
}
