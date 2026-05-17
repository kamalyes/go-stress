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
package assistant

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSessionStoreLifecycle(t *testing.T) {
	dir := t.TempDir()
	store := NewSessionStore(dir)

	// 初始为空
	metas, err := store.List()
	require.NoError(t, err)
	assert.Empty(t, metas)

	created, err := store.Create("")
	require.NoError(t, err)
	assert.Equal(t, defaultSessionTitle, created.Title)
	assert.Len(t, created.ID, 16)

	// 首轮提问后自动定名，且只取第一行
	saved, err := store.Append(created.ID,
		SessionTurn{Role: "user", Content: "帮我压一下登录接口\n顺便看下 p95"},
		SessionTurn{Role: "assistant", Content: "好的"},
	)
	require.NoError(t, err)
	assert.Equal(t, "帮我压一下登录接口", saved.Title)
	require.Len(t, saved.Turns, 2)

	// 重新打开一个 store 实例仍能读到，确认真的落盘
	reopened := NewSessionStore(dir)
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
	assert.True(t, errors.Is(err, ErrSessionNotFound))

	metas, err = reopened.List()
	require.NoError(t, err)
	assert.Empty(t, metas)
}

func TestSessionStoreListSortsByUpdatedAt(t *testing.T) {
	store := NewSessionStore(t.TempDir())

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
	_, err = store.Append(first.ID, SessionTurn{Role: "user", Content: "新问题"})
	require.NoError(t, err)
	metas, err = store.List()
	require.NoError(t, err)
	assert.Equal(t, first.ID, metas[0].ID)
}

// TestSessionStoreUpdatedAtStrictlyIncreases 模拟时钟粒度粗导致连续写入同一时刻，更新时间仍严格递增
func TestSessionStoreUpdatedAtStrictlyIncreases(t *testing.T) {
	store := NewSessionStore(t.TempDir())
	future := time.Now().Add(time.Hour)
	store.lastUpdated = future

	first, err := store.Create("早的")
	require.NoError(t, err)
	assert.True(t, first.UpdatedAt.After(future), "新建时间应严格晚于最近写入时间")

	second, err := store.Create("晚的")
	require.NoError(t, err)
	assert.True(t, second.UpdatedAt.After(first.UpdatedAt))

	_, err = store.Append(first.ID, SessionTurn{Role: "user", Content: "新问题"})
	require.NoError(t, err)
	metas, err := store.List()
	require.NoError(t, err)
	require.Len(t, metas, 2)
	assert.Equal(t, first.ID, metas[0].ID, "追加后应严格升到最前")
	assert.True(t, metas[0].UpdatedAt.After(metas[1].UpdatedAt))
}

func TestSessionStoreRejectsInvalidID(t *testing.T) {
	store := NewSessionStore(t.TempDir())

	// 只允许十六进制，杜绝路径穿越
	for _, id := range []string{"", "../../etc/passwd", "abc/def", "zzz", "a-b"} {
		_, err := store.Get(id)
		require.Error(t, err, "ID %q 应被拒绝", id)
		assert.False(t, validSessionID(id))
	}
	assert.True(t, validSessionID("0a1b2c3d4e5f6071"))
}
