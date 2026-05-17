/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 11:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 11:20:00
 * @FilePath: \go-stress\assistant\service_test.go
 * @Description: 助手测试：SSE 解析、工具循环、事件流
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeLLM 第一轮要求调用工具，收到工具结果后给出最终回答
func fakeLLM(t *testing.T) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
			Tools []json.RawMessage `json:"tools"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.NotEmpty(t, body.Tools, "请求必须携带工具定义")

		hasToolResult := false
		for _, message := range body.Messages {
			if message.Role == "tool" {
				hasToolResult = true
			}
		}

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		writeFrame := func(payload string) {
			fmt.Fprintf(w, "data: %s\n\n", payload)
			if flusher != nil {
				flusher.Flush()
			}
		}

		if !hasToolResult {
			writeFrame(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"stress_examples","arguments":"{}"}}]}}]}`)
			writeFrame(`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`)
		} else {
			writeFrame(`{"choices":[{"delta":{"content":"已拿到示例，可以开始写用例"}}]}`)
			writeFrame(`{"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":8,"total_tokens":28}}`)
		}
		writeFrame(`[DONE]`)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestServiceChatStreamsToolLoop(t *testing.T) {
	llm := fakeLLM(t)
	toolbox := mcp.NewServer(logger.NewEmptyLogger(), "test")
	toolbox.SetRunsDir(t.TempDir())

	service := New(Settings{
		BaseURL:  llm.URL,
		APIKey:   "test-key",
		Model:    "test-model",
		MaxSteps: 4,
		Timeout:  10 * time.Second,
	}, toolbox, logger.NewEmptyLogger())
	require.True(t, service.Configured())

	body := `{"messages":[{"role":"user","content":"帮我写一个下单接口的用例"}]}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/assistant/chat", strings.NewReader(body))
	recorder := httptest.NewRecorder()

	service.HandleChat(recorder, request)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Header().Get("Content-Type"), "text/event-stream")

	events := parseSSE(t, recorder.Body.String())
	require.NotEmpty(t, events)

	types := make([]string, 0, len(events))
	for _, event := range events {
		types = append(types, event.Type)
	}
	assert.Contains(t, types, "meta")
	assert.Contains(t, types, "tool_start")
	assert.Contains(t, types, "tool_end")
	assert.Contains(t, types, "done")

	for _, event := range events {
		switch event.Type {
		case "tool_start":
			assert.Equal(t, "stress_examples", event.Name)
		case "tool_end":
			assert.NotNil(t, event.OK)
			assert.True(t, *event.OK)
			assert.NotEmpty(t, event.Content)
		case "done":
			assert.Contains(t, event.Answer, "已拿到示例")
			require.NotNil(t, event.Usage)
			assert.Equal(t, 28, event.Usage.TotalTokens)
		}
	}
}

func TestServiceExplicitAgentDispatch(t *testing.T) {
	llm := fakeLLM(t)
	toolbox := mcp.NewServer(logger.NewEmptyLogger(), "test")
	toolbox.SetRunsDir(t.TempDir())

	service := New(Settings{
		BaseURL:  llm.URL,
		APIKey:   "test-key",
		Model:    "test-model",
		MaxSteps: 4,
		Timeout:  10 * time.Second,
	}, toolbox, logger.NewEmptyLogger())

	// 点名 explore：不走主线模型，过程事件直接下发
	body := `{"role":"explore","messages":[{"role":"user","content":"看看 stress_examples 的用法"}]}`
	recorder := httptest.NewRecorder()
	service.HandleChat(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/chat", strings.NewReader(body)))

	require.Equal(t, http.StatusOK, recorder.Code)
	events := parseSSE(t, recorder.Body.String())

	types := make([]string, 0, len(events))
	for _, event := range events {
		types = append(types, event.Type)
	}
	assert.Contains(t, types, "agent_start")
	assert.Contains(t, types, "agent_step")
	assert.Contains(t, types, "agent_end")
	assert.Contains(t, types, "done")
	// 显式派发时主线不参与，不应出现普通工具卡片事件
	assert.NotContains(t, types, "tool_start")

	for _, event := range events {
		switch event.Type {
		case "agent_start":
			assert.Equal(t, "explore", event.Role)
			assert.NotEmpty(t, event.AgentID)
		case "agent_step":
			assert.Equal(t, "explore", event.Role)
			assert.NotEmpty(t, event.Kind)
		case "agent_end":
			require.NotNil(t, event.OK)
			assert.True(t, *event.OK)
			assert.Contains(t, event.Answer, "已拿到示例")
		case "done":
			assert.Contains(t, event.Answer, "已拿到示例")
		}
	}
}

// fakeTaskLLM 主线第一轮派出两个 task；子 agent 与后续调用直接给结论
func fakeTaskLLM(t *testing.T) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		writeFrame := func(payload string) {
			fmt.Fprintf(w, "data: %s\n\n", payload)
			if flusher != nil {
				flusher.Flush()
			}
		}

		// 子 agent 带角色提示词；主线拿到工具结果后也只回结论
		if strings.Contains(string(raw), "你是代码探索子 agent") || strings.Contains(string(raw), `"role":"tool"`) {
			writeFrame(`{"choices":[{"delta":{"content":"两处都看完了"}}]}`)
			writeFrame(`{"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":4,"total_tokens":14}}`)
			writeFrame(`[DONE]`)
			return
		}

		writeFrame(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"task_1","type":"function","function":{"name":"task","arguments":"{\"role\":\"explore\",\"task\":\"看 a.go\"}"}}]}}]}`)
		writeFrame(`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"task_2","type":"function","function":{"name":"task","arguments":"{\"role\":\"explore\",\"task\":\"看 b.go\"}"}}]}}]}`)
		writeFrame(`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`)
		writeFrame(`[DONE]`)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestServiceParallelTaskDispatch(t *testing.T) {
	llm := fakeTaskLLM(t)
	toolbox := mcp.NewServer(logger.NewEmptyLogger(), "test")
	toolbox.SetRunsDir(t.TempDir())

	service := New(Settings{
		BaseURL:  llm.URL,
		APIKey:   "test-key",
		Model:    "test-model",
		MaxSteps: 4,
		Timeout:  10 * time.Second,
	}, toolbox, logger.NewEmptyLogger())

	body := `{"messages":[{"role":"user","content":"并行看两处实现"}]}`
	recorder := httptest.NewRecorder()
	service.HandleChat(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/chat", strings.NewReader(body)))

	require.Equal(t, http.StatusOK, recorder.Code)
	events := parseSSE(t, recorder.Body.String())

	counts := map[string]int{}
	for _, event := range events {
		counts[event.Type]++
	}
	// 两条 task 各自展开成子 agent，两张卡片都要有开始与结束
	assert.Equal(t, 2, counts["tool_start"])
	assert.Equal(t, 2, counts["agent_start"])
	assert.Equal(t, 2, counts["agent_end"])
	assert.Equal(t, 1, counts["done"])
}

func TestServiceStatusWithoutConfig(t *testing.T) {
	service := New(Settings{Model: "deepseek-v4.1-flash"}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	assert.False(t, service.Configured())

	waiting := service.Status()
	assert.Equal(t, false, waiting["configured"])
	assert.NotEmpty(t, waiting["hint"])

	recorder := httptest.NewRecorder()
	service.HandleChat(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/chat", strings.NewReader(`{"message":"hi"}`)))
	assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
}

func TestNormalizeTurnsDropsTrailingAssistantAndOldTurns(t *testing.T) {
	turns := make([]Turn, 0, maxHistoryTurns+3)
	for i := 0; i < maxHistoryTurns+3; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		turns = append(turns, Turn{Role: role, Content: fmt.Sprintf("t%d", i)})
	}
	turns = append(turns, Turn{Role: "assistant", Content: "多余的回答"})

	out := normalizeTurns(chatRequest{Messages: turns})
	require.Len(t, out, maxHistoryTurns)
	assert.Equal(t, "user", out[len(out)-1].Role)
	assert.NotEqual(t, "多余的回答", out[len(out)-1].Content)
}

// parseSSE 解析事件流为结构体
func parseSSE(t *testing.T, raw string) []Event {
	t.Helper()
	events := make([]Event, 0, 16)

	scanner := bufio.NewScanner(strings.NewReader(raw))
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var event Event
		require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(line, "data:")), &event))
		events = append(events, event)
	}
	require.NoError(t, scanner.Err())
	return events
}

