/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\checkpoint\checkpoint_test.go
 * @Description: 检查点测试：保存复用、项目优先匹配、完成与持久化
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package checkpoint

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreSaveReusesSessionCard(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "checkpoints.json"))

	first, err := store.Save(Card{
		Title:     "订单接口压测",
		Goal:      "验证 /api/v1/orders 在并发 200 下 p95 ≤ 300ms",
		SessionID: "sess-1",
		Target:    "测试环境",
		Criteria:  []string{"p95<=300ms", "成功率>=99.5%"},
		Steps:     []Step{{Title: "生成配置", Status: StepDone, Evidence: "validate ok=true"}},
		Next:      []string{"小流量试跑"},
	})
	require.NoError(t, err)
	assert.NotEmpty(t, first.ID)
	assert.Equal(t, StatusOpen, first.Status)

	// 同会话再次保存：复用 ID 并合并进度
	second, err := store.Save(Card{
		Title:     "订单接口压测",
		SessionID: "sess-1",
		Status:    StatusPaused,
		RunID:     "run-123",
		Steps:     []Step{{Title: "小流量试跑", Status: StepDone, Evidence: "成功率 100%"}},
	})
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID)
	assert.Equal(t, StatusPaused, second.Status)
	assert.Equal(t, "run-123", second.RunID)
	assert.Len(t, store.List(), 1)
}

func TestStoreLatestOpenPrefersProject(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "checkpoints.json"))

	_, err := store.Save(Card{Title: "A 项目任务", Project: "alpha", Status: StatusOpen})
	require.NoError(t, err)
	_, err = store.Save(Card{Title: "B 项目任务", Project: "beta", Status: StatusBlocked, Next: []string{"等节点恢复"}})
	require.NoError(t, err)
	_, err = store.Save(Card{Title: "已完成任务", Project: "alpha", Status: StatusDone})
	require.NoError(t, err)

	latest := store.LatestOpen("alpha")
	require.NotNil(t, latest)
	assert.Equal(t, "A 项目任务", latest.Title)

	fallback := store.LatestOpen("gamma")
	require.NotNil(t, fallback)
	assert.NotEqual(t, StatusDone, fallback.Status)
}

func TestStoreCloseDeleteAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "checkpoints.json")
	store := NewStore(path)

	saved, err := store.Save(Card{Title: "集群任务观察", TaskID: "task-9", Danger: "集群任务运行中"})
	require.NoError(t, err)
	block := saved.RenderBlock()
	assert.Contains(t, block, "task-9")
	assert.Contains(t, block, "集群任务运行中")

	closed, err := store.Close(saved.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusDone, closed.Status)
	assert.Nil(t, store.LatestOpen(""), "已完成的不再续接")

	reopened := NewStore(path)
	got, ok := reopened.Get(saved.ID)
	require.True(t, ok)
	assert.Equal(t, StatusDone, got.Status)
	require.NoError(t, reopened.Delete(saved.ID))
	assert.Empty(t, reopened.List())
	assert.Error(t, reopened.Delete(saved.ID))
}
