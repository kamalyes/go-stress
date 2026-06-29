/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:11:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:11:00
 * @FilePath: \go-stress\assistant\sessions_test.go
 * @Description: 会话存储测试：落盘、排序、首轮定名、删除与非法 ID
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package session

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreLifecycle(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	// 初始为空
	metas, err := store.List()
	require.NoError(t, err)
	assert.Empty(t, metas)

	created, err := store.Create("")
	require.NoError(t, err)
	assert.Equal(t, DefaultTitle, created.Title)
	assert.Len(t, created.ID, 16)

	// 首轮提问后自动定名，且只取第一行
	saved, err := store.Append(created.ID,
		Turn{Role: "user", Content: "帮我压一下登录接口\n顺便看下 p95"},
		Turn{Role: "assistant", Content: "好的"},
	)
	require.NoError(t, err)
	assert.Equal(t, "帮我压一下登录接口", saved.Title)
	require.Len(t, saved.Turns, 2)

	// 重新打开一个 store 实例仍能读到，确认真的落盘
	reopened := NewStore(dir)
	detail, err := reopened.Get(created.ID)
	require.NoError(t, err)
	assert.Equal(t, saved.Title, detail.Title)
	assert.Len(t, detail.Turns, 2)

	// 重命名
	renamed, err := reopened.Rename(created.ID, "登录压测")
	require.NoError(t, err)
	assert.Equal(t, "登录压测", renamed.Title)

	// 删除后列表清空、再取报不存在
	require.NoError(t, reopened.Delete(created.ID))
	_, err = reopened.Get(created.ID)
	assert.True(t, errors.Is(err, ErrNotFound))

	metas, err = reopened.List()
	require.NoError(t, err)
	assert.Empty(t, metas)
}

func TestStoreKeepsTurnStats(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	created, err := store.Create("统计")
	require.NoError(t, err)

	_, err = store.Append(created.ID,
		Turn{Role: "user", Content: "跑一次"},
		Turn{
			Role:      "assistant",
			Content:   "跑完了",
			Steps:     3,
			ToolCalls: 2,
			ElapsedMS: 4200,
			Usage:     &Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120},
		},
	)
	require.NoError(t, err)

	// 重新打开仍带统计：刷新页面后底部的耗时/步数/消耗靠它还原
	detail, err := NewStore(dir).Get(created.ID)
	require.NoError(t, err)
	require.Len(t, detail.Turns, 2)

	assistantTurn := detail.Turns[1]
	assert.Equal(t, 3, assistantTurn.Steps)
	assert.Equal(t, 2, assistantTurn.ToolCalls)
	assert.EqualValues(t, 4200, assistantTurn.ElapsedMS)
	require.NotNil(t, assistantTurn.Usage)
	assert.Equal(t, 120, assistantTurn.Usage.TotalTokens)
}

func TestStoreKeepsToolRecords(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	created, err := store.Create("工具过程")
	require.NoError(t, err)

	_, err = store.Append(created.ID, Turn{Role: "user", Content: "跑一下看看"},
		Turn{
			Role:    "assistant",
			Content: "跑完了",
			Tools: []ToolRecord{
				{ID: "t1", Name: "stress_run", Arguments: `{"requests":1}`, OK: true, Content: "ok", ElapsedMS: 12},
				{ID: "t2", Name: "workspace_read", Content: "文件不存在"},
			},
		})
	require.NoError(t, err)

	// 重新打开仍带工具过程：刷新后才能展开回看每一步
	detail, err := NewStore(dir).Get(created.ID)
	require.NoError(t, err)
	require.Len(t, detail.Turns, 2)

	tools := detail.Turns[1].Tools
	require.Len(t, tools, 2)
	assert.Equal(t, "stress_run", tools[0].Name)
	assert.True(t, tools[0].OK)
	assert.False(t, tools[1].OK)
	assert.Equal(t, "文件不存在", tools[1].Content)
}

func TestStoreListSortsByUpdatedAt(t *testing.T) {
	store := NewStore(t.TempDir())

	first, err := store.Create("早的")
	require.NoError(t, err)
	time.Sleep(10 * time.Millisecond)
	second, err := store.Create("晚的")
	require.NoError(t, err)

	metas, err := store.List()
	require.NoError(t, err)
	require.Len(t, metas, 2)
	// 最近更新的排前面
	assert.Equal(t, second.ID, metas[0].ID)
	assert.Equal(t, first.ID, metas[1].ID)

	// 给早的那个追加一轮，它应该升到最前
	_, err = store.Append(first.ID, Turn{Role: "user", Content: "新问题"})
	require.NoError(t, err)
	metas, err = store.List()
	require.NoError(t, err)
	assert.Equal(t, first.ID, metas[0].ID)
}

// TestStoreUpdatedAtStrictlyIncreases 模拟时钟粒度粗导致连续写入同一时刻，更新时间仍严格递增
func TestStoreUpdatedAtStrictlyIncreases(t *testing.T) {
	store := NewStore(t.TempDir())
	future := time.Now().Add(time.Hour)
	store.lastUpdated = future

	first, err := store.Create("早的")
	require.NoError(t, err)
	assert.True(t, first.UpdatedAt.After(future), "新建时间应严格晚于最近写入时间")

	second, err := store.Create("晚的")
	require.NoError(t, err)
	assert.True(t, second.UpdatedAt.After(first.UpdatedAt))

	_, err = store.Append(first.ID, Turn{Role: "user", Content: "新问题"})
	require.NoError(t, err)
	metas, err := store.List()
	require.NoError(t, err)
	require.Len(t, metas, 2)
	assert.Equal(t, first.ID, metas[0].ID, "追加后应严格升到最前")
	assert.True(t, metas[0].UpdatedAt.After(metas[1].UpdatedAt))
}

func TestStoreRejectsInvalidID(t *testing.T) {
	store := NewStore(t.TempDir())

	// 只允许十六进制，杜绝路径穿越
	for _, id := range []string{"", "../../etc/passwd", "abc/def", "zzz", "a-b"} {
		_, err := store.Get(id)
		require.Error(t, err, "ID %q 应被拒绝", id)
		assert.False(t, ValidID(id))
	}
	assert.True(t, ValidID("0a1b2c3d4e5f6071"))
}

func TestStoreArchive(t *testing.T) {
	store := NewStore(t.TempDir())
	created, err := store.Create("待归档会话")
	require.NoError(t, err)

	archived, err := store.SetArchived(created.ID, true)
	require.NoError(t, err)
	assert.True(t, archived.Archived)

	metas, err := store.List()
	require.NoError(t, err)
	require.Len(t, metas, 1)
	assert.True(t, metas[0].Archived)

	restored, err := store.SetArchived(created.ID, false)
	require.NoError(t, err)
	assert.False(t, restored.Archived)

	_, err = store.SetArchived("missing", true)
	require.Error(t, err)
}
