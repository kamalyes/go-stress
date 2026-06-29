/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_pg_testutil_test.go
 * @Description: 仓储测试夹具：每个用例独立的 SQLite 内存库
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/kamalyes/go-stress/internal/model"
)

// newTestDB 构造每个测试独立的 SQLite 内存库
func newTestDB(t *testing.T) *DB {
	t.Helper()
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	gdb, err := gorm.Open(sqlite.Open("file:"+name+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("打开内存数据库失败: %v", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatalf("获取底层连接失败: %v", err)
	}
	// 模型表名带 schema 前缀，SQLite 需要先 ATTACH 同名库；单连接保证 attach 对所有查询可见
	sqlDB.SetMaxOpenConns(1)
	for _, schema := range []string{model.SchemaOps, model.SchemaDW, model.SchemaADS} {
		if err := gdb.Exec("ATTACH DATABASE ':memory:' AS " + schema).Error; err != nil {
			t.Fatalf("挂载 SQLite schema %s 失败: %v", schema, err)
		}
	}
	return &DB{DB: gdb}
}
