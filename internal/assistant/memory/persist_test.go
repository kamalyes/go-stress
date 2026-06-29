/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\assistant\memory\persist_test.go
 * @Description: 测试 persist.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package memory

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeJSON 把任意值写成 JSON 文件
func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
}

func TestPersistScheduleFlushLockedOnlyOnce(t *testing.T) {
	store := NewStore(t.TempDir())
	store.mu.Lock()
	store.scheduleFlushLocked()
	assert.True(t, store.flushScheduled)
	// 已排队时再调用不重复排
	store.scheduleFlushLocked()
	assert.True(t, store.flushScheduled)
	store.mu.Unlock()

	// 手动 Flush 会复位标记
	store.Flush()
	store.mu.RLock()
	assert.False(t, store.flushScheduled)
	store.mu.RUnlock()
}

func TestPersistSnapshotReturnsCopy(t *testing.T) {
	store := &Store{dir: t.TempDir(), maxItems: maxMemories}
	// 未加载时 snapshot 负责补一次加载
	assert.Empty(t, store.snapshot())
	assert.True(t, store.loaded)

	store.items = []Memory{{ID: "a", Text: "原文"}}
	snap := store.snapshot()
	require.Len(t, snap, 1)
	snap[0].Text = "被改"
	assert.Equal(t, "原文", store.items[0].Text, "副本修改不能影响存储")
}

func TestPersistLoadLockedMissingFile(t *testing.T) {
	store := &Store{dir: t.TempDir()}
	store.loadLocked()
	assert.True(t, store.loaded)
	assert.Empty(t, store.items)
	assert.Empty(t, store.loadErr)
}

func TestPersistLoadLockedReadError(t *testing.T) {
	dir := t.TempDir()
	// memories.json 是目录：读取失败但不是「不存在」
	require.NoError(t, os.Mkdir(filepath.Join(dir, fileName), 0o700))
	store := &Store{dir: dir}
	store.loadLocked()
	assert.NotEmpty(t, store.loadErr)
	assert.Empty(t, store.items)
}

func TestPersistLoadLockedNormalizesAndMergesVectors(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC().Truncate(time.Second)
	writeJSON(t, filepath.Join(dir, fileName), []persistedMemory{
		{ID: "a", Kind: KindFact, Text: "甲", Scope: "PROJECT", Status: "", Hits: 3, CreatedAt: now, UpdatedAt: now},
		// 老格式：向量内联
		{ID: "b", Kind: KindPreference, Text: "乙", Status: "Pending", Vector: []float32{1, 2}},
		// 向量文件优先于内联
		{ID: "c", Text: "丙", Vector: []float32{9}},
	})
	writeJSON(t, filepath.Join(dir, vectorFileName), map[string][]float32{
		"a": {0.5, 0.5},
		"c": {7, 7},
	})

	store := &Store{dir: dir}
	store.loadLocked()
	require.Len(t, store.items, 3)

	a, b, c := store.items[0], store.items[1], store.items[2]
	assert.Equal(t, ScopeProject, a.Scope)
	assert.Equal(t, StatusActive, a.Status)
	assert.Equal(t, 3, a.Hits)
	assert.True(t, now.Equal(a.CreatedAt))
	assert.Equal(t, []float32{0.5, 0.5}, a.Vector)

	assert.Equal(t, StatusPending, b.Status)
	assert.Equal(t, []float32{1, 2}, b.Vector)

	assert.Equal(t, []float32{7, 7}, c.Vector)
	// 存在内联向量但向量文件缺失的条目：需要迁移
	assert.True(t, store.vectorsDirty)

	// 已加载时再调用不重复读盘
	store.items = nil
	store.loadLocked()
	assert.Nil(t, store.items)
}

func TestPersistLoadLockedNoMigrationWhenVectorsComplete(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, fileName), []persistedMemory{{ID: "a", Text: "甲"}})
	writeJSON(t, filepath.Join(dir, vectorFileName), map[string][]float32{"a": {1}})
	store := &Store{dir: dir}
	store.loadLocked()
	assert.False(t, store.vectorsDirty)
}

func TestPersistLoadVectorsLocked(t *testing.T) {
	dir := t.TempDir()
	store := &Store{dir: dir}

	// 缺失
	assert.Nil(t, store.loadVectorsLocked())

	// 损坏
	require.NoError(t, os.WriteFile(filepath.Join(dir, vectorFileName), []byte("{坏"), 0o600))
	assert.Nil(t, store.loadVectorsLocked())

	// 正常
	writeJSON(t, filepath.Join(dir, vectorFileName), map[string][]float32{"x": {1, 0}})
	assert.Equal(t, map[string][]float32{"x": {1, 0}}, store.loadVectorsLocked())
}

func TestPersistQuarantineLocked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fileName)
	require.NoError(t, os.WriteFile(path, []byte("坏"), 0o600))

	store := &Store{dir: dir}
	store.quarantineLocked(path, assert.AnError)
	assert.Contains(t, store.loadErr, "已备份到 "+fileName+".corrupt-")
	assert.Contains(t, store.loadErr, assert.AnError.Error())
	_, err := os.Stat(path)
	assert.True(t, os.IsNotExist(err))

	// 原文件不存在：备份失败
	store.quarantineLocked(filepath.Join(dir, "missing.json"), assert.AnError)
	assert.Contains(t, store.loadErr, "备份失败")
}

