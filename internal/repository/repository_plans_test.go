/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_plans_test.go
 * @Description: 计划 PostgreSQL 仓储测试：空值与空 ID 校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"testing"
)

// TestPlanStoreSaveValidation 空计划与空 ID 直接报错
func TestPlanStoreSaveValidation(t *testing.T) {
	store := NewPlanStore(newTestDB(t))
	ctx := context.Background()
	if err := store.Save(ctx, nil); err == nil {
		t.Fatal("空计划应被拒绝")
	}
	if err := store.Save(ctx, &PlanRecord{}); err == nil {
		t.Fatal("空计划 ID 应被拒绝")
	}
}
