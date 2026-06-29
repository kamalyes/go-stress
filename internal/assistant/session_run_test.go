/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\assistant\session_run_test.go
 * @Description: 测试 session_run.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// toolResultsOf 取消息里所有工具结果：tool_call_id → 结果文本
func toolResultsOf(messages []llmx.Message) map[string]string {
	out := make(map[string]string)
	for _, message := range messages {
		if message.Role != llmx.RoleTool {
			continue
		}
		for _, part := range message.Content {
			if result, ok := part.(llmx.ToolResultPart); ok {
				out[message.ToolCallID] = result.Result
			}
		}
	}
	return out
}

func TestSessionRunLoopWithoutModel(t *testing.T) {
	service := newScriptedService(t, Settings{}, nil)
	err := service.RunSession(context.Background(), []Turn{{Role: "user", Content: "hi"}}, func(Event) {})
	require.Error(t, err)
	assert.Equal(t, "模型未配置", err.Error())
}

// TestSessionRunLoopToolThenAnswer 第一轮调工具、第二轮给答案：ID/参数兜底、结果回填与用量累计
func TestSessionRunLoopToolThenAnswer(t *testing.T) {
	model := &scriptedModel{reply: func(index int, messages []llmx.Message) (*llmx.Response, error) {
		if index == 0 {
			// 模型没给 ID 与参数
			return toolResponse(10, llmx.ToolCallPart{Name: "stress_examples"}), nil
		}
		return textResponse("已拿到示例", 6), nil
	}}
	service := newScriptedService(t, Settings{MaxSteps: 4, Timeout: 5 * time.Second}, model)
	events, emit := collectEvents()

	err := service.RunSession(context.Background(), []Turn{{Role: "user", Content: "给我看看配置示例"}}, emit)
	require.NoError(t, err)
	require.Equal(t, 2, model.callCount())

	starts := eventsOf(*events, "tool_start")
	require.Len(t, starts, 1)
	assert.Equal(t, "stress_examples", starts[0].Name)
	assert.True(t, strings.HasPrefix(starts[0].ID, "call_"), "缺 ID 时自动编号: %s", starts[0].ID)
	assert.Equal(t, "{}", starts[0].Arguments)

	ends := eventsOf(*events, "tool_end")
	require.Len(t, ends, 1)
	require.NotNil(t, ends[0].OK)
	assert.True(t, *ends[0].OK)
	assert.NotEmpty(t, ends[0].Content)

	// 第一轮请求带工具定义；第二轮回填了同一 ID 的工具结果
	first := model.call(0)
	assert.NotEmpty(t, first.opts.Tools)
	assert.Equal(t, 5*time.Second, first.opts.Timeout)
	assert.Equal(t, llmx.RoleSystem, first.messages[0].Role)
	results := toolResultsOf(model.call(1).messages)
	require.Contains(t, results, starts[0].ID)
	assert.NotEmpty(t, results[starts[0].ID])

	done := eventsOf(*events, "done")
	require.Len(t, done, 1)
	assert.Equal(t, "已拿到示例", done[0].Answer)
	assert.Equal(t, "fake", done[0].Model)
	assert.Equal(t, 2, done[0].Steps)
	assert.Equal(t, 1, done[0].ToolCalls)
	require.NotNil(t, done[0].Usage)
	assert.Equal(t, 16, done[0].Usage.TotalTokens)
	assert.Equal(t, "已拿到示例", joinedText(*events))
}

func TestSessionRunLoopStreamsReasoning(t *testing.T) {
	model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) {
		resp := textResponse("答", 1)
		resp.Choices[0].Reasoning = "想一想"
		return resp, nil
	}}
	service := newScriptedService(t, Settings{}, model)
	events, emit := collectEvents()
	require.NoError(t, service.RunSession(context.Background(), []Turn{{Role: "user", Content: "你好"}}, emit))

	reasoning := eventsOf(*events, "reasoning")
	require.Len(t, reasoning, 1)
	assert.Equal(t, "想一想", reasoning[0].Delta)
	// 未配置步数时默认 8 步，这里一步就结束
	assert.Equal(t, 1, eventsOf(*events, "done")[0].Steps)
}

