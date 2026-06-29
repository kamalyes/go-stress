/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\chat\fake_test.go
 * @Description: 假模型端到端冒烟：不联网也能锁住终端输出结构
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRunWithFakeModel 假模型跑完整轮次：工具行、代码块、footer 都要出现
//
// 这条用例的价值不在断言具体文案，而在「无 Key、无网络」也能验证整条
// 终端渲染链路；管道输出必须保持无 ANSI，否则重定向进日志会变成乱码
func TestRunWithFakeModel(t *testing.T) {
	var out bytes.Buffer
	err := Run(Options{
		Version: "test",
		RunsDir: t.TempDir(),
		Fake:    true,
		In:      strings.NewReader("给我一条登录用例\n/exit\n"),
		Out:     &out,
	})
	require.NoError(t, err)

	text := out.String()
	assert.Contains(t, text, "go-stress chat")
	assert.Contains(t, text, "⏺", "工具开始行")
	assert.Contains(t, text, "⎿", "工具结果行")
	assert.Contains(t, text, "┌─ yaml", "YAML 代码块")
	assert.Contains(t, text, "tokens", "结束摘要")
	assert.Contains(t, text, "会话结束")
	assert.NotContains(t, text, "\x1b[", "管道输出不应混入转义序列")
}
