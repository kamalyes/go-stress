/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\pkg\persist\tx.go
 * @Description: 事务挂在 ctx 上：同一 gorm 实例的仓储自动加入当前事务，嵌套调用复用外层事务
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package persist

import (
	"context"
	"reflect"

	"gorm.io/gorm"
)

// txKey 按 gorm 实例区分事务：不同库的事务互不影响
//
// [EN] Transaction key scoped by gorm instance so transactions on different databases never mix.
type txKey struct{ instance any }

// innermostTxKey 记录 ctx 上最内层的事务，供 TxFromContext 读取
//
// [EN] Marks the innermost transaction on ctx for TxFromContext.
type innermostTxKey struct{}

// txState 挂在 ctx 上的事务状态
//
// [EN] Transaction state carried on ctx.
type txState struct {
	db *gorm.DB
}

// instanceOf 取 gorm 实例标识：同一个 *gorm.DB 派生出的连接共享同一个 Dialector
//
// [EN] Returns the gorm instance identity: connections derived from one *gorm.DB share a Dialector.
func instanceOf(db *gorm.DB) any {
	if db == nil || db.Config == nil || db.Dialector == nil {
		return nil
	}
	if reflect.ValueOf(db.Dialector).Kind() != reflect.Pointer {
		return nil
	}
	return db.Dialector
}

// Conn 返回带事务的连接：ctx 上已有同一实例的事务时直接复用，否则绑定 ctx 返回原始连接
//
// [EN] Returns the connection bound to ctx, reusing the transaction on ctx for the same instance when present.
func Conn(ctx context.Context, db *gorm.DB) *gorm.DB {
	if db == nil {
		return nil
	}
	if ctx != nil {
		if st, ok := ctx.Value(txKey{instance: instanceOf(db)}).(*txState); ok && st != nil && st.db != nil {
			return st.db
		}
	}
	return db.WithContext(ctx)
}

// WithTx 在一个事务里执行 fn，事务挂在 fn 收到的 ctx 上
//
// 把 ctx 传给同一 gorm 实例下的任意 Repository 方法，这些方法自动跑在事务里；
// 已在同一实例的事务里时直接复用外层事务，嵌套调用要么一起提交要么一起回滚。
// fn 返回错误或 panic 时回滚，否则提交。
//
// [EN] Runs fn inside a transaction carried on ctx. Repository methods built on the same gorm
// instance join it automatically; nested calls reuse the outer transaction. Rolls back on error
// or panic, commits otherwise.
func WithTx(ctx context.Context, db *gorm.DB, fn func(ctx context.Context) error) error {
	if db == nil {
		return ErrNilDB
	}
	if fn == nil {
		return nil
	}
	key := txKey{instance: instanceOf(db)}
	if st, ok := ctx.Value(key).(*txState); ok && st != nil && st.db != nil {
		return fn(ctx)
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		st := &txState{db: tx}
		inner := context.WithValue(context.WithValue(ctx, key, st), innermostTxKey{}, st)
		return fn(inner)
	})
}

// TxFromContext 取 ctx 上最内层的事务连接，不在事务里时返回 false
//
// [EN] Returns the innermost transaction on ctx, or false when ctx is not inside a transaction.
func TxFromContext(ctx context.Context) (*gorm.DB, bool) {
	if ctx == nil {
		return nil, false
	}
	st, ok := ctx.Value(innermostTxKey{}).(*txState)
	if !ok || st == nil || st.db == nil {
		return nil, false
	}
	return st.db, true
}

// DB 返回绑定当前 ctx 的连接；ctx 在事务里时返回事务连接
//
// [EN] Returns the connection bound to ctx, or the transaction connection when ctx carries one.
func (r *Repository[T]) DB(ctx context.Context) *gorm.DB {
	return Conn(ctx, r.db)
}

// WithTx 在本仓储所属连接上开事务，事务经 ctx 传递
//
// [EN] Runs fn in a transaction on this repository's connection, carried through ctx.
func (r *Repository[T]) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return WithTx(ctx, r.db, fn)
}