func TestSessionRunLoopModelErrors(t *testing.T) {
	cases := []struct {
		name    string
		resp    *llmx.Response
		err     error
		wantErr string
	}{
		{"模型报错", nil, errors.New("上游 502"), "上游 502"},
		{"没有候选", &llmx.Response{}, nil, "模型没有返回内容"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return tc.resp, tc.err }}
			service := newScriptedService(t, Settings{}, model)
			events, emit := collectEvents()
			err := service.RunSession(context.Background(), []Turn{{Role: "user", Content: "你好"}}, emit)
			require.Error(t, err)
			assert.Equal(t, tc.wantErr, err.Error())
			assert.Empty(t, eventsOf(*events, "done"))
		})
	}
}

func TestSessionRunLoopCancelledContext(t *testing.T) {
	model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return textResponse("x", 1), nil }}
	service := newScriptedService(t, Settings{}, model)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := service.RunSession(ctx, []Turn{{Role: "user", Content: "你好"}}, func(Event) {})
	assert.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 0, model.callCount())
}

func TestSessionRunLoopTokenLimit(t *testing.T) {
	model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) {
		return toolResponse(100, llmx.ToolCallPart{ID: "c1", Name: "stress_examples"}), nil
	}}
	service := newScriptedService(t, Settings{SessionTokenLimit: 50}, model)
	events, emit := collectEvents()
	require.NoError(t, service.RunSession(context.Background(), []Turn{{Role: "user", Content: "你好"}}, emit))

	// 超预算立即收口，不执行工具也不再请求
	assert.Equal(t, 1, model.callCount())
	assert.Empty(t, eventsOf(*events, "tool_start"))
	errs := eventsOf(*events, "error")
	require.Len(t, errs, 1)
	assert.Equal(t, "本轮 token 用量超过上限（100/50），已停止", errs[0].Message)
	done := eventsOf(*events, "done")
	require.Len(t, done, 1)
	assert.Equal(t, 1, done[0].Steps)
	assert.Equal(t, 0, done[0].ToolCalls)
	assert.Equal(t, 100, done[0].Usage.TotalTokens)
}

// TestSessionRunLoopMaxToolCalls 工具次数达上限：本轮调用全部回填「未执行」，再不带工具收尾
func TestSessionRunLoopMaxToolCalls(t *testing.T) {
	model := &scriptedModel{reply: func(index int, _ []llmx.Message) (*llmx.Response, error) {
		if index == 0 {
			return toolResponse(4,
				llmx.ToolCallPart{ID: "c1", Name: "stress_examples"},
				llmx.ToolCallPart{ID: "c2", Name: "stress_examples"},
			), nil
		}
		return textResponse("收尾结论", 6), nil
	}}
	service := newScriptedService(t, Settings{MaxToolCalls: 1}, model)
	events, emit := collectEvents()
	require.NoError(t, service.RunSession(context.Background(), []Turn{{Role: "user", Content: "你好"}}, emit))

	require.Equal(t, 2, model.callCount())
	assert.Empty(t, eventsOf(*events, "tool_start"), "达上限时这一轮不执行任何工具")

	final := model.call(1)
	assert.Empty(t, final.opts.Tools)
	assert.Equal(t, map[string]string{"c1": "未执行：本轮工具调用次数已达上限", "c2": "未执行：本轮工具调用次数已达上限"},
		toolResultsOf(final.messages))
	last := final.messages[len(final.messages)-1]
	assert.Contains(t, last.String(), "（系统提示）工具调用已达 1 次上限")

	meta := eventsOf(*events, "meta")
	require.NotEmpty(t, meta)
	assert.Contains(t, meta[len(meta)-1].Message, "工具调用已达 1 次上限")

	done := eventsOf(*events, "done")
	require.Len(t, done, 1)
	assert.Equal(t, "收尾结论", done[0].Answer)
	assert.Equal(t, 2, done[0].Steps)
	assert.Equal(t, 1, done[0].ToolCalls)
	assert.Equal(t, 10, done[0].Usage.TotalTokens)
}

func TestSessionRunLoopMaxSteps(t *testing.T) {
	model := &scriptedModel{reply: func(index int, _ []llmx.Message) (*llmx.Response, error) {
		if index < 2 {
			return toolResponse(1, llmx.ToolCallPart{Name: "stress_examples", Arguments: "{}"}), nil
		}
		return textResponse("步数用完的结论", 1), nil
	}}
	service := newScriptedService(t, Settings{MaxSteps: 2}, model)
	events, emit := collectEvents()
	require.NoError(t, service.RunSession(context.Background(), []Turn{{Role: "user", Content: "你好"}}, emit))

	require.Equal(t, 3, model.callCount())
	assert.Len(t, eventsOf(*events, "tool_end"), 2)
	assert.Contains(t, model.call(2).messages[len(model.call(2).messages)-1].String(), "工具循环已达 2 轮上限")
	done := eventsOf(*events, "done")
	require.Len(t, done, 1)
	assert.Equal(t, "步数用完的结论", done[0].Answer)
	assert.Equal(t, 3, done[0].Steps)
	assert.Equal(t, 2, done[0].ToolCalls)
	assert.Equal(t, 3, done[0].Usage.TotalTokens)
}

