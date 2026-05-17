/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 13:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 13:00:00
 * @FilePath: \go-stress\internal\infra\database\table.go
 * @Description: 表信息：字段（含默认值 / 注释 / 主键）与 DDL，供查询台「表信息」页使用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package database

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"github.com/kamalyes/go-stress/internal/config"
)

// sqlIdentifier 允许的表 / 库名：DDL 里没法用占位符，只能先严格校验
var sqlIdentifier = regexp.MustCompile(`^[A-Za-z0-9_$]+$`)

// Field 表字段
type Field struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	// Default 列默认值表达式；没有为空
	Default string `json:"default,omitempty"`
	// Key PK / UNI / MUL
	Key string `json:"key,omitempty"`
	// Extra auto_increment 之类的附加信息（MySQL）
	Extra string `json:"extra,omitempty"`
	// Comment 字段注释（MySQL 原生，Postgres 走 col_description）
	Comment string `json:"comment,omitempty"`
}

// Index 表索引
type Index struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
	Primary bool     `json:"primary"`
}

// TableInfo 表信息：字段 + 索引 + DDL
type TableInfo struct {
	Driver  string  `json:"driver"`
	Table   string  `json:"table"`
	Comment string  `json:"comment,omitempty"`
	Columns []Field `json:"columns"`
	Indexes []Index `json:"indexes,omitempty"`
	DDL     string  `json:"ddl"`
}

// InspectTable 读取一张表的字段、索引与 DDL
func InspectTable(ctx context.Context, conn config.ConnConfig, table string) (TableInfo, error) {
	table = strings.TrimSpace(table)
	if table == "" {
		return TableInfo{}, fmt.Errorf("缺少表名")
	}
	if strings.ToLower(strings.TrimSpace(conn.Type)) != "sql" {
		return TableInfo{}, fmt.Errorf("数据源不是 SQL 类型")
	}
	schemaName, tableName := splitSQLTable(table)
	if !sqlIdentifier.MatchString(tableName) || (schemaName != "" && !sqlIdentifier.MatchString(schemaName)) {
		return TableInfo{}, fmt.Errorf("表名只支持字母、数字、下划线与 $")
	}

	db, err := openSQL(conn)
	if err != nil {
		return TableInfo{}, err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(ctx, SQLWorkbenchTimeout)
	defer cancel()

	driver := conn.SQLDriver()
	info := TableInfo{Driver: driver, Table: table}
	if driver == "postgres" {
		if schemaName == "" {
			schemaName = "public"
		}
		return loadPostgresTableInfo(ctx, db, info, schemaName, tableName)
	}
	return loadMySQLTableInfo(ctx, db, info, schemaName, tableName)
}

// loadMySQLTableInfo 读 MySQL 字段（带注释）、索引与 SHOW CREATE TABLE
func loadMySQLTableInfo(ctx context.Context, db *sql.DB, info TableInfo, schemaName, tableName string) (TableInfo, error) {
	// 没写库名时用当前连接的库
	if schemaName == "" {
		if err := db.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&schemaName); err != nil || schemaName == "" {
			return info, fmt.Errorf("无法确定当前数据库，请在表名前写上库名")
		}
	}

	rows, err := db.QueryContext(ctx, `SELECT column_name, column_type, is_nullable, COALESCE(column_default, ''), column_key, extra, column_comment
FROM information_schema.columns
WHERE table_schema = ? AND table_name = ?
ORDER BY ordinal_position`, schemaName, tableName)
	if err != nil {
		return info, err
	}
	defer rows.Close()
	for rows.Next() {
		var field Field
		var nullable string
		if err := rows.Scan(&field.Name, &field.Type, &nullable, &field.Default, &field.Key, &field.Extra, &field.Comment); err != nil {
			return info, err
		}
		field.Nullable = strings.EqualFold(nullable, "yes")
		info.Columns = append(info.Columns, field)
	}
	if err := rows.Err(); err != nil {
		return info, err
	}
	if len(info.Columns) == 0 {
		return info, fmt.Errorf("表 %s.%s 不存在或没有字段", schemaName, tableName)
	}

	// 表注释
	_ = db.QueryRowContext(ctx, `SELECT table_comment FROM information_schema.tables WHERE table_schema = ? AND table_name = ?`,
		schemaName, tableName).Scan(&info.Comment)

	// SHOW CREATE TABLE 直接拿现成 DDL，比自己拼更准
	createSQL := fmt.Sprintf("SHOW CREATE TABLE %s.%s", mysqlQuote(schemaName), mysqlQuote(tableName))
	var name, ddl string
	if err := db.QueryRowContext(ctx, createSQL).Scan(&name, &ddl); err == nil {
		info.DDL = ddl
	} else {
		info.DDL = buildDDL("mysql", schemaName, tableName, info.Columns, info.Indexes)
	}

	indexes, err := loadMySQLIndexes(ctx, db, schemaName, tableName)
	if err == nil {
		info.Indexes = indexes
		if info.DDL == "" {
			info.DDL = buildDDL("mysql", schemaName, tableName, info.Columns, info.Indexes)
		}
	}
	return info, nil
}

