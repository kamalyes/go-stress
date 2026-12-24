package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkflowListAndGet(t *testing.T) {
	server := NewServer(logger.NewEmptyLogger(), "test")

	text, isErr, err := server.CallTool(context.Background(), "workflow_list", json.RawMessage(`{}`))
	require.NoError(t, err)
	require.False(t, isErr, text)

	var list struct {
		Count     int `json:"count"`
		Workflows []struct {
			ID           string   `json:"id"`
			Background   string   `json:"background"`
			StepOutline  []string `json:"step_outline"`
			Prerequisite int      `json:"prerequisite_count"`
			StepCount    int      `json:"step_count"`
			Title        string   `json:"title"`
		} `json:"workflows"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &list))
	assert.GreaterOrEqual(t, list.Count, 8)
	ids := map[string]bool{}
	for _, item := range list.Workflows {
		ids[item.ID] = true
		assert.NotEmpty(t, item.Background, item.ID)
		assert.NotEmpty(t, item.StepOutline, item.ID)
		assert.Greater(t, item.Prerequisite, 0, item.ID)
	}
	assert.True(t, ids["write_case"])
	assert.True(t, ids["har_to_case"])
	assert.True(t, ids["diagnose_run"])

	// query 过滤
	text, isErr, err = server.CallTool(context.Background(), "workflow_list", json.RawMessage(`{"query":"har"}`))
	require.NoError(t, err)
	require.False(t, isErr, text)
	require.NoError(t, json.Unmarshal([]byte(text), &list))
	assert.GreaterOrEqual(t, list.Count, 1)
	for _, item := range list.Workflows {
		assert.Contains(t, item.ID, "har")
	}

	// workflow_get 返回完整背景、前置、步骤与 task_plan 模板
	text, isErr, err = server.CallTool(context.Background(), "workflow_get", json.RawMessage(`{"id":"write_case"}`))
	require.NoError(t, err)
	require.False(t, isErr, text)

	var detail struct {
		Workflow struct {
			Background    string   `json:"background"`
			Prerequisites []string `json:"prerequisites"`
			Steps         []struct {
				Step  int      `json:"step"`
				Title string   `json:"title"`
				Goal  string   `json:"goal"`
				Tools []string `json:"tools"`
				Gate  string   `json:"gate"`
			} `json:"steps"`
		} `json:"workflow"`
		PlanTemplate struct {
			Title         string   `json:"title"`
			Background    string   `json:"background"`
			Prerequisites []string `json:"prerequisites"`
			Items         []struct {
				Text   string `json:"text"`
				Status string `json:"status"`
			} `json:"items"`
		} `json:"plan_template"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &detail))
	assert.NotEmpty(t, detail.Workflow.Background)
	assert.NotEmpty(t, detail.Workflow.Prerequisites)
	require.GreaterOrEqual(t, len(detail.Workflow.Steps), 4)
	for index, step := range detail.Workflow.Steps {
		assert.Equal(t, index+1, step.Step)
		assert.NotEmpty(t, step.Title)
		assert.NotEmpty(t, step.Goal)
		assert.NotEmpty(t, step.Gate)
	}
	assert.Equal(t, detail.Workflow.Background, detail.PlanTemplate.Background)
	assert.Equal(t, detail.Workflow.Prerequisites, detail.PlanTemplate.Prerequisites)
	assert.Len(t, detail.PlanTemplate.Items, len(detail.Workflow.Steps))
	for _, item := range detail.PlanTemplate.Items {
		assert.Equal(t, "todo", item.Status)
		assert.NotEmpty(t, item.Text)
		assert.NotRegexp(t, `^第\d+步`, item.Text, "前端会自动编号，模板文本不要再带「第N步」")
	}

	// 未知 id 明确报错并提示候选
	_, isErr, err = server.CallTool(context.Background(), "workflow_get", json.RawMessage(`{"id":"nope"}`))
	require.NoError(t, err)
	assert.True(t, isErr)
}

func TestInitializeAndPromptsMentionWorkflow(t *testing.T) {
	server := NewServer(logger.NewEmptyLogger(), "test")

	init := server.initialize(json.RawMessage(`{"protocolVersion":"2025-06-18"}`))
	instructions, _ := init["instructions"].(string)
	assert.Contains(t, instructions, "workflow_list")
	assert.Contains(t, instructions, "task_plan")
	assert.Contains(t, instructions, "background")

	prompts := server.listPrompts()
	raw, err := json.Marshal(prompts)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "agent-workflow")

	got, rpcErr := server.getPrompt(json.RawMessage(`{"name":"agent-workflow","arguments":{"goal":"压一下登录接口"}}`))
	require.Nil(t, rpcErr)
	raw, err = json.Marshal(got)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "workflow_get")
	assert.Contains(t, string(raw), "task_plan")
	assert.Contains(t, string(raw), "压一下登录接口")
}
