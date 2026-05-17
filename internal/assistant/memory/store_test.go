/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:16:22
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:00:17
 * @FilePath: \go-stress\assistant\memory\store_test.go
 * @Description: 记忆存储测试：去重写入、分词召回、向量排序、淘汰与损坏文件备份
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

func TestStoreAddAndDedupe(t *testing.T) {
	store := NewStore(t.TempDir())

	first, err := store.Add(Memory{Text: "核心接口 p95 达标线是 300ms", Kind: KindFact})
	require.NoError(t, err)
	assert.NotEmpty(t, first.ID)

	// 相同文本再写一次只更新时间，不新增
	second, err := store.Add(Memory{Text: "核心接口 p95 达标线是 300ms"})
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID)
	assert.Len(t, store.List(), 1)

	// 空文本拒绝
	_, err = store.Add(Memory{Text: "   "})
	assert.Error(t, err)
}

func TestStoreMergesNearDuplicates(t *testing.T) {
	store := NewStore(t.TempDir())

	first, err := store.Add(Memory{Text: "登录接口需要先取 token 再压下单"})
	require.NoError(t, err)
	// 只差一个标点：分词集合完全一致，应合并到同一条
	second, err := store.Add(Memory{Text: "登录接口需要先取 token，再压下单"})
	require.NoError(t, err)

	assert.Equal(t, first.ID, second.ID, "近似重复应合并")
	assert.Len(t, store.List(), 1)
}

func TestStoreKeywordRecallWithoutVectors(t *testing.T) {
	store := NewStore(t.TempDir())
	_, err := store.Add(Memory{Text: "登录接口需要先取 token 再压下单", Kind: KindConclusion})
	require.NoError(t, err)
	_, err = store.Add(Memory{Text: "报告产物在 runs 目录下", Kind: KindFact})
	require.NoError(t, err)

	// 无向量时走关键词：应命中提到「token」的那条
	hits := store.Search(nil, "登录 token 怎么取", 5)
	require.NotEmpty(t, hits)
	assert.Contains(t, hits[0].Text, "token")
	assert.Greater(t, hits[0].Score, 0.0)
}

func TestStoreKeywordRecallIgnoresNoise(t *testing.T) {
	store := NewStore(t.TempDir())
	_, err := store.Add(Memory{Text: "插件目录在 go-stress skills 下"})
	require.NoError(t, err)
	_, err = store.Add(Memory{Text: "核心接口 p95 达标线是 300ms"})
	require.NoError(t, err)

	// 英文按整词匹配：hi 不应命中 this/skills 这类子串
	assert.Empty(t, store.Search(nil, "hi", 5))
	// 纯停用词不参与召回
	assert.Empty(t, store.Search(nil, "的 了 是", 5))

	hits := store.Search(nil, "p95 达标线", 5)
	require.NotEmpty(t, hits)
	assert.Contains(t, hits[0].Text, "p95")
}

func TestStoreVectorRecallRanksByCosine(t *testing.T) {
	store := NewStore(t.TempDir())
	_, err := store.Add(Memory{Text: "A 方案", Vector: []float32{1, 0, 0}})
	require.NoError(t, err)
	_, err = store.Add(Memory{Text: "B 方案", Vector: []float32{0.9, 0.1, 0}})
	require.NoError(t, err)

	// 查询向量接近 A，A 应排第一
	hits := store.Search([]float32{0.95, 0.05, 0}, "随便", 5)
	require.Len(t, hits, 2)
	assert.Equal(t, "A 方案", hits[0].Text)
	assert.Greater(t, hits[0].Score, hits[1].Score)

	// 相似度低于阈值的不再进榜，避免噪音记忆被拼进提示词
	other := NewStore(t.TempDir())
	_, err = other.Add(Memory{Text: "正交向量", Vector: []float32{0, 1, 0}})
	require.NoError(t, err)
	assert.Empty(t, other.Search([]float32{1, 0, 0}, "", 5))
}

func TestStoreDeleteAndPersistence(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	saved, err := store.Add(Memory{Text: "记住：并发上限 1000"})
	require.NoError(t, err)

	// 重新打开仍能读到
	reopened := NewStore(dir)
	items := reopened.List()
	require.Len(t, items, 1)
	assert.Equal(t, saved.ID, items[0].ID)

	require.NoError(t, reopened.Delete(saved.ID))
	assert.Empty(t, reopened.List())
	assert.Error(t, reopened.Delete(saved.ID))
}

