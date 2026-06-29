/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 02:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:00:00
 * @FilePath: \go-stress\mcp\core\register_test.go
 * @Description: 路径越界校验：符号链接前缀（macOS /var → /private/var）不应误伤
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 工作目录记录为真实路径、访问路径走符号链接前缀时应放行
func TestResolvePathAcceptsSymlinkedRootPrefix(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	require.NoError(t, os.MkdirAll(realDir, 0o755))
	linkDir := filepath.Join(base, "link")
	require.NoError(t, os.Symlink(realDir, linkDir))

	file := filepath.Join(realDir, "case.yaml")
	require.NoError(t, os.WriteFile(file, []byte("concurrency: 1\n"), 0o600))

	registry := NewRegistry("test", realDir, "runs")
	got, err := registry.ResolvePath(filepath.Join(linkDir, "case.yaml"))
	require.NoError(t, err, "符号链接前缀等价于工作目录本身，不应被判越界")
	assert.Equal(t, filepath.Join(linkDir, "case.yaml"), got)
}

// 跳出工作目录的路径仍必须拒绝
func TestResolvePathRejectsOutside(t *testing.T) {
	base := t.TempDir()
	inside := filepath.Join(base, "inside")
	require.NoError(t, os.MkdirAll(inside, 0o755))

	outside := filepath.Join(base, "outside.yaml")
	require.NoError(t, os.WriteFile(outside, []byte("x"), 0o600))

	registry := NewRegistry("test", inside, "runs")
	_, err := registry.ResolvePath(outside)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "只允许访问工作目录内")
}

// 通过符号链接指向目录外的文件也必须拒绝
func TestResolvePathRejectsSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	inside := filepath.Join(base, "inside")
	require.NoError(t, os.MkdirAll(inside, 0o755))

	outside := filepath.Join(base, "secret.yaml")
	require.NoError(t, os.WriteFile(outside, []byte("x"), 0o600))

	escape := filepath.Join(inside, "secret.yaml")
	require.NoError(t, os.Symlink(outside, escape))

	registry := NewRegistry("test", inside, "runs")
	_, err := registry.ResolvePath(escape)
	require.Error(t, err, "符号链接指向目录外不能放行")
}
