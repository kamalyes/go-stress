/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_test.go
 * @Description: 仓储汇总测试：事务经 ctx 传递、嵌套复用与统一时间源
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/kamalyes/go-stress/pkg/persist"
)

// newTestRepositories 构造挂到内存 SQLite 上的仓储汇总
func newTestRepositories(t *testing.T) *Repositories {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开内存数据库失败: %v", err)
	}
	return NewRepositories(&DB{DB: gdb})
}

// TestRepositoriesWithTxSharesConnection 事务内取得的连接在嵌套调用中保持不变
func TestRepositoriesWithTxSharesConnection(t *testing.T) {
	repos := newTestRepositories(t)

	var outer, nested *gorm.DB
	err := repos.WithTx(context.Background(), func(ctx context.Context) error {
		outer = repos.Conn(ctx)
		if outer == nil {
			t.Fatal("事务内 Conn 返回 nil")
		}
		if _, ok := persist.TxFromContext(ctx); !ok {
			t.Fatal("事务上下文未挂到 ctx 上")
		}
		return repos.WithTx(ctx, func(inner context.Context) error {
			nested = repos.Conn(inner)
			return nil
		})
	})
	if err != nil {
		t.Fatalf("WithTx 失败: %v", err)
	}
	if nested != outer {
		t.Fatal("嵌套事务应复用外层连接")
	}
}

// TestRepositoriesWithTxRollsBackOnError 回调返回错误时向上透传
func TestRepositoriesWithTxRollsBackOnError(t *testing.T) {
	repos := newTestRepositories(t)
	want := errors.New("boom")
	err := repos.WithTx(context.Background(), func(context.Context) error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("期望透传回调错误，实际: %v", err)
	}
}

// TestRepositoriesNowUsesDBClock 统一时间源取 DB.NowFunc
func TestRepositoriesNowUsesDBClock(t *testing.T) {
	repos := newTestRepositories(t)
	fixed := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	repos.DB().Config.NowFunc = func() time.Time { return fixed }
	if got := repos.Now(); !got.Equal(fixed) {
		t.Fatalf("Now 应返回 DB.NowFunc，实际: %v", got)
	}
}

// TestRepositoriesNilSafe 空句柄上查询安全返回，不 panic
func TestRepositoriesNilSafe(t *testing.T) {
	repos := NewRepositories(nil)
	if repos.DB() != nil || repos.Conn(context.Background()) != nil {
		t.Fatal("空句柄应返回 nil")
	}
	if err := repos.WithTx(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, persist.ErrNilDB) {
		t.Fatalf("空句柄应返回 ErrNilDB，实际: %v", err)
	}
}
