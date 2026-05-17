/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:00:00
 * @FilePath: \go-stress\assistant\agent\runner_test.go
 * @Description: 子 agent 执行器测试：工具白名单、步数上限、结果回填与角色注册
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package agent

import (
	"context"
	"encoding/json"
	"testing"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeModel 按脚本依次返回响应，并记录每次请求
type fakeModel struct {
	responses []*llmx.Response
	index     int
	toolNames [][]string
}

func (m *fakeModel) GenerateContent(_ context.Context, _ []llmx.Message, opts ...llmx.Option) (*llmx.Response, error) {
	options := llmx.Apply(opts...)
	names := make([]string, 0, len(options.Tools))
	for _, def := range options.Tools {
		names = append(names, def.Name)
	}
	m.toolNames = append(m.toolNames, names)

	index := m.index
	if index >= len(m.responses) {
		index = len(m.responses) - 1
	}
	m.index++
	return m.responses[index], nil
}

// fakeTools 记录被调用的工具
type fakeTools struct {
	specs []mcp.ToolSpec
	calls []string
}

func (t *fakeTools) Specs() []mcp.ToolSpec { return t.specs }

func (t *fakeTools) CallTool(_ context.Context, name string, args json.RawMessage) (string, bool, error) {
	t.calls = append(t.calls, name)
	return "ok:" + name + ":" + string(args), false, nil
}

func textResponse(text string) *llmx.Response {
	return &llmx.Response{Choices: []llmx.Choice{{
		Content: []llmx.Part{llmx.TextPart{Text: text}},
	}}}
}

func callResponse(name string) *llmx.Response {
	return &llmx.Response{Choices: []llmx.Choice{{
		Content: []llmx.Part{llmx.ToolCallPart{ID: "call-1", Name: name, Arguments: `{"path":"a.go"}`}},
	}}}
}

func newTestTools() *fakeTools {
	return &fakeTools{specs: []mcp.ToolSpec{
		{Name: "workspace_read", Description: "读文件"},
		{Name: "workspace_write", Description: "写文件"},
		{Name: "task", Description: "派生子 agent"},
	}}
}

func TestRunExecutesToolThenAnswers(t *testing.T) {
	model := &fakeModel{responses: []*llmx.Response{callResponse("workspace_read"), textResponse("读完了")}}
	tools := newTestTools()

	runner := NewRunner(1)
	result := runner.Run(context.Background(), Request{
		Role:  Role{Name: "explore", SystemPrompt: "只读", Tools: []string{"workspace_read"}, MaxSteps: 5},
		Task:  "看看 a.go",
		Model: model,
		Tools: tools,
	})

	require.Empty(t, result.Error)
	assert.Equal(t, "读完了", result.Answer)
	assert.Equal(t, 1, result.ToolCalls)
	assert.Equal(t, []string{"workspace_read"}, tools.calls)
	// task 自身必须被排除，白名单外的工具不出现
	require.NotEmpty(t, model.toolNames)
	assert.Equal(t, []string{"workspace_read"}, model.toolNames[0])
}

func TestRunStopsAtMaxSteps(t *testing.T) {
	model := &fakeModel{responses: []*llmx.Response{callResponse("workspace_read")}}
	runner := NewRunner(1)

	result := runner.Run(context.Background(), Request{
		Role:     Role{Name: "explore", SystemPrompt: "只读", MaxSteps: 2},
		Task:     "一直读",
		Model:    model,
		Tools:    newTestTools(),
		MaxSteps: 2,
	})

	assert.Equal(t, 2, result.Steps)
	assert.Equal(t, 2, result.ToolCalls)
	assert.Contains(t, result.Error, "步上限")
}

func TestRunCompressesContextAndContinues(t *testing.T) {
	model := &fakeModel{responses: []*llmx.Response{
		callResponse("workspace_read"),
		textResponse("进展：已读 a.go，还差 b.go"),
		textResponse("完成：a.go 已读，b.go 不存在"),
	}}
	runner := NewRunner(1)

	result := runner.Run(context.Background(), Request{
		Role:     Role{Name: "explore", SystemPrompt: "只读", MaxSteps: 1},
		Task:     "读 a 再读 b",
		Model:    model,
		Tools:    newTestTools(),
		MaxSteps: 1,
	})

	assert.Empty(t, result.Error)
	// 超出原预算后压缩上下文续跑，步数继续累加
	assert.Equal(t, 2, result.Steps)
	assert.Contains(t, result.Answer, "完成")
	require.Len(t, model.toolNames, 3)
	// 中间那次是压缩调用，不能带工具
	assert.Empty(t, model.toolNames[1])
}

func TestRunRejectsEmptyTask(t *testing.T) {
	runner := NewRunner(1)
	result := runner.Run(context.Background(), Request{
		Role:  Role{Name: "explore"},
		Model: &fakeModel{responses: []*llmx.Response{textResponse("x")}},
		Tools: newTestTools(),
	})
	assert.Contains(t, result.Error, "task 不能为空")
}

func TestRunTracesSteps(t *testing.T) {
	model := &fakeModel{responses: []*llmx.Response{callResponse("workspace_read"), textResponse("读完了")}}
	var kinds []string
	var seqs []int

	result := NewRunner(1).Run(context.Background(), Request{
		AgentID: "call-1",
		Role:    Role{Name: "explore", SystemPrompt: "只读", Tools: []string{"workspace_read"}, MaxSteps: 5},
		Task:    "看看 a.go",
		Model:   model,
		Tools:   newTestTools(),
		Trace: func(event TraceEvent) {
			kinds = append(kinds, event.Kind+"/"+event.Status)
			seqs = append(seqs, event.Seq)
			assert.Equal(t, "call-1", event.AgentID)
			assert.Equal(t, "explore", event.Role)
		},
	})

	require.Empty(t, result.Error)
	// 开始 → 决策 → 工具开始/结束 → 结束，顺序固定，前端据此拼时间线
	assert.Equal(t, []string{"start/", "model/end", "tool/start", "tool/end", "end/"}, kinds)
	for index, seq := range seqs {
		assert.Equal(t, index+1, seq)
	}
}

func TestRegistryHasBuiltinRoles(t *testing.T) {
	registry := NewRegistry()
	for _, name := range []string{"explore", "coder", "reviewer", "ops"} {
		role, ok := registry.Get(name)
		assert.True(t, ok, name)
		assert.NotEmpty(t, role.SystemPrompt)
		assert.NotEmpty(t, role.Tools)
	}
}
