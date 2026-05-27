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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestExtractItemsAndPickText(t *testing.T) {
	items, err := extractItems([]byte(`{"tasks":[{"taskId":"t1","state":"RUNNING"},{"task_id":"t2","state":"DONE"}]}`), "tasks")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("数量不符: %d", len(items))
	}
	if got := pickText(items[0], "task_id", "taskId"); got != "t1" {
		t.Fatalf("应兼容 camelCase: %q", got)
	}
	if got := pickText(items[1], "task_id", "taskId"); got != "t2" {
		t.Fatalf("应兼容 snake_case: %q", got)
	}
}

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

func TestLoadSessionViewSwitchesSessions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/assistant/sessions":
			_, _ = w.Write([]byte(`{"sessions":[{"id":"s1","title":"会话一","turns":1},{"id":"s2","title":"会话二","turns":1}]}`))
		case "/api/v1/assistant/sessions/s1":
			_, _ = w.Write([]byte(`{"id":"s1","title":"会话一","turns":[{"role":"user","content":"你好\n世界"},{"role":"assistant","content":"回复","model":"gpt-4.1","usage":{"total_tokens":1500}}]}`))
		case "/api/v1/assistant/sessions/s2":
			_, _ = w.Write([]byte(`{"id":"s2","title":"会话二","turns":[{"role":"user","content":"第二个会话"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTuiClient(server.URL, "")
	index := 0
	title, lines, errMsg := client.loadView(viewSession, &index)
	if errMsg != "" {
		t.Fatalf("加载会话失败: %s", errMsg)
	}
	if !strings.Contains(title, "会话 1/2") || !strings.Contains(title, "会话一") {
		t.Fatalf("标题不符: %s", title)
	}
	if len(lines) != 2 || lines[0] != "[用户] 你好 世界" {
		t.Fatalf("会话行不符: %#v", lines)
	}
	if !strings.Contains(lines[1], "[助手] 回复") || !strings.Contains(lines[1], "gpt-4.1 · 1500 tok") {
		t.Fatalf("助手行缺少模型或用量: %s", lines[1])
	}

	// 左移越界循环到最后一个会话
	index = -1
	title, lines, errMsg = client.loadView(viewSession, &index)
	if errMsg != "" || index != 1 || !strings.Contains(title, "会话 2/2") || !strings.Contains(lines[0], "第二个会话") {
		t.Fatalf("左移切换会话失败: index=%d title=%s lines=%#v err=%s", index, title, lines, errMsg)
	}

	// 越界右移回绕到第一个会话
	index = 2
	title, _, _ = client.loadView(viewSession, &index)
	if index != 0 || !strings.Contains(title, "会话 1/2") {
		t.Fatalf("右移回绕失败: index=%d title=%s", index, title)
	}
}

func TestFetchModelAndAgentView(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/assistant/model-catalog":
			_, _ = w.Write([]byte(`{
				"catalog":{
					"providers":[{"id":"openai-compatible","name":"OpenAI 兼容","base_url":"https://api.openai.com/v1"}],
					"models":[{"id":"gpt-4.1","provider":"openai-compatible","input_price_per_m":2,"output_price_per_m":8}]
				},
				"resolved_roles":{
					"main":[{"model":{"id":"gpt-4.1"},"provider":{"id":"openai-compatible"}}],
					"fast":[{"alias":"fast","model":{"id":"gpt-4.1-mini"},"provider":{"id":"openai-compatible"}}]
				}
			}`))
		case "/api/v1/assistant/agents":
			_, _ = w.Write([]byte(`{"agents":[{"name":"explore","title":"探索","description":"只读探索代码","model":"fast","tools":["read_file","grep"],"max_steps":8,"timeout_seconds":120,"token_budget":0,"builtin":true}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := newTuiClient(server.URL, "")
	title, lines, err := client.fetchView(viewModel)
	if err != nil {
		t.Fatalf("加载模型目录失败: %v", err)
	}
	if !strings.Contains(title, "Provider 1") || !strings.Contains(title, "Model 1") {
		t.Fatalf("模型标题不符: %s", title)
	}
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"openai-compatible", "gpt-4.1", "角色   fast", "fast(gpt-4.1-mini)"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("模型视图缺少 %q:\n%s", want, joined)
		}
	}

	agentTitle, agentLines, err := client.fetchView(viewAgent)
	if err != nil {
		t.Fatalf("加载角色失败: %v", err)
	}
	if !strings.Contains(agentTitle, "角色（1）") {
		t.Fatalf("角色标题不符: %s", agentTitle)
	}
	agentText := strings.Join(agentLines, "\n")
	for _, want := range []string{"explore", "只读探索代码", "模型:fast", "步数:8", "超时:120s", "预算:不限", "内置:是", "read_file,grep"} {
		if !strings.Contains(agentText, want) {
			t.Fatalf("角色视图缺少 %q:\n%s", want, agentText)
		}
	}
}
