/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:40:00
 * @FilePath: \go-stress\chat\attach_test.go
 * @Description: 终端图片附件测试：@图片 转 data URL、非图片忽略、缺失文件提示
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCollectImagesReadsPicture(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shot.png")
	require.NoError(t, os.WriteFile(path, []byte("fake-png"), 0o644))

	images, notes := collectImages("看看这个 @" + path + " 有什么问题")
	require.Len(t, images, 1)
	assert.Empty(t, notes)
	assert.Contains(t, images[0], "data:image/png;base64,")
}

func TestCollectImagesIgnoresNonImage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	require.NoError(t, os.WriteFile(path, []byte("package main"), 0o644))

	images, notes := collectImages("@查看 " + path)
	assert.Empty(t, images)
	assert.Empty(t, notes)
}

func TestCollectImagesReportsMissingFile(t *testing.T) {
	images, notes := collectImages("@" + filepath.Join(t.TempDir(), "missing.png"))
	assert.Empty(t, images)
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0], "读不到图片")
}
