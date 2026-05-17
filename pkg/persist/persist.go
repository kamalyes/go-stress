/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\pkg\persist\persist.go
 * @Description: 简化版 GORM 仓储基座：CRUD、Upsert、条件查询与事务复用的统一入口
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

// Package persist 提供简化的 GORM 仓储基座，用法与 linmi 的 commonpkgs/pkg/persist 同形：
//
//	repo := persist.NewRepository[model.CaseModel](db.DB)
//	row, err := repo.Take(ctx, persist.Eq("id", id))
//	_, err = repo.Upsert(ctx, row, persist.UpsertOptions{
//		Target:  []string{"id"},
//		Updates: persist.UpdateColumns("name", "updated_at"),
//	})
//	err = repo.WithTx(ctx, func(ctx context.Context) error {
//		_, err := repo.DeleteWhere(ctx, persist.Eq("id", id))
//		return err
//	})
//
// 规则：
//   - 写操作与单行条件查询拒绝空条件，避免误伤整张表
//   - 查不到时：Get/Take 返回 ErrNotFound，GetByID/First 返回 (nil, nil)，按调用方需要选
//   - 复杂查询（原生 SQL、Group、Select 指定列）用 repo.DB(ctx) 作为出口，事务经 ctx 自动生效
//   - 这里只做通用能力，不绑定任何业务表；业务错误文案由仓储层补齐
//
// [EN] Package persist is a simplified GORM repository foundation shaped like commonpkgs/pkg/persist.
// [EN] It covers CRUD, Upsert, conditional queries and ctx-carried transactions without any
// [EN] business coupling; repositories layer their own error messages on top.
package persist

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// WriteBatchSize 批量插入的分批上限
//
// [EN] Chunk size for batch inserts.
const WriteBatchSize = 500

var (
	// ErrNotFound 记录不存在，等同 gorm.ErrRecordNotFound，便于 errors.Is 判断
	//
	// [EN] Record not found; same value as gorm.ErrRecordNotFound so errors.Is works.
	ErrNotFound = gorm.ErrRecordNotFound

	// ErrNilDB 构造仓储时 db 为空
	//
	// [EN] Returned when constructing a repository with a nil db.
	ErrNilDB = errors.New("persist: db 不能为空")

	// ErrEmptyConditions 条件为空会作用于整张表，已拒绝
	//
	// [EN] Rejects empty conditions because they would affect the whole table.
	ErrEmptyConditions = errors.New("persist: 条件为空会作用于整张表，已拒绝")
)

// IsNotFound 判断错误是否为记录不存在
//
// [EN] Reports whether err means record not found.
func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}

// Repository 泛型仓储：绑定一个 gorm 连接，提供通用读写方法
//
// [EN] Repository is a generic repository bound to one gorm connection.
type Repository[T any] struct {
	db *gorm.DB
}

// NewRepository 创建泛型仓储；db 为空直接 panic，属于启动期装配错误
//
// [EN] Creates a generic repository; panics on a nil db as a startup wiring error.
func NewRepository[T any](db *gorm.DB) *Repository[T] {
	if db == nil {
		panic(ErrNilDB.Error())
	}
	return &Repository[T]{db: db}
}

