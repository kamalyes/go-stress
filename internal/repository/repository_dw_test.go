/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_dw_test.go
 * @Description: 维度事实层仓储测试：空标识短路与运行事实校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"testing"

	"github.com/kamalyes/go-stress/internal/model"
)

// TestDWStoreValidation 空维度 ID 直接返回，空运行 ID 报错
func TestDWStoreValidation(t *testing.T) {
	store := NewDWStore(newTestDB(t))
	ctx := context.Background()
	if err := store.SyncDimCase(ctx, ""); err != nil {
		t.Fatalf("空用例 ID 刷新维度应短路: %v", err)
	}
	if err := store.SyncDimPlan(ctx, ""); err != nil {
		t.Fatalf("空计划 ID 刷新维度应短路: %v", err)
	}
	if err := store.AppendFactRun(ctx, model.FactRunModel{}); err == nil {
		t.Fatal("空运行 ID 的事实应被拒绝")
	}
}
