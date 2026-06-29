/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\assistant\context_test.go
 * @Description: 测试 context.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scriptedCall 假模型收到的一次请求
type scriptedCall struct {
	messages []llmx.Message
	opts     *llmx.Options
}

// scriptedModel 进程内假模型：按调用序号返回预设响应，并记录每次请求
type scriptedModel struct {
	mu    sync.Mutex
	calls []scriptedCall
	reply func(index int, messages []llmx.Message) (*llmx.Response, error)
}

func (m *scriptedModel) GenerateContent(ctx context.Context, messages []llmx.Message, opts ...llmx.Option) (*llmx.Response, error) {
	return m.StreamGenerateContent(ctx, messages, nil, opts...)
}

func (m *scriptedModel) StreamGenerateContent(_ context.Context, messages []llmx.Message, stream llmx.StreamHandler, opts ...llmx.Option) (*llmx.Response, error) {
	m.mu.Lock()
	index := len(m.calls)
	m.calls = append(m.calls, scriptedCall{messages: append([]llmx.Message(nil), messages...), opts: llmx.Apply(opts...)})
	m.mu.Unlock()

	resp, err := m.reply(index, messages)
	if err == nil && resp != nil && stream != nil && len(resp.Choices) > 0 {
		choice := resp.Choices[0]
		if text := choice.Text(); text != "" || choice.Reasoning != "" {
			if streamErr := stream(&llmx.Chunk{Content: text, Reasoning: choice.Reasoning}); streamErr != nil {
				return nil, streamErr
			}
		}
	}
	return resp, err
}

// callCount 已收到的请求数
func (m *scriptedModel) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

// call 第 index 次请求
func (m *scriptedModel) call(index int) scriptedCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls[index]
}

// textResponse 纯文本响应
func textResponse(text string, totalTokens int) *llmx.Response {
	return &llmx.Response{
		Choices: []llmx.Choice{{Content: []llmx.Part{llmx.TextPart{Text: text}}}},
		Usage:   llmx.Usage{PromptTokens: totalTokens / 2, CompletionTokens: totalTokens - totalTokens/2, TotalTokens: totalTokens},
	}
}

// toolResponse 要求调用工具的响应
func toolResponse(totalTokens int, calls ...llmx.ToolCallPart) *llmx.Response {
	parts := make([]llmx.Part, 0, len(calls))
	for _, call := range calls {
		parts = append(parts, call)
	}
	return &llmx.Response{
		Choices: []llmx.Choice{{Content: parts}},
		Usage:   llmx.Usage{TotalTokens: totalTokens},
	}
}

// newScriptedService 构造只用假模型、所有落盘目录都指向临时目录的服务
func newScriptedService(t *testing.T, settings Settings, model *scriptedModel) *Service {
	t.Helper()
	t.Setenv("GO_STRESS_MEMORY", "off")
	t.Setenv("GO_STRESS_SKILLS_DIR", t.TempDir())
	t.Setenv("GO_STRESS_RESOURCES_DIR", t.TempDir())
	t.Setenv("GO_STRESS_KNOWLEDGE_DIR", t.TempDir())
	// 集群探测指向必然拒绝连接的地址，不碰本机真实 Master
	t.Setenv("GO_STRESS_MASTER_URL", "http://127.0.0.1:1")

	if settings.Model == "" {
		settings.Model = "fake"
	}
	toolbox := mcp.NewServer(logger.NewEmptyLogger(), "test")
	toolbox.SetRunsDir(t.TempDir())
	service := New(settings, toolbox, logger.NewEmptyLogger())
	service.sessions = session.NewStore(t.TempDir())
	if model != nil {
		service.mu.Lock()
		service.model = model
		service.mu.Unlock()
	}
	return service
}

// isSummaryCall 是否是历史摘要请求
func isSummaryCall(messages []llmx.Message) bool {
	return len(messages) > 0 && strings.Contains(messages[0].String(), "压缩成不超过 200 字")
}

// makeTurns 生成 n 轮一问一答交替的历史
func makeTurns(n int) []Turn {
	turns := make([]Turn, 0, n)
	for index := 0; index < n; index++ {
		if index%2 == 0 {
			turns = append(turns, Turn{Role: "user", Content: fmt.Sprintf("问题 %d", index)})
		} else {
			turns = append(turns, Turn{Role: "assistant", Content: fmt.Sprintf("回答 %d", index)})
		}
	}
	return turns
}

