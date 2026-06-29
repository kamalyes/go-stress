/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\mcp\workspace_test.go
 * @Description: 文件读写、编辑、列目录与命令执行工具的测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newWorkspaceServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	server := NewServer(logger.NewEmptyLogger(), "test")
	server.SetWorkDir(root)
	return server, root
}

func TestWorkspaceWriteReadEdit(t *testing.T) {
	server, root := newWorkspaceServer(t)
	ctx := context.Background()

	text, isErr, err := server.CallTool(ctx, "workspace_write", json.RawMessage(`{
		"path": "cases/login.yaml",
		"content": "url: https://example.com/api\nconcurrency: 10\n"
	}`))
	require.NoError(t, err)
	require.False(t, isErr, text)

	var written struct {
		OK     bool   `json:"ok"`
		Action string `json:"action"`
		Lines  int    `json:"lines"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &written))
	assert.True(t, written.OK)
	assert.Equal(t, "新建", written.Action)
	assert.Equal(t, 2, written.Lines)
	assert.FileExists(t, filepath.Join(root, "cases", "login.yaml"))

	// 未声明 overwrite 时不得覆盖
	text, isErr, err = server.CallTool(ctx, "workspace_write", json.RawMessage(`{
		"path": "cases/login.yaml", "content": "x: 1"
	}`))
	require.NoError(t, err)
	require.False(t, isErr)
	var rejected struct {
		OK bool `json:"ok"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &rejected))
	assert.False(t, rejected.OK, "未声明 overwrite 时不应覆盖")

	text, isErr, err = server.CallTool(ctx, "workspace_read", json.RawMessage(`{
		"path": "cases/login.yaml"
	}`))
	require.NoError(t, err)
	require.False(t, isErr)
	var read struct {
		OK         bool   `json:"ok"`
		TotalLines int    `json:"total_lines"`
		Content    string `json:"content"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &read))
	assert.True(t, read.OK)
	assert.Equal(t, 2, read.TotalLines)
	assert.Contains(t, read.Content, "concurrency: 10")

	text, isErr, err = server.CallTool(ctx, "workspace_edit", json.RawMessage(`{
		"path": "cases/login.yaml",
		"old_string": "concurrency: 10",
		"new_string": "concurrency: 50"
	}`))
	require.NoError(t, err)
	require.False(t, isErr, text)
	var edited struct {
		OK           bool   `json:"ok"`
		Replacements int    `json:"replacements"`
		Diff         string `json:"diff"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &edited))
	assert.True(t, edited.OK)
	assert.Equal(t, 1, edited.Replacements)
	assert.Contains(t, edited.Diff, "-concurrency: 10")
	assert.Contains(t, edited.Diff, "+concurrency: 50")

	data, err := os.ReadFile(filepath.Join(root, "cases", "login.yaml"))
	require.NoError(t, err)
	assert.Contains(t, string(data), "concurrency: 50")
}

func TestWorkspaceRejectsEscape(t *testing.T) {
	server, _ := newWorkspaceServer(t)
	ctx := context.Background()

	_, isErr, err := server.CallTool(ctx, "workspace_read", json.RawMessage(`{"path":"../outside.txt"}`))
	require.NoError(t, err)
	assert.True(t, isErr)

	// 越界目标必须是另一处真实的绝对路径：Windows 上 "/tmp/x" 不带卷标，
	// filepath.IsAbs 判 false，会被 Join 进工作目录反而变成合法路径；
	// 路径里的反斜杠也不能手拼进 JSON，否则会变成非法转义（\U）
	outside := filepath.Join(t.TempDir(), "go-stress-escape-test.txt")
	args, err := json.Marshal(map[string]string{
		"path":    outside,
		"content": "x",
	})
	require.NoError(t, err)

	_, isErr, err = server.CallTool(ctx, "workspace_write", args)
	require.NoError(t, err)
	assert.True(t, isErr, "工作目录外的绝对路径应被拒绝: %s", outside)
}

func TestWorkspaceList(t *testing.T) {
	server, root := newWorkspaceServer(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.yaml"), []byte("a: 1"), 0o644))
	require.NoError(t, os.Mkdir(filepath.Join(root, "cases"), 0o755))

	text, isErr, err := server.CallTool(context.Background(), "workspace_list", json.RawMessage(`{}`))
	require.NoError(t, err)
	require.False(t, isErr, text)
	assert.Contains(t, text, "a.yaml")
	assert.Contains(t, text, "cases")
}

func TestShellRunExecutes(t *testing.T) {
	server, _ := newWorkspaceServer(t)

	text, isErr, err := server.CallTool(context.Background(), "shell_run", json.RawMessage(`{
		"command": "echo hello-from-shell"
	}`))
	require.NoError(t, err)
	require.False(t, isErr, text)

	var result struct {
		OK       bool   `json:"ok"`
		ExitCode int    `json:"exit_code"`
		Stdout   string `json:"stdout"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	assert.True(t, result.OK)
	assert.Equal(t, 0, result.ExitCode)
	assert.Contains(t, result.Stdout, "hello-from-shell")
}

func TestShellRunRejectsDangerousCommand(t *testing.T) {
	server, _ := newWorkspaceServer(t)

	for _, command := range []string{"rm -rf /", "sudo ls", "mkfs.ext4 /dev/sda1"} {
		text, isErr, err := server.CallTool(context.Background(), "shell_run",
			json.RawMessage(`{"command":`+quoteJSON(t, command)+`}`))
		require.NoError(t, err)
		require.False(t, isErr)
		var rejected struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		require.NoError(t, json.Unmarshal([]byte(text), &rejected))
		assert.False(t, rejected.OK)
		assert.Contains(t, rejected.Error, "拒绝")
	}
}

func quoteJSON(t *testing.T, value string) string {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return string(data)
}

// TestReadConfigScript 专用工具一次返回压测脚本原文与结构化摘要
func TestReadConfigScript(t *testing.T) {
	server, root := newWorkspaceServer(t)
	require.NoError(t, os.WriteFile(filepath.Join(root, "login.yaml"),
		[]byte("url: https://example.com/api\nconcurrency: 10\nrequests: 5\n"), 0o644))

	text, isErr, err := server.CallTool(context.Background(), "stress_read_config",
		json.RawMessage(`{"path":"login.yaml"}`))
	require.NoError(t, err)
	require.False(t, isErr, text)

	var result struct {
		OK      bool           `json:"ok"`
		Valid   bool           `json:"valid"`
		Lines   int            `json:"lines"`
		Content string         `json:"content"`
		Summary map[string]any `json:"summary"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	assert.True(t, result.OK)
	assert.True(t, result.Valid)
	assert.Equal(t, 3, result.Lines)
	assert.Contains(t, result.Content, "concurrency: 10")
	assert.NotNil(t, result.Summary)
}

// TestServeStdio 一行一条 JSON-RPC，stdout 只能出现协议数据
func TestServeStdio(t *testing.T) {
	server, _ := newWorkspaceServer(t)
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		``,
	}, "\n")

	var out bytes.Buffer
	require.NoError(t, server.ServeStdio(context.Background(), strings.NewReader(input), &out))

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	require.Len(t, lines, 2)
	assert.Contains(t, lines[0], `"protocolVersion"`)
	assert.Contains(t, lines[1], "stress_read_config")
	assert.Contains(t, lines[1], "workspace_edit")
}
