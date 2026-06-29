//go:build cgo

/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\pkg\persist\persist_test.go
 * @Description: 泛型仓储基座单测：CRUD、Upsert、条件校验、事务传播与错误语义
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package persist_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/kamalyes/go-stress/pkg/persist"
)

// demoRow 测试用表：主键唯一，name 唯一，外部驱动用 sqlite
type demoRow struct {
	ID        string `gorm:"primaryKey"`
	Key       string `gorm:"uniqueIndex"`
	Name      string
	Note      string
	CreatedAt time.Time
}

func (demoRow) TableName() string { return "demo_rows" }

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "persist.db")
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开 sqlite 失败: %v", err)
	}
	if err := db.AutoMigrate(&demoRow{}); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("获取连接池失败: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestCRUDAndConditions(t *testing.T) {
	ctx := context.Background()
	repo := persist.NewRepository[demoRow](openTestDB(t))

	created, err := repo.Create(ctx, &demoRow{ID: "r1", Key: "k1", Name: "first", Note: "n"})
	if err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if created.ID != "r1" {
		t.Fatalf("Create 回填异常: %+v", created)
	}

	got, err := repo.Get(ctx, "r1")
	if err != nil || got.Name != "first" {
		t.Fatalf("Get 失败: row=%+v err=%v", got, err)
	}
	missing, err := repo.GetByID(ctx, "absent")
	if err != nil || missing != nil {
		t.Fatalf("GetByID 缺省应返回 (nil,nil): row=%+v err=%v", missing, err)
	}
	if _, err := repo.Get(ctx, "absent"); !persist.IsNotFound(err) {
		t.Fatalf("Get 不存在应返回 ErrNotFound: %v", err)
	}

	// 条件查询：Eq / In / Raw / First
	row, err := repo.Take(ctx, persist.Eq("key", "k1"))
	if err != nil || row.ID != "r1" {
		t.Fatalf("Take 失败: row=%+v err=%v", row, err)
	}
	raw, err := repo.First(ctx, "name = ? AND note = ?", "first", "n")
	if err != nil || raw == nil || raw.ID != "r1" {
		t.Fatalf("First 失败: row=%+v err=%v", raw, err)
	}
	absent, err := repo.First(ctx, "name = ?", "nope")
	if err != nil || absent != nil {
		t.Fatalf("First 不存在应返回 (nil,nil): row=%+v err=%v", absent, err)
	}

	rows, err := repo.ListAll(ctx, "id ASC")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListAll 失败: rows=%+v err=%v", rows, err)
	}
	rows, err = repo.ListWhere(ctx, []persist.Cond{persist.In("key", []string{"k1", "k2"})}, "id ASC")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListWhere In 失败: rows=%+v err=%v", rows, err)
	}

	total, err := repo.CountAll(ctx)
	if err != nil || total != 1 {
		t.Fatalf("CountAll 失败: total=%d err=%v", total, err)
	}
	exists, err := repo.Exists(ctx, persist.Ne("key", "k1"))
	if err != nil || exists {
		t.Fatalf("Exists 失败: exists=%v err=%v", exists, err)
	}

	// 更新与删除
	if _, err := repo.UpdateWhere(ctx, map[string]any{"name": "renamed"}, persist.Eq("id", "r1")); err != nil {
		t.Fatalf("UpdateWhere 失败: %v", err)
	}
	if err := repo.UpdateFields(ctx, "r1", map[string]any{"note": "updated"}); err != nil {
		t.Fatalf("UpdateFields 失败: %v", err)
	}
	updated, _ := repo.Get(ctx, "r1")
	if updated == nil || updated.Name != "renamed" || updated.Note != "updated" {
		t.Fatalf("更新结果异常: %+v", updated)
	}
	limitRows, err := repo.ListLimit(ctx, nil, 1, "id DESC")
	if err != nil || len(limitRows) != 1 {
		t.Fatalf("ListLimit 失败: %+v err=%v", limitRows, err)
	}
	if err := repo.Delete(ctx, "r1"); err != nil {
		t.Fatalf("Delete 失败: %v", err)
	}
	total, _ = repo.CountAll(ctx)
	if total != 0 {
		t.Fatalf("删除未生效: total=%d", total)
	}
}

