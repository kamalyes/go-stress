/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\ops\exec.go
 * @Description: 运维工具的受控命令执行：白名单可执行、参数校验、超时与输出上限
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package ops

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const (
	// maxOpsOutputBytes 单次命令返回上限，避免把整份日志塞进上下文
	maxOpsOutputBytes = 256 << 10
	// defaultOpsTimeout 默认执行超时
	defaultOpsTimeout = 15 * time.Second
	// maxOpsTimeout 允许请求方指定的最大超时
	maxOpsTimeout = 90 * time.Second
)

// identPattern 资源名、命名空间只允许这些字符，杜绝把参数拼进 shell
var identPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,252}$`)

// sanitizeIdent 校验单个标识符；空值直接放过（表示用默认值）
func sanitizeIdent(value, label string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	if !identPattern.MatchString(trimmed) {
		return "", fmt.Errorf("%s 含非法字符: %q（只允许字母、数字、. _ -）", label, value)
	}
	return trimmed, nil
}

// commandResult 一次命令执行的结果
type commandResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exit_code"`
	TimedOut bool   `json:"timed_out"`
	Command  string `json:"command"`
	Elapsed  int64  `json:"elapsed_ms"`
}

// runCommand 执行白名单命令；输出超限截断，超时返回部分输出并标记
func runCommand(ctx context.Context, timeout time.Duration, name string, args ...string) commandResult {
	if timeout <= 0 {
		timeout = defaultOpsTimeout
	}
	if timeout > maxOpsTimeout {
		timeout = maxOpsTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	started := time.Now()
	cmd := exec.CommandContext(runCtx, name, args...)
	var stdout, stderr limitedBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	result := commandResult{
		Stdout:  stdout.String(),
		Stderr:  stderr.String(),
		Command: strings.Join(append([]string{name}, args...), " "),
		Elapsed: time.Since(started).Milliseconds(),
	}
	result.TimedOut = runCtx.Err() == context.DeadlineExceeded
	if err != nil && !result.TimedOut {
		if exitErr, ok := err.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
		} else {
			result.ExitCode = -1
			if result.Stderr == "" {
				result.Stderr = err.Error()
			}
		}
	}
	return result
}

// limitedBuffer 带上限的缓冲区：超过上限后只标记，不再追加
type limitedBuffer struct {
	buffer    bytes.Buffer
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := maxOpsOutputBytes - b.buffer.Len()
	if remaining <= 0 {
		b.truncated = true
		return len(p), nil
	}
	if len(p) > remaining {
		b.buffer.Write(p[:remaining])
		b.truncated = true
		return len(p), nil
	}
	return b.buffer.Write(p)
}

func (b *limitedBuffer) String() string {
	if b.truncated {
		return b.buffer.String() + "\n…（输出已截断）"
	}
	return b.buffer.String()
}

// splitNonEmptyLines 按行切分并去掉空行
func splitNonEmptyLines(text string) []string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if trimmed := strings.TrimRight(line, "\r"); strings.TrimSpace(trimmed) != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