func TestContextBuildMessagesShortHistory(t *testing.T) {
	model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return nil, errors.New("不应调用") }}
	service := newScriptedService(t, Settings{}, model)
	settings, chat := service.snapshot()

	turns := []Turn{
		{Role: "user", Content: "第一问"},
		{Role: "assistant", Content: "第一答"},
		{Role: "user", Content: "第二问"},
	}
	messages, err := service.buildMessages(context.Background(), settings, chat, "系统", turns)
	require.NoError(t, err)
	// system + 索引 + 3 条原文，不压缩、不调模型
	require.Len(t, messages, 5)
	assert.Equal(t, "系统", messages[0].String())
	assert.Equal(t, "【会话索引】\n- 第一问\n- 第二问", messages[1].String())
	assert.Equal(t, llmx.RoleUser, messages[2].Role)
	assert.Equal(t, llmx.RoleAssistant, messages[3].Role)
	assert.Equal(t, "第一答", messages[3].String())
	assert.Equal(t, 0, model.callCount())

	// 只有助手轮次时没有索引层
	messages, err = service.buildMessages(context.Background(), settings, chat, "系统", []Turn{{Role: "assistant", Content: "hi"}})
	require.NoError(t, err)
	require.Len(t, messages, 2)
}

func TestContextBuildMessagesSummaryFailureFallbacks(t *testing.T) {
	model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return nil, errors.New("模型挂了") }}
	service := newScriptedService(t, Settings{}, model)
	settings, chat := service.snapshot()
	turns := makeTurns(keepRecentTurns + 2)

	// 摘要失败且无落盘摘要：退化为「已省略」
	messages, err := service.buildMessages(context.Background(), settings, chat, "系统", turns)
	require.NoError(t, err)
	require.Len(t, messages, 3+keepRecentTurns)
	assert.Equal(t, "【更早的 2 条对话因篇幅已省略】", messages[2].String())
	assert.Equal(t, "问题 2", messages[3].String())

	// 有落盘摘要（无指纹）时用落盘摘要续接
	sess, err := service.sessions.Create("续接")
	require.NoError(t, err)
	require.NoError(t, service.sessions.SetSummary(sess.ID, &session.ContextSummary{Text: "落盘摘要"}))
	ctx := withSessionID(context.Background(), sess.ID)
	messages, err = service.buildMessages(ctx, settings, chat, "系统", turns)
	require.NoError(t, err)
	assert.Equal(t, "【更早的对话摘要】\n落盘摘要", messages[2].String())
}

func TestContextBuildMessagesWithReference(t *testing.T) {
	service := newScriptedService(t, Settings{}, &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return nil, nil }})
	settings, chat := service.snapshot()
	ref, err := service.sessions.Create("上次排查")
	require.NoError(t, err)
	_, err = service.sessions.Append(ref.ID, session.Turn{Role: "user", Content: "旧问题"})
	require.NoError(t, err)

	messages, err := service.buildMessages(context.Background(), settings, chat, "系统",
		[]Turn{{Role: "user", Content: "接着 @session:" + ref.ID + " 说"}})
	require.NoError(t, err)
	require.Len(t, messages, 4)
	assert.Contains(t, messages[1].String(), "【引用会话 "+ref.ID+"】上次排查")
	assert.Contains(t, messages[2].String(), "【会话索引】")
}

func TestContextBuildContextIndex(t *testing.T) {
	assert.Empty(t, buildContextIndex(nil))

	turns := []Turn{
		{Role: "assistant", Content: "助手不进索引"},
		{Role: "user", Content: "  "},
		{Role: "user", Content: "多行\n提问"},
		{Role: "user", Content: strings.Repeat("长", 70)},
		{Role: "user", Content: "回车\r\n\t制表"},
	}
	index := buildContextIndex(turns)
	require.Len(t, index, 3)
	assert.Equal(t, "多行 提问", index[0])
	assert.Equal(t, strings.Repeat("长", 60)+"…", index[1])
	assert.Equal(t, "回车 制表", index[2])
	for _, line := range index {
		assert.NotContains(t, line, "\n")
	}

	// 最多 8 条
	many := make([]Turn, 0, 12)
	for i := 0; i < 12; i++ {
		many = append(many, Turn{Role: "user", Content: fmt.Sprintf("q%d", i)})
	}
	index = buildContextIndex(many)
	require.Len(t, index, 8)
	assert.Equal(t, "q0", index[0])
	assert.Equal(t, "q7", index[7])
}

