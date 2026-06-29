/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\infra\metrics\registry_types_test.go
 * @Description: 测试 registry_types.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package metrics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTrendConstants 校验采样参数之间的大小关系
func TestTrendConstants(t *testing.T) {
	assert.Equal(t, 10*time.Second, TrendInterval)
	assert.Equal(t, 15*time.Minute, DefaultTrendWindow)
	assert.Equal(t, 60*time.Minute, MaxTrendWindow)
	assert.Less(t, TrendInterval, DefaultTrendWindow)
	assert.LessOrEqual(t, DefaultTrendWindow, MaxTrendWindow)
}

// TestTrendWindowsCatalog 可选窗口升序、含默认窗口、不超过上限
func TestTrendWindowsCatalog(t *testing.T) {
	require.NotEmpty(t, trendWindows)
	assert.Contains(t, trendWindows, DefaultTrendWindow)
	assert.Equal(t, MaxTrendWindow, trendWindows[len(trendWindows)-1])
	for i, window := range trendWindows {
		assert.Positive(t, window)
		assert.LessOrEqual(t, window, MaxTrendWindow)
		assert.Zero(t, window%TrendInterval, "窗口应为采样间隔整数倍: %v", window)
		if i > 0 {
			assert.Greater(t, window, trendWindows[i-1], "窗口应严格升序")
		}
	}
}

// TestTrendAreasCatalog 分区键唯一、标签非空
func TestTrendAreasCatalog(t *testing.T) {
	keys := make([]string, 0, len(TrendAreas))
	seen := map[string]bool{}
	for _, area := range TrendAreas {
		assert.NotEmpty(t, area.Key)
		assert.NotEmpty(t, area.Label)
		assert.False(t, seen[area.Key], "分区键重复: %s", area.Key)
		seen[area.Key] = true
		keys = append(keys, area.Key)
	}
	assert.Equal(t, []string{"mcp", "model", "tool", "knowledge", "http"}, keys)
}

// TestRuntimeStatsZeroValue 零值快照不含任何条目
func TestRuntimeStatsZeroValue(t *testing.T) {
	var stats RuntimeStats
	assert.False(t, stats.MCP.Enabled)
	assert.False(t, stats.MCP.Healthy)
	assert.True(t, stats.MCP.LastCallAt.IsZero())
	assert.Nil(t, stats.MCPTools)
	assert.Nil(t, stats.Models)
	assert.Nil(t, stats.Trend)
	assert.Zero(t, stats.TrendWindowSeconds)

	var point TrendPoint
	assert.Nil(t, point.Values)
	assert.Zero(t, point.Values["mcp"], "nil 值表读取应返回 0")
}
