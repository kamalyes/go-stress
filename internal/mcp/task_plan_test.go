/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:10:00
 * @FilePath: \go-stress\mcp\task_plan_test.go
 * @Description: task_plan 测试：整表提交、状态统计、非法状态拒绝
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTaskPlanAcceptsFullList(t *testing.T) {
	server := NewServer(logger.NewEmptyLogger(), "test")

	text, isErr, err := server.CallTool(context.Background(), "task_plan", json.RawMessage(`{
		"items": [
			{"text": "写用例", "status": "done"},
			{"text": "小流量试跑", "status": "doing"},
			{"text": "放大并发"}
		]
	}`))
	require.NoError(t, err)
	require.False(t, isErr, text)

	var result struct {
		OK    bool `json:"ok"`
		Total int  `json:"total"`
		Done  int  `json:"done"`
		Items []struct {
			Text   string `json:"text"`
			Status string `json:"status"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	assert.True(t, result.OK)
	assert.Equal(t, 3, result.Total)
	assert.Equal(t, 1, result.Done)
	// 缺省状态补成 todo，保证前端拿到的状态永远合法
	assert.Equal(t, "todo", result.Items[2].Status)
}

func TestTaskPlanRejectsBadInput(t *testing.T) {
	server := NewServer(logger.NewEmptyLogger(), "test")

	cases := map[string]string{
		"空清单":  `{"items": []}`,
		"状态非法": `{"items": [{"text": "写用例", "status": "finished"}]}`,
		"缺少文本": `{"items": [{"text": "  ", "status": "todo"}]}`,
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			text, isErr, err := server.CallTool(context.Background(), "task_plan", json.RawMessage(args))
			require.NoError(t, err)
			assert.True(t, isErr, "非法入参应作为工具错误返回: %s", text)
		})
	}
}

// TestTaskPlanCarriesBackgroundAndPrerequisites 背景、前置条件与标题随计划整表返回
func TestTaskPlanCarriesBackgroundAndPrerequisites(t *testing.T) {
	server := NewServer(logger.NewEmptyLogger(), "test")

	text, isErr, err := server.CallTool(context.Background(), "task_plan", json.RawMessage(`{
		"title": "HAR 转压测用例",
		"background": "用户录制了登录→下单流程，需要还原成可执行压测并验证 token 传递",
		"prerequisites": ["Master 与 Slave 在线", "  ", "用户允许小流量试压"],
		"items": [
			{"text": "第1步 分析 HAR", "status": "done"},
			{"text": "第2步 校验配置", "status": "doing"}
		]
	}`))
	require.NoError(t, err)
	require.False(t, isErr, text)

	var result struct {
		OK            bool     `json:"ok"`
		Title         string   `json:"title"`
		Background    string   `json:"background"`
		Prerequisites []string `json:"prerequisites"`
		Total         int      `json:"total"`
		Done          int      `json:"done"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	assert.True(t, result.OK)
	assert.Equal(t, "HAR 转压测用例", result.Title)
	assert.Contains(t, result.Background, "登录→下单")
	assert.Equal(t, []string{"Master 与 Slave 在线", "用户允许小流量试压"}, result.Prerequisites)
	assert.Equal(t, 2, result.Total)
	assert.Equal(t, 1, result.Done)
}
