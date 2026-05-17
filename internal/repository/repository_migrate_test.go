/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_migrate_test.go
 * @Description: 建库迁移测试：失败路径带回具体上下文
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"strings"
	"testing"
)

// TestMigrateSchemasRequired 非 PostgreSQL 方言下创建 schema 失败时给出明确错误
func TestMigrateSchemasRequired(t *testing.T) {
	db := newTestDB(t)
	err := db.migrate()
	if err == nil {
		t.Fatal("SQLite 不支持 CREATE SCHEMA，迁移应返回错误")
	}
	if !strings.Contains(err.Error(), "创建 schema") {
		t.Fatalf("迁移错误缺少上下文: %v", err)
	}
}
