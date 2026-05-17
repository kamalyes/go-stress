/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 11:00:00
 * @FilePath: \go-stress\internal\infra\database\query.go
 * @Description: SQL 工作台：拿公共数据源执行查询，并把库表结构摊给前端
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
)

const (
	// SQLWorkbenchTimeout 单次执行上限：卡住的语句不能把 HTTP 连接一起拖死
	SQLWorkbenchTimeout = 15 * time.Second
	// SQLWorkbenchDefaultRows 默认返回行数
	SQLWorkbenchDefaultRows = 200
	// SQLWorkbenchMaxRows 单次最多返回行数：结果集再大也只回这么多，其余截断
	SQLWorkbenchMaxRows = 1000
	// MaxCellRunes 单元格字符上限：大字段截断，避免响应撑爆
	MaxCellRunes = 2000
	// SQLWorkbenchMaxTables 结构树最多返回的表数量
	SQLWorkbenchMaxTables = 800
)

// QueryInput 查询台执行入参
type QueryInput struct {
	SQL string `json:"sql"`
	// Limit 期望行数；0 用默认值，超过上限按上限算
	Limit int `json:"limit"`
}

// Column 结果列
type Column struct {
	Name string `json:"name"`
	// Type 驱动返回的列类型，前端只在悬停时展示
	Type string `json:"type,omitempty"`
}

// QueryResult 一次查询的结果
type QueryResult struct {
	Columns []Column `json:"columns"`
	// Rows 单元格用指针：null 与空串是两回事，界面上要能区分
	Rows         [][]*string `json:"rows"`
	RowCount     int         `json:"row_count"`
	Truncated    bool        `json:"truncated"`
	AffectedRows int64       `json:"affected_rows"`
	ElapsedMs    float64     `json:"elapsed_ms"`
	// Statement 判定出来的语句类型：query / exec，前端据此决定展示表格还是影响行数
	Statement string `json:"statement"`
}

// Table 结构树 / 表清单里的一个表
type Table struct {
	Schema string `json:"schema,omitempty"`
	Name   string `json:"name"`
	// Kind table / view
	Kind string `json:"kind"`
	// Comment 表注释，dbx 的结构树会在表名后面显示它
	Comment string `json:"comment,omitempty"`
	// RowCount 大致行数：MySQL 取引擎统计值，Postgres 取 n_live_tup
	RowCount int64 `json:"row_count,omitempty"`
	// SizeBytes 表占用的磁盘空间（含索引）
	SizeBytes int64 `json:"size_bytes,omitempty"`
	// UpdatedAt 最近更新时间：MySQL 用 update_time，Postgres 用最近一次 vacuum/analyze
	UpdatedAt string `json:"updated_at,omitempty"`
}

// Schema 数据源结构：不带 table 时只有表清单，带了就附上字段
type Schema struct {
	Driver  string  `json:"driver"`
	Tables  []Table `json:"tables"`
	Table   string  `json:"table,omitempty"`
	Columns []Field `json:"columns,omitempty"`
}

