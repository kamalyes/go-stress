/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\testcase\cases_snapshot_test.go
 * @Description: 测试 cases_snapshot.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/pkg/snapshot"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const snapshotCaseConfig = `protocol: http
url: https://example.com/ping
concurrency: 1
requests: 1
`

// dbRepo 模拟数据库模式的仓储：只覆盖 FileBacked
type dbRepo struct{ Repository }

func (dbRepo) FileBacked() bool { return false }

func findSnapshot(t *testing.T, list []*snapshot.Manifest, note string) *snapshot.Manifest {
	t.Helper()
	for _, m := range list {
		if m.Note == note {
			return m
		}
	}
	t.Fatalf("没有找到备注为 %s 的快照", note)
	return nil
}

// TestStoreSnapshotRestore 写前自动快照、差异对比与整库回滚
func TestStoreSnapshotRestore(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "cases"), logger.NewEmptyLogger())
	first, err := store.createCase(&consolepb.CreateCaseRequest{Name: "first", Content: snapshotCaseConfig})
	require.NoError(t, err)
	second, err := store.createCase(&consolepb.CreateCaseRequest{Name: "second", Content: snapshotCaseConfig})
	require.NoError(t, err)

	list, err := store.Snapshots()
	require.NoError(t, err)
	before := findSnapshot(t, list, "新建用例：second")

	changes, err := store.SnapshotDiff(before.ID)
	require.NoError(t, err)
	var added []string
	for _, c := range changes {
		if c.Type == "added" {
			added = append(added, c.Path)
		}
	}
	require.NotEmpty(t, added)
	for _, p := range added {
		assert.True(t, strings.Contains(p, second.ID) || strings.Contains(p, second.Workspace), "新增文件应属于第二个用例: %s", p)
	}

	result, err := store.RestoreSnapshot(before.ID)
	require.NoError(t, err)
	assert.Equal(t, before.ID, result.Snapshot.ID)
	_, ok := store.Get(second.ID)
	assert.False(t, ok, "回滚后重新载入，快照之后的用例消失")
	_, ok = store.Get(first.ID)
	assert.True(t, ok)

	_, err = store.SnapshotDiff("not-exist")
	assert.Error(t, err)
	_, err = store.RestoreSnapshot("not-exist")
	assert.Error(t, err)
}

// TestAutoSnapshotSkipsUnchanged 内容未变时不重复保存
func TestAutoSnapshotSkipsUnchanged(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "cases"), logger.NewEmptyLogger())
	_, err := store.createCase(&consolepb.CreateCaseRequest{Name: "a", Content: snapshotCaseConfig})
	require.NoError(t, err)

	store.autoSnapshot("第一次")
	list, err := store.Snapshots()
	require.NoError(t, err)
	count := len(list)
	store.autoSnapshot("第二次")
	list, err = store.Snapshots()
	require.NoError(t, err)
	assert.Len(t, list, count)
	assert.Equal(t, "第一次", list[0].Note)
}

// TestSnapshotUnavailable 未启用快照与数据库模式给出不同提示
func TestSnapshotUnavailable(t *testing.T) {
	disabled := NewStore("", logger.NewEmptyLogger())
	disabled.autoSnapshot("无操作")
	_, err := disabled.Snapshots()
	assert.EqualError(t, err, "用例库未启用快照")
	_, err = disabled.SnapshotDiff("x")
	assert.EqualError(t, err, "用例库未启用快照")
	_, err = disabled.RestoreSnapshot("x")
	assert.EqualError(t, err, "用例库未启用快照")

	pg := &Store{repo: dbRepo{}}
	assert.ErrorContains(t, pg.snapshotUnavailable(), "pg_dump")
	_, err = pg.Snapshots()
	assert.ErrorContains(t, err, "PostgreSQL")
}

// TestStoreReload 重新载入以磁盘为准，丢弃内存里的脏数据
func TestStoreReload(t *testing.T) {
	store := newTestStore(t)
	c, err := store.createCase(&consolepb.CreateCaseRequest{Name: "keep", Content: snapshotCaseConfig})
	require.NoError(t, err)

	store.mu.Lock()
	store.cases["ghost"] = store.cases[c.ID]
	store.mu.Unlock()
	store.reload()

	_, ok := store.Get("ghost")
	assert.False(t, ok)
	got, ok := store.Get(c.ID)
	require.True(t, ok)
	assert.Equal(t, "keep", got.Name)
}