func TestSearchHitsIncrement(t *testing.T) {
	store := NewStore(t.TempDir())
	saved, err := store.Add(Memory{Text: "压测前先校验配置"})
	require.NoError(t, err)

	store.Search(nil, "压测 校验 配置", 3)
	items := store.List()
	require.Len(t, items, 1)
	assert.Equal(t, saved.ID, items[0].ID)
	assert.Greater(t, items[0].Hits, 0)
}

func TestStoreFlushPersistsHits(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	_, err := store.Add(Memory{Text: "压测前先校验配置"})
	require.NoError(t, err)

	// 命中计数默认延迟落盘，Flush 后必须能在新实例里读到
	store.Search(nil, "压测 校验 配置", 3)
	store.Flush()

	reopened := NewStore(dir)
	items := reopened.List()
	require.Len(t, items, 1)
	assert.Greater(t, items[0].Hits, 0)
}

func TestStoreVectorsStoredSeparately(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	_, err := store.Add(Memory{Text: "A 方案", Vector: []float32{1, 0, 0}})
	require.NoError(t, err)

	// 元数据文件不再内联向量，命中计数刷新时只重写这份小文件
	meta, err := os.ReadFile(filepath.Join(dir, fileName))
	require.NoError(t, err)
	assert.NotContains(t, string(meta), "vector")

	vectors, err := os.Stat(filepath.Join(dir, vectorFileName))
	require.NoError(t, err)
	assert.Greater(t, vectors.Size(), int64(0))

	reopened := NewStore(dir)
	hits := reopened.Search([]float32{1, 0, 0}, "", 5)
	require.Len(t, hits, 1)
	assert.InDelta(t, 1.0, hits[0].Score, 0.001)
	// 列表接口不下发向量，避免几十 MB 的浮点数组发给前端
	assert.Nil(t, reopened.List()[0].Vector)
}

func TestStoreEvictionKeepsFreshEntries(t *testing.T) {
	store := NewStore(t.TempDir())
	store.maxItems = 2
	old := time.Now().Add(-48 * time.Hour)

	store.mu.Lock()
	store.items = []Memory{
		{ID: "old-hit", Text: "老记忆甲", Kind: KindFact, Hits: 5, CreatedAt: old, UpdatedAt: old},
		{ID: "old-zero", Text: "老记忆乙", Kind: KindFact, Hits: 0, CreatedAt: old, UpdatedAt: old},
	}
	store.mu.Unlock()

	fresh, err := store.Add(Memory{Text: "刚写入的新记忆"})
	require.NoError(t, err)

	ids := make([]string, 0, 2)
	for _, item := range store.List() {
		ids = append(ids, item.ID)
	}
	assert.Len(t, ids, 2)
	assert.Contains(t, ids, fresh.ID, "新写入的记忆不能被立刻淘汰")
	assert.Contains(t, ids, "old-hit")
	assert.NotContains(t, ids, "old-zero")
}

func TestStoreQuarantinesCorruptFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, fileName), []byte("{坏的"), 0o600))

	store := NewStore(dir)
	assert.Empty(t, store.List())
	assert.NotEmpty(t, store.Stats().LoadError)

	matches, err := filepath.Glob(filepath.Join(dir, fileName+".corrupt-*"))
	require.NoError(t, err)
	assert.Len(t, matches, 1, "损坏文件应留一份备份")
}

func TestTokenizeSkipsFullWidthPunctuation(t *testing.T) {
	tokens := tokenize("压测，上不去。")
	for _, token := range tokens {
		assert.NotContains(t, token, "，")
		assert.NotContains(t, token, "。")
	}
	assert.Contains(t, tokens, "压测")
	assert.Contains(t, tokens, "上不")

	// ASCII 标点同样只是分隔符
	code := tokenize("p95>300ms")
	assert.Contains(t, code, "p95")
	assert.Contains(t, code, "300ms")

	// 含全角标点的记忆也要能被正常召回
	store := NewStore(t.TempDir())
	_, err := store.Add(Memory{Text: "压测，上不去时先看节点 CPU"})
	require.NoError(t, err)
	assert.Len(t, store.Search(nil, "压测上不去", 3), 1)
}

func TestStoreStatsCountsSearches(t *testing.T) {
	store := NewStore(t.TempDir())
	_, err := store.Add(Memory{Text: "压测前先校验配置"})
	require.NoError(t, err)

	store.Search(nil, "压测 校验 配置", 3)
	store.Search(nil, "量子计算", 3)

	stats := store.Stats()
	assert.Equal(t, 1, stats.Total)
	assert.EqualValues(t, 2, stats.Searches)
	assert.EqualValues(t, 1, stats.HitSearches)
	assert.EqualValues(t, 1, stats.MissSearches)
}
