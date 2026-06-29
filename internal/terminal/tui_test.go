/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\terminal\tui_test.go
 * @Description: TUI 辅助函数单测：列表解析、字段兼容、命令解析、会话切换与渲染
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package terminal

import (
	"testing"
)

func TestParseTUICommand(t *testing.T) {
	cases := []struct {
		input string
		kind  tuiActionKind
		view  tuiView
	}{
		{"/model", tuiActionView, viewModel},
		{"/MODELS", tuiActionView, viewModel},
		{"/agent", tuiActionView, viewAgent},
		{"/plan", tuiActionView, viewPlan},
		{"/task", tuiActionView, viewTask},
		{"/node", tuiActionView, viewNode},
		{"/notify", tuiActionView, viewNotify},
		{"/session", tuiActionView, viewSession},
		{"agent", tuiActionView, viewAgent},
		{"/refresh", tuiActionRefresh, ""},
		{"/readall", tuiActionReadAll, ""},
		{"/help", tuiActionHelp, ""},
		{"/quit", tuiActionQuit, ""},
		{"", tuiActionNone, ""},
		{"/", tuiActionNone, ""},
	}
	for _, tc := range cases {
		action, err := parseTUICommand(tc.input)
		if err != nil {
			t.Fatalf("%q 解析失败: %v", tc.input, err)
		}
		if action.Kind != tc.kind || action.View != tc.view {
			t.Fatalf("%q 解析结果不符: %+v", tc.input, action)
		}
	}
	if _, err := parseTUICommand("/nope"); err == nil {
		t.Fatal("未知命令应报错")
	}
}

func TestShiftTUIViewAndClampScroll(t *testing.T) {
	if got := shiftTUIView(viewSession, -1); got != viewAgent {
		t.Fatalf("首视图左移应回到末尾: %s", got)
	}
	if got := shiftTUIView(viewAgent, 1); got != viewSession {
		t.Fatalf("末尾视图右移应回到开头: %s", got)
	}
	if got := shiftTUIView(viewPlan, 1); got != viewNode {
		t.Fatalf("视图右移结果不符: %s", got)
	}
	if got := clampScroll(-3, 10); got != 0 {
		t.Fatalf("负滚动应归零: %d", got)
	}
	if got := clampScroll(99, 10); got != 9 {
		t.Fatalf("超界滚动应贴底: %d", got)
	}
	if got := clampScroll(5, 0); got != 0 {
		t.Fatalf("空列表滚动应归零: %d", got)
	}
}
