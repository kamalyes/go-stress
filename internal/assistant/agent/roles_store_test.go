/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\agent\roles_store_test.go
 * @Description: 可配置角色存储测试：增删改、复制、内置保护、落盘重载与字段校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoleStoreBuiltinDefaults(t *testing.T) {
	store := NewRoleStore("")
	list := store.List()
	require.Len(t, list, 4)
	for _, role := range list {
		assert.True(t, role.Builtin)
	}
	assert.True(t, store.Builtin("explore"))
}

func TestRoleStoreSeedsBuiltinsOnInit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "roles.json")
	NewRoleStore(path)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var stored []Role
	require.NoError(t, json.Unmarshal(data, &stored))
	require.Len(t, stored, 4)
	for _, role := range stored {
		assert.True(t, role.Builtin)
		assert.NotEmpty(t, role.SystemPrompt)
	}
}

func TestRoleStoreMigrationAddsMissingBuiltin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "roles.json")
	// 老版本文件里只有自定义角色，没有内置角色
	legacy := []Role{{Name: "legacy-role", Title: "老角色", SystemPrompt: "老提示词"}}
	data, err := json.Marshal(legacy)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))

	store := NewRoleStore(path)
	require.Len(t, store.List(), 5)
	_, ok := store.Get("legacy-role")
	assert.True(t, ok)
	for _, name := range []string{"explore", "coder", "reviewer", "ops"} {
		role, exists := store.Get(name)
		require.True(t, exists, name)
		assert.True(t, role.Builtin)
	}

	reloaded := NewRoleStore(path)
	require.Len(t, reloaded.List(), 5)
}

func TestRoleStoreUpsertCustomAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "roles.json")
	store := NewRoleStore(path)

	saved, err := store.Upsert(Role{
		Name:           "sql-audit",
		Title:          "SQL 审计",
		SystemPrompt:   "你是 SQL 审计角色",
		Tools:          []string{"datasource_query", "datasource_query"},
		Model:          "Main",
		Skills:         []string{"report", "report"},
		MaxSteps:       8,
		TimeoutSeconds: 120,
		TokenBudget:    5000,
	})
	require.NoError(t, err)
	assert.False(t, saved.Builtin)
	assert.Equal(t, []string{"datasource_query"}, saved.Tools)
	assert.Equal(t, []string{"report"}, saved.Skills)
	assert.Equal(t, "main", saved.Model)

	reloaded := NewRoleStore(path)
	got, ok := reloaded.Get("sql-audit")
	require.True(t, ok)
	assert.Equal(t, "SQL 审计", got.Title)
	assert.Equal(t, 5000, got.TokenBudget)
	assert.Equal(t, 120, got.TimeoutSeconds)
}

func TestRoleStoreUpsertValidates(t *testing.T) {
	store := NewRoleStore("")
	cases := []struct {
		name string
		role Role
		want string
	}{
		{name: "非法名称", role: Role{Name: "Bad Name", SystemPrompt: "x"}, want: "角色名"},
		{name: "缺少提示词", role: Role{Name: "empty-prompt"}, want: "系统提示词"},
		{name: "步数超限", role: Role{Name: "steps", SystemPrompt: "x", MaxSteps: 100}, want: "最大步数"},
		{name: "超时超限", role: Role{Name: "timeout", SystemPrompt: "x", TimeoutSeconds: 9999}, want: "超时范围"},
		{name: "预算为负", role: Role{Name: "budget", SystemPrompt: "x", TokenBudget: -1}, want: "token 预算"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := store.Upsert(tc.role)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestRoleStoreBuiltinEditableButNotDeletable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "roles.json")
	store := NewRoleStore(path)

	require.ErrorContains(t, store.Delete("explore"), "内置角色不可删除")

	edited, err := store.Upsert(Role{Name: "explore", SystemPrompt: "新的提示词", MaxSteps: 6})
	require.NoError(t, err)
	assert.True(t, edited.Builtin)

	reloaded := NewRoleStore(path)
	got, ok := reloaded.Get("explore")
	require.True(t, ok)
	assert.Equal(t, "新的提示词", got.SystemPrompt)
	assert.True(t, got.Builtin)
}

func TestRoleStoreCopyAndDelete(t *testing.T) {
	store := NewRoleStore("")
	copied, err := store.Copy("explore", "explore-fast")
	require.NoError(t, err)
	assert.Equal(t, "explore-fast", copied.Name)
	assert.False(t, copied.Builtin)
	assert.Contains(t, copied.Title, "副本")

	_, err = store.Copy("explore", "explore-fast")
	require.ErrorContains(t, err, "目标角色已存在")

	_, err = store.Copy("missing", "x")
	require.ErrorContains(t, err, "角色不存在")

	require.NoError(t, store.Delete("explore-fast"))
	_, ok := store.Get("explore-fast")
	assert.False(t, ok)
	require.ErrorContains(t, store.Delete("explore-fast"), "角色不存在")
}

func TestRoleStoreTokenBudgetStopsRun(t *testing.T) {
	model := &fakeModel{responses: []*llmx.Response{{
		Choices: []llmx.Choice{{Content: []llmx.Part{llmx.TextPart{Text: "还在想"}}}},
		Usage:   llmx.Usage{TotalTokens: 200},
	}}}
	runner := NewRunner(1)
	result := runner.Run(context.Background(), Request{
		Role: Role{
			Name:         "budget",
			SystemPrompt: "x",
			MaxSteps:     5,
			TokenBudget:  100,
		},
		Task:  "跑一下",
		Model: model,
		Tools: newTestTools(),
	})
	assert.Contains(t, result.Error, "token 预算超限")
	assert.Equal(t, 200, result.Tokens)
	assert.Equal(t, 1, result.Steps)
}

func TestRoleStoreTimeoutHonorsRoleConfig(t *testing.T) {
	model := &fakeModel{responses: []*llmx.Response{textResponse("ok")}}
	result := NewRunner(1).Run(context.Background(), Request{
		Role:  Role{Name: "slow", SystemPrompt: "x", TimeoutSeconds: 30},
		Task:  "说 ok",
		Model: model,
		Tools: newTestTools(),
	})
	assert.Empty(t, result.Error)
	assert.Equal(t, "ok", result.Answer)
}
