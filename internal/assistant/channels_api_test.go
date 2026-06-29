/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\assistant\channels_api_test.go
 * @Description: 多通道配置校验、脱敏与预算闸门单测
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/llm"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNormalizeChannels 校验通道列表并保留同 ID 旧密钥
func TestNormalizeChannels(t *testing.T) {
	existing := []llm.Channel{{ID: "c1", APIKey: "old-secret"}}
	out, err := normalizeChannels([]llm.Channel{
		{ID: "c1", BaseURL: "https://api.example.com/v1/", Model: "m1", Enabled: true},
		{BaseURL: "https://backup.example.com/v1", Model: "m2", APIKey: "new-secret", Enabled: true},
	}, existing)
	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.Equal(t, "https://api.example.com/v1", out[0].BaseURL)
	assert.Equal(t, "old-secret", out[0].APIKey)
	assert.Equal(t, "https://backup.example.com/v1::m2", out[1].ID)
	assert.Equal(t, "new-secret", out[1].APIKey)
	assert.Equal(t, 1, out[0].Weight)

	// 非法输入逐项拒绝
	_, err = normalizeChannels([]llm.Channel{{ID: "c1", BaseURL: "ftp://x", Model: "m"}}, nil)
	assert.Error(t, err)
	_, err = normalizeChannels([]llm.Channel{{ID: "c1", BaseURL: "https://x", Model: ""}}, nil)
	assert.Error(t, err)
	_, err = normalizeChannels([]llm.Channel{
		{ID: "dup", BaseURL: "https://x", Model: "m"},
		{ID: "dup", BaseURL: "https://y", Model: "m"},
	}, nil)
	assert.Error(t, err)
}

// TestMaskChannels 脱敏视图不包含密钥原文
func TestMaskChannels(t *testing.T) {
	masked := maskChannels([]llm.Channel{{
		ID: "c1", Name: "主通道", BaseURL: "https://x", Model: "m", APIKey: "secret", Enabled: true,
	}})
	require.Len(t, masked, 1)
	_, hasKey := masked[0]["api_key"]
	assert.False(t, hasKey)
	assert.Equal(t, true, masked[0]["api_key_set"])
}

// TestCheckBudget 今日与本月预算超限时拒绝新会话
func TestCheckBudget(t *testing.T) {
	dir := t.TempDir()
	store := session.NewStore(dir)
	sess, err := store.Create("预算")
	require.NoError(t, err)
	_, err = store.Append(sess.ID,
		session.Turn{Role: "assistant", Content: "a", At: time.Now(), Model: "m",
			Usage: &session.Usage{PromptTokens: 60, CompletionTokens: 40, TotalTokens: 100}},
	)
	require.NoError(t, err)

	svc := New(Settings{DailyTokenLimit: 50}, nil, nil)
	svc.sessions = store
	assert.Error(t, svc.checkBudget())

	svc.settings.DailyTokenLimit = 200
	assert.NoError(t, svc.checkBudget())

	svc.settings.DailyTokenLimit = 0
	svc.settings.MonthlyTokenLimit = 50
	assert.Error(t, svc.checkBudget())

	svc.settings.MonthlyTokenLimit = 0
	assert.NoError(t, svc.checkBudget())
}
