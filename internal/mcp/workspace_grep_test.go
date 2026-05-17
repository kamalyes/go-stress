/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:05:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:05:00
 * @FilePath: \go-stress\mcp\workspace_grep_test.go
 * @Description: 工作目录检索测试：命中、glob 过滤与目录跳过
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceGrepFindsMatches(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.go"),
		[]byte("package demo\n// needle 在这里\nconst MaxSteps = 26\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "b.yaml"),
		[]byte("concurrency: 10\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "node_modules"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "node_modules", "skip.go"),
		[]byte("needle 不该出现\n"), 0o644))

	server := NewServer(logger.NewEmptyLogger(), "test")
	server.SetWorkDir(root)

	args, _ := json.Marshal(map[string]any{"pattern": "needle"})
	text, isErr, err := server.CallTool(context.Background(), "workspace_grep", args)
	require.NoError(t, err)
	require.False(t, isErr, "检索失败: %s", text)
	assert.Contains(t, text, "a.go")
	assert.NotContains(t, text, "node_modules", "依赖目录应被跳过")
}

func TestWorkspaceGrepGlobAndCase(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.go"), []byte("MaxSteps\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "b.yaml"), []byte("maxsteps\n"), 0o644))

	server := NewServer(logger.NewEmptyLogger(), "test")
	server.SetWorkDir(root)

	args, _ := json.Marshal(map[string]any{
		"pattern":     "maxsteps",
		"glob":        "*.yaml",
		"ignore_case": true,
	})
	text, isErr, err := server.CallTool(context.Background(), "workspace_grep", args)
	require.NoError(t, err)
	require.False(t, isErr, "检索失败: %s", text)
	assert.Contains(t, text, "b.yaml")
	assert.NotContains(t, text, "a.go", "glob 过滤后不应命中 .go")
}
