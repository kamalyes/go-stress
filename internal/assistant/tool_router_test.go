/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\tool_router_test.go
 * @Description: 工具路由测试：调用统计与权重、意图裁剪、无信号不裁剪、落盘与重置
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToolRouterRecordAndWeights(t *testing.T) {
	router := NewToolRouter("")
	router.Record("stress_run", true, 200)
	router.Record("stress_run", false, 600)
	router.Record("browser_open", true, 100)

	stats := router.Stats()
	require.Len(t, stats, 2)
	assert.Equal(t, "stress_run", stats[0].Name)
	assert.Equal(t, 2, stats[0].Calls)
	assert.Equal(t, 1, stats[0].Success)
	assert.Equal(t, 1, stats[0].Failures)
	assert.InDelta(t, 400, avgMS(stats[0]), 0.01)

	weights := router.Weights()
	require.Len(t, weights, 2)
	// browser_open 成功率 100% 且更快，权重应高于 stress_run
	assert.Equal(t, "browser_open", weights[0].Name)
	assert.Greater(t, weights[0].Weight, weights[1].Weight)

	router.Reset()
	assert.Empty(t, router.Stats())
	// nil 路由器安全
	var nilRouter *ToolRouter
	nilRouter.Record("x", true, 1)
	assert.Nil(t, nilRouter.Stats())
	assert.Nil(t, nilRouter.Weights())
	nilRouter.Reset()
}

func TestToolRouterSelectByIntent(t *testing.T) {
	router := NewToolRouter("")
	all := []string{
		"stress_about", "stress_capabilities", "stress_config_schema", "stress_validate_config",
		"stress_run", "stress_report_analyze", "stress_report_list", "stress_quick_config",
		"browser_open", "browser_click", "browser_type", "browser_snapshot", "browser_eval",
		"browser_screenshot", "browser_close", "stress_record", "cluster_tasks", "cluster_run",
		"knowledge_search", "stress_resource_search", "stress_resource_read", "requirement_review",
	}
	// 工具数不超过上限时不裁剪
	assert.Len(t, router.Select(all[:10], "压测一下", nil, 18), 10)

	// 浏览器意图：保留核心 + 浏览器工具
	selected := router.Select(all, "帮我打开浏览器点击登录按钮", nil, 12)
	require.Len(t, selected, 12)
	selectedSet := map[string]bool{}
	for _, name := range selected {
		selectedSet[name] = true
	}
	for _, name := range []string{"browser_open", "browser_click", "browser_type", "stress_about", "stress_run"} {
		assert.True(t, selectedSet[name], "应保留 %s", name)
	}
	assert.False(t, selectedSet["knowledge_search"])

	// 技能工具优先进入子集
	skillSelected := router.Select(all, "帮我看看", []string{"knowledge_search"}, 12)
	assert.Contains(t, skillSelected, "knowledge_search")

	// 没有意图信号也没有技能：不裁剪
	assert.Len(t, router.Select(all, "你好", nil, 12), len(all))

	// 权重高的工具优先补齐
	router.Record("requirement_review", true, 50)
	weighted := router.Select(all, "压测一下", nil, 14)
	assert.Contains(t, weighted, "requirement_review")
}

func TestToolRouterPersistAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool-router.json")
	router := NewToolRouter(path)
	router.Record("stress_run", true, 100)

	reloaded := NewToolRouter(path)
	stats := reloaded.Stats()
	require.Len(t, stats, 1)
	assert.Equal(t, "stress_run", stats[0].Name)
	assert.Equal(t, 1, stats[0].Calls)

	// 损坏文件忽略并从空开始
	require.NoError(t, os.WriteFile(path, []byte("{broken"), 0o600))
	assert.Empty(t, NewToolRouter(path).Stats())
}
