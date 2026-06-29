/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\terminal\tui_client_test.go
 * @Description: 测试 tui_client.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package terminal

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
