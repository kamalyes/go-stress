/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_cases_pg_test.go
 * @Description: 用例 PostgreSQL 仓储测试：元信息与无句柄安全
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import "testing"

// TestPGCaseRepositoryMeta 用例 PostgreSQL 仓储元信息与空句柄保护
func TestPGCaseRepositoryMeta(t *testing.T) {
	repo := NewPGCaseRepository(newTestDB(t))
	if repo.Location() != "postgres://ops.cases" {
		t.Fatalf("位置不符: %s", repo.Location())
	}
	if repo.FileBacked() {
		t.Fatal("PostgreSQL 存储不应标记为文件快照")
	}
	if err := repo.Save(nil); err == nil {
		t.Fatal("空用例保存应返回错误而不是 panic")
	}
}