// TestContextIndexBlockKeepsListShape 超长条目截断后，拼出的索引块每行仍是一条列表项
func TestContextIndexBlockKeepsListShape(t *testing.T) {
	index := buildContextIndex([]Turn{
		{Role: "user", Content: strings.Repeat("长", 70)},
		{Role: "user", Content: "短问题"},
	})
	block := "- " + strings.Join(index, "\n- ")
	lines := strings.Split(block, "\n")
	require.Len(t, lines, 2)
	for _, line := range lines {
		assert.True(t, strings.HasPrefix(line, "- "), line)
	}
}

func TestContextContextInfo(t *testing.T) {
	service := newScriptedService(t, Settings{}, nil)

	short := makeTurns(4)
	info := service.contextInfo(context.Background(), short)
	assert.Equal(t, ContextInfo{TotalTurns: 4, RawTurns: 4, Index: []string{"问题 0", "问题 2"}}, info)

	long := makeTurns(keepRecentTurns + 4)
	info = service.contextInfo(context.Background(), long)
	assert.Equal(t, keepRecentTurns+4, info.TotalTurns)
	assert.Equal(t, keepRecentTurns, info.RawTurns)
	assert.Equal(t, 4, info.CompactedTurns)
	assert.False(t, info.Summarized)

	// 有落盘摘要时带上摘要，索引以落盘为准
	sess, err := service.sessions.Create("info")
	require.NoError(t, err)
	require.NoError(t, service.sessions.SetSummary(sess.ID, &session.ContextSummary{Text: "摘要正文", Index: []string{"落盘索引"}}))
	info = service.contextInfo(withSessionID(context.Background(), sess.ID), long)
	assert.True(t, info.Summarized)
	assert.Equal(t, "摘要正文", info.Summary)
	assert.Equal(t, []string{"落盘索引"}, info.Index)

	// 落盘摘要没有索引时保留现算的索引
	require.NoError(t, service.sessions.SetSummary(sess.ID, &session.ContextSummary{Text: "只有正文"}))
	info = service.contextInfo(withSessionID(context.Background(), sess.ID), long)
	assert.Equal(t, buildContextIndex(long), info.Index)
}

func TestContextPersistedSummary(t *testing.T) {
	service := newScriptedService(t, Settings{}, nil)
	older := makeTurns(3)
	sess, err := service.sessions.Create("p")
	require.NoError(t, err)
	ctx := withSessionID(context.Background(), sess.ID)

	assert.Empty(t, service.persistedSummary(context.Background(), older), "无会话 ID")
	assert.Empty(t, service.persistedSummary(ctx, older), "无摘要")

	cases := []struct {
		name    string
		summary session.ContextSummary
		want    string
	}{
		{"指纹不一致", session.ContextSummary{Key: "other", Text: "x"}, ""},
		{"指纹一致", session.ContextSummary{Key: summaryKey(older), Text: "命中"}, "命中"},
		{"无指纹也可用", session.ContextSummary{Text: "无指纹"}, "无指纹"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := tc.summary
			require.NoError(t, service.sessions.SetSummary(sess.ID, &summary))
			assert.Equal(t, tc.want, service.persistedSummary(ctx, older))
		})
	}
}

