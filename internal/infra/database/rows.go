/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 14:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 14:30:00
 * @FilePath: \go-stress\internal\infra\database\rows.go
 * @Description: 行级写操作：结果网格内联编辑与 CSV/XLSX 导入
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package database

import (
	"context"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/config"
)

// RowUpdateInput 单行更新；dry_run 只生成 SQL 供确认，不改数据
type RowUpdateInput struct {
	Table string `json:"table"`
	// PKColumn / PKValue 定位一行；没有主键的表不允许内联编辑
	PKColumn string `json:"pk_column"`
	PKValue  string `json:"pk_value"`
	// Changes 列名 → 新值；null 表示置 NULL
	Changes map[string]*string `json:"changes"`
	DryRun  bool               `json:"dry_run"`
}

// RowsInput 批量插入（导入用）
type RowsInput struct {
	Table   string      `json:"table"`
	Columns []string    `json:"columns"`
	Rows    [][]*string `json:"rows"`
	DryRun  bool        `json:"dry_run"`
}

// WriteResult 写操作结果：dry_run 时返回语预计执行的 SQL
type WriteResult struct {
	Statements   []string `json:"statements"`
	AffectedRows int64    `json:"affected_rows"`
	DryRun       bool     `json:"dry_run"`
}

// UpdateRow 按主键更新一行
func UpdateRow(ctx context.Context, conn config.ConnConfig, input RowUpdateInput) (WriteResult, error) {
	table := strings.TrimSpace(input.Table)
	if table == "" {
		return WriteResult{}, fmt.Errorf("缺少表名")
	}
	if !validTableRef(table) {
		return WriteResult{}, fmt.Errorf("表名只支持字母、数字、下划线与 $")
	}
	if !sqlIdentifier.MatchString(strings.TrimSpace(input.PKColumn)) {
		return WriteResult{}, fmt.Errorf("主键列名不合法")
	}
	if len(input.Changes) == 0 {
		return WriteResult{}, fmt.Errorf("没有要修改的字段")
	}

	driver := conn.SQLDriver()
	placeholders := make([]string, 0, len(input.Changes)+1)
	args := make([]any, 0, len(input.Changes)+1)
	for column, value := range input.Changes {
		if !sqlIdentifier.MatchString(column) {
			return WriteResult{}, fmt.Errorf("列名 %q 不合法", column)
		}
		if value == nil {
			placeholders = append(placeholders, quoteIdentifier(driver, column)+" = NULL")
			continue
		}
		placeholders = append(placeholders, fmt.Sprintf("%s = %s", quoteIdentifier(driver, column), placeholderOf(driver, len(args)+1)))
		args = append(args, *value)
	}
	args = append(args, input.PKValue)
	statement := fmt.Sprintf("UPDATE %s SET %s WHERE %s = %s",
		qualifyTableRef(driver, table),
		strings.Join(placeholders, ", "),
		quoteIdentifier(driver, strings.TrimSpace(input.PKColumn)),
		placeholderOf(driver, len(args)),
	)

	if input.DryRun {
		return WriteResult{Statements: []string{statement}, DryRun: true}, nil
	}

	db, err := openSQL(conn)
	if err != nil {
		return WriteResult{}, err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(ctx, SQLWorkbenchTimeout)
	defer cancel()
	result, err := db.ExecContext(ctx, statement, args...)
	if err != nil {
		return WriteResult{Statements: []string{statement}}, err
	}
	affected, _ := result.RowsAffected()
	return WriteResult{Statements: []string{statement}, AffectedRows: affected}, nil
}

// InsertRows 批量插入：导入 CSV/XLSX 时用，事务内执行
func InsertRows(ctx context.Context, conn config.ConnConfig, input RowsInput) (WriteResult, error) {
	table := strings.TrimSpace(input.Table)
	if table == "" {
		return WriteResult{}, fmt.Errorf("缺少表名")
	}
	if !validTableRef(table) {
		return WriteResult{}, fmt.Errorf("表名只支持字母、数字、下划线与 $")
	}
	if len(input.Columns) == 0 {
		return WriteResult{}, fmt.Errorf("缺少列名")
	}
	if len(input.Rows) == 0 {
		return WriteResult{}, fmt.Errorf("没有要导入的数据")
	}
	if len(input.Rows) > 5000 {
		return WriteResult{}, fmt.Errorf("单次最多导入 5000 行")
	}
	for _, column := range input.Columns {
		if !sqlIdentifier.MatchString(column) {
			return WriteResult{}, fmt.Errorf("列名 %q 不合法", column)
		}
	}

	driver := conn.SQLDriver()
	quotedColumns := make([]string, 0, len(input.Columns))
	for _, column := range input.Columns {
		quotedColumns = append(quotedColumns, quoteIdentifier(driver, column))
	}

	statements := make([]string, 0, len(input.Rows))
	args := make([]any, 0, len(input.Rows)*len(input.Columns))
	columnCount := len(input.Columns)
	for _, row := range input.Rows {
		placeholders := make([]string, 0, columnCount)
		for columnIndex := 0; columnIndex < columnCount; columnIndex++ {
			placeholders = append(placeholders, placeholderOf(driver, len(args)+1))
			if columnIndex < len(row) && row[columnIndex] != nil {
				args = append(args, *row[columnIndex])
			} else {
				args = append(args, nil)
			}
		}
		statements = append(statements, fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
			qualifyTableRef(driver, table),
			strings.Join(quotedColumns, ", "),
			strings.Join(placeholders, ", "),
		))
	}

	if input.DryRun {
		return WriteResult{Statements: statements, DryRun: true}, nil
	}

	db, err := openSQL(conn)
	if err != nil {
		return WriteResult{}, err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(ctx, SQLWorkbenchTimeout)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return WriteResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var affected int64
	offset := 0
	for _, statement := range statements {
		result, err := tx.ExecContext(ctx, statement, args[offset:offset+columnCount]...)
		if err != nil {
			return WriteResult{Statements: statements}, err
		}
		offset += columnCount
		rows, _ := result.RowsAffected()
		affected += rows
	}
	if err := tx.Commit(); err != nil {
		return WriteResult{Statements: statements}, err
	}
	return WriteResult{Statements: statements, AffectedRows: affected}, nil
}

// placeholderOf 按方言生成第 n 个占位符（从 1 开始）
func placeholderOf(driver string, index int) string {
	if driver == "postgres" {
		return fmt.Sprintf("$%d", index)
	}
	return "?"
}

// validTableRef 允许 schema.table 形式的两段名
func validTableRef(table string) bool {
	schema, name := splitSQLTable(strings.TrimSpace(table))
	if !sqlIdentifier.MatchString(name) {
		return false
	}
	return schema == "" || sqlIdentifier.MatchString(schema)
}

// qualifyTableRef 按方言拼 schema.table
func qualifyTableRef(driver, table string) string {
	schema, name := splitSQLTable(strings.TrimSpace(table))
	return qualifyTable(driver, schema, name)
}