func TestSessionRunLoopSkillSelection(t *testing.T) {
	newModel := func() *scriptedModel {
		return &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return textResponse("ok", 1), nil }}
	}

	t.Run("按提问自动命中技能", func(t *testing.T) {
		model := newModel()
		service := newScriptedService(t, Settings{}, model)
		events, emit := collectEvents()
		require.NoError(t, service.RunSession(context.Background(), []Turn{{Role: "user", Content: "帮我压测网关"}}, emit))

		meta := eventsOf(*events, "meta")
		require.Len(t, meta, 1)
		assert.Equal(t, "service-test", meta[0].Skill)
		assert.True(t, meta[0].SkillAuto)
		assert.Contains(t, model.call(0).messages[0].String(), "## 当前技能：服务压测（/service-test）")
	})

	t.Run("显式指定技能不再自动选", func(t *testing.T) {
		model := newModel()
		service := newScriptedService(t, Settings{}, model)
		events, emit := collectEvents()
		require.NoError(t, service.RunSessionWithSkill(context.Background(),
			[]Turn{{Role: "user", Content: "帮我压测网关"}}, "report", emit))

		assert.Empty(t, eventsOf(*events, "meta"))
		system := model.call(0).messages[0].String()
		assert.Contains(t, system, "（/report）")
		assert.NotContains(t, system, "（/service-test）")
	})

	t.Run("闲聊不注入技能", func(t *testing.T) {
		model := newModel()
		service := newScriptedService(t, Settings{}, model)
		events, emit := collectEvents()
		require.NoError(t, service.RunSession(context.Background(), []Turn{{Role: "user", Content: "你好"}}, emit))
		assert.Empty(t, eventsOf(*events, "meta"))
		assert.NotContains(t, model.call(0).messages[0].String(), "## 当前技能")
	})
}

func TestSessionRunLoopSteerAndContextEvent(t *testing.T) {
	model := &scriptedModel{reply: func(_ int, messages []llmx.Message) (*llmx.Response, error) {
		if isSummaryCall(messages) {
			return textResponse("早期摘要", 1), nil
		}
		return textResponse("ok", 1), nil
	}}
	service := newScriptedService(t, Settings{}, model)
	pending := []string{"顺便看下 p99"}
	ctx := withSteerSource(context.Background(), func() []string {
		out := pending
		pending = nil
		return out
	})
	turns := makeTurns(keepRecentTurns + 3)
	events, emit := collectEvents()
	require.NoError(t, service.RunSession(ctx, turns, emit))

	// 历史被压缩时下发分层状态
	contextEvents := eventsOf(*events, "context")
	require.Len(t, contextEvents, 1)
	require.NotNil(t, contextEvents[0].Context)
	assert.Equal(t, 3, contextEvents[0].Context.CompactedTurns)

	steer := eventsOf(*events, "steer")
	require.Len(t, steer, 1)
	assert.Equal(t, "顺便看下 p99", steer[0].Message)

	// 最后一次是主请求：插话作为用户消息并入末尾
	primary := model.call(model.callCount() - 1)
	last := primary.messages[len(primary.messages)-1]
	assert.Equal(t, llmx.RoleUser, last.Role)
	assert.Equal(t, "顺便看下 p99", last.String())
}