func TestContextReferencedSessionBlock(t *testing.T) {
	assert.Empty(t, (&Service{}).referencedSessionBlock([]Turn{{Role: "user", Content: "@session:abcdef"}}), "无会话存储")

	service := newScriptedService(t, Settings{}, nil)
	assert.Empty(t, service.referencedSessionBlock(nil))
	assert.Empty(t, service.referencedSessionBlock([]Turn{{Role: "user", Content: "没有引用"}}))
	assert.Empty(t, service.referencedSessionBlock([]Turn{{Role: "user", Content: "@session:abc"}}), "ID 太短不算引用")

	ref, err := service.sessions.Create("历史会话")
	require.NoError(t, err)
	turns := make([]session.Turn, 0, 22)
	for i := 0; i < 22; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		content := fmt.Sprintf("第%02d轮", i)
		if i == 21 {
			content = strings.Repeat("长", 450)
		}
		turns = append(turns, session.Turn{Role: role, Content: content})
	}
	_, err = service.sessions.Append(ref.ID, turns...)
	require.NoError(t, err)

	// 重复引用去重，不存在的会话跳过；只看最后一条用户输入
	block := service.referencedSessionBlock([]Turn{
		{Role: "user", Content: "@session:" + ref.ID},
		{Role: "assistant", Content: "好"},
		{Role: "user", Content: "看 @session:" + ref.ID + " 和 @session:" + ref.ID + " 以及 @session:deadbeef00"},
	})
	assert.True(t, strings.HasPrefix(block, "【引用会话 "+ref.ID+"】历史会话\n"))
	assert.Equal(t, 1, strings.Count(block, "【引用会话"))
	// 只取最近 20 轮
	assert.NotContains(t, block, "第00轮")
	assert.NotContains(t, block, "第01轮")
	assert.Contains(t, block, "用户：第02轮")
	assert.Contains(t, block, "助手：第03轮")
	// 每轮截断到 400 字
	assert.Contains(t, block, "助手："+strings.Repeat("长", 400)+"\n…")
	assert.NotContains(t, block, strings.Repeat("长", 401))
}

func TestContextSummarize(t *testing.T) {
	turns := makeTurns(4)

	t.Run("空历史不调模型", func(t *testing.T) {
		model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return textResponse("x", 1), nil }}
		service := newScriptedService(t, Settings{}, model)
		settings, _ := service.snapshot()
		assert.Empty(t, service.summarize(context.Background(), settings, model, nil))
		assert.Equal(t, 0, model.callCount())
	})

	t.Run("成功后缓存并落盘", func(t *testing.T) {
		model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) {
			return textResponse("  摘要结果  ", 10), nil
		}}
		service := newScriptedService(t, Settings{Timeout: 5 * time.Second}, model)
		settings, _ := service.snapshot()
		sess, err := service.sessions.Create("s")
		require.NoError(t, err)
		ctx := withSessionID(context.Background(), sess.ID)

		assert.Equal(t, "摘要结果", service.summarize(ctx, settings, model, turns))
		assert.Equal(t, "摘要结果", service.summarize(ctx, settings, model, turns))
		require.Equal(t, 1, model.callCount(), "同一段历史只调一次模型")

		call := model.call(0)
		require.Len(t, call.messages, 2)
		assert.Contains(t, call.messages[1].String(), "用户：问题 0\n助手：回答 1\n")
		assert.Equal(t, 5*time.Second, call.opts.Timeout)
		assert.Zero(t, call.opts.Temperature)
		assert.Empty(t, call.opts.Tools)

		persisted := service.sessions.GetSummary(sess.ID)
		require.NotNil(t, persisted)
		assert.Equal(t, summaryKey(turns), persisted.Key)
		assert.Equal(t, "摘要结果", persisted.Text)
		assert.Equal(t, []string{"问题 0", "问题 2"}, persisted.Index)
		assert.Equal(t, len(turns), persisted.CoveredTurns)
	})

	t.Run("指纹一致的落盘摘要直接复用", func(t *testing.T) {
		model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return textResponse("新摘要", 1), nil }}
		service := newScriptedService(t, Settings{}, model)
		settings, _ := service.snapshot()
		sess, err := service.sessions.Create("s")
		require.NoError(t, err)
		require.NoError(t, service.sessions.SetSummary(sess.ID, &session.ContextSummary{Key: summaryKey(turns), Text: "旧摘要"}))

		assert.Equal(t, "旧摘要", service.summarize(withSessionID(context.Background(), sess.ID), settings, model, turns))
		assert.Equal(t, 0, model.callCount())
		// 复用结果也进内存缓存
		assert.Equal(t, "旧摘要", service.summarize(context.Background(), settings, model, turns))
		assert.Equal(t, 0, model.callCount())
	})

	t.Run("模型失败或空文本返回空", func(t *testing.T) {
		cases := []struct {
			name string
			resp *llmx.Response
			err  error
		}{
			{"错误", nil, errors.New("boom")},
			{"空响应", nil, nil},
			{"无候选", &llmx.Response{}, nil},
			{"空白文本", textResponse("   ", 1), nil},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return tc.resp, tc.err }}
				service := newScriptedService(t, Settings{}, model)
				settings, _ := service.snapshot()
				assert.Empty(t, service.summarize(context.Background(), settings, model, turns))
			})
		}
	})

	t.Run("超时上限与摘要截断", func(t *testing.T) {
		cases := []struct {
			name    string
			timeout time.Duration
			want    time.Duration
		}{
			{"未配置", 0, 30 * time.Second},
			{"超过上限", time.Minute, 30 * time.Second},
			{"正常", 10 * time.Second, 10 * time.Second},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) {
					return textResponse(strings.Repeat("摘", maxSummaryRunes+10), 1), nil
				}}
				service := newScriptedService(t, Settings{Timeout: tc.timeout}, model)
				settings, _ := service.snapshot()
				got := service.summarize(context.Background(), settings, model, turns)
				assert.Equal(t, strings.Repeat("摘", maxSummaryRunes)+"\n…", got)
				assert.Equal(t, tc.want, model.call(0).opts.Timeout)
			})
		}
	})
}

