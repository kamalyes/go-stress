/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_audit_test.go
 * @Description: 审计仓储测试：空记录校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"testing"
)

// TestAuditStoreAppendValidation 空审计记录直接报错
func TestAuditStoreAppendValidation(t *testing.T) {
	store := NewAuditStore(newTestDB(t))
	if err := store.Append(context.Background(), nil); err == nil {
		t.Fatal("空审计记录应被拒绝")
	}
}
