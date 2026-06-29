/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_cases_test.go
 * @Description: 用例 PostgreSQL 仓储测试：空值校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"testing"

	"github.com/kamalyes/go-stress/internal/model"
)

// TestCaseStoreSaveValidation 用例主键为空时直接报错，避免写出无法定位的行
func TestCaseStoreSaveValidation(t *testing.T) {
	store := NewCaseStore(newTestDB(t))
	ctx := context.Background()
	if err := store.Save(ctx, nil); err == nil {
		t.Fatal("空用例应被拒绝")
	}
	if err := store.Save(ctx, &model.CaseModel{}); err == nil {
		t.Fatal("空用例 ID 应被拒绝")
	}
}
