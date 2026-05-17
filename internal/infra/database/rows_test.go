/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\infra\database\rows_test.go
 * @Description: 写语句拼装与表名校验测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package database

import "testing"

func TestPlaceholderOf(t *testing.T) {
	if got := placeholderOf("postgres", 3); got != "$3" {
		t.Fatalf("Postgres 占位符错误: %s", got)
	}
	if got := placeholderOf("mysql", 3); got != "?" {
		t.Fatalf("MySQL 占位符错误: %s", got)
	}
}

func TestValidTableRef(t *testing.T) {
	if !validTableRef("public.leases") || !validTableRef("leases") {
		t.Fatalf("合法表名被拒绝")
	}
	if validTableRef("public.leases;drop") || validTableRef("a b") {
		t.Fatalf("非法表名被放行")
	}
}
