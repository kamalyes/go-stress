/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\chat\commands_test.go
 * @Description: 终端命令单测：统一命令表、/model 选择、/agent 角色与 Master 远程视图
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newCommandRepl 构造带真实 Service 的 REPL；HOME 指向临时目录避免写真实配置
func newCommandRepl(t *testing.T, settings assistant.Settings) (*repl, *bytes.Buffer) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	service := assistant.New(settings, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	var out bytes.Buffer
	r := &repl{service: service, out: &out, theme: newTheme(false)}
	return r, &out
}

func TestCommandTableConsistent(t *testing.T) {
	require.NotEmpty(t, commandTable)
	for _, entry := range commandTable {
		assert.True(t, strings.HasPrefix(entry.Name, "/"), "命令名应以 / 开头: %q", entry.Name)
		assert.NotEmpty(t, entry.Usage, "缺少用法: %s", entry.Name)
		assert.NotEmpty(t, entry.Help, "缺少说明: %s", entry.Name)
		assert.NotNil(t, entry.Run, "缺少处理函数: %s", entry.Name)
		assert.Same(t, &commandTable[indexOfCommand(entry.Name)], commandIndex[entry.Name])
		for _, alias := range entry.Aliases {
			assert.Same(t, &commandTable[indexOfCommand(entry.Name)], commandIndex[strings.ToLower(alias)], "别名未指向同一命令: %s", alias)
		}
	}

	// /help 直接渲染命令表，每个用法都能看到
	r, out := newCommandRepl(t, assistant.Settings{})
	handled, _ := r.command("/help")
	require.True(t, handled)
	for _, entry := range commandTable {
		assert.Contains(t, out.String(), entry.Usage)
	}

	// 斜杠技能匹配必须让出命令表里的所有命令与别名，不能被当成技能名
	for name := range commandReservedNames {
		line, ok := r.resolveSkillCommand("/" + name)
		assert.False(t, ok, "命令 %s 不应被技能匹配拦截", name)
		assert.Equal(t, "/"+name, line)
	}
}

func indexOfCommand(name string) int {
	for index, entry := range commandTable {
		if entry.Name == name {
			return index
		}
	}
	return -1
}

func TestModelCommandListsAndSwitches(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[{"id":"remote-model"}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	r, out := newCommandRepl(t, assistant.Settings{
		BaseURL: server.URL,
		Model:   "model-a",
		Models:  []string{"model-b"},
		Timeout: 5 * time.Second,
	})

	handled, quit := r.command("/model")
	require.True(t, handled)
	require.False(t, quit)
	text := out.String()
	assert.Contains(t, text, "model-a")
	assert.Contains(t, text, "model-b")
	assert.Contains(t, text, "remote-model")
	assert.Contains(t, text, "（当前）")
	assert.Contains(t, text, "用法：/model")

	out.Reset()
	handled, _ = r.command("/model model-b")
	require.True(t, handled)
	assert.Contains(t, out.String(), "已切换到模型 model-b")
	assert.Equal(t, "model-b", r.service.SettingsView()["model"])
}

func TestModelCommandInteractiveSelection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer server.Close()

	r, out := newCommandRepl(t, assistant.Settings{
		BaseURL: server.URL,
		Model:   "model-a",
		Models:  []string{"model-b"},
		Timeout: 5 * time.Second,
	})
	r.interactive = true
	r.keys = newKeyReader(strings.NewReader("2\n"))

	handled, _ := r.command("/model")
	require.True(t, handled)
	assert.Contains(t, out.String(), "选择模型编号")
	assert.Equal(t, "model-b", r.service.SettingsView()["model"])
}

func TestAgentCommandSelectsRole(t *testing.T) {
	r, out := newCommandRepl(t, assistant.Settings{})

	handled, _ := r.command("/agent")
	require.True(t, handled)
	text := out.String()
	assert.Contains(t, text, "explore")
	assert.Contains(t, text, "主线助手")
	assert.Contains(t, text, "用法：/agent")

	out.Reset()
	handled, _ = r.command("/agent explore")
	require.True(t, handled)
	assert.Equal(t, "explore", r.activeAgent)
	assert.Contains(t, out.String(), "已切换到角色 explore")

	out.Reset()
	handled, _ = r.command("/agent off")
	require.True(t, handled)
	assert.Empty(t, r.activeAgent)
	assert.Contains(t, out.String(), "已回到主线助手")

	out.Reset()
	handled, _ = r.command("/agent nope")
	require.True(t, handled)
	assert.Contains(t, out.String(), "未知角色")
	assert.Empty(t, r.activeAgent)
}

