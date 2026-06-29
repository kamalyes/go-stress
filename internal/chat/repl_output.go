/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 16:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 16:00:00
 * @FilePath: \go-stress\internal\chat\repl_output.go
 * @Description: 旋转指示、工具结果展示与输出小工具
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant"
)

func (r *repl) printf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clearSpinLineLocked()
	fmt.Fprintf(r.out, format, args...)
}

// clearSpinLineLocked 若光标停在动效行上，先回车清行再输出真实内容
//
// 必须与动效共用同一把锁：否则正文会插在 \r 刷新到一半的动效行里
func (r *repl) clearSpinLineLocked() {
	if r.spinLine {
		fmt.Fprint(r.out, "\r\x1b[2K")
		r.spinLine = false
	}
}

// spinStart 启动等待动效（幂等：已存在则先停掉）
func (r *repl) spinStart(label, hint string) {
	if !r.anim {
		return
	}
	r.spinStop()

	r.mu.Lock()
	st := &spinnerState{label: label, stop: make(chan struct{}), done: make(chan struct{})}
	r.spin = st
	r.mu.Unlock()

	go r.spinLoop(st, hint)
}

// spinStop 停止等待动效并清掉那一行（幂等）
func (r *repl) spinStop() {
	r.mu.Lock()
	st := r.spin
	r.spin = nil
	r.mu.Unlock()
	if st == nil {
		return
	}

	close(st.stop)
	<-st.done

	r.mu.Lock()
	r.clearSpinLineLocked()
	r.mu.Unlock()
}

// spinLoop 按固定帧率重绘动效行，直到被停止
func (r *repl) spinLoop(st *spinnerState, hint string) {
	defer close(st.done)

	ticker := time.NewTicker(spinnerInterval)
	defer ticker.Stop()

	start := time.Now()
	for frame := 0; ; frame++ {
		r.paintSpin(st, frame, time.Since(start), hint)
		select {
		case <-st.stop:
			return
		case <-ticker.C:
		}
	}
}

// paintSpin 重绘一帧；已被替换的动效不再抢行
func (r *repl) paintSpin(st *spinnerState, frame int, elapsed time.Duration, hint string) {
	line := spinnerLine(r.theme, stageAt(st.label, elapsed), frame, elapsed, hint)

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.spin != st {
		return
	}
	fmt.Fprintf(r.out, "\r\x1b[2K  %s", line)
	r.spinLine = true
}

func (r *repl) dim(text string) string { return r.theme.dim(text) }

func (r *repl) bold(text string) string { return r.theme.strong(text) }

func (r *repl) soft(text string) string { return r.theme.soft(text) }

func (r *repl) red(text string) string { return r.theme.fail(text) }

func (r *repl) cyan(text string) string { return r.theme.accent(text) }

// formatToolArgs 工具调用参数展示
//
// 文件与命令类只显示关键字段（路径/命令），避免把整个文件内容铺在终端；
// 其它工具放宽到 240 字，比原来的 72 字能看到更多上下文
func formatToolArgs(name, args string) string {
	var fields map[string]any
	if err := json.Unmarshal([]byte(args), &fields); err == nil {
		pick := func(key string) string {
			value, ok := fields[key].(string)
			if !ok {
				return ""
			}
			return strings.TrimSpace(value)
		}
		switch name {
		case "workspace_read", "workspace_write", "workspace_edit", "stress_save_config":
			if path := pick("path"); path != "" {
				return path
			}
		case "workspace_list":
			if dir := pick("dir"); dir != "" {
				return dir
			}
			return "."
		case "shell_run":
			if command := pick("command"); command != "" {
				return truncate(command, 240)
			}
		}
	}

	compact := strings.Join(strings.Fields(args), " ")
	if compact == "" || compact == "{}" {
		return ""
	}
	return truncate(compact, 240)
}