func TestPersistSaveLocked(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mem")
	store := &Store{dir: dir, loaded: true, dirty: true}
	store.items = []Memory{{ID: "a", Kind: KindFact, Text: "甲", Hits: 2, Vector: []float32{1, 0}}}

	// 向量未变更：只写元数据
	require.NoError(t, store.saveLocked())
	assert.False(t, store.dirty)
	_, err := os.Stat(filepath.Join(dir, vectorFileName))
	assert.True(t, os.IsNotExist(err))

	meta, err := os.ReadFile(filepath.Join(dir, fileName))
	require.NoError(t, err)
	var records []persistedMemory
	require.NoError(t, json.Unmarshal(meta, &records))
	require.Len(t, records, 1)
	assert.Equal(t, "a", records[0].ID)
	assert.Equal(t, 2, records[0].Hits)
	assert.Empty(t, records[0].Vector, "元数据不内联向量")

	// 向量变更：一起写向量文件并复位标记
	store.vectorsDirty = true
	require.NoError(t, store.saveLocked())
	assert.False(t, store.vectorsDirty)
	var vectors map[string][]float32
	data, err := os.ReadFile(filepath.Join(dir, vectorFileName))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &vectors))
	assert.Equal(t, map[string][]float32{"a": {1, 0}}, vectors)
}

func TestPersistSaveVectorsLockedSkipsEmpty(t *testing.T) {
	dir := t.TempDir()
	store := &Store{dir: dir}
	store.items = []Memory{{ID: "a", Vector: []float32{1}}, {ID: "b"}}
	require.NoError(t, store.saveVectorsLocked())
	data, err := os.ReadFile(filepath.Join(dir, vectorFileName))
	require.NoError(t, err)
	assert.JSONEq(t, `{"a":[1]}`, string(data))
}

func TestPersistSaveLockedMkdirError(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))
	store := &Store{dir: blocker, dirty: true}
	err := store.saveLocked()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "创建记忆目录失败")
	assert.True(t, store.dirty, "失败时保留 dirty")
}

func TestPersistSaveMetaLockedWriteError(t *testing.T) {
	dir := t.TempDir()
	// 目标是非空目录，rename 失败
	require.NoError(t, os.MkdirAll(filepath.Join(dir, fileName, "x"), 0o700))
	store := &Store{dir: dir}
	err := store.saveMetaLocked()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "保存记忆失败")
}

func TestPersistWriteAtomicFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.json")
	require.NoError(t, writeAtomicFile(path, []byte("v1")))
	require.NoError(t, writeAtomicFile(path, []byte("v2")))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "v2", string(data))
	_, err = os.Stat(path + ".tmp")
	assert.True(t, os.IsNotExist(err))

	// rename 失败时清理临时文件
	busy := filepath.Join(dir, "busy")
	require.NoError(t, os.MkdirAll(filepath.Join(busy, "child"), 0o700))
	require.Error(t, writeAtomicFile(busy, []byte("x")))
	_, err = os.Stat(busy + ".tmp")
	assert.True(t, os.IsNotExist(err))

	// 父目录不存在时写临时文件失败
	assert.Error(t, writeAtomicFile(filepath.Join(dir, "no", "a.json"), []byte("x")))
}

func TestPersistEvictLocked(t *testing.T) {
	now := time.Now()
	old := now.Add(-2 * evictGrace)

	ids := func(items []Memory) []string {
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, item.ID)
		}
		return out
	}

	t.Run("未超限不动", func(t *testing.T) {
		store := &Store{maxItems: 3, items: []Memory{{ID: "a"}, {ID: "b"}}}
		store.evictLocked()
		assert.Equal(t, []string{"a", "b"}, ids(store.items))
	})

	t.Run("上限为零走默认值", func(t *testing.T) {
		store := &Store{items: []Memory{{ID: "a"}, {ID: "b"}}}
		store.evictLocked()
		assert.Len(t, store.items, 2)
	})

	t.Run("新条目超限按价值截断", func(t *testing.T) {
		store := &Store{maxItems: 2, items: []Memory{
			{ID: "low", Hits: 0, UpdatedAt: now},
			{ID: "high", Hits: 5, UpdatedAt: now},
			{ID: "mid", Hits: 2, UpdatedAt: now},
			{ID: "old", Hits: 99, UpdatedAt: old},
		}}
		store.evictLocked()
		assert.Equal(t, []string{"high", "mid"}, ids(store.items))
	})

	t.Run("新条目优先其余按价值补位", func(t *testing.T) {
		store := &Store{maxItems: 3, items: []Memory{
			{ID: "old-low", Hits: 1, UpdatedAt: old},
			{ID: "fresh", Hits: 0, UpdatedAt: now},
			{ID: "old-high", Hits: 9, UpdatedAt: old},
			{ID: "old-zero", Hits: 0, UpdatedAt: old},
		}}
		store.evictLocked()
		assert.Equal(t, []string{"fresh", "old-high", "old-low"}, ids(store.items))
	})
}

func TestPersistSortByValue(t *testing.T) {
	now := time.Now()
	items := []Memory{
		{ID: "a", Hits: 1, UpdatedAt: now.Add(-time.Hour)},
		{ID: "b", Hits: 3, UpdatedAt: now.Add(-2 * time.Hour)},
		{ID: "c", Hits: 1, UpdatedAt: now},
		{ID: "d", Hits: 0, UpdatedAt: now},
	}
	sortByValue(items)
	got := make([]string, 0, len(items))
	for _, item := range items {
		got = append(got, item.ID)
	}
	// 先比命中次数，同分再比更新时间
	assert.Equal(t, []string{"b", "c", "a", "d"}, got)
}