func TestCollectToolRecordPairsAndTruncates(t *testing.T) {
	records := make([]session.ToolRecord, 0, 2)
	pending := map[string]string{}
	ok := true

	collectToolRecord(&records, pending, Event{
		Type: "tool_start", ID: "a", Name: "stress_run", Arguments: strings.Repeat("x", 700),
	})
	collectToolRecord(&records, pending, Event{
		Type: "tool_end", ID: "a", Name: "stress_run", OK: &ok,
		Content: strings.Repeat("y", 1300), ElapsedMS: 30,
	})
	require.Len(t, records, 1)
	assert.Equal(t, "stress_run", records[0].Name)
	assert.True(t, records[0].OK)
	assert.True(t, records[0].Truncated)
	assert.Less(t, len([]rune(records[0].Arguments)), 700)
	assert.Less(t, len([]rune(records[0].Content)), 1300)
	assert.EqualValues(t, 30, records[0].ElapsedMS)

	// 没有 ID 的调用靠名字配对；没带 OK 视为失败
	collectToolRecord(&records, pending, Event{Type: "tool_start", Name: "shell_run", Arguments: "{}"})
	collectToolRecord(&records, pending, Event{Type: "tool_end", Name: "shell_run", Content: "boom"})
	require.Len(t, records, 2)
	assert.False(t, records[1].OK)
	assert.Equal(t, "shell_run", records[1].Name)
}

func TestHandleChatRequiresUserTurn(t *testing.T) {
	llm := fakeLLM(t)
	service := New(Settings{BaseURL: llm.URL, Model: "test-model", MaxSteps: 2, Timeout: 5 * time.Second},
		mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())

	recorder := httptest.NewRecorder()
	service.HandleChat(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/chat",
		strings.NewReader(`{"messages":[{"role":"assistant","content":"我在"}]}`)))
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
}
