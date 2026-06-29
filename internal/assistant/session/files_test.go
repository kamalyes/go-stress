/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\assistant\session\files_test.go
 * @Description: 测试 files.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package session

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFilesGetLocked(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	// 非法 ID 直接拒绝，不碰磁盘
	_, err := store.getLocked("../x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "非法会话 ID")

	// 文件不存在返回 ErrNotFound
	_, err = store.getLocked("abcdef")
	assert.ErrorIs(t, err, ErrNotFound)

	// 文件损坏返回解析错误，而不是 ErrNotFound
	require.NoError(t, os.WriteFile(filepath.Join(dir, "badbad.json"), []byte("{"), 0o600))
	_, err = store.getLocked("badbad")
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrNotFound))
	assert.Contains(t, err.Error(), "解析会话失败")

	// 正常文件
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a1b2c3.json"), []byte(`{"id":"a1b2c3","title":"t"}`), 0o600))
	got, err := store.getLocked("a1b2c3")
	require.NoError(t, err)
	assert.Equal(t, "a1b2c3", got.ID)
	assert.Equal(t, "t", got.Title)
	assert.NotNil(t, got.Turns)
}

func TestFilesPathLocked(t *testing.T) {
	store := NewStore("/data/sessions")
	assert.Equal(t, filepath.Join("/data/sessions", "abc123.json"), store.pathLocked("abc123"))
}

func TestFilesWriteLocked(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "sessions")
	store := NewStore(dir)

	session := &Session{ID: "cafe01", Title: "写入", Turns: []Turn{{Role: "user", Content: "你好"}}}
	require.NoError(t, store.writeLocked(session))

	// 目录自动创建，临时文件不残留
	_, err := os.Stat(filepath.Join(dir, "cafe01.json.tmp"))
	assert.True(t, os.IsNotExist(err))

	got, err := readSessionFile(filepath.Join(dir, "cafe01.json"))
	require.NoError(t, err)
	assert.Equal(t, "写入", got.Title)
	require.Len(t, got.Turns, 1)
	assert.Equal(t, "你好", got.Turns[0].Content)

	// 覆盖写入
	session.Title = "改名"
	require.NoError(t, store.writeLocked(session))
	got, err = readSessionFile(filepath.Join(dir, "cafe01.json"))
	require.NoError(t, err)
	assert.Equal(t, "改名", got.Title)
}

func TestFilesWriteLockedErrors(t *testing.T) {
	// 目录位置被普通文件占用：创建目录失败
	blocker := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))
	err := NewStore(blocker).writeLocked(&Session{ID: "abc"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "创建会话目录失败")

	// 目标路径是非空目录：rename 失败且清理临时文件
	dir := t.TempDir()
	target := filepath.Join(dir, "abc.json")
	require.NoError(t, os.MkdirAll(filepath.Join(target, "child"), 0o700))
	err = NewStore(dir).writeLocked(&Session{ID: "abc"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "保存会话失败")
	_, statErr := os.Stat(target + ".tmp")
	assert.True(t, os.IsNotExist(statErr))
}

func TestFilesReadSessionFile(t *testing.T) {
	dir := t.TempDir()

	_, err := readSessionFile(filepath.Join(dir, "missing.json"))
	assert.True(t, os.IsNotExist(err))

	path := filepath.Join(dir, "ok.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"id":"ab","turns":null}`), 0o600))
	got, err := readSessionFile(path)
	require.NoError(t, err)
	// turns 为 null 时归一成空切片，前端拿到 [] 而不是 null
	assert.NotNil(t, got.Turns)
	assert.Empty(t, got.Turns)

	require.NoError(t, os.WriteFile(path, []byte("not json"), 0o600))
	_, err = readSessionFile(path)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "解析会话失败")
}

func TestFilesNewSessionID(t *testing.T) {
	seen := make(map[string]bool, 100)
	for i := 0; i < 100; i++ {
		id := newSessionID()
		require.Len(t, id, 16)
		_, err := hex.DecodeString(id)
		require.NoError(t, err)
		assert.True(t, ValidID(id))
		assert.False(t, seen[id], "ID 不应重复")
		seen[id] = true
	}
}

func TestFilesValidID(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		{"", false},
		{"a", true},
		{"ABCDEF0123456789", true},
		{strings.Repeat("a", 32), true},
		{strings.Repeat("a", 33), false},
		{"abcg", false},
		{"ab.c", false},
		{"ab c", false},
		{"中文", false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, ValidID(tc.id), "id=%q", tc.id)
	}
}

func TestFilesNormalizeTitle(t *testing.T) {
	long := strings.Repeat("长", maxTitleRunes+5)
	cases := []struct {
		name, in, want string
	}{
		{"空白回退默认", "   ", DefaultTitle},
		{"去首尾空白", "  标题 ", "标题"},
		{"刚好上限", strings.Repeat("长", maxTitleRunes), strings.Repeat("长", maxTitleRunes)},
		{"超长截断", long, strings.Repeat("长", maxTitleRunes) + "…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, normalizeTitle(tc.in))
		})
	}
}

func TestFilesTitleFromText(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"空", "", DefaultTitle},
		{"只有换行", "\n\n", DefaultTitle},
		{"取第一行", "第一行\n第二行", "第一行"},
		{"CRLF", "  第一行 \r\n第二行", "第一行"},
		{"超长截断", strings.Repeat("x", maxTitleRunes+1), strings.Repeat("x", maxTitleRunes) + "…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, titleFromText(tc.in))
		})
	}
}

func TestFilesClipTitle(t *testing.T) {
	assert.Equal(t, "", clipTitle(""))
	assert.Equal(t, "短", clipTitle("短"))
	// 按字符而不是字节截断
	clipped := clipTitle(strings.Repeat("测", maxTitleRunes+1))
	assert.Equal(t, maxTitleRunes+1, len([]rune(clipped)))
	assert.True(t, strings.HasSuffix(clipped, "…"))
}

func TestFilesForkTitleFallbacks(t *testing.T) {
	store := NewStore(t.TempDir())
	source, err := store.Create("")
	require.NoError(t, err)

	// 源标题是默认标题时追加分支后缀
	forked, err := store.Fork(source.ID, 0, "  ")
	require.NoError(t, err)
	assert.Equal(t, DefaultTitle+" · 分支", forked.Title)
	assert.Empty(t, forked.Turns)

	// 指定超长标题时按上限截断
	forked, err = store.Fork(source.ID, 5, strings.Repeat("分", maxTitleRunes+3))
	require.NoError(t, err)
	assert.Equal(t, strings.Repeat("分", maxTitleRunes)+"…", forked.Title)
	assert.False(t, forked.CreatedAt.IsZero())
	assert.WithinDuration(t, time.Now(), forked.CreatedAt, time.Minute)

	// 非法 ID
	_, err = store.Fork("../../x", 1, "")
	require.Error(t, err)
}