func TestContextSummaryKey(t *testing.T) {
	base := []Turn{{Role: "user", Content: "a"}, {Role: "assistant", Content: "b"}}
	assert.Equal(t, summaryKey(base), summaryKey([]Turn{{Role: "user", Content: "a"}, {Role: "assistant", Content: "b"}}))
	assert.NotEmpty(t, summaryKey(nil))

	cases := []struct {
		name  string
		other []Turn
	}{
		{"内容不同", []Turn{{Role: "user", Content: "a"}, {Role: "assistant", Content: "c"}}},
		{"角色不同", []Turn{{Role: "assistant", Content: "a"}, {Role: "assistant", Content: "b"}}},
		{"顺序不同", []Turn{{Role: "assistant", Content: "b"}, {Role: "user", Content: "a"}}},
		{"分隔边界不同", []Turn{{Role: "user", Content: "ab"}, {Role: "assistant", Content: ""}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.NotEqual(t, summaryKey(base), summaryKey(tc.other))
		})
	}
}

func TestContextLastUserInput(t *testing.T) {
	cases := []struct {
		name  string
		turns []Turn
		want  string
	}{
		{"空", nil, ""},
		{"只有助手", []Turn{{Role: "assistant", Content: "a"}}, ""},
		{"取最后一条用户", []Turn{{Role: "user", Content: "1"}, {Role: "user", Content: "2"}, {Role: "assistant", Content: "a"}}, "2"},
		{"非助手角色都算用户", []Turn{{Role: "user", Content: "1"}, {Role: "", Content: "空角色"}}, "空角色"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, lastUserInput(tc.turns))
		})
	}
}

// collectEvents 收集事件的 emit
func collectEvents() (*[]Event, func(Event)) {
	var mu sync.Mutex
	events := make([]Event, 0, 16)
	return &events, func(event Event) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, event)
	}
}

// eventsOf 按类型筛选事件
func eventsOf(events []Event, kind string) []Event {
	out := make([]Event, 0, len(events))
	for _, event := range events {
		if event.Type == kind {
			out = append(out, event)
		}
	}
	return out
}

// joinedText 拼接所有 text 增量
func joinedText(events []Event) string {
	var b strings.Builder
	for _, event := range eventsOf(events, "text") {
		b.WriteString(event.Delta)
	}
	return b.String()
}