// Get 按主键取一行，查不到返回 ErrNotFound
//
// [EN] Loads one row by primary key, returning ErrNotFound when absent.
func (r *Repository[T]) Get(ctx context.Context, id any) (*T, error) {
	var row T
	if err := r.DB(ctx).First(&row, "id = ?", id).Error; err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

// GetByID 同 Get，查不到返回 (nil, nil)，由调用方决定是否转业务错误
//
// [EN] Like Get but returns (nil, nil) when absent so callers decide how to map it.
func (r *Repository[T]) GetByID(ctx context.Context, id any) (*T, error) {
	row, err := r.Get(ctx, id)
	if IsNotFound(err) {
		return nil, nil
	}
	return row, err
}

// First 按原生条件取第一行，查不到返回 (nil, nil)
//
// 给 Cond 表达不了的条件用（IS NULL、类型转换这类），T 不存在主键排序要求
//
// [EN] Loads the first row under a raw predicate, returning (nil, nil) when absent; for
// conditions Cond cannot express such as IS NULL or casts.
func (r *Repository[T]) First(ctx context.Context, query string, args ...any) (*T, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("persist: 查询条件不能为空")
	}
	var row T
	if err := r.DB(ctx).Where(query, args...).First(&row).Error; err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// Take 按条件取一行，查不到返回 ErrNotFound；至少需要一条条件
//
// [EN] Loads one row by conditions, returning ErrNotFound when absent; requires at least one condition.
func (r *Repository[T]) Take(ctx context.Context, conds ...Cond) (*T, error) {
	if err := requireConds(conds); err != nil {
		return nil, err
	}
	q, err := applyConds(r.DB(ctx), conds)
	if err != nil {
		return nil, err
	}
	var row T
	if err := q.Take(&row).Error; err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

// ListAll 按给定排序取出全部行；orderBy 为内部可信的排序表达式
//
// [EN] Lists every row ordered by the given trusted order expressions.
func (r *Repository[T]) ListAll(ctx context.Context, orderBy ...string) ([]T, error) {
	return r.ListWhere(ctx, nil, orderBy...)
}

// ListWhere 按条件取出全部行；conds 为空表示不过滤
//
// [EN] Lists all rows matching conds; an empty conds slice means no filter.
func (r *Repository[T]) ListWhere(ctx context.Context, conds []Cond, orderBy ...string) ([]T, error) {
	q, err := applyConds(r.DB(ctx), conds)
	if err != nil {
		return nil, err
	}
	if len(orderBy) > 0 {
		q = q.Order(strings.Join(orderBy, ", "))
	}
	rows := make([]T, 0)
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListLimit 按条件取至多 limit 行，limit <= 0 表示不限制
//
// [EN] Lists at most limit rows matching conds; limit <= 0 means unlimited.
func (r *Repository[T]) ListLimit(ctx context.Context, conds []Cond, limit int, orderBy ...string) ([]T, error) {
	q, err := applyConds(r.DB(ctx), conds)
	if err != nil {
		return nil, err
	}
	if len(orderBy) > 0 {
		q = q.Order(strings.Join(orderBy, ", "))
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	rows := make([]T, 0)
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// CountAll 统计全表行数
//
// [EN] Counts all rows in the table.
func (r *Repository[T]) CountAll(ctx context.Context) (int64, error) {
	var total int64
	if err := r.DB(ctx).Model(new(T)).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

// CountWhere 按条件统计行数；至少需要一条条件
//
// [EN] Counts rows matching conds; requires at least one condition.
func (r *Repository[T]) CountWhere(ctx context.Context, conds ...Cond) (int64, error) {
	if err := requireConds(conds); err != nil {
		return 0, err
	}
	q, err := applyConds(r.DB(ctx).Model(new(T)), conds)
	if err != nil {
		return 0, err
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

// Exists 判断满足条件的行是否存在；至少需要一条条件
//
// [EN] Reports whether any row matches conds; requires at least one condition.
func (r *Repository[T]) Exists(ctx context.Context, conds ...Cond) (bool, error) {
	total, err := r.CountWhere(ctx, conds...)
	if err != nil {
		return false, err
	}
	return total > 0, nil
}

// Create 插入一行；gorm 会回填自增主键与时间字段
//
// [EN] Inserts one row; gorm fills back auto-increment keys and timestamps.
func (r *Repository[T]) Create(ctx context.Context, entity *T) (*T, error) {
	if entity == nil {
		return nil, errors.New("persist: 实体不能为空")
	}
	if err := r.DB(ctx).Create(entity).Error; err != nil {
		return nil, err
	}
	return entity, nil
}

// CreateBatch 批量插入，按 WriteBatchSize 自动分批
//
// [EN] Batch inserts rows, chunked by WriteBatchSize.
func (r *Repository[T]) CreateBatch(ctx context.Context, entities []*T) error {
	if len(entities) == 0 {
		return nil
	}
	return r.DB(ctx).CreateInBatches(entities, WriteBatchSize).Error
}

// Save 按主键保存整行：存在则更新，不存在则插入（gorm Save 语义）
//
// [EN] Saves the whole row by primary key: update when present, insert otherwise.
func (r *Repository[T]) Save(ctx context.Context, entity *T) error {
	if entity == nil {
		return errors.New("persist: 实体不能为空")
	}
	return r.DB(ctx).Save(entity).Error
}

// UpsertOptions Upsert 参数
//
// Target 必须有唯一约束；Updates 为 nil 表示 DO NOTHING，否则冲突时按给出的列更新，
// 值可以是具体值、gorm.Expr 或 UpdateColumns 生成的 EXCLUDED.列
//
// [EN] Options for Upsert. Target must carry a unique constraint; a nil Updates means
// DO NOTHING, otherwise the given columns are updated on conflict. Values may be literals,
// gorm.Expr, or EXCLUDED.col assignments produced by UpdateColumns.
type UpsertOptions struct {
	// Target 冲突目标列（ON CONFLICT (...)）
	//
	// [EN] Conflict target columns (ON CONFLICT (...)).
	Target []string

	// Updates 冲突时更新的列；nil 表示 DO NOTHING
	//
	// [EN] Columns to update on conflict; nil means DO NOTHING.
	Updates map[string]any
}

// UpdateColumns 生成「冲突时取新行值」的更新列：列 → EXCLUDED.列
//
// [EN] Builds conflict updates that take incoming values: column -> EXCLUDED.column.
func UpdateColumns(columns ...string) map[string]any {
	updates := make(map[string]any, len(columns))
	for _, column := range columns {
		updates[column] = gorm.Expr("EXCLUDED." + column)
	}
	return updates
}

// Upsert 插入一行，冲突时按 UpsertOptions 更新或跳过，返回本次是否实际写入
//
// [EN] Inserts one row, updating or skipping on conflict per UpsertOptions, and reports
// whether anything was written.
func (r *Repository[T]) Upsert(ctx context.Context, row *T, opts UpsertOptions) (bool, error) {
	if row == nil {
		return false, errors.New("persist: 实体不能为空")
	}
	conflict, err := buildOnConflict(opts)
	if err != nil {
		return false, err
	}
	res := r.DB(ctx).Clauses(conflict).Create(row)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// buildOnConflict 按参数拼装 ON CONFLICT，列名在此校验
//
// [EN] Builds ON CONFLICT from options and validates column names.
func buildOnConflict(opts UpsertOptions) (clause.OnConflict, error) {
	for _, column := range opts.Target {
		if err := validateColumn(column); err != nil {
			return clause.OnConflict{}, err
		}
	}
	if len(opts.Target) == 0 && opts.Updates != nil {
		return clause.OnConflict{}, errors.New("persist: 指定 Updates 时 Target 不能为空")
	}
	conflict := clause.OnConflict{Columns: make([]clause.Column, len(opts.Target))}
	for i, column := range opts.Target {
		conflict.Columns[i] = clause.Column{Name: column}
	}
	if opts.Updates == nil {
		conflict.DoNothing = true
		return conflict, nil
	}
	if len(opts.Updates) == 0 {
		return clause.OnConflict{}, errors.New("persist: Updates 为空 map，不更新请传 nil")
	}
	if err := validateColumnKeys(opts.Updates); err != nil {
		return clause.OnConflict{}, err
	}
	conflict.DoUpdates = clause.Assignments(opts.Updates)
	return conflict, nil
}

// UpdateFields 按主键更新显式列，列名做标识符校验
//
// [EN] Updates explicit columns by primary key after validating column names.
func (r *Repository[T]) UpdateFields(ctx context.Context, id any, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	if err := validateColumnKeys(fields); err != nil {
		return err
	}
	return r.DB(ctx).Model(new(T)).Where("id = ?", id).Updates(fields).Error
}

// UpdateWhere 按条件更新显式列，返回受影响行数；至少需要一条条件
//
// [EN] Updates explicit columns matching conds and returns the affected count; requires
// at least one condition.
func (r *Repository[T]) UpdateWhere(ctx context.Context, fields map[string]any, conds ...Cond) (int64, error) {
	if err := requireConds(conds); err != nil {
		return 0, err
	}
	if len(fields) == 0 {
		return 0, nil
	}
	if err := validateColumnKeys(fields); err != nil {
		return 0, err
	}
	q, err := applyConds(r.DB(ctx).Model(new(T)), conds)
	if err != nil {
		return 0, err
	}
	res := q.Updates(fields)
	return res.RowsAffected, res.Error
}

// Delete 按主键物理删除，记录不存在时不报错
//
// [EN] Physically deletes by primary key; a missing row is not an error.
func (r *Repository[T]) Delete(ctx context.Context, id any) error {
	if id == nil {
		return errors.New("persist: 主键不能为空")
	}
	return r.DB(ctx).Delete(new(T), "id = ?", id).Error
}

// DeleteBatch 按主键批量物理删除
//
// [EN] Physically deletes by primary key in batch.
func (r *Repository[T]) DeleteBatch(ctx context.Context, ids ...any) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.DeleteWhere(ctx, In("id", ids))
	return err
}

// DeleteWhere 按条件物理删除，返回受影响行数；至少需要一条条件
//
// [EN] Physically deletes rows matching conds and returns the affected count; requires at
// least one condition.
func (r *Repository[T]) DeleteWhere(ctx context.Context, conds ...Cond) (int64, error) {
	if err := requireConds(conds); err != nil {
		return 0, err
	}
	q, err := applyConds(r.DB(ctx), conds)
	if err != nil {
		return 0, err
	}
	res := q.Delete(new(T))
	return res.RowsAffected, res.Error
}