// Query 用指定数据源执行一条 SQL
//
// 写操作走 Exec，读操作走 Query；两边都带超时与行数上限，
// 让「随手查一眼」不至于把 Master 的内存打满
func Query(ctx context.Context, conn config.ConnConfig, input QueryInput) (QueryResult, error) {
	if strings.ToLower(strings.TrimSpace(conn.Type)) != string(config.ProcessorTypeSQL) {
		return QueryResult{}, fmt.Errorf("数据源不是 SQL 类型")
	}
	statement := strings.TrimSpace(input.SQL)
	if statement == "" {
		return QueryResult{}, errors.New("SQL 不能为空")
	}

	limit := input.Limit
	if limit <= 0 {
		limit = SQLWorkbenchDefaultRows
	}
	if limit > SQLWorkbenchMaxRows {
		limit = SQLWorkbenchMaxRows
	}

	db, err := openSQL(conn)
	if err != nil {
		return QueryResult{}, err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(ctx, SQLWorkbenchTimeout)
	defer cancel()

	kind := sqlStatementKind(statement)
	start := time.Now()
	if kind == "exec" {
		result, err := db.ExecContext(ctx, statement)
		elapsed := float64(time.Since(start).Microseconds()) / 1000
		if err != nil {
			return QueryResult{ElapsedMs: elapsed, Statement: kind}, err
		}
		affected, _ := result.RowsAffected()
		return QueryResult{AffectedRows: affected, ElapsedMs: elapsed, Statement: kind}, nil
	}

	rows, err := db.QueryContext(ctx, statement)
	elapsed := func() float64 { return float64(time.Since(start).Microseconds()) / 1000 }
	if err != nil {
		return QueryResult{ElapsedMs: elapsed(), Statement: kind}, err
	}
	defer rows.Close()

	names, err := rows.Columns()
	if err != nil {
		return QueryResult{ElapsedMs: elapsed(), Statement: kind}, err
	}
	columns := make([]Column, len(names))
	types, _ := rows.ColumnTypes()
	for i, name := range names {
		columns[i] = Column{Name: name}
		if i < len(types) {
			columns[i].Type = types[i].DatabaseTypeName()
		}
	}

	rowsOut := make([][]*string, 0, limit)
	truncated := false
	raw := make([]any, len(names))
	targets := make([]any, len(names))
	for i := range raw {
		targets[i] = &raw[i]
	}
	for rows.Next() {
		if len(rowsOut) >= limit {
			truncated = true
			break
		}
		if err := rows.Scan(targets...); err != nil {
			return QueryResult{Columns: columns, ElapsedMs: elapsed(), Statement: kind}, err
		}
		record := make([]*string, len(names))
		for i, value := range raw {
			record[i] = sqlCellText(value)
		}
		rowsOut = append(rowsOut, record)
	}
	if err := rows.Err(); err != nil {
		return QueryResult{Columns: columns, ElapsedMs: elapsed(), Statement: kind}, err
	}

	return QueryResult{
		Columns:   columns,
		Rows:      rowsOut,
		RowCount:  len(rowsOut),
		Truncated: truncated,
		ElapsedMs: elapsed(),
		Statement: kind,
	}, nil
}

// InspectSchema 读取库表结构；table 形如 users 或 public.users
func InspectSchema(ctx context.Context, conn config.ConnConfig, table string) (Schema, error) {
	if strings.ToLower(strings.TrimSpace(conn.Type)) != string(config.ProcessorTypeSQL) {
		return Schema{}, fmt.Errorf("数据源不是 SQL 类型")
	}
	db, err := openSQL(conn)
	if err != nil {
		return Schema{}, err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(ctx, SQLWorkbenchTimeout)
	defer cancel()

	driver := conn.SQLDriver()
	schema := Schema{Driver: driver, Tables: []Table{}}
	tablesSQL := mysqlTablesSQL
	if driver == "postgres" {
		tablesSQL = postgresTablesSQL
	}
	rows, err := db.QueryContext(ctx, tablesSQL)
	if err != nil {
		return Schema{}, err
	}
	for rows.Next() {
		var schemaName, tableName, tableType, tableComment, updatedAt sql.NullString
		var rowCount, sizeBytes int64
		if err := rows.Scan(&schemaName, &tableName, &tableType, &tableComment, &rowCount, &sizeBytes, &updatedAt); err != nil {
			rows.Close()
			return Schema{}, err
		}
		if len(schema.Tables) >= SQLWorkbenchMaxTables {
			break
		}
		kind := "table"
		if strings.Contains(strings.ToLower(tableType.String), "view") {
			kind = "view"
		}
		schema.Tables = append(schema.Tables, Table{
			Schema:    schemaName.String,
			Name:      tableName.String,
			Kind:      kind,
			Comment:   tableComment.String,
			RowCount:  rowCount,
			SizeBytes: sizeBytes,
			UpdatedAt: updatedAt.String,
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Schema{}, err
	}

	table = strings.TrimSpace(table)
	if table == "" {
		return schema, nil
	}
	schema.Table = table

	schemaName, tableName := splitSQLTable(table)
	columnsSQL := mysqlColumnsSQL
	args := []any{tableName}
	if schemaName != "" {
		args = append(args, schemaName)
	}
	if driver == "postgres" {
		if schemaName != "" {
			columnsSQL = postgresColumnsSQL
		} else {
			columnsSQL = postgresColumnsNoSchemaSQL
		}
	} else if schemaName == "" {
		columnsSQL = mysqlColumnsNoSchemaSQL
	}
	columnRows, err := db.QueryContext(ctx, columnsSQL, args...)
	if err != nil {
		return schema, err
	}
	defer columnRows.Close()
	for columnRows.Next() {
		var name, columnType, nullable sql.NullString
		if err := columnRows.Scan(&name, &columnType, &nullable); err != nil {
			return schema, err
		}
		schema.Columns = append(schema.Columns, Field{
			Name:     name.String,
			Type:     columnType.String,
			Nullable: strings.EqualFold(nullable.String, "yes") || strings.EqualFold(nullable.String, "true"),
		})
	}
	return schema, columnRows.Err()
}

const (
	mysqlTablesSQL = `SELECT table_schema, table_name, table_type, table_comment,
       COALESCE(table_rows, 0),
       COALESCE(data_length, 0) + COALESCE(index_length, 0),
       COALESCE(DATE_FORMAT(update_time, '%Y-%m-%d %H:%i:%s'), '')
FROM information_schema.tables
WHERE table_schema NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys')
ORDER BY table_schema, table_name`

	// Postgres 的 information_schema 没有注释，直接读 pg_class + obj_description；
	// 行数用 pg_stat_user_tables 的统计值，大小用 pg_total_relation_size
	postgresTablesSQL = `SELECT n.nspname, c.relname,
       CASE WHEN c.relkind IN ('v', 'm') THEN 'VIEW' ELSE 'BASE TABLE' END,
       COALESCE(obj_description(c.oid, 'pg_class'), ''),
       CASE WHEN c.relkind IN ('v', 'm') THEN 0 ELSE COALESCE(s.n_live_tup, 0) END,
       pg_total_relation_size(c.oid),
       COALESCE(to_char(GREATEST(s.last_vacuum, s.last_autovacuum, s.last_analyze, s.last_autoanalyze), 'YYYY-MM-DD HH24:MI:SS'), '')
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_stat_user_tables s ON s.relid = c.oid
WHERE c.relkind IN ('r', 'p', 'v', 'm')
  AND n.nspname NOT IN ('pg_catalog', 'information_schema')
ORDER BY n.nspname, c.relname`

	mysqlColumnsSQL = `SELECT column_name, column_type, is_nullable
FROM information_schema.columns
WHERE table_name = ? AND table_schema = ?
ORDER BY ordinal_position`

	postgresColumnsSQL = `SELECT column_name, data_type, is_nullable
FROM information_schema.columns
WHERE table_name = $1 AND table_schema = $2
ORDER BY ordinal_position`

	mysqlColumnsNoSchemaSQL = `SELECT column_name, column_type, is_nullable
FROM information_schema.columns
WHERE table_name = ?
ORDER BY table_schema, ordinal_position`

	postgresColumnsNoSchemaSQL = `SELECT column_name, data_type, is_nullable
FROM information_schema.columns
WHERE table_name = $1
ORDER BY table_schema, ordinal_position`
)

// openSQL 按数据源配置打开连接池
func openSQL(conn config.ConnConfig) (*sql.DB, error) {
	dsn, err := conn.SQLDSN()
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(conn.SQLDriver(), dsn)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	// 查询台是人在用：单连接足够，也避免一次误点开出一堆连接挂在库上
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return db, nil
}

// sqlStatementKind 判断语句该走 Query 还是 Exec
func sqlStatementKind(statement string) string {
	cleaned := strings.TrimLeft(statement, " \t\r\n(")
	fields := strings.Fields(cleaned)
	if len(fields) == 0 {
		return "query"
	}
	switch strings.ToLower(fields[0]) {
	case "select", "show", "describe", "desc", "explain", "with", "table", "values", "pragma":
		return "query"
	}
	return "exec"
}

// sqlCellText 把驱动返回值转成可下发的文本；null 保持 null
func sqlCellText(value any) *string {
	switch typed := value.(type) {
	case nil:
		return nil
	case []byte:
		text := clipCell(string(typed))
		return &text
	case string:
		text := clipCell(typed)
		return &text
	case time.Time:
		text := typed.Format(time.RFC3339)
		return &text
	default:
		text := clipCell(fmt.Sprint(typed))
		return &text
	}
}

// clipCell 截断超长单元格
func clipCell(text string) string {
	runes := []rune(text)
	if len(runes) <= MaxCellRunes {
		return text
	}
	return string(runes[:MaxCellRunes]) + "…"
}

// splitSQLTable 拆出 schema 与表名；没有点号时 schema 为空
func splitSQLTable(table string) (schemaName, tableName string) {
	if index := strings.LastIndex(table, "."); index > 0 {
		return table[:index], table[index+1:]
	}
	return "", table
}
