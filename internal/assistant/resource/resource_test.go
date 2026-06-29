/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\resource\resource_test.go
 * @Description: 压测资源库测试：内置资源校验、自然语言检索、引用块与初始化落盘
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package resource

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/kamalyes/go-stress/resources"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuiltinResourcesValid(t *testing.T) {
	list, errs := Load(resources.FS)
	require.Empty(t, errs)
	require.GreaterOrEqual(t, len(list), 8)
	for _, item := range list {
		assert.NotEmpty(t, item.ID)
		assert.NotEmpty(t, item.Description)
		assert.NotEmpty(t, item.Content)
		assert.NotEmpty(t, item.Tags)
	}
}

func TestValidateDetectsBrokenResources(t *testing.T) {
	broken := fstest.MapFS{
		"skills/_meta.yaml": &fstest.MapFile{Data: []byte("category: templates\ndescription: x\ntags: [a]\nfiles:\n  - name: Bad_Name.md\n    description: y\nusage: z\n")},
	}
	errs := Validate(broken)
	require.NotEmpty(t, errs)
	assert.Contains(t, errs[0].Error(), "category")

	missingFile := fstest.MapFS{
		"skills/_meta.yaml": &fstest.MapFile{Data: []byte("category: skills\ndescription: x\ntags: [a]\nfiles:\n  - name: missing.md\n    description: y\nusage: z\n")},
	}
	errs = Validate(missingFile)
	require.NotEmpty(t, errs)
	assert.Contains(t, errs[0].Error(), "不存在")
}

func TestSearchFindsRelevantResources(t *testing.T) {
	list, errs := Load(resources.FS)
	require.Empty(t, errs)

	hits := Search(list, "登录 token 依赖链 模板", 3)
	require.NotEmpty(t, hits)
	assert.Equal(t, "templates/login-chain.yaml", hits[0].ID)
	assert.Greater(t, hits[0].Score, 0)

	diagnoseHits := Search(list, "429 限流 错误率高", 2)
	require.NotEmpty(t, diagnoseHits)
	assert.Equal(t, "diagnostics/high-error-rate.md", diagnoseHits[0].ID)

	assert.Empty(t, Search(list, "", 3))
	assert.Empty(t, Search(list, "zzzz-not-found", 3))
}

func TestBlockIncludesCitationPaths(t *testing.T) {
	store := NewStore("")
	hits := store.Search("登录 token 模板", 2)
	block := Block(hits, 600)
	assert.Contains(t, block, "[资源:templates/login-chain.yaml]")
	assert.LessOrEqual(t, len([]rune(block)), 800)
	assert.Empty(t, Block(nil, 600))
}

func TestSeedWritesOnceAndKeepsEdits(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resources")
	require.NoError(t, Seed(dir))

	metaPath := filepath.Join(dir, "skills", "_meta.yaml")
	_, err := os.Stat(metaPath)
	require.NoError(t, err)

	// 用户修改过的文件在再次初始化时不被覆盖
	original, err := os.ReadFile(metaPath)
	require.NoError(t, err)
	custom := append(original, []byte("# custom-edit\n")...)
	require.NoError(t, os.WriteFile(metaPath, custom, 0o600))
	require.NoError(t, Seed(dir))
	data, err := os.ReadFile(metaPath)
	require.NoError(t, err)
	assert.Equal(t, custom, data)

	store := NewStore(dir)
	list, errs := store.List()
	require.Empty(t, errs)
	require.NotEmpty(t, list)
	// 落盘目录损坏时退回内置资源
	require.NoError(t, os.WriteFile(metaPath, []byte("bad: [yaml"), 0o600))
	fallback := NewStore(dir)
	fallbackList, _ := fallback.List()
	assert.GreaterOrEqual(t, len(fallbackList), 8)
}