func TestMasterViewCommands(t *testing.T) {
	var mu sync.Mutex
	actions := make([]string, 0, 2)
	unreadQueries := make([]string, 0, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/tasks":
			fmt.Fprint(w, `{"tasks":[{"id":"t-1","state":"TASK_STATE_RUNNING","protocol":"PROTOCOL_HTTP","total_workers":10,"assigned_slaves":["s1","s2"],"target":"http://example.com"}]}`)
		case "/api/v1/plans":
			fmt.Fprint(w, `{"plans":[{"id":"p-1","name":"每日巡检","enabled":true,"running":false,"current_stage":"smoke","last_error":""}]}`)
		case "/api/v1/slaves":
			fmt.Fprint(w, `{"slaves":[{"id":"node-1","state":"AGENT_STATE_IDLE","region":"sh","ip":"10.0.0.1","resource_usage":{"cpu_percent":12.5,"memory_percent":40.2},"running_tasks":["t-1"],"draining":false}]}`)
		case "/api/v1/assistant/notifications":
			if r.Method == http.MethodPost {
				var body struct {
					Action string `json:"action"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				mu.Lock()
				actions = append(actions, body.Action)
				mu.Unlock()
				fmt.Fprint(w, `{"ok":true,"action":"all_read","updated":3}`)
				return
			}
			mu.Lock()
			unreadQueries = append(unreadQueries, r.URL.Query().Get("unread"))
			mu.Unlock()
			fmt.Fprint(w, `{"notifications":[{"id":"n1","level":"warning","title":"任务失败","message":"失败率过高","source":"task","at":"2026-05-27T10:00:00Z","read":false}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("GO_STRESS_MASTER_URL", server.URL)
	t.Setenv("GO_STRESS_API_TOKEN", "")

	r, out := newCommandRepl(t, assistant.Settings{})

	handled, _ := r.command("/task")
	require.True(t, handled)
	assert.Contains(t, out.String(), "t-1")
	assert.Contains(t, out.String(), "running")
	assert.Contains(t, out.String(), "http")
	assert.Contains(t, out.String(), "http://example.com")

	out.Reset()
	handled, _ = r.command("/plan")
	require.True(t, handled)
	assert.Contains(t, out.String(), "p-1")
	assert.Contains(t, out.String(), "每日巡检")
	assert.Contains(t, out.String(), "smoke")

	out.Reset()
	handled, _ = r.command("/node")
	require.True(t, handled)
	assert.Contains(t, out.String(), "node-1")
	assert.Contains(t, out.String(), "idle")
	assert.Contains(t, out.String(), "10.0.0.1")
	assert.Contains(t, out.String(), "40%")

	out.Reset()
	handled, _ = r.command("/notify")
	require.True(t, handled)
	assert.Contains(t, out.String(), "任务失败")
	assert.Contains(t, out.String(), "warning")
	assert.Contains(t, out.String(), "未读")

	out.Reset()
	handled, _ = r.command("/notify unread")
	require.True(t, handled)
	assert.Contains(t, out.String(), "任务失败")

	out.Reset()
	handled, _ = r.command("/notify readall")
	require.True(t, handled)
	assert.Contains(t, out.String(), "已全部标记为已读（3 条）")

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []string{"all_read"}, actions)
	require.Len(t, unreadQueries, 2)
	assert.Equal(t, "", unreadQueries[0])
	assert.Equal(t, "1", unreadQueries[1])
}

func TestMasterViewCommandsReportConnectionError(t *testing.T) {
	// 用一个立即关闭的端口，模拟 Master 未启动
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Close()
	t.Setenv("GO_STRESS_MASTER_URL", server.URL)
	t.Setenv("GO_STRESS_API_TOKEN", "")

	r, out := newCommandRepl(t, assistant.Settings{})
	handled, _ := r.command("/node")
	require.True(t, handled)
	assert.Contains(t, out.String(), "连接 Master 失败")
	assert.Contains(t, out.String(), "go-stress master")
}
