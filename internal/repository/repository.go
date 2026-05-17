/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\repository\repository.go
 * @Description: 控制台仓储汇总：一次构造全部 Store，事务与连接经 ctx 传递
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/kamalyes/go-stress/pkg/persist"
)

// Repositories 控制台全部仓储的汇总入口
//
// 领域层只持有这一个值：需要哪张表就取对应 Store，事务里的读写把 WithTx 给出的 ctx
// 继续往下传即可，同一 *gorm.DB 下的所有 Store 自动加入当前事务。
//
// [EN] The single entry holding every console repository. Domain code takes the store it
// [EN] needs and passes the ctx produced by WithTx downwards; every store built on the same
// [EN] *gorm.DB joins that transaction automatically.
type Repositories struct {
	db *DB

	Cases     *CaseStore
	Plans     *PlanStore
	Runs      *RunStore
	Folders   *FolderStore
	Audit     *AuditStore
	DW        *DWStore
	Documents *DocumentStore
}

// NewRepositories 基于同一个数据库句柄构造全部仓储
//
// [EN] Builds every repository on top of the same database handle.
func NewRepositories(db *DB) *Repositories {
	if db == nil {
		return &Repositories{}
	}
	return &Repositories{
		db:        db,
		Cases:     NewCaseStore(db),
		Plans:     NewPlanStore(db),
		Runs:      NewRunStore(db),
		Folders:   NewFolderStore(db),
		Audit:     NewAuditStore(db),
		DW:        NewDWStore(db),
		Documents: NewDocumentStore(db),
	}
}

// DB 底层数据库句柄，用于需要自定义查询或迁移的场景
//
// [EN] The underlying database handle for custom queries and migrations.
func (r *Repositories) DB() *DB {
	if r == nil {
		return nil
	}
	return r.db
}

// Conn 返回绑定当前 ctx 的连接；ctx 在事务里时返回事务连接
//
// [EN] Returns the connection bound to ctx, or the transaction connection when ctx carries one.
func (r *Repositories) Conn(ctx context.Context) *gorm.DB {
	if r == nil || r.db == nil {
		return nil
	}
	return persist.Conn(ctx, r.db.DB)
}

// WithTx 在一个事务里执行 fn，事务挂在 fn 收到的 ctx 上
//
// 把 ctx 传给任意 Store 方法即可让它们跑在同一事务里；嵌套调用复用外层事务，
// fn 返回错误或 panic 时整体回滚。
//
// [EN] Runs fn in a transaction carried on the ctx passed to fn. Passing that ctx to any
// [EN] store method runs it inside the transaction; nested calls reuse the outer one.
func (r *Repositories) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if r == nil || r.db == nil {
		return persist.ErrNilDB
	}
	return persist.WithTx(ctx, r.db.DB, fn)
}

// Now 统一的时间源：写入时间戳走这里，测试可以替换 DB.NowFunc 对齐口径
//
// [EN] The single time source for timestamps; tests can align it through DB.NowFunc.
func (r *Repositories) Now() time.Time {
	if r != nil && r.db != nil && r.db.DB != nil && r.db.DB.Config != nil && r.db.DB.Config.NowFunc != nil {
		return r.db.DB.Config.NowFunc()
	}
	return time.Now()
}
