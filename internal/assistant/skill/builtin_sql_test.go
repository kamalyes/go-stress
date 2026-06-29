/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\assistant\skill\builtin_sql_test.go
 * @Description: 测试 builtin_sql.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuiltinSQLRequiredFields(t *testing.T) {
	require.NotEmpty(t, sqlSkills)
	modes := map[string]bool{"generate": true, "explain": true, "optimize": true}
	seen := make(map[string]bool, len(sqlSkills))
	for _, item := range sqlSkills {
		t.Run(item.Name, func(t *testing.T) {
			assert.True(t, strings.HasPrefix(item.Name, "sql-"), "SQL 技能统一 sql- 前缀")
			assert.False(t, seen[item.Name], "SQL 技能名重复")
			seen[item.Name] = true
			assert.Equal(t, "sql", item.Kind)
			assert.True(t, modes[item.Mode], "未知模式: %s", item.Mode)
			assert.NotEmpty(t, strings.TrimSpace(item.Title))
			assert.NotEmpty(t, strings.TrimSpace(item.Description))
			assert.NotEmpty(t, strings.TrimSpace(item.instructions))
			assert.NotEmpty(t, item.Triggers)
			assert.Nil(t, item.Sandbox)
		})
	}
}

func TestBuiltinSQLMergedIntoBuiltin(t *testing.T) {
	// init 把 SQL 技能并入内置表：每条都能经 FindBuiltin 找到且字段一致
	for _, item := range sqlSkills {
		found, ok := FindBuiltin(item.Name)
		require.True(t, ok, item.Name)
		assert.Equal(t, "sql", found.Kind)
		assert.Equal(t, item.Mode, found.Mode)
	}
	// 只并入一次
	count := 0
	for _, item := range builtinSkills {
		if item.Kind == "sql" {
			count++
		}
	}
	assert.Equal(t, len(sqlSkills), count)
}

func TestBuiltinSQLMatchByQuestion(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"帮我看看这个执行计划", "sql-explain"},
		{"这张表该加索引吗，给个联合索引方案", "sql-index"},
		{"深分页太慢了", "sql-pagination"},
		{"用窗口函数取每组前三", "sql-window"},
		{"删除数据前怎么回滚", "sql-safe-write"},
		{"两边数据对账", "sql-reconcile"},
		{"出现死锁了", "sql-lock"},
		{"写个迁移脚本加字段", "sql-migration"},
	}
	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			matched, ok := MatchBuiltin(tc.input)
			require.True(t, ok, tc.input)
			assert.Equal(t, tc.want, matched.Name)
		})
	}
}
