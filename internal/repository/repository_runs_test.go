/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_runs_test.go
 * @Description: 运行记录仓储测试：空任务校验与空删除
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"testing"
)

// TestRunStoreValidation 空运行记录保存报错，空删除直接成功
func TestRunStoreValidation(t *testing.T) {
	store := NewRunStore(newTestDB(t))
	ctx := context.Background()
	if err := store.Save(ctx, nil); err == nil {
		t.Fatal("空运行记录应被拒绝")
	}
	if err := store.Delete(ctx, nil); err != nil {
		t.Fatalf("空删除应成功: %v", err)
	}
}