func TestContextRunDirectWithoutSummary(t *testing.T) {
	model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return nil, errors.New("不应调用") }}
	service := newScriptedService(t, Settings{}, model)
	settings, chat := service.snapshot()
	events, emit := collectEvents()

	route := Route{Tool: "no_such_tool", Arguments: "  "}
	err := service.runDirect(context.Background(), settings, chat, "系统", []Turn{{Role: "user", Content: "q"}}, route, emit)
	require.NoError(t, err)
	assert.Equal(t, 0, model.callCount())

	starts := eventsOf(*events, "tool_start")
	require.Len(t, starts, 1)
	assert.Equal(t, "direct_no_such_tool", starts[0].ID)
	assert.Equal(t, "{}", starts[0].Arguments, "空参数归一成 {}")

	ends := eventsOf(*events, "tool_end")
	require.Len(t, ends, 1)
	require.NotNil(t, ends[0].OK)
	assert.False(t, *ends[0].OK)
	assert.True(t, ends[0].Direct)
	assert.Equal(t, "未知工具: no_such_tool", ends[0].Content)

	assert.Equal(t, formatDirectContent("未知工具: no_such_tool"), joinedText(*events))

	done := eventsOf(*events, "done")
	require.Len(t, done, 1)
	assert.True(t, done[0].Direct)
	assert.Equal(t, 1, done[0].Steps)
	assert.Equal(t, 1, done[0].ToolCalls)
	assert.Equal(t, "未知工具: no_such_tool", done[0].Answer)
	assert.Nil(t, done[0].Usage)
}

func TestContextRunDirectWithSummary(t *testing.T) {
	cases := []struct {
		name       string
		resp       *llmx.Response
		err        error
		wantAnswer string
		wantError  bool
		wantUsage  int
	}{
		{"模型补结论", textResponse(" 结论：工具不存在 ", 7), nil, "结论：工具不存在", false, 7},
		{"模型空文本回退工具结果", textResponse("  ", 3), nil, "未知工具: no_such_tool", false, 3},
		{"模型失败", nil, errors.New("超时"), "未知工具: no_such_tool", true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := &scriptedModel{reply: func(int, []llmx.Message) (*llmx.Response, error) { return tc.resp, tc.err }}
			service := newScriptedService(t, Settings{DirectSummary: true, Timeout: 3 * time.Second}, model)
			settings, chat := service.snapshot()
			events, emit := collectEvents()

			err := service.runDirect(context.Background(), settings, chat, "系统",
				[]Turn{{Role: "user", Content: "q"}}, Route{Tool: "no_such_tool", Arguments: `{"a":1}`}, emit)
			require.NoError(t, err)
			require.Equal(t, 1, model.callCount())

			call := model.call(0)
			assert.Empty(t, call.opts.Tools, "补结论时不带工具")
			assert.Equal(t, 3*time.Second, call.opts.Timeout)
			last := call.messages[len(call.messages)-1]
			assert.Equal(t, llmx.RoleUser, last.Role)
			assert.Contains(t, last.String(), "我已经直接调用了工具 no_such_tool")
			assert.Equal(t, `{"a":1}`, eventsOf(*events, "tool_start")[0].Arguments)

			errs := eventsOf(*events, "error")
			if tc.wantError {
				require.Len(t, errs, 1)
				assert.Equal(t, "补充结论失败：超时", errs[0].Message)
			} else {
				assert.Empty(t, errs)
			}

			done := eventsOf(*events, "done")
			require.Len(t, done, 1)
			assert.Equal(t, tc.wantAnswer, done[0].Answer)
			assert.Equal(t, "fake", done[0].Model)
			assert.False(t, done[0].Direct)
			if tc.wantUsage > 0 {
				require.NotNil(t, done[0].Usage)
				assert.Equal(t, tc.wantUsage, done[0].Usage.TotalTokens)
			} else {
				assert.Nil(t, done[0].Usage)
			}
		})
	}
}

func TestContextSplitRunes(t *testing.T) {
	cases := []struct {
		name string
		text string
		size int
		want []string
	}{
		{"空文本", "", 3, []string{""}},
		{"非法块大小", "abc", 0, []string{"abc"}},
		{"负块大小", "abc", -1, []string{"abc"}},
		{"整除", "abcd", 2, []string{"ab", "cd"}},
		{"有余数", "abcde", 2, []string{"ab", "cd", "e"}},
		{"块比文本大", "ab", 10, []string{"ab"}},
		{"按字符切中文", "压测网关", 3, []string{"压测网", "关"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, splitRunes(tc.text, tc.size))
		})
	}
}

func TestContextToolNames(t *testing.T) {
	service := newScriptedService(t, Settings{}, nil)
	names := service.toolNames()
	specs := service.tools.Specs()
	require.Len(t, names, len(specs))
	for index, spec := range specs {
		assert.Equal(t, spec.Name, names[index])
	}
	assert.Contains(t, names, "stress_examples")
}