// loadMySQLIndexes 用 SHOW INDEX 汇总索引
func loadMySQLIndexes(ctx context.Context, db *sql.DB, schemaName, tableName string) ([]Index, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf("SHOW INDEX FROM %s.%s", mysqlQuote(schemaName), mysqlQuote(tableName)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	values := make([]any, len(columns))
	targets := make([]any, len(columns))
	for i := range values {
		targets[i] = &values[i]
	}
	indexByName := make(map[string]*Index)
	order := make([]string, 0, 4)
	for rows.Next() {
		if err := rows.Scan(targets...); err != nil {
			return nil, err
		}
		var name, column string
		var nonUnique int
		for i, key := range columns {
			text := sqlTextOf(values[i])
			switch strings.ToLower(key) {
			case "key_name":
				name = text
			case "column_name":
				column = text
			case "non_unique":
				if text == "0" {
					nonUnique = 0
				} else {
					nonUnique = 1
				}
			}
		}
		if name == "" {
			continue
		}
		index, ok := indexByName[name]
		if !ok {
			index = &Index{Name: name, Unique: nonUnique == 0, Primary: name == "PRIMARY"}
			indexByName[name] = index
			order = append(order, name)
		}
		if column != "" {
			index.Columns = append(index.Columns, column)
		}
	}
	out := make([]Index, 0, len(order))
	for _, name := range order {
		out = append(out, *indexByName[name])
	}
	return out, rows.Err()
}

// loadPostgresTableInfo 读 Postgres 字段（含注释/默认值/主键）、索引并拼 DDL
func loadPostgresTableInfo(ctx context.Context, db *sql.DB, info TableInfo, schemaName, tableName string) (TableInfo, error) {
	rows, err := db.QueryContext(ctx, `SELECT a.attname,
       format_type(a.atttypid, a.atttypmod),
       NOT a.attnotnull,
       COALESCE(pg_get_expr(ad.adbin, ad.adrelid), ''),
       COALESCE(col_description(a.attrelid, a.attnum), ''),
       COALESCE(i.indisprimary, false)
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
LEFT JOIN pg_index i ON i.indrelid = a.attrelid AND a.attnum = ANY(i.indkey) AND i.indisprimary
WHERE n.nspname = $1 AND c.relname = $2 AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`, schemaName, tableName)
	if err != nil {
		return info, err
	}
	defer rows.Close()
	for rows.Next() {
		var field Field
		var primary bool
		if err := rows.Scan(&field.Name, &field.Type, &field.Nullable, &field.Default, &field.Comment, &primary); err != nil {
			return info, err
		}
		if primary {
			field.Key = "PK"
		}
		info.Columns = append(info.Columns, field)
	}
	if err := rows.Err(); err != nil {
		return info, err
	}
	if len(info.Columns) == 0 {
		return info, fmt.Errorf("表 %s.%s 不存在或没有字段", schemaName, tableName)
	}

	_ = db.QueryRowContext(ctx, `SELECT COALESCE(obj_description(c.oid, 'pg_class'), '')
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relname = $2`, schemaName, tableName).Scan(&info.Comment)

	indexes, err := loadPostgresIndexes(ctx, db, schemaName, tableName)
	if err == nil {
		info.Indexes = indexes
	}
	info.DDL = buildDDL("postgres", schemaName, tableName, info.Columns, info.Indexes)
	return info, nil
}

// loadPostgresIndexes 读索引与包含的列
func loadPostgresIndexes(ctx context.Context, db *sql.DB, schemaName, tableName string) ([]Index, error) {
	rows, err := db.QueryContext(ctx, `SELECT i.relname, ix.indisunique, ix.indisprimary, a.attname
FROM pg_index ix
JOIN pg_class i ON i.oid = ix.indexrelid
JOIN pg_class t ON t.oid = ix.indrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = ANY(ix.indkey)
WHERE n.nspname = $1 AND t.relname = $2
ORDER BY i.relname, a.attnum`, schemaName, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	indexByName := make(map[string]*Index)
	order := make([]string, 0, 4)
	for rows.Next() {
		var name, column string
		var unique, primary bool
		if err := rows.Scan(&name, &unique, &primary, &column); err != nil {
			return nil, err
		}
		index, ok := indexByName[name]
		if !ok {
			index = &Index{Name: name, Unique: unique, Primary: primary}
			indexByName[name] = index
			order = append(order, name)
		}
		if column != "" {
			index.Columns = append(index.Columns, column)
		}
	}
	out := make([]Index, 0, len(order))
	for _, name := range order {
		out = append(out, *indexByName[name])
	}
	return out, rows.Err()
}

// buildDDL 在拿不到现成 DDL 时按字段拼一份；比空着强，也够看懂表结构
func buildDDL(driver, schemaName, tableName string, fields []Field, indexes []Index) string {
	qualified := qualifyTable(driver, schemaName, tableName)
	lines := make([]string, 0, len(fields)+len(indexes)+2)
	lines = append(lines, fmt.Sprintf("CREATE TABLE %s (", qualified))
	for i, field := range fields {
		part := "  " + quoteIdentifier(driver, field.Name) + " " + field.Type
		if field.Default != "" {
			part += " DEFAULT " + field.Default
		}
		if !field.Nullable {
			part += " NOT NULL"
		}
		if i < len(fields)-1 || len(indexes) > 0 {
			part += ","
		}
		lines = append(lines, part)
	}
	for i, index := range indexes {
		if !index.Primary {
			continue
		}
		cols := make([]string, 0, len(index.Columns))
		for _, column := range index.Columns {
			cols = append(cols, quoteIdentifier(driver, column))
		}
		part := "  PRIMARY KEY (" + strings.Join(cols, ", ") + ")"
		if i < len(indexes)-1 {
			part += ","
		}
		lines = append(lines, part)
	}
	lines = append(lines, ");")
	ddl := strings.Join(lines, "\n")

	// 注释单独成句：Postgres 的注释不在 CREATE TABLE 里
	if driver == "postgres" {
		for _, field := range fields {
			if field.Comment == "" {
				continue
			}
			ddl += fmt.Sprintf("\nCOMMENT ON COLUMN %s.%s IS '%s';",
				qualified, quoteIdentifier(driver, field.Name), strings.ReplaceAll(field.Comment, "'", "''"))
		}
	}
	return ddl
}

// qualifyTable 按方言拼 schema.table
func qualifyTable(driver, schemaName, tableName string) string {
	if schemaName == "" {
		return quoteIdentifier(driver, tableName)
	}
	return quoteIdentifier(driver, schemaName) + "." + quoteIdentifier(driver, tableName)
}

// quoteIdentifier 按方言给标识符加引号
func quoteIdentifier(driver, name string) string {
	if driver == "postgres" {
		return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
	}
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

// mysqlQuote MySQL 专用引号
func mysqlQuote(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

// sqlTextOf 把 Scan 出来的任意值转成文本
func sqlTextOf(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case []byte:
		return string(typed)
	case string:
		return typed
	default:
		return fmt.Sprint(typed)
	}
}