// printDetailResult 打印文件/命令类工具的结构化明细
//
// 返回 false 表示不是这类工具，调用方继续走通用的「输出 N 行」摘要
func (r *repl) printDetailResult(event assistant.Event) bool {
	switch event.Name {
	case "workspace_read", "workspace_write", "workspace_edit", "workspace_list", "shell_run":
	default:
		return false
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(event.Content), &payload); err != nil {
		return false
	}
	if success, ok := payload["ok"].(bool); ok && !success {
		if message := textValue(payload["error"]); message != "" {
			r.printf("    %s\n", r.red(message))
		}
		return true
	}

	switch event.Name {
	case "workspace_read":
		r.printf("    %s %s %s\n",
			r.theme.dim("读取"), r.theme.soft(textValue(payload["path"])),
			r.theme.dim(fmt.Sprintf("%d 行（共 %d 行）",
				intValue(payload["lines"]), intValue(payload["total_lines"]))))
		if content := textValue(payload["content"]); content != "" {
			for _, line := range firstLines(content, 5) {
				r.printf("      %s\n", r.theme.dim(line))
			}
		}

	case "workspace_write":
		r.printf("    %s %s %s\n",
			r.theme.ok(textValue(payload["action"])), r.theme.soft(textValue(payload["path"])),
			r.theme.dim(fmt.Sprintf("%d 行 · %d B",
				intValue(payload["lines"]), intValue(payload["bytes"]))))

	case "workspace_edit":
		r.printf("    %s %s\n", r.theme.soft(textValue(payload["path"])),
			r.theme.dim(fmt.Sprintf("替换 %d 处 · %d → %d 行",
				intValue(payload["replacements"]), intValue(payload["lines_before"]), intValue(payload["lines_after"]))))
		for _, line := range strings.Split(textValue(payload["diff"]), "\n") {
			switch {
			case line == "":
				continue
			case strings.HasPrefix(line, "+"):
				r.printf("      %s\n", r.theme.ok(line))
			case strings.HasPrefix(line, "-"):
				r.printf("      %s\n", r.theme.fail(line))
			default:
				r.printf("      %s\n", r.theme.dim(line))
			}
		}

	case "workspace_list":
		r.printf("    %s %s\n", r.theme.soft(textValue(payload["dir"])),
			r.theme.dim(fmt.Sprintf("%d 个条目", intValue(payload["count"]))))
		entries, _ := payload["entries"].([]any)
		for index, item := range entries {
			if index >= 20 {
				r.printf("      %s\n", r.theme.dim(fmt.Sprintf("…还有 %d 个", len(entries)-20)))
				break
			}
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			marker := "·"
			if boolValue(entry["dir"]) {
				marker = "▸"
			}
			r.printf("      %s %s\n", r.theme.dim(marker), r.theme.soft(textValue(entry["name"])))
		}

	case "shell_run":
		r.printf("    %s %s\n", r.theme.dim("$"), r.theme.soft(textValue(payload["command"])))
		r.printf("    %s\n", r.theme.dim(fmt.Sprintf("退出码 %d · %s",
			intValue(payload["exit_code"]), formatElapsed(int64(intValue(payload["elapsed_ms"]))))))
		if stdout := strings.TrimRight(textValue(payload["stdout"]), "\n"); stdout != "" {
			for _, line := range lastLines(stdout, 20) {
				r.printf("      %s\n", r.theme.dim(line))
			}
		}
		if stderr := strings.TrimRight(textValue(payload["stderr"]), "\n"); stderr != "" {
			for _, line := range lastLines(stderr, 20) {
				r.printf("      %s\n", r.theme.fail(line))
			}
		}
		if boolValue(payload["truncated"]) {
			r.printf("      %s\n", r.theme.dim("（输出已截断）"))
		}
	}
	return true
}

func textValue(value any) string {
	text, _ := value.(string)
	return text
}

func intValue(value any) int {
	number, _ := value.(float64)
	return int(number)
}

func boolValue(value any) bool {
	flag, _ := value.(bool)
	return flag
}

// lastLines 取末尾若干行，命令输出通常结论在最后
func lastLines(text string, limit int) []string {
	lines := strings.Split(text, "\n")
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	return lines
}

func formatElapsed(milliseconds int64) string {
	if milliseconds < 1000 {
		return fmt.Sprintf("%dms", milliseconds)
	}
	return fmt.Sprintf("%.2fs", float64(milliseconds)/1000)
}

func looksLikeYAML(content string) bool {
	return strings.Contains(content, `"yaml"`) && strings.Contains(content, `\n`)
}

func countLines(content string) int {
	return len(strings.Split(content, "\n"))
}

func firstLines(content string, limit int) []string {
	lines := strings.Split(content, "\n")
	if len(lines) > limit {
		lines = lines[:limit]
	}
	return lines
}

func truncate(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "…"
}
