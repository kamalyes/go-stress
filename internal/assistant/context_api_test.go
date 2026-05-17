/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:20:00
 * @FilePath: \go-stress\assistant\context_api_test.go
 * @Description: @ 上下文候选测试：跳过依赖目录、关键词过滤与空根目录
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func contextPaths(items []map[string]any) []string {
	paths := make([]string, 0, len(items))
	for _, item := range items {
		if path, ok := item["path"].(string); ok {
			paths = append(paths, path)
		}
	}
	return paths
}

func TestContextFilesSkipsDependencyDirs(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "node_modules", "pkg"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "node_modules", "pkg", "index.js"), []byte("x"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "internal", "api"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "internal", "api", "handler.go"), []byte("package api"), 0o644))

	paths := contextPaths(contextFiles(root, ""))
	assert.Contains(t, paths, filepath.Join("internal", "api", "handler.go"))
	for _, path := range paths {
		assert.NotContains(t, path, "node_modules")
	}
}

func TestContextFilesFiltersByKeyword(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "handler.go"), []byte("package x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "README.md"), []byte("# x"), 0o644))

	paths := contextPaths(contextFiles(root, "handler"))
	require.Len(t, paths, 1)
	assert.Equal(t, "handler.go", paths[0])
}

func TestContextFilesEmptyRoot(t *testing.T) {
	assert.Empty(t, contextFiles("", ""))
}
