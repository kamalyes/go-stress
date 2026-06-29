/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 11:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 11:20:00
 * @FilePath: \go-stress\distributed\master\sql_workbench_test.go
 * @Description: SQL 工作台的纯逻辑测试：语句类型、表名拆分与单元格转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package database

import (
	"strings"
	"testing"
	"time"
)

func TestSQLStatementKind(t *testing.T) {
	cases := map[string]string{
		"select * from t":          "query",
		"  WITH x AS (SELECT 1) ":  "query",
		"(select 1)":               "query",
		"SHOW TABLES":              "query",
		"explain select 1":         "query",
		"insert into t values (1)": "exec",
		"update t set a = 1":       "exec",
		"delete from t":            "exec",
		"create table t (id int)":  "exec",
		"":                         "query",
	}
	for statement, want := range cases {
		if got := sqlStatementKind(statement); got != want {
			t.Fatalf("sqlStatementKind(%q) = %q, want %q", statement, got, want)
		}
	}
}

func TestSplitSQLTable(t *testing.T) {
	if schema, table := splitSQLTable("public.leases"); schema != "public" || table != "leases" {
		t.Fatalf("带 schema 拆分错误: %q / %q", schema, table)
	}
	if schema, table := splitSQLTable("leases"); schema != "" || table != "leases" {
		t.Fatalf("不带 schema 拆分错误: %q / %q", schema, table)
	}
}

func TestClipCell(t *testing.T) {
	short := "hello"
	if got := clipCell(short); got != short {
		t.Fatalf("短文本不应被截断: %q", got)
	}
	long := strings.Repeat("字", MaxCellRunes+10)
	got := clipCell(long)
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("超长文本应以省略号结尾")
	}
	if len([]rune(got)) != MaxCellRunes+1 {
		t.Fatalf("截断长度不对: %d", len([]rune(got)))
	}
}

func TestSQLCellText(t *testing.T) {
	if sqlCellText(nil) != nil {
		t.Fatalf("NULL 必须保持 nil，不能变成空串")
	}
	if got := sqlCellText([]byte("abc")); got == nil || *got != "abc" {
		t.Fatalf("[]byte 转文本失败: %v", got)
	}
	stamp := time.Date(2025, 11, 11, 10, 30, 0, 0, time.UTC)
	if got := sqlCellText(stamp); got == nil {
		t.Fatal("时间列不应为 NULL")
	} else if *got != "2025-11-11T10:30:00Z" {
		t.Fatalf("时间格式不对: %s", *got)
	}
	if got := sqlCellText(42); got == nil || *got != "42" {
		t.Fatalf("数字转文本失败: %v", got)
	}
}

func TestBuildDDL(t *testing.T) {
	ddl := buildDDL("postgres", "public", "leases",
		[]Field{
			{Name: "lease_key", Type: "character varying", Nullable: false, Comment: "租约键"},
			{Name: "expires_at", Type: "timestamptz", Default: "now()", Nullable: true},
		},
		[]Index{{Name: "leases_pkey", Columns: []string{"lease_key"}, Primary: true, Unique: true}},
	)
	if !strings.Contains(ddl, `CREATE TABLE "public"."leases"`) {
		t.Fatalf("缺少 CREATE TABLE: %s", ddl)
	}
	if !strings.Contains(ddl, `"lease_key" character varying NOT NULL`) {
		t.Fatalf("字段定义不对: %s", ddl)
	}
	if !strings.Contains(ddl, `PRIMARY KEY ("lease_key")`) {
		t.Fatalf("缺少主键: %s", ddl)
	}
	if !strings.Contains(ddl, `COMMENT ON COLUMN "public"."leases"."lease_key" IS '租约键';`) {
		t.Fatalf("缺少字段注释: %s", ddl)
	}
}

func TestQuoteIdentifier(t *testing.T) {
	if got := quoteIdentifier("postgres", `we"ird`); got != `"we""ird"` {
		t.Fatalf("Postgres 引号转义错误: %s", got)
	}
	if got := quoteIdentifier("mysql", "we`ird"); got != "`we``ird`" {
		t.Fatalf("MySQL 引号转义错误: %s", got)
	}
}
