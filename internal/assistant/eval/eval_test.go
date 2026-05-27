/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\eval\eval_test.go
 * @Description: 评测集测试：场景库完整性、断言打分、工具循环、存储与 A/B 对比
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package eval

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeModel struct {
	responses []*llmx.Response
	index     int
}

func (m *fakeModel) GenerateContent(_ context.Context, _ []llmx.Message, _ ...llmx.Option) (*llmx.Response, error) {
	index := m.index
	if index >= len(m.responses) {
		index = len(m.responses) - 1
	}
	m.index++
	return m.responses[index], nil
}

func textResp(text string) *llmx.Response {
	return &llmx.Response{Choices: []llmx.Choice{{Content: []llmx.Part{llmx.TextPart{Text: text}}}}}
}

type fakeTools struct {
	calls []string
}

func (t *fakeTools) Specs() []mcp.ToolSpec {
	return []mcp.ToolSpec{{Name: "stress_validate_config", Description: "校验配置"}}
}

func (t *fakeTools) CallTool(_ context.Context, name string, _ json.RawMessage) (string, bool, error) {
	t.calls = append(t.calls, name)
	return `{"ok":true}`, false, nil
}

func TestBuiltinScenariosCoverAllCategories(t *testing.T) {
	scenarios := BuiltinScenarios()
	require.GreaterOrEqual(t, len(scenarios), 6)
	categories := map[string]bool{}
	for _, scenario := range scenarios {
		categories[scenario.Category] = true
		assert.NotEmpty(t, scenario.ID)
		assert.NotEmpty(t, scenario.Prompt)
		assert.NotEmpty(t, scenario.Assertions)
		assert.Greater(t, scenario.MaxScore, 0)
		assert.Equal(t, scenario.MaxScore, scenario.Threshold)
	}
	for _, want := range []string{
		"config_gen", "dependency_repair", "failure_attribution",
		"report_read", "script_writing", "knowledge_qa",
	} {
		assert.True(t, categories[want], "缺少分类 %s", want)
	}
}

func TestRunnerScoresPassAndFail(t *testing.T) {
	scenario := Scenario{
		ID:       "demo",
		Name:     "示例",
		Category: "demo",
		Prompt:   "回答",
		Assertions: []Assertion{
			{Kind: AssertContains, Values: []string{"p95"}, Required: true, Weight: 2},
			{Kind: AssertNotContains, Values: []string{"不确定"}, Weight: 1},
		},
	}
	runner := &Runner{Model: &fakeModel{responses: []*llmx.Response{textResp("p95 达标，结论明确")}}}
	run, err := runner.Run(context.Background(), Options{Scenarios: []Scenario{scenario}, Model: "fake"})
	require.NoError(t, err)
	require.Len(t, run.Results, 1)
	assert.True(t, run.Results[0].Passed)
	assert.Equal(t, 3, run.Results[0].Score)
	assert.Equal(t, 3, run.MaxScore)
	assert.Equal(t, 100.0, run.PassRate)

	failRunner := &Runner{Model: &fakeModel{responses: []*llmx.Response{textResp("我不确定")}}}
	failRun, err := failRunner.Run(context.Background(), Options{Scenarios: []Scenario{scenario}})
	require.NoError(t, err)
	assert.False(t, failRun.Results[0].Passed)
	assert.Equal(t, 0, failRun.Results[0].Score)
	assert.Equal(t, 0.0, failRun.PassRate)
}

func TestRunnerExecutesToolLoop(t *testing.T) {
	tools := &fakeTools{}
	scenario := Scenario{
		ID:       "tool-demo",
		Name:     "工具场景",
		Category: "demo",
		Prompt:   "先校验配置",
		Assertions: []Assertion{
			{Kind: AssertToolUsed, Values: []string{"stress_validate_config"}, Required: true},
			{Kind: AssertContains, Values: []string{"通过"}, Required: true},
		},
	}
	model := &fakeModel{responses: []*llmx.Response{
		{Choices: []llmx.Choice{{Content: []llmx.Part{llmx.ToolCallPart{
			ID: "c1", Name: "stress_validate_config", Arguments: `{"config":"x"}`,
		}}}}},
		textResp("校验通过"),
	}}
	runner := &Runner{Model: model, Tools: tools}
	run, err := runner.Run(context.Background(), Options{Scenarios: []Scenario{scenario}})
	require.NoError(t, err)
	require.Len(t, tools.calls, 1)
	assert.Equal(t, "stress_validate_config", tools.calls[0])
	assert.True(t, run.Results[0].Passed)
	assert.Equal(t, 2, run.Results[0].Steps)
	assert.Equal(t, []string{"stress_validate_config"}, run.Results[0].Tools)
}

