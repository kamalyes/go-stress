/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\terminal\tui_render_test.go
 * @Description: 测试 tui_render.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package terminal

import (
	"strings"
	"testing"
	"time"
)

func TestTruncateAndRenderTUI(t *testing.T) {
	if got := truncateRunes("abcdef", 4); got != "abc…" {
		t.Fatalf("截断结果不符: %q", got)
	}
	if got := truncateRunes("abc", 10); got != "abc" {
		t.Fatalf("未超长不应截断: %q", got)
	}
	out := renderTUI(tuiFrame{
		Width:   80,
		Height:  12,
		View:    viewTask,
		URL:     "http://127.0.0.1:8080",
		Title:   "任务（1）",
		Lines:   []string{"t1 RUNNING"},
		Updated: time.Unix(0, 0),
	})
	for _, want := range []string{"任务（1）", "t1 RUNNING", "q 退出", "1 会话", "2 任务", "7 角色"} {
		if !strings.Contains(out, want) {
			t.Fatalf("渲染内容缺少 %q:\n%s", want, out)
		}
	}
	// 命令输入模式展示输入缓冲
	commandOut := renderTUI(tuiFrame{
		Width: 80, Height: 12, View: viewModel, CommandMode: true, Command: "/mod", Updated: time.Unix(0, 0),
	})
	if !strings.Contains(commandOut, "> /mod") {
		t.Fatalf("命令输入行未渲染:\n%s", commandOut)
	}
}
