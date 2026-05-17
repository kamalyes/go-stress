/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 15:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 15:00:00
 * @FilePath: \go-stress\internal\infra\database\er.go
 * @Description: ER 图：按库读出表、字段与外键关系，前端只负责画
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/config"
)

const (
	// erMaxTables 一次最多画多少张表：再多前端也看不清
	erMaxTables = 40
)

// ERColumn ER 图里的字段
type ERColumn struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Primary bool   `json:"primary"`
	// Foreign 本列是外键的一端
	Foreign bool `json:"foreign"`
}

// ERTable ER 图里的一张表
type ERTable struct {
	Schema  string     `json:"schema,omitempty"`
	Name    string     `json:"name"`
	Columns []ERColumn `json:"columns"`
}

// ERRelation 外键关系：从 from 指向 to
type ERRelation struct {
	FromSchema string `json:"from_schema,omitempty"`
	FromTable  string `json:"from_table"`
	FromColumn string `json:"from_column"`
	ToSchema   string `json:"to_schema,omitempty"`
	ToTable    string `json:"to_table"`
	ToColumn   string `json:"to_column"`
}

// ERDiagram 一张 ER 图
type ERDiagram struct {
	Driver    string       `json:"driver"`
	Tables    []ERTable    `json:"tables"`
	Relations []ERRelation `json:"relations"`
	Truncated bool         `json:"truncated"`
}

// ER 读取库里的表、字段与外键
func ER(ctx context.Context, conn config.ConnConfig) (ERDiagram, error) {
	if strings.ToLower(strings.TrimSpace(conn.Type)) != "sql" {
		return ERDiagram{}, fmt.Errorf("数据源不是 SQL 类型")
	}
	db, err := openSQL(conn)
	if err != nil {
		return ERDiagram{}, err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(ctx, SQLWorkbenchTimeout)
	defer cancel()

	driver := conn.SQLDriver()
	diagram := ERDiagram{Driver: driver, Tables: []ERTable{}, Relations: []ERRelation{}}
	tablesSQL, relationsSQL := mysqlERSQL, mysqlRelationsSQL
	if driver == "postgres" {
		tablesSQL, relationsSQL = postgresERSQL, postgresRelationsSQL
	}

	if err := loadERTables(ctx, db, tablesSQL, &diagram); err != nil {
		return diagram, err
	}
	if err := loadERRelations(ctx, db, relationsSQL, &diagram); err != nil {
		return diagram, err
	}

	// 外键列打个标记，图上好区分
	foreign := make(map[string]bool, len(diagram.Relations)*2)
	for _, relation := range diagram.Relations {
		foreign[erKey(relation.FromSchema, relation.FromTable, relation.FromColumn)] = true
		foreign[erKey(relation.ToSchema, relation.ToTable, relation.ToColumn)] = true
	}
	for tableIndex := range diagram.Tables {
		table := &diagram.Tables[tableIndex]
		for columnIndex := range table.Columns {
			column := &table.Columns[columnIndex]
			if foreign[erKey(table.Schema, table.Name, column.Name)] {
				column.Foreign = true
			}
		}
	}
	return diagram, nil
}

// loadERTables 读表与字段，最多 erMaxTables 张
func loadERTables(ctx context.Context, db *sql.DB, query string, diagram *ERDiagram) error {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()

	index := make(map[string]int)
	for rows.Next() {
		var schemaName, tableName, columnName, columnType string
		var primary bool
		if err := rows.Scan(&schemaName, &tableName, &columnName, &columnType, &primary); err != nil {
			return err
		}
		key := erKey(schemaName, tableName, "")
		tableIndex, exists := index[key]
		if !exists {
			if len(diagram.Tables) >= erMaxTables {
				diagram.Truncated = true
				continue
			}
			diagram.Tables = append(diagram.Tables, ERTable{Schema: schemaName, Name: tableName})
			tableIndex = len(diagram.Tables) - 1
			index[key] = tableIndex
		}
		diagram.Tables[tableIndex].Columns = append(diagram.Tables[tableIndex].Columns, ERColumn{
			Name:    columnName,
			Type:    columnType,
			Primary: primary,
		})
	}
	return rows.Err()
}

// loadERRelations 读外键关系（只处理单列外键，够画图用）
func loadERRelations(ctx context.Context, db *sql.DB, query string, diagram *ERDiagram) error {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var relation ERRelation
		if err := rows.Scan(&relation.FromSchema, &relation.FromTable, &relation.FromColumn,
			&relation.ToSchema, &relation.ToTable, &relation.ToColumn); err != nil {
			return err
		}
		diagram.Relations = append(diagram.Relations, relation)
	}
	return rows.Err()
}

// erKey 表/列的唯一键：库名可能为空，用点号拼起来
func erKey(schemaName, tableName, columnName string) string {
	parts := []string{schemaName, tableName}
	if columnName != "" {
		parts = append(parts, columnName)
	}
	return strings.Join(parts, ".")
}

const (
	mysqlERSQL = `SELECT c.table_schema, c.table_name, c.column_name, c.column_type, c.column_key = 'PRI'
FROM information_schema.columns c
JOIN information_schema.tables t
  ON t.table_schema = c.table_schema AND t.table_name = c.table_name
WHERE c.table_schema NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys')
  AND t.table_type = 'BASE TABLE'
ORDER BY c.table_schema, c.table_name, c.ordinal_position`

	mysqlRelationsSQL = `SELECT table_schema, table_name, column_name,
       referenced_table_schema, referenced_table_name, referenced_column_name
FROM information_schema.key_column_usage
WHERE referenced_table_name IS NOT NULL
  AND table_schema NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys')`

	postgresERSQL = `SELECT n.nspname, c.relname, a.attname,
       format_type(a.atttypid, a.atttypmod),
       COALESCE(i.indisprimary, false)
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
LEFT JOIN pg_index i ON i.indrelid = c.oid AND a.attnum = ANY(i.indkey) AND i.indisprimary
WHERE c.relkind = 'r' AND n.nspname NOT IN ('pg_catalog', 'information_schema')
ORDER BY n.nspname, c.relname, a.attnum`

	postgresRelationsSQL = `SELECT n.nspname, t.relname, a.attname,
       rn.nspname, rt.relname, ra.attname
FROM pg_constraint con
JOIN pg_class t ON t.oid = con.conrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
JOIN pg_class rt ON rt.oid = con.confrelid
JOIN pg_namespace rn ON rn.oid = rt.relnamespace
JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = con.conkey[1]
JOIN pg_attribute ra ON ra.attrelid = rt.oid AND ra.attnum = con.confkey[1]
WHERE con.contype = 'f'`
)
