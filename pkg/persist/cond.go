/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\pkg\persist\cond.go
 * @Description: 查询条件构造：普通条件校验列名后拼装，特殊条件走 Raw 原生 SQL
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package persist

import (
	"errors"
	"fmt"
	"regexp"

	"gorm.io/gorm"
)

var columnPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Cond 一条查询条件：优先用 Eq / In 等构造器生成，列名会做标识符校验；
// 表达不了的条件（IS NULL、类型转换等）用 Raw 直接写原生条件
//
// [EN] One query condition. Prefer constructors like Eq / In which validate the column name;
// use Raw for conditions they cannot express (IS NULL, casts, etc.).
type Cond struct {
	column string
	op     string
	value  any
	raw    string
	args   []any
}

// Eq 等值条件：column = value
//
// [EN] Equality condition: column = value.
func Eq(column string, value any) Cond {
	return Cond{column: column, op: "=", value: value}
}

// Ne 不等条件：column <> value
//
// [EN] Inequality condition: column <> value.
func Ne(column string, value any) Cond {
	return Cond{column: column, op: "<>", value: value}
}

// Gt 大于条件：column > value
//
// [EN] Greater-than condition: column > value.
func Gt(column string, value any) Cond {
	return Cond{column: column, op: ">", value: value}
}

// Gte 大于等于条件：column >= value
//
// [EN] Greater-or-equal condition: column >= value.
func Gte(column string, value any) Cond {
	return Cond{column: column, op: ">=", value: value}
}

// Lt 小于条件：column < value
//
// [EN] Less-than condition: column < value.
func Lt(column string, value any) Cond {
	return Cond{column: column, op: "<", value: value}
}

// Lte 小于等于条件：column <= value
//
// [EN] Less-or-equal condition: column <= value.
func Lte(column string, value any) Cond {
	return Cond{column: column, op: "<=", value: value}
}

// In 集合条件：column IN (values...)，values 为切片或数组
//
// [EN] Set condition: column IN (values...), where values is a slice or array.
func In(column string, values any) Cond {
	return Cond{column: column, op: "IN", value: values}
}

// Raw 原生条件：query 与 args 直接交给 gorm 的参数绑定，只传内部可信的固定 SQL 片段
//
// [EN] Raw condition: query and args are handed to gorm's parameter binder; pass only trusted
// fixed SQL fragments from internal code.
func Raw(query string, args ...any) Cond {
	return Cond{raw: query, args: args}
}

// validateColumn 校验列名只含字母、数字与下划线，避免动态拼装把列名变成注入点
//
// [EN] Validates that a column name contains only letters, digits and underscores.
func validateColumn(column string) error {
	if !columnPattern.MatchString(column) {
		return fmt.Errorf("persist: 非法列名 %q", column)
	}
	return nil
}

// validateColumnKeys 校验 map 形式的更新列名
//
// [EN] Validates column names used as map keys for updates.
func validateColumnKeys(fields map[string]any) error {
	for column := range fields {
		if err := validateColumn(column); err != nil {
			return err
		}
	}
	return nil
}

// requireConds 写操作与单行条件查询至少需要一条有效条件，拒绝整表范围
//
// [EN] Writes and single-row conditional reads require at least one valid condition so an
// accidental empty condition cannot hit the whole table.
func requireConds(conds []Cond) error {
	if len(conds) == 0 {
		return ErrEmptyConditions
	}
	for _, cond := range conds {
		if cond.raw == "" && cond.column == "" {
			return errors.New("persist: 条件不能为空")
		}
	}
	return nil
}

// applyConds 把条件逐条挂到查询上，列名与原生条件在此校验
//
// [EN] Attaches each condition to the query after validating column names and raw conditions.
func applyConds(q *gorm.DB, conds []Cond) (*gorm.DB, error) {
	for _, cond := range conds {
		if cond.raw != "" {
			q = q.Where(cond.raw, cond.args...)
			continue
		}
		if cond.column == "" {
			return nil, errors.New("persist: 条件不能为空")
		}
		if err := validateColumn(cond.column); err != nil {
			return nil, err
		}
		if cond.op == "IN" {
			q = q.Where(cond.column+" IN ?", cond.value)
			continue
		}
		q = q.Where(cond.column+" "+cond.op+" ?", cond.value)
	}
	return q, nil
}
