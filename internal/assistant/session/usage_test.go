/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\assistant\session\usage_test.go
 * @Description: 会话上下文摘要与 token 用量聚合单测
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSetAndGetSummary 摘要层按会话落盘并可重新读取
func TestSetAndGetSummary(t *testing.T) {
	store := NewStore(t.TempDir())
	sess, err := store.Create("摘要测试")
	require.NoError(t, err)

	require.NoError(t, store.SetSummary(sess.ID, &ContextSummary{
		Key:          "fp-1",
		Text:         "目标是压登录接口",
		Index:        []string{"压登录接口"},
		CoveredTurns: 8,
	}))
	reloaded := NewStore(store.Dir())
	summary := reloaded.GetSummary(sess.ID)
	require.NotNil(t, summary)
	assert.Equal(t, "fp-1", summary.Key)
	assert.Equal(t, "目标是压登录接口", summary.Text)
	assert.Equal(t, []string{"压登录接口"}, summary.Index)
	assert.False(t, summary.UpdatedAt.IsZero())

	// 写入不存在的会话返回错误；nil 摘要清空已有内容
	assert.Error(t, store.SetSummary("missing", &ContextSummary{Text: "x"}))
	require.NoError(t, store.SetSummary(sess.ID, nil))
	assert.Nil(t, store.GetSummary(sess.ID))
}

// TestUsageTotals 聚合用量：按模型拆分、统计今日并只保留用量最高的会话
func TestUsageTotals(t *testing.T) {
	store := NewStore(t.TempDir())
	now := time.Now()
	yesterday := now.Add(-48 * time.Hour)

	first, err := store.Create("高用量")
	require.NoError(t, err)
	_, err = store.Append(first.ID,
		Turn{Role: "user", Content: "q1", At: yesterday},
		Turn{Role: "assistant", Content: "a1", At: yesterday, Model: "m1",
			Usage: &Usage{PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150}},
		Turn{Role: "assistant", Content: "a2", At: now, Model: "m1",
			Usage: &Usage{PromptTokens: 200, CompletionTokens: 100, TotalTokens: 300}},
	)
	require.NoError(t, err)

	second, err := store.Create("低用量")
	require.NoError(t, err)
	_, err = store.Append(second.ID,
		Turn{Role: "assistant", Content: "a3", At: now, Model: "m2",
			Usage: &Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}},
		Turn{Role: "assistant", Content: "直出", At: now, Direct: true},
	)
	require.NoError(t, err)

	// 损坏的文件不应影响统计
	require.NoError(t, os.WriteFile(filepath.Join(store.Dir(), "broken.json"), []byte("{not json"), 0o600))

	totals := store.UsageTotals()
	assert.Equal(t, 2, totals.Sessions)
	assert.Equal(t, 3, totals.Turns)
	assert.Equal(t, 310, totals.PromptTokens)
	assert.Equal(t, 155, totals.CompletionTokens)
	assert.Equal(t, 465, totals.TotalTokens)
	assert.Equal(t, 315, totals.TodayTokens)
	require.Len(t, totals.ByModel, 2)
	assert.Equal(t, 450, totals.ByModel["m1"].TotalTokens)
	assert.Equal(t, 15, totals.ByModel["m2"].TotalTokens)
	require.NotEmpty(t, totals.TopSessions)
	assert.Equal(t, first.ID, totals.TopSessions[0].ID)
	assert.Equal(t, 450, totals.TopSessions[0].TotalTokens)
}

// TestUsageTotalsEmpty 没有会话目录时返回零值
func TestUsageTotalsEmpty(t *testing.T) {
	store := NewStore(t.TempDir() + "/missing")
	totals := store.UsageTotals()
	assert.Equal(t, 0, totals.TotalTokens)
	assert.Empty(t, totals.TopSessions)
	assert.Empty(t, store.UsageRecords())
}

// TestUsageRecords 返回每条带用量的助手轮次明细，缺失模型归为 unknown
func TestUsageRecords(t *testing.T) {
	store := NewStore(t.TempDir())
	sess, err := store.Create("明细")
	require.NoError(t, err)
	now := time.Now()
	_, err = store.Append(sess.ID,
		Turn{Role: "assistant", Content: "a1", At: now, Model: " m1 ",
			Usage: &Usage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}},
		Turn{Role: "assistant", Content: "a2", At: now, Model: "m2",
			Usage: &Usage{PromptTokens: 20, CompletionTokens: 10, TotalTokens: 30}},
		Turn{Role: "assistant", Content: "a3", At: now, Direct: true},
		Turn{Role: "assistant", Content: "a4", At: now, Usage: &Usage{TotalTokens: 0}},
	)
	require.NoError(t, err)

	records := store.UsageRecords()
	require.Len(t, records, 2)
	assert.Equal(t, sess.ID, records[0].SessionID)
	assert.Equal(t, "明细", records[0].SessionTitle)
	assert.Equal(t, "m1", records[0].Model)
	assert.Equal(t, 15, records[0].TotalTokens)
	assert.Equal(t, 20, records[1].PromptTokens)
	assert.Equal(t, 10, records[1].CompletionTokens)
}
