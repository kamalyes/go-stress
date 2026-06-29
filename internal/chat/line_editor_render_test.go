/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\chat\line_editor_render_test.go
 * @Description: 测试 line_editor_render.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLineEditorLayoutWrapsByDisplayWidth(t *testing.T) {
	editor := &lineEditor{r: &repl{}, historyIdx: -1}
	// 宽 13：每行可用 13-1-2=10 列，中文占两列 → 每行 5 个字
	editor.setBuffer("一二三四五六七\nab")
	rows, row, col := editor.layout(13)
	assert.Equal(t, []string{"一二三四五", "六七", "ab"}, rows)
	assert.Equal(t, 2, row)
	assert.Equal(t, 2+2, col)

	// 光标在折行处：落到下一行行首
	editor.cursor = 5
	_, row, col = editor.layout(13)
	assert.Equal(t, 1, row)
	assert.Equal(t, 2, col)

	// 恰好写满一行且光标在末尾：另起一行，避免终端待换行状态导致错位
	editor.setBuffer("一二三四五")
	rows, row, col = editor.layout(13)
	assert.Len(t, rows, 2)
	assert.Equal(t, 1, row)
	assert.Equal(t, 2, col)
}

func TestInputHistoryPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	t.Setenv("GO_STRESS_CHAT_HISTORY", path)

	first := &repl{}
	first.loadInputHistory()
	first.appendInputHistory("压测 /ping")
	first.appendInputHistory("多行\n输入")
	first.appendInputHistory("多行\n输入") // 连续重复只记一次

	second := &repl{}
	second.loadInputHistory()
	assert.Equal(t, []string{"压测 /ping", "多行\n输入"}, second.inputHistory)

	info, err := os.Stat(path)
	require.NoError(t, err)
	// Windows 没有 Unix 权限位，Stat 恒为 0666，只在类 Unix 系统上校验仅属主可读写
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}

	// 没读过历史文件的会话（管道/测试）不落盘
	t.Setenv("GO_STRESS_CHAT_HISTORY", filepath.Join(t.TempDir(), "none.jsonl"))
	pipe := &repl{}
	pipe.appendInputHistory("x")
	_, err = os.Stat(historyPath())
	assert.True(t, os.IsNotExist(err))
}