func TestUpsertModes(t *testing.T) {
	ctx := context.Background()
	repo := persist.NewRepository[demoRow](openTestDB(t))

	row := &demoRow{ID: "r1", Key: "k1", Name: "old", Note: "keep"}
	if _, err := repo.Upsert(ctx, row, persist.UpsertOptions{
		Target:  []string{"key"},
		Updates: persist.UpdateColumns("name"),
	}); err != nil {
		t.Fatalf("首次 Upsert 失败: %v", err)
	}

	// 冲突时只更新 name，note 保留旧值
	row2 := &demoRow{ID: "r2", Key: "k1", Name: "new", Note: "overwrite"}
	written, err := repo.Upsert(ctx, row2, persist.UpsertOptions{
		Target:  []string{"key"},
		Updates: persist.UpdateColumns("name"),
	})
	if err != nil || !written {
		t.Fatalf("冲突 Upsert 失败: written=%v err=%v", written, err)
	}
	got, _ := repo.Take(ctx, persist.Eq("key", "k1"))
	if got == nil || got.ID != "r1" || got.Name != "new" || got.Note != "keep" {
		t.Fatalf("Upsert 更新结果异常: %+v", got)
	}

	// Updates 为 nil：DO NOTHING
	written, err = repo.Upsert(ctx, &demoRow{ID: "r3", Key: "k1", Name: "skip"}, persist.UpsertOptions{
		Target: []string{"key"},
	})
	if err != nil || written {
		t.Fatalf("DO NOTHING 应未写入: written=%v err=%v", written, err)
	}
	got, _ = repo.Take(ctx, persist.Eq("key", "k1"))
	if got == nil || got.Name != "new" {
		t.Fatalf("DO NOTHING 后记录被改动: %+v", got)
	}

	// 无冲突插入：DO NOTHING 也应返回写入成功
	written, err = repo.Upsert(ctx, &demoRow{ID: "r4", Key: "k2", Name: "fresh"}, persist.UpsertOptions{
		Target: []string{"key"},
	})
	if err != nil || !written {
		t.Fatalf("无冲突插入失败: written=%v err=%v", written, err)
	}
}

func TestWriteRejectsEmptyOrInvalidConditions(t *testing.T) {
	ctx := context.Background()
	repo := persist.NewRepository[demoRow](openTestDB(t))
	if _, err := repo.Create(ctx, &demoRow{ID: "r1", Key: "k1"}); err != nil {
		t.Fatalf("准备数据失败: %v", err)
	}

	// 空条件写操作必须拒绝，避免整表误删/误改
	if _, err := repo.DeleteWhere(ctx); !errors.Is(err, persist.ErrEmptyConditions) {
		t.Fatalf("DeleteWhere 空条件应返回 ErrEmptyConditions: %v", err)
	}
	if _, err := repo.UpdateWhere(ctx, map[string]any{"name": "x"}); !errors.Is(err, persist.ErrEmptyConditions) {
		t.Fatalf("UpdateWhere 空条件应返回 ErrEmptyConditions: %v", err)
	}
	if _, err := repo.CountWhere(ctx); !errors.Is(err, persist.ErrEmptyConditions) {
		t.Fatalf("CountWhere 空条件应返回 ErrEmptyConditions: %v", err)
	}
	if _, err := repo.Take(ctx); !errors.Is(err, persist.ErrEmptyConditions) {
		t.Fatalf("Take 空条件应返回 ErrEmptyConditions: %v", err)
	}

	// 非法列名注入应被拒绝
	if _, err := repo.Take(ctx, persist.Eq("id; DROP TABLE demo_rows", "r1")); err == nil {
		t.Fatalf("非法列名应被拒绝")
	}
	if _, err := repo.UpdateWhere(ctx, map[string]any{"name) VALUES (1); --": "x"}, persist.Eq("id", "r1")); err == nil {
		t.Fatalf("非法更新列名应被拒绝")
	}
	if _, err := repo.Upsert(ctx, &demoRow{ID: "r9", Key: "k9"}, persist.UpsertOptions{
		Target:  []string{"key"},
		Updates: persist.UpdateColumns("bad-name"),
	}); err == nil {
		t.Fatalf("非法冲突更新列名应被拒绝")
	}
	if _, err := repo.Upsert(ctx, &demoRow{ID: "r9", Key: "k9"}, persist.UpsertOptions{
		Updates: persist.UpdateColumns("name"),
	}); err == nil {
		t.Fatalf("Target 为空但指定 Updates 应被拒绝")
	}
	if _, err := repo.Upsert(ctx, &demoRow{ID: "r9", Key: "k9"}, persist.UpsertOptions{
		Target:  []string{"key"},
		Updates: map[string]any{},
	}); err == nil {
		t.Fatalf("空 Updates map 应被拒绝")
	}

	total, err := repo.CountAll(ctx)
	if err != nil || total != 1 {
		t.Fatalf("拒绝后数据不应变化: total=%d err=%v", total, err)
	}
}

