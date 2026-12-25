/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 05:00:00
 * @FilePath: \go-stress\internal\assistant\memory\health_test.go
 * @Description: 记忆 2.0 测试：作用域自我学习、状态与过期过滤、体检与清理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package memory

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 作用域自我学习：内置通用四类按文案自动归类，显式指定优先
func TestStoreAutoLearnsScope(t *testing.T) {
	store := NewStore(t.TempDir())
	store.LearnProject("go-stress")

	cases := []struct {
		text string
		want Scope
	}{
		{"local-100 上核心接口 p95 达标线是 300ms", ScopeEnv},
		{"go-stress 的压测配置统一放在 cases 目录", ScopeProject},
		{"刚才那次压测的报告里错误率偏高", ScopeSession},
		{"报告产物统一落在 runs 目录下", ScopeGlobal},
	}
	for _, c := range cases {
		saved, err := store.Add(Memory{Text: c.text, Kind: KindFact})
		require.NoError(t, err)
		assert.Equal(t, c.want, saved.Scope, "文案：%s", c.text)
	}

	// 显式指定作用域时不被自动学习覆盖
	explicit, err := store.Add(Memory{Text: "本地调试地址是 http://127.0.0.1:8080", Scope: ScopeProject})
	require.NoError(t, err)
	assert.Equal(t, ScopeProject, explicit.Scope)

	// 学到的词落盘，重新打开后仍能识别
	reopened := NewStore(store.Dir())
	hints := reopened.LearnedScopeHints()
	assert.Contains(t, hints.Projects, "go-stress")
}

// 过期与非生效状态不参与召回
func TestStoreSearchSkipsExpiredAndInactive(t *testing.T) {
	store := NewStore(t.TempDir())
	past := time.Now().Add(-time.Hour)

	_, err := store.Add(Memory{Text: "核心接口 p95 达标线是 300ms", Kind: KindConclusion, ExpiresAt: &past})
	require.NoError(t, err)
	_, err = store.Add(Memory{Text: "核心接口 p95 达标线是 500ms", Kind: KindConclusion, Status: StatusPending})
	require.NoError(t, err)
	_, err = store.Add(Memory{Text: "核心接口 p95 达标线是 200ms", Kind: KindConclusion, Verified: true})
	require.NoError(t, err)

	hits := store.Search(nil, "核心接口 p95 达标线", 5)
	require.Len(t, hits, 1)
	assert.Contains(t, hits[0].Text, "200ms")
}

// 体检能发现过期、冲突与未验证；清理会标记过期
func TestStoreHealthAndCleanup(t *testing.T) {
	store := NewStore(t.TempDir())
	past := time.Now().Add(-time.Hour)

	_, err := store.Add(Memory{Text: "旧结论：下单接口 p95 稳定在 120ms", Kind: KindConclusion, ExpiresAt: &past})
	require.NoError(t, err)
	_, err = store.Add(Memory{
		Text: "预发压测前先跑小流量试跑再放大", Kind: KindPreference,
		Trigger: "预发压测前", Rule: "先小流量试跑再放大",
	})
	require.NoError(t, err)
	// 相同触发条件、不同规则：构成冲突
	_, err = store.Add(Memory{
		Text: "预发压测前需要确认节点是否在线", Kind: KindPreference,
		Trigger: "预发压测前", Rule: "直接提交集群发压",
	})
	require.NoError(t, err)

	report := store.Health()
	assert.Equal(t, 1, report.Expired)
	assert.Equal(t, 1, report.Conflicts, "同一触发条件不同规则要报冲突")
	assert.GreaterOrEqual(t, report.Unverified, 2, "偏好规则未验证要提示")
	assert.False(t, report.Healthy)
	assert.NotEmpty(t, report.ByScope)
	assert.NotEmpty(t, report.Issues)

	cleanup := store.Cleanup()
	assert.Equal(t, 1, cleanup.ExpiredMarked)
	assert.Equal(t, 3, cleanup.Remaining)

	// 过期状态落盘：重启后仍标记为 expired
	reopened := NewStore(store.Dir())
	for _, item := range reopened.List() {
		if item.Kind == KindConclusion {
			assert.Equal(t, StatusExpired, item.Status)
		}
	}
}

// 磁盘上已存在的重复条目：体检要报重复，清理要合并
func TestStoreCleanupRemovesDuplicatesFromDisk(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	raw := `[
  {"id":"a1","kind":"experience","text":"登录接口需要先取 token 再压下单","scope":"global","status":"active","created_at":"` + now.Format(time.RFC3339) + `","updated_at":"` + now.Format(time.RFC3339) + `"},
  {"id":"a2","kind":"experience","text":"登录接口需要先取 token，再压下单","scope":"global","status":"active","created_at":"` + now.Format(time.RFC3339) + `","updated_at":"` + now.Format(time.RFC3339) + `"}
]`
	require.NoError(t, os.WriteFile(filepath.Join(dir, fileName), []byte(raw), 0o600))

	store := NewStore(dir)
	store.mu.Lock()
	store.loaded = true
	store.items = []Memory{
		{ID: "a1", Kind: KindExperience, Scope: ScopeGlobal, Status: StatusActive, Text: "登录接口需要先取 token 再压下单", CreatedAt: now, UpdatedAt: now},
		{ID: "a2", Kind: KindExperience, Scope: ScopeGlobal, Status: StatusActive, Text: "登录接口需要先取 token，再压下单", CreatedAt: now, UpdatedAt: now},
	}
	store.mu.Unlock()

	report := store.Health()
	assert.Equal(t, 1, report.Duplicates)
	cleanup := store.Cleanup()
	assert.Equal(t, 1, cleanup.DuplicatesRemoved)
	assert.Equal(t, 1, cleanup.Remaining)
}
