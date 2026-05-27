/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\assistant\route_test.go
 * @Description: 规则路由、直出与历史摘要的测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMatchDirectRoute(t *testing.T) {
	cases := []struct {
		name  string
		input string
		tool  string
		// args 为空表示期望固定入参 {}
		args string
		ok   bool
	}{
		{name: "分析最近报告", input: "最近一次报告怎么样", tool: "stress_report_analyze", ok: true},
		{name: "分析报告优先", input: "分析报告并列出报告", tool: "stress_report_analyze", ok: true},
		{name: "列出历史报告", input: "列出历史报告", tool: "stress_report_list", ok: true},
		{name: "任务列表", input: "现在有哪些任务在跑", tool: "cluster_tasks", ok: true},
		{name: "能力清单", input: "你有哪些工具", tool: "stress_capabilities", ok: true},
		{name: "配置字段", input: "配置怎么写", tool: "stress_config_schema", ok: true},
		{name: "开始录制", input: "帮我录制一下下单流程", tool: "stress_record", args: `{"action":"start"}`, ok: true},
		{name: "停止抓包", input: "停止抓包吧", tool: "stress_record", args: `{"action":"stop"}`, ok: true},
		{name: "录制状态", input: "现在录制状态如何", tool: "stress_record", args: `{"action":"status"}`, ok: true},
		{name: "录制证书", input: "根证书怎么装", tool: "stress_record", args: `{"action":"ca"}`, ok: true},
		{name: "分析录制", input: "分析一下刚才录的接口", tool: "stress_record", args: `{"action":"analyze"}`, ok: true},
		{name: "故障提问不触发录制", input: "开始录制按钮为什么没反应", ok: false},
		{name: "空输入", input: "   ", ok: false},
		{name: "普通需求不命中", input: "帮我写一个登录压测用例", ok: false},
		{name: "长输入不命中", input: strings.Repeat("最近一次报告", 40), ok: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			route, ok := matchDirectRoute(tc.input)
			assert.Equal(t, tc.ok, ok)
			if tc.ok {
				assert.Equal(t, tc.tool, route.Tool)
				want := tc.args
				if want == "" {
					want = "{}"
				}
				assert.Equal(t, want, route.Arguments)
			}
		})
	}
}

func TestFormatDirectContent(t *testing.T) {
	jsonOut := formatDirectContent(`{"count":1,"runs":[{"id":"a"}]}`)
	assert.Contains(t, jsonOut, "```json")
	assert.Contains(t, jsonOut, `"count": 1`)

	textOut := formatDirectContent("plain text")
	assert.Contains(t, textOut, "```text")
	assert.Contains(t, textOut, "plain text")

	assert.Equal(t, "（工具没有返回内容）", formatDirectContent("   "))
}

// TestRunSessionDirectRoute 命中规则后应直调工具，并且只让模型补一次结论
func TestRunSessionDirectRoute(t *testing.T) {
	var calls int32
	var sawTools int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		var body struct {
			Tools []json.RawMessage `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.Tools) > 0 {
			atomic.StoreInt32(&sawTools, 1)
		}

		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"结论：工具清单如上"},"finish_reason":"stop"}],"usage":{"total_tokens":12}}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	toolbox := mcp.NewServer(logger.NewEmptyLogger(), "test")
	toolbox.SetRunsDir(t.TempDir())
	service := New(Settings{
		BaseURL:       server.URL + "/v1",
		Model:         "fake",
		MaxSteps:      2,
		Timeout:       5 * time.Second,
		DirectRoute:   true,
		DirectSummary: true,
	}, toolbox, logger.NewEmptyLogger())

	var events []Event
	err := service.RunSession(context.Background(),
		[]Turn{{Role: "user", Content: "你有哪些工具"}},
		func(event Event) { events = append(events, event) })
	require.NoError(t, err)

	var started, ended, done bool
	var direct bool
	var text string
	for _, event := range events {
		switch event.Type {
		case "tool_start":
			started = event.Name == "stress_capabilities"
		case "tool_end":
			ended = event.Name == "stress_capabilities"
			direct = event.Direct
		case "text":
			text += event.Delta
		case "done":
			done = true
		}
	}
	assert.True(t, started, "应直接发起工具调用")
	assert.True(t, ended)
	assert.True(t, direct, "直出的 tool_end 必须标记 Direct")
	assert.Contains(t, text, "```json")
	assert.Contains(t, text, "结论：工具清单如上")
	assert.True(t, done)

	assert.EqualValues(t, 1, atomic.LoadInt32(&calls), "只应调用一次模型（补充结论）")
	assert.EqualValues(t, 0, atomic.LoadInt32(&sawTools), "直出后的补充调用不应再带工具")
}

// TestBuildMessagesSummarizesOldTurns 历史超出窗口时应产生摘要并复用缓存
func TestBuildMessagesSummarizesOldTurns(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"摘要：目标是压登录接口"},"finish_reason":"stop"}]}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	service := New(Settings{
		BaseURL: server.URL + "/v1",
		Model:   "fake",
		Timeout: 5 * time.Second,
	}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	settings, model := service.snapshot()

	turns := make([]Turn, 0, 30)
	for index := 0; index < 15; index++ {
		turns = append(turns, Turn{Role: "user", Content: fmt.Sprintf("问题 %d", index)})
		turns = append(turns, Turn{Role: "assistant", Content: fmt.Sprintf("回答 %d", index)})
	}

	messages, err := service.buildMessages(context.Background(), settings, model, "系统提示", turns)
	require.NoError(t, err)

	// system + 索引 + 摘要 + 最近 12 条
	require.Len(t, messages, 3+keepRecentTurns)
	assert.Contains(t, messages[1].String(), "会话索引")
	assert.Contains(t, messages[1].String(), "问题 0")
	assert.Contains(t, messages[2].String(), "更早的对话摘要")
	assert.Contains(t, messages[2].String(), "目标是压登录接口")
	assert.Contains(t, messages[3].String(), "问题 9")

	// 同样的历史再来一次，必须命中缓存，不再请求模型
	_, err = service.buildMessages(context.Background(), settings, model, "系统提示", turns)
	require.NoError(t, err)
	assert.EqualValues(t, 1, atomic.LoadInt32(&calls), "摘要应被缓存复用")
}