func TestWithTxPropagatesAndRollsBack(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	repo := persist.NewRepository[demoRow](db)
	other := persist.NewRepository[demoRow](db)

	// 事务提交：同一实例下不同仓储实例都能加入事务
	var committed bool
	err := repo.WithTx(ctx, func(txCtx context.Context) error {
		committed = true
		if _, ok := persist.TxFromContext(txCtx); !ok {
			t.Fatalf("事务内应能取到事务连接")
		}
		if _, err := other.Create(txCtx, &demoRow{ID: "r1", Key: "k1", Name: "in-tx"}); err != nil {
			return err
		}
		// 嵌套 WithTx 复用外层事务，不回滚外层
		return repo.WithTx(txCtx, func(inner context.Context) error {
			_, err := repo.Create(inner, &demoRow{ID: "r2", Key: "k2", Name: "nested"})
			return err
		})
	})
	if err != nil || !committed {
		t.Fatalf("事务提交失败: committed=%v err=%v", committed, err)
	}
	total, _ := repo.CountAll(ctx)
	if total != 2 {
		t.Fatalf("事务应写入 2 行: total=%d", total)
	}

	// 事务回滚：fn 返回错误时全部回滚
	sentinel := errors.New("boom")
	err = repo.WithTx(ctx, func(txCtx context.Context) error {
		if _, err := repo.Create(txCtx, &demoRow{ID: "r3", Key: "k3", Name: "rollback"}); err != nil {
			return err
		}
		if _, err := repo.DeleteWhere(txCtx, persist.Eq("id", "r1")); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("事务应返回原始错误: %v", err)
	}
	total, _ = repo.CountAll(ctx)
	if total != 2 {
		t.Fatalf("回滚后应保持 2 行: total=%d", total)
	}
	// 事务外不应拿到事务连接
	if _, ok := persist.TxFromContext(ctx); ok {
		t.Fatalf("事务外不应取到事务连接")
	}
}

func TestCreateBatchAndDeleteBatch(t *testing.T) {
	ctx := context.Background()
	repo := persist.NewRepository[demoRow](openTestDB(t))
	rows := make([]*demoRow, 0, 3)
	for i, id := range []string{"a", "b", "c"} {
		rows = append(rows, &demoRow{ID: id, Key: "k-" + id, Name: id, Note: string(rune('0' + i))})
	}
	if err := repo.CreateBatch(ctx, rows); err != nil {
		t.Fatalf("CreateBatch 失败: %v", err)
	}
	total, _ := repo.CountAll(ctx)
	if total != 3 {
		t.Fatalf("批量写入数量异常: %d", total)
	}
	if err := repo.DeleteBatch(ctx, "a", "c"); err != nil {
		t.Fatalf("DeleteBatch 失败: %v", err)
	}
	remaining, _ := repo.ListAll(ctx, "id ASC")
	if len(remaining) != 1 || remaining[0].ID != "b" {
		t.Fatalf("批量删除结果异常: %+v", remaining)
	}
	// 批量删除空列表是幂等空操作
	if err := repo.DeleteBatch(ctx); err != nil {
		t.Fatalf("空批量删除应无错误: %v", err)
	}
}

func TestNilInputs(t *testing.T) {
	db := openTestDB(t)
	repo := persist.NewRepository[demoRow](db)
	ctx := context.Background()

	if _, err := repo.Create(ctx, nil); err == nil {
		t.Fatalf("Create nil 应报错")
	}
	if _, err := repo.Upsert(ctx, nil, persist.UpsertOptions{Target: []string{"key"}}); err == nil {
		t.Fatalf("Upsert nil 应报错")
	}
	if err := repo.Save(ctx, nil); err == nil {
		t.Fatalf("Save nil 应报错")
	}
	if err := persist.WithTx(ctx, nil, func(context.Context) error { return nil }); !errors.Is(err, persist.ErrNilDB) {
		t.Fatalf("nil db 事务应返回 ErrNilDB: %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Fatalf("nil db 构造仓储应 panic")
		}
	}()
	_ = persist.NewRepository[demoRow](nil)
}