func TestRunnerCategoryFilterAndErrors(t *testing.T) {
	runner := &Runner{Model: &fakeModel{responses: []*llmx.Response{textResp("ok")}}}
	run, err := runner.Run(context.Background(), Options{Category: "knowledge_qa"})
	require.NoError(t, err)
	require.Len(t, run.Results, 1)
	assert.Equal(t, "knowledge_qa", run.Results[0].Category)

	_, err = runner.Run(context.Background(), Options{Category: "not-exists"})
	require.ErrorContains(t, err, "没有匹配")

	_, err = (&Runner{}).Run(context.Background(), Options{})
	require.ErrorContains(t, err, "缺少模型")
}

func TestAssertionKinds(t *testing.T) {
	scenario := Scenario{
		ID: "asserts", Prompt: "x",
		Assertions: []Assertion{
			{Kind: AssertRegex, Pattern: `p95\s*<\s*300`, Required: true},
			{Kind: AssertMinLength, Min: 10},
			{Kind: AssertJSONValid},
		},
	}
	scenario.Finalize()
	results := evaluateAssertions(scenario, `结论 p95 < 300，数据 {"a":1}`, nil)
	require.Len(t, results, 3)
	assert.True(t, results[0].Passed)
	assert.True(t, results[1].Passed)
	assert.True(t, results[2].Passed)
	bad := evaluateAssertions(scenario, "短", nil)
	assert.False(t, bad[0].Passed)
	assert.False(t, bad[1].Passed)
	assert.False(t, bad[2].Passed)
}

func TestStoreSaveGetList(t *testing.T) {
	store := NewStore(t.TempDir())
	now := time.Now()
	first := &Run{ID: "eval_a", CreatedAt: now.Add(-time.Hour), Model: "m1", Total: 1, Passed: 1, PassRate: 100}
	second := &Run{ID: "eval_b", CreatedAt: now, Model: "m2", Total: 1, Passed: 0, PassRate: 0}
	require.NoError(t, store.Save(first))
	require.NoError(t, store.Save(second))

	loaded, err := store.Get("eval_a")
	require.NoError(t, err)
	assert.Equal(t, "m1", loaded.Model)

	latest := store.Latest()
	require.NotNil(t, latest)
	assert.Equal(t, "eval_b", latest.ID)

	runs, err := store.List(1)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, "eval_b", runs[0].ID)

	_, err = store.Get("../etc/passwd")
	require.ErrorContains(t, err, "非法评测 ID")
	require.ErrorContains(t, store.Save(&Run{}), "缺少 ID")
}

func TestCompareAndRenderMarkdown(t *testing.T) {
	baseline := &Run{
		ID: "base", Model: "m1", PromptVersion: "p1", ToolSetVersion: "t1",
		TotalScore: 5, MaxScore: 6, Passed: 1, Total: 2, PassRate: 50,
		Results: []ScenarioResult{
			{ID: "a", Name: "场景A", Category: "c", Score: 3, MaxScore: 3, Passed: true},
			{ID: "b", Name: "场景B", Category: "c", Score: 2, MaxScore: 3, Passed: false},
		},
	}
	candidate := &Run{
		ID: "cand", Model: "m2", PromptVersion: "p2", ToolSetVersion: "t1",
		TotalScore: 5, MaxScore: 6, Passed: 1, Total: 2, PassRate: 50,
		Results: []ScenarioResult{
			{ID: "a", Name: "场景A", Category: "c", Score: 2, MaxScore: 3, Passed: false},
			{ID: "b", Name: "场景B", Category: "c", Score: 3, MaxScore: 3, Passed: true},
		},
	}
	comparison := Compare(baseline, candidate)
	assert.True(t, comparison.PromptChanged)
	assert.False(t, comparison.ToolsChanged)
	assert.Equal(t, []string{"a"}, comparison.Regressions)
	assert.Equal(t, []string{"b"}, comparison.Improvements)
	assert.Equal(t, 0, comparison.ScoreDelta)

	markdown := comparison.RenderMarkdown()
	assert.Contains(t, markdown, "存在回归")
	assert.Contains(t, markdown, "回归场景：a")
	assert.Contains(t, markdown, "| 场景A (a)")
	assert.Contains(t, markdown, "提示词有变更")
}

func TestCompareAddedAndRemovedScenarios(t *testing.T) {
	baseline := &Run{ID: "b", Results: []ScenarioResult{{ID: "old", Name: "旧", Score: 1, MaxScore: 1, Passed: true}}}
	candidate := &Run{ID: "c", Results: []ScenarioResult{{ID: "new", Name: "新", Score: 1, MaxScore: 1, Passed: true}}}
	comparison := Compare(baseline, candidate)
	statuses := map[string]string{}
	for _, delta := range comparison.Deltas {
		statuses[delta.ID] = delta.Status
	}
	assert.Equal(t, StatusAdded, statuses["new"])
	assert.Equal(t, StatusRemoved, statuses["old"])
	assert.Equal(t, []string{"old"}, comparison.Regressions)
}
