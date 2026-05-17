/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\distributed\master\pg_runs.go
 * @Description: 运行记录的 PostgreSQL 存储实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package run

import (
	"context"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/model"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

// pgRunRepo 运行记录的 PostgreSQL 存储实现
type pgRunRepo struct {
	store *repo.RunStore
}

// NewPGRunStore 创建 PostgreSQL 存储的运行记录库
func NewPGRunStore(db *repo.DB, baseDir string, retention time.Duration, log logger.ILogger) *RunStore {
	return newRunStore(baseDir, retention, &pgRunRepo{store: repo.NewRunStore(db)}, log)
}

// location 存储位置
func (r *pgRunRepo) location() string { return "postgres://ops.runs" }

// load 载入全部运行记录
func (r *pgRunRepo) load() ([]*proto.RunRecord, error) {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()

	rows, err := r.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*proto.RunRecord, 0, len(rows))
	for i := range rows {
		out = append(out, rows[i].ToProto())
	}
	return out, nil
}

// save 覆盖写入一条运行记录
func (r *pgRunRepo) save(rec *proto.RunRecord) error {
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()
	return r.store.Save(ctx, model.RunModelFromProto(rec))
}

// remove 删除一批运行记录
func (r *pgRunRepo) remove(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), pgOpTimeout)
	defer cancel()
	return r.store.Delete(ctx, ids)
}

// 保证 pgRunRepo 实现运行记录仓库接口
var _ runRepository = (*pgRunRepo)(nil)
