/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 17:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 17:10:00
 * @FilePath: \go-stress\mcp\save_test.go
 * @Description: stress_save_config 测试：目录内写入、覆盖保护、越界拒绝
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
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

const saveTestConfig = "url: https://example.com/api\nconcurrency: 10\nrequests: 5\n"

func newSaveTestServer(t *testing.T) *Server {
	t.Helper()
	return NewServer(logger.NewEmptyLogger(), "test")
}

func TestSaveConfigWritesInsideWorkingDirectory(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)

	server := newSaveTestServer(t)
	text, isErr, err := server.CallTool(context.Background(), "stress_save_config", json.RawMessage(`{
		"path": "cases/order.yaml",
		"config": "url: https://example.com/api\nconcurrency: 10\nrequests: 5\n"
	}`))
	require.NoError(t, err)
	require.False(t, isErr, text)

	var result struct {
		OK     bool   `json:"ok"`
		Path   string `json:"path"`
		Format string `json:"format"`
		Bytes  int    `json:"bytes"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	assert.True(t, result.OK)
	assert.Equal(t, "yaml", result.Format)
	// 只比对末尾相对片段：Windows 的临时目录可能返回 8.3 短路径，
	// 与 Getwd 拿到的长路径字面量不同，直接比全路径会误报
	assert.True(t, strings.HasSuffix(filepath.Clean(result.Path), filepath.Join("cases", "order.yaml")),
		"落盘路径应在工作目录的 cases/ 下: %s", result.Path)
	assert.Positive(t, result.Bytes)

	data, err := os.ReadFile(result.Path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "concurrency: 10")
}

func TestSaveConfigProtectsExistingFile(t *testing.T) {
	t.Chdir(t.TempDir())

	server := newSaveTestServer(t)
	args := json.RawMessage(`{"path": "case.yaml", "config": "url: https://example.com/api\nconcurrency: 2\nrequests: 1\n"}`)

	text, isErr, err := server.CallTool(context.Background(), "stress_save_config", args)
	require.NoError(t, err)
	require.False(t, isErr)
	assert.Contains(t, text, `"ok": true`)

	text, isErr, err = server.CallTool(context.Background(), "stress_save_config",
		json.RawMessage(`{"path": "case.yaml", "config": "url: https://example.com/api\nconcurrency: 3\nrequests: 1\n"}`))
	require.NoError(t, err)
	require.False(t, isErr)
	assert.Contains(t, text, `"ok": false`)
	assert.Contains(t, text, "overwrite")

	// 显式覆盖后写入成功
	text, isErr, err = server.CallTool(context.Background(), "stress_save_config",
		json.RawMessage(`{"path": "case.yaml", "config": "url: https://example.com/api\nconcurrency: 4\nrequests: 1\n", "overwrite": true}`))
	require.NoError(t, err)
	require.False(t, isErr)
	assert.Contains(t, text, `"ok": true`)
}

func TestSaveConfigRejectsPathOutsideWorkingDirectory(t *testing.T) {
	t.Chdir(t.TempDir())

	outside := filepath.Join(t.TempDir(), "escape.yaml")
	// 必须用 json.Marshal 构造参数：Windows 路径里的反斜杠直接拼进 JSON
	// 会变成非法转义（\U），工具只会报「参数解析失败」，测不到越界逻辑
	args, err := json.Marshal(map[string]string{
		"path":   outside,
		"config": "url: https://example.com/a",
	})
	require.NoError(t, err)

	server := newSaveTestServer(t)
	text, isErr, err := server.CallTool(context.Background(), "stress_save_config", args)
	require.NoError(t, err)
	assert.True(t, isErr)
	assert.Contains(t, text, "工作目录")
}
