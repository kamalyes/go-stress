/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\mcp\workspace.go
 * @Description: 工作目录内的文件读写、编辑、列目录与命令执行工具
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package fsx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

const (
	// maxReadBytes 单次读取上限
	maxReadBytes = 1 << 20
	// maxWriteBytes 单次写入上限
	maxWriteBytes = 2 << 20
	// maxCommandOutput 命令单路输出上限（stdout / stderr 各一份）
	maxCommandOutput = 32 << 10
	// maxCommandTimeout 命令超时上限
	maxCommandTimeout = 5 * time.Minute
	// maxListEntries 列目录返回的条目上限
	maxListEntries = 200
)

func registerWorkspaceTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "workspace_read",
		Description: "读取工作目录内的文本文件，返回按行切分的内容与总行数" +
			"offset/limit 用于分段读大文件；改动文件前先读它，不要凭记忆改",
		InputSchema: core.Object(map[string]any{
			"path":   core.Prop("string", "文件路径（相对工作目录或工作目录内的绝对路径）"),
			"offset": core.Prop("integer", "起始行号，从 1 开始，默认 1"),
			"limit":  core.Prop("integer", "最多读取多少行，默认 200，上限 2000"),
		}, "path"),
		Call: core.Bind(s, workspaceReadTool),
	})

	s.Add(&core.Tool{
		Name: "workspace_write",
		Description: "在工作目录内创建或整文件覆盖写入已存在的文件必须显式 overwrite=true，" +
			"新建时自动创建父目录；适合生成脚本、配置、资料文件",
		InputSchema: core.Object(map[string]any{
			"path":      core.Prop("string", "目标路径，如 cases/login.yaml 或 scripts/run.sh"),
			"content":   core.Prop("string", "完整文件内容"),
			"overwrite": core.Prop("boolean", "文件已存在时是否覆盖，默认 false"),
		}, "path", "content"),
		Call: core.Bind(s, workspaceWriteTool),
	})

	s.Add(&core.Tool{
		Name: "workspace_edit",
		Description: "对工作目录内的文本文件做精确字符串替换old_string 必须在文件中唯一，" +
			"否则需 replace_all=true；替换成功返回 diff，便于核对改动",
		InputSchema: core.Object(map[string]any{
			"path":        core.Prop("string", "文件路径"),
			"old_string":  core.Prop("string", "被替换的原文，建议带足上下文保证唯一"),
			"new_string":  core.Prop("string", "替换后的内容；传空串表示删除"),
			"replace_all": core.Prop("boolean", "是否替换全部匹配，默认 false"),
		}, "path", "old_string"),
		Call: core.Bind(s, workspaceEditTool),
	})

	s.Add(&core.Tool{
		Name:        "workspace_list",
		Description: "列出工作目录内的文件与子目录（不递归，按名称排序），用于确认项目结构",
		InputSchema: core.Object(map[string]any{
			"dir": core.Prop("string", "目录，默认工作目录本身"),
		}),
		Call: core.Bind(s, workspaceListTool),
	})

	s.Add(&core.Tool{
		Name: "shell_run",
		Description: "在工作目录内执行一条命令并返回退出码、stdout、stderr 与耗时" +
			"破坏性命令会被拒绝；命令超时上限 5 分钟，输出各截到 32KB",
		InputSchema: core.Object(map[string]any{
			"command":         core.Prop("string", "要执行的命令，如 go test ./..."),
			"timeout_seconds": core.Prop("integer", "超时秒数，默认 60，上限 300"),
			"workdir":         core.Prop("string", "子目录（相对工作目录），默认工作目录本身"),
		}, "command"),
		Call: core.Bind(s, shellRunTool),
	})
}

func workspaceReadTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	absPath, err := s.ResolvePath(in.Path)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return map[string]any{"ok": false, "error": "文件不存在: " + in.Path}, nil
	}
	if info.IsDir() {
		return map[string]any{"ok": false, "error": "这是目录，请用 workspace_list: " + in.Path}, nil
	}
	if info.Size() > maxReadBytes {
		return map[string]any{"ok": false, "error": fmt.Sprintf("文件超过 %d KB，请用 shell_run 分段查看", maxReadBytes>>10)}, nil
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("读取文件失败: %w", err)
	}

	lines := splitLines(string(data))
	total := len(lines)
	offset := in.Offset
	if offset <= 0 {
		offset = 1
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 2000 {
		limit = 2000
	}
	start := offset - 1
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}

	return map[string]any{
		"ok":          true,
		"path":        in.Path,
		"total_lines": total,
		"offset":      offset,
		"lines":       end - start,
		"truncated":   end < total,
		"content":     strings.Join(lines[start:end], "\n"),
	}, nil
}

func workspaceWriteTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Path      string `json:"path"`
		Content   string `json:"content"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	if len(in.Content) > maxWriteBytes {
		return nil, fmt.Errorf("内容超过 %d KB 上限", maxWriteBytes>>10)
	}
	absPath, err := s.ResolvePath(in.Path)
	if err != nil {
		return nil, err
	}

	created := true
	if _, statErr := os.Stat(absPath); statErr == nil {
		created = false
		if !in.Overwrite {
			return map[string]any{
				"ok":    false,
				"error": "文件已存在，确认覆盖请传 overwrite=true",
				"path":  in.Path,
			}, nil
		}
	}

	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, fmt.Errorf("创建目录失败: %w", err)
	}
	if err := os.WriteFile(absPath, []byte(in.Content), 0o644); err != nil {
		return nil, fmt.Errorf("写入文件失败: %w", err)
	}

	action := "覆盖"
	if created {
		action = "新建"
	}
	return map[string]any{
		"ok":      true,
		"path":    in.Path,
		"action":  action,
		"bytes":   len(in.Content),
		"lines":   len(splitLines(in.Content)),
		"summary": fmt.Sprintf("%s %s（%d 行，%d B）", action, in.Path, len(splitLines(in.Content)), len(in.Content)),
	}, nil
}

func workspaceEditTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Path       string `json:"path"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	if in.OldString == "" {
		return nil, fmt.Errorf("old_string 不能为空")
	}
	absPath, err := s.ResolvePath(in.Path)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return map[string]any{"ok": false, "error": "读取文件失败: " + err.Error()}, nil
	}
	original := string(data)
	count := strings.Count(original, in.OldString)
	if count == 0 {
		return map[string]any{"ok": false, "error": "没有找到 old_string，请先 workspace_read 确认原文"}, nil
	}
	if count > 1 && !in.ReplaceAll {
		return map[string]any{
			"ok":    false,
			"error": fmt.Sprintf("old_string 匹配到 %d 处，请补充上下文或传 replace_all=true", count),
		}, nil
	}

	replaced := strings.ReplaceAll(original, in.OldString, in.NewString)
	if err := os.WriteFile(absPath, []byte(replaced), 0o644); err != nil {
		return nil, fmt.Errorf("写入文件失败: %w", err)
	}

	return map[string]any{
		"ok":           true,
		"path":         in.Path,
		"replacements": count,
		"lines_before": len(splitLines(original)),
		"lines_after":  len(splitLines(replaced)),
		"diff":         editDiff(in.OldString, in.NewString),
		"summary":      fmt.Sprintf("%s · 替换 %d 处 · %d → %d 行", in.Path, count, len(splitLines(original)), len(splitLines(replaced))),
	}, nil
}

func workspaceListTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Dir string `json:"dir"`
	}
	if len(bytes.TrimSpace(args)) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
	}
	if strings.TrimSpace(in.Dir) == "" {
		in.Dir = "."
	}
	absPath, err := s.ResolvePath(in.Dir)
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(absPath)
	if err != nil {
		return nil, fmt.Errorf("读取目录失败: %w", err)
	}
	type entry struct {
		Name  string `json:"name"`
		Dir   bool   `json:"dir"`
		Size  int64  `json:"size"`
		IsGo  bool   `json:"go,omitempty"`
		IsYML bool   `json:"yaml,omitempty"`
	}
	list := make([]entry, 0, len(entries))
	for _, item := range entries {
		info, statErr := item.Info()
		if statErr != nil {
			continue
		}
		list = append(list, entry{
			Name:  item.Name(),
			Dir:   item.IsDir(),
			Size:  info.Size(),
			IsGo:  strings.HasSuffix(item.Name(), ".go"),
			IsYML: strings.HasSuffix(item.Name(), ".yaml") || strings.HasSuffix(item.Name(), ".yml"),
		})
		if len(list) >= maxListEntries {
			break
		}
	}
	return map[string]any{
		"ok":        true,
		"dir":       in.Dir,
		"count":     len(list),
		"entries":   list,
		"truncated": len(entries) > len(list),
		"summary":   fmt.Sprintf("%s · %d 个条目", in.Dir, len(list)),
	}, nil
}

