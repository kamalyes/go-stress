/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\cmd\go-stress\help_test.go
 * @Description: 测试 help.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureMainStdout 捕获 fn 执行期间写到标准输出的内容
func captureMainStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	defer func() { os.Stdout = old }()
	fn()
	require.NoError(t, w.Close())
	out := <-done
	require.NoError(t, r.Close())
	return out
}

// TestBuildVersion ldflags 注入优先；否则取构建信息
func TestBuildVersion(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })

	version = "v9.9.9"
	assert.Equal(t, "v9.9.9", buildVersion())

	version = ""
	got := buildVersion()
	// 测试二进制没有模块版本，落到 devel（可能带 VCS 修订号）
	assert.Regexp(t, regexp.MustCompile(`^(devel(\+[0-9a-f]{1,12}(-dirty)?)?|unknown|v.+)$`), got)
}

// TestPrintVersion 输出版本号与项目地址
func TestPrintVersion(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	version = "v1.2.3"
	out := captureMainStdout(t, printVersion)
	assert.Equal(t, "go-stress v1.2.3\n高性能 HTTP/gRPC/WebSocket 压测工具\nhttps://github.com/kamalyes/go-stress\n", out)
}

// TestPrintBanner 横幅包含工具名
func TestPrintBanner(t *testing.T) {
	out := captureMainStdout(t, printBanner)
	assert.Contains(t, out, "Go Stress Testing Tool")
	assert.True(t, strings.HasPrefix(out, "\n╔"))
}

// TestPrintHeader 标题前空一行
func TestPrintHeader(t *testing.T) {
	assert.Equal(t, "\n标题\n", captureMainStdout(t, func() { printHeader("标题") }))
}

// TestPrintSimpleUsage 列出子命令与快速开始
func TestPrintSimpleUsage(t *testing.T) {
	useFreshMainFlags(t)
	out := captureMainStdout(t, printSimpleUsage)
	for _, want := range []string{"使用方法:", "go-stress plan", "go-stress tui", "go-stress version", "快速开始:", "-mode slave"} {
		assert.Contains(t, out, want)
	}
}

// TestPrintExamplesHelp 示例与配置样例都输出
func TestPrintExamplesHelp(t *testing.T) {
	out := captureMainStdout(t, printExamplesHelp)
	for _, want := range []string{"基本示例:", "go-stress -protocol grpc", "配置文件示例 (config.yaml):", "protocol: http", "docs/guides/cli.md"} {
		assert.Contains(t, out, want)
	}
}

// TestPrintExamples 每条示例一行
func TestPrintExamples(t *testing.T) {
	out := captureMainStdout(t, printExamples)
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	assert.Equal(t, "# 简单HTTP压测", lines[0])
	assert.Equal(t, "go-stress -url https://example.com -c 10 -n 100", lines[1])
	assert.Contains(t, out, "stress-report/<时间戳>/index.html")
}

// TestPrintConfigExample 配置样例是合法 YAML 头部
func TestPrintConfigExample(t *testing.T) {
	out := captureMainStdout(t, printConfigExample)
	assert.True(t, strings.HasPrefix(out, "protocol: http\nurl: https://api.example.com/users\nmethod: POST\n"))
	assert.Contains(t, out, `Authorization: "Bearer {{env "API_TOKEN"}}"`)
}

// TestPrintVariablesHelp 变量帮助把示例实际解析出来
func TestPrintVariablesHelp(t *testing.T) {
	out := captureMainStdout(t, printVariablesHelp)
	assert.Contains(t, out, "变量功能说明:")
	assert.Contains(t, out, "所有可用变量函数:")
	assert.Contains(t, out, "docs/guides/variables.md")
}

// TestPrintVariableExamples 序号与随机值被解析，不残留模板
func TestPrintVariableExamples(t *testing.T) {
	out := captureMainStdout(t, func() { printVariableExamples(config.NewVariableResolver()) })
	assert.Regexp(t, `实际示例: https://api\.example\.com/user/\d+`, out)
	assert.Regexp(t, `X-Request-ID: \w{8}-\w{4}-\w{4}-\w{4}-\w{12}`, out)
	assert.Contains(t, out, "# 环境变量和其他")
}

// TestPrintRandomExamples 随机串长度与年龄区间
func TestPrintRandomExamples(t *testing.T) {
	out := captureMainStdout(t, func() { printRandomExamples(config.NewVariableResolver()) })
	m := regexp.MustCompile(`"username": "user_(\S+)", "age": (\d+)`).FindStringSubmatch(out)
	require.Len(t, m, 3, out)
	assert.Len(t, m[1], 8)
}

// TestPrintEnvironmentExamples 日期按格式输出
func TestPrintEnvironmentExamples(t *testing.T) {
	out := captureMainStdout(t, func() { printEnvironmentExamples(config.NewVariableResolver()) })
	assert.Regexp(t, `\{"date": "\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}"\}`, out)
}

// TestPrintAvailableFunctions 确定性函数的示例值
func TestPrintAvailableFunctions(t *testing.T) {
	out := captureMainStdout(t, func() { printAvailableFunctions(config.NewVariableResolver()) })
	for _, want := range []string{
		"MD5 (示例: 098f6bcd4621d373cade4e832627b4f6)",
		"SHA1 (示例: a94a8fe5ccb19ba6...)",
		"SHA256 (示例: 9f86d081884c7d65...)",
		"Base64编码 (示例: aGVsbG8=)",
		"Base64解码 (示例: hello)",
		"十六进制编码 (示例: 68656c6c6f)",
		"转大写 (示例: HELLO)",
		"截取子串 (示例: he)",
		"加法 (示例: 3)",
		"乘法 (示例: 12)",
		"最大值 (示例: 10)",
		"拼接字符串 (示例: abc)",
	} {
		assert.Contains(t, out, want)
	}
}

// TestHashExampleLine 解析失败或结果不足 16 位时不打印示例，不 panic
func TestHashExampleLine(t *testing.T) {
	assert.Equal(t, "  SHA1 (示例: a94a8fe5ccb19ba6...)\n",
		hashExampleLine("  SHA1", "a94a8fe5ccb19ba61c4c0873d391e987982fbbd3", nil))
	assert.NotPanics(t, func() {
		assert.Equal(t, "  SHA1\n", hashExampleLine("  SHA1", "", errors.New("解析失败")))
		assert.Equal(t, "  SHA1\n", hashExampleLine("  SHA1", "short", nil))
		assert.Equal(t, "  SHA1\n", hashExampleLine("  SHA1", "a94a8fe5ccb19ba61c4c", errors.New("x")))
	})
}
