/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\fsx\workspace_internal_test.go
 * @Description: 文件能力域的内部逻辑测试：危险命令拦截、行切分与 diff
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package fsx

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRejectDangerousCommandAllowsNormal(t *testing.T) {
	for _, command := range []string{
		"go test ./...",
		"rm -rf ./build",
		"rm build/app",
		"git status",
	} {
		assert.NoError(t, rejectDangerousCommand(command), command)
	}
	for _, command := range []string{
		"rm -rf /",
		"rm -rf .",
		"rm -rf *",
		"shutdown -h now",
		"dd if=/dev/zero of=/dev/sda",
		"sudo rm -rf /tmp/x",
	} {
		assert.Error(t, rejectDangerousCommand(command), command)
	}
}

func TestRejectExternalFetch(t *testing.T) {
	// 普通命令与「参数里带 curl 字样」不能误伤
	for _, command := range []string{
		"go test ./...",
		"grep -r curl .",
		"echo wget",
	} {
		assert.NoError(t, rejectExternalFetch(command), command)
	}
	// 命令词位置出现 curl/wget 一律拦下，引导用内置工具
	for _, command := range []string{
		"curl -sS https://x.com/app.js -o app.js",
		"wget https://x.com/app.js",
		"echo hi && curl https://x.com",
		"cat a | wget -q -O b https://x.com",
	} {
		assert.Error(t, rejectExternalFetch(command), command)
	}
}

func TestSplitLines(t *testing.T) {
	assert.Empty(t, splitLines(""))
	assert.Equal(t, []string{"a"}, splitLines("a\n"))
	assert.Equal(t, []string{"a", "b"}, splitLines("a\nb"))
	assert.Len(t, splitLines("a\n\nb"), 3)
	assert.True(t, strings.HasPrefix(editDiff("a\nb", "a\nc"), "@@"))
}