func shellRunTool(s *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Command        string `json:"command"`
		TimeoutSeconds int    `json:"timeout_seconds"`
		WorkDir        string `json:"workdir"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	command := strings.TrimSpace(in.Command)
	if command == "" {
		return nil, fmt.Errorf("command 不能为空")
	}
	if err := rejectDangerousCommand(command); err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "summary": "命令被安全策略拒绝"}, nil
	}
	// 抓页面/资源不该绕外部命令：环境里没有 curl/wget，直接引导到内置工具
	if err := rejectExternalFetch(command); err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "summary": "命令被安全策略拒绝"}, nil
	}

	dir := s.WorkDir()
	if strings.TrimSpace(in.WorkDir) != "" {
		absDir, err := s.ResolvePath(in.WorkDir)
		if err != nil {
			return nil, err
		}
		dir = absDir
	}

	timeout := time.Duration(in.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	if timeout > maxCommandTimeout {
		timeout = maxCommandTimeout
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var stdout, stderr limitedBuffer
	shell, shellFlag := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, shellFlag = "cmd", "/C"
	}
	cmd := exec.CommandContext(runCtx, shell, shellFlag, command)
	cmd.Dir = dir
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	started := time.Now()
	runErr := cmd.Run()
	elapsed := time.Since(started)

	exitCode := 0
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else if runCtx.Err() == context.DeadlineExceeded {
			exitCode = -1
			stderr.WriteString(fmt.Sprintf("\n（命令超时 %s，已终止）", timeout))
		} else {
			exitCode = -1
			stderr.WriteString("\n")
			stderr.WriteString(runErr.Error())
		}
	}

	return map[string]any{
		"ok":         exitCode == 0,
		"exit_code":  exitCode,
		"command":    command,
		"stdout":     stdout.String(),
		"stderr":     stderr.String(),
		"truncated":  stdout.Truncated() || stderr.Truncated(),
		"elapsed_ms": elapsed.Milliseconds(),
		"summary":    fmt.Sprintf("%s · 退出码 %d · %s", command, exitCode, elapsed.Round(time.Millisecond)),
	}, nil
}

// rejectExternalFetch 拦截 curl / wget：执行环境里没有它们，抓页面要用内置工具
//
// 只认命令词位置，避免把参数里的 curl 字样误判；管道与 && 之后也算一条命令
func rejectExternalFetch(command string) error {
	normalized := strings.NewReplacer("&&", ";", "||", ";", "|", ";", "\n", ";").Replace(command)
	for _, part := range strings.Split(normalized, ";") {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		word := strings.ToLower(filepath.Base(fields[0]))
		if word != "curl" && word != "wget" {
			continue
		}
		return fmt.Errorf("环境里没有 %s：抓网页/前端 bundle 用 ops_net_probe"+
			"（mode=http，save_path 可把完整响应落盘），登录与取数用 browser_*，不要绕外部下载命令", word)
	}
	return nil
}

// rejectDangerousCommand 拦截明显会破坏系统的命令
//
// 这是启发式防线而不是安全边界：shell 的表达能力太强，绕法很多
// 真正的保护是「只允许在工作目录内执行」这一条，这里只挡住最常见的手滑
func rejectDangerousCommand(command string) error {
	lower := strings.ToLower(command)
	patterns := []string{
		"rm -rf /", "rm -fr /", "rm -rf /*", "rm -rf ~", "rm -rf $home",
		"mkfs", "dd if=", "shutdown", "reboot", "poweroff", "halt",
		":(){", ":() {", "chmod 777 /", "chmod -r 777 /",
		"> /dev/sd", "> /dev/nvme", "mv /* /dev/null",
	}
	for _, pattern := range patterns {
		if strings.Contains(lower, pattern) {
			return fmt.Errorf("命令包含高危操作，已拒绝: %s", command)
		}
	}

	fields := strings.Fields(lower)
	if len(fields) == 0 {
		return fmt.Errorf("command 不能为空")
	}
	if fields[0] == "sudo" {
		return fmt.Errorf("已拒绝 sudo：请用有权限的账户直接执行")
	}
	if fields[0] == "rm" {
		hasRecursive := false
		for _, field := range fields[1:] {
			if strings.HasPrefix(field, "-") && (strings.Contains(field, "r") || strings.Contains(field, "f")) {
				hasRecursive = true
				continue
			}
			if !hasRecursive {
				continue
			}
			switch field {
			case "/", "/*", "~", ".", "..", "*":
				return fmt.Errorf("拒绝执行可能清空目录的命令: %s", command)
			}
		}
	}
	return nil
}

// editDiff 生成替换处的最小 diff（- 旧行 / + 新行），供终端着色展示
func editDiff(oldText, newText string) string {
	var builder strings.Builder
	builder.WriteString("@@\n")
	for index, line := range strings.Split(oldText, "\n") {
		if index >= 12 {
			builder.WriteString("…\n")
			break
		}
		builder.WriteString("-")
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	for index, line := range strings.Split(newText, "\n") {
		if index >= 12 {
			builder.WriteString("…\n")
			break
		}
		builder.WriteString("+")
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	return strings.TrimRight(builder.String(), "\n")
}

// splitLines 按行切分，末尾换行不额外算一行
func splitLines(text string) []string {
	trimmed := strings.TrimSuffix(text, "\n")
	if trimmed == "" {
		return []string{}
	}
	return strings.Split(trimmed, "\n")
}

// limitedBuffer 带上限的写缓冲，避免一条命令把内存打满
type limitedBuffer struct {
	buffer    bytes.Buffer
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buffer.Len() >= maxCommandOutput {
		b.truncated = true
		return len(p), nil
	}
	remaining := maxCommandOutput - b.buffer.Len()
	if len(p) > remaining {
		b.truncated = true
		p = p[:remaining]
	}
	b.buffer.Write(p)
	return len(p), nil
}

func (b *limitedBuffer) String() string { return b.buffer.String() }

func (b *limitedBuffer) WriteString(text string) {
	_, _ = b.Write([]byte(text))
}

func (b *limitedBuffer) Truncated() bool { return b.truncated }