func TestSessionRunConcludeWithoutTools(t *testing.T) {
	cases := []struct {
		name    string
		timeout time.Duration
		want    time.Duration
	}{
		{"未配置走上限", 0, concludeTimeout},
		{"超过上限截到上限", 5 * time.Minute, concludeTimeout},
		{"小于上限沿用", 7 * time.Second, 7 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return textResponse("结论", 4), nil }}
			service := newScriptedService(t, Settings{Timeout: tc.timeout}, model)
			settings, _ := service.snapshot()
			events, emit := collectEvents()
			usage := &Usage{TotalTokens: 10}

			err := service.concludeWithoutTools(context.Background(), model, settings,
				[]llmx.Message{llmx.User("q")}, emit, 3, 5, usage, "测试原因")
			require.NoError(t, err)

			call := model.call(0)
			assert.Equal(t, tc.want, call.opts.Timeout)
			assert.Empty(t, call.opts.Tools)
			require.Len(t, call.messages, 2)
			assert.True(t, strings.HasPrefix(call.messages[1].String(), "（系统提示）测试原因：不要再调用任何工具"))

			meta := eventsOf(*events, "meta")
			require.Len(t, meta, 1)
			assert.Equal(t, "测试原因，基于已获得的信息直接给出结论", meta[0].Message)
			assert.Equal(t, "结论", joinedText(*events))

			done := eventsOf(*events, "done")
			require.Len(t, done, 1)
			assert.Equal(t, "结论", done[0].Answer)
			assert.Equal(t, 4, done[0].Steps)
			assert.Equal(t, 5, done[0].ToolCalls)
			assert.Equal(t, 14, done[0].Usage.TotalTokens)
			// 调用方的累计用量同步更新
			assert.Equal(t, 14, usage.TotalTokens)
		})
	}
}

func TestSessionRunConcludeWithoutToolsFailures(t *testing.T) {
	t.Run("模型报错只发错误不发 done", func(t *testing.T) {
		model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return nil, errors.New("断了") }}
		service := newScriptedService(t, Settings{}, model)
		settings, _ := service.snapshot()
		events, emit := collectEvents()
		require.NoError(t, service.concludeWithoutTools(context.Background(), model, settings, nil, emit, 1, 1, &Usage{}, "原因"))
		errs := eventsOf(*events, "error")
		require.Len(t, errs, 1)
		assert.Equal(t, "原因，收尾回答失败：断了", errs[0].Message)
		assert.Empty(t, eventsOf(*events, "done"))
	})

	t.Run("空响应给空答案", func(t *testing.T) {
		model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return nil, nil }}
		service := newScriptedService(t, Settings{}, model)
		settings, _ := service.snapshot()
		events, emit := collectEvents()
		require.NoError(t, service.concludeWithoutTools(context.Background(), model, settings, nil, emit, 1, 0, &Usage{TotalTokens: 2}, "原因"))
		done := eventsOf(*events, "done")
		require.Len(t, done, 1)
		assert.Empty(t, done[0].Answer)
		assert.Equal(t, 2, done[0].Usage.TotalTokens)
	})
}

func TestSessionRunCollectToolResult(t *testing.T) {
	service := newScriptedService(t, Settings{}, nil)
	longText := strings.Repeat("x", maxToolOutputForModel+1)

	cases := []struct {
		name          string
		content       string
		isErr         bool
		callErr       error
		wantOK        bool
		wantClient    string
		wantTruncated bool
		wantModel     string
	}{
		{"正常输出", "结果", false, nil, true, "结果", false, "结果"},
		{"空输出兜底", "  ", false, nil, true, "（无输出）", false, "（无输出）"},
		{"工具报错", "失败原因", true, nil, false, "失败原因", false, "失败原因"},
		{"调用异常覆盖内容", "忽略", false, errors.New("连接失败"), false, "连接失败", false, "连接失败"},
		{"超出模型上限", longText, false, nil, true, longText, false,
			strings.Repeat("x", maxToolOutputForModel) + "\n…" + "\n（结果过长已截断；完整内容已展示给用户）"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := service.collectToolResult("id-1", "demo_tool", tc.content, tc.isErr, tc.callErr, 12)
			event := result.event
			assert.Equal(t, "tool_end", event.Type)
			assert.Equal(t, "id-1", event.ID)
			assert.Equal(t, "demo_tool", event.Name)
			require.NotNil(t, event.OK)
			assert.Equal(t, tc.wantOK, *event.OK)
			assert.Equal(t, tc.wantClient, event.Content)
			assert.Equal(t, tc.wantTruncated, event.Truncated)
			assert.EqualValues(t, 12, event.ElapsedMS)

			assert.Equal(t, llmx.RoleTool, result.message.Role)
			assert.Equal(t, "id-1", result.message.ToolCallID)
			assert.Equal(t, map[string]string{"id-1": tc.wantModel}, toolResultsOf([]llmx.Message{result.message}))
		})
	}

	// 超出前端上限时前端内容也截断
	huge := strings.Repeat("y", maxToolOutputForClient+5)
	result := service.collectToolResult("id-2", "demo_tool", huge, false, nil, 1)
	assert.True(t, result.event.Truncated)
	assert.Equal(t, strings.Repeat("y", maxToolOutputForClient)+"\n…", result.event.Content)
}
