/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\mcp\stress\runbook_test.go
 * @Description: 压测 Runbook / 检查点 / 记忆桥工具测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kamalyes/go-stress/internal/assistant/memory"
	"github.com/kamalyes/go-stress/internal/checkpoint"
	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/kamalyes/go-stress/internal/runbook"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunbookTools(t *testing.T) {
	registry := newClusterRegistry()

	list := callTool(t, registry, "runbook_list", map[string]any{"query": "集群发压"})
	assert.Equal(t, "runbook_list", list["kind"])
	items, ok := list["runbooks"].([]map[string]any)
	require.True(t, ok)
	require.NotEmpty(t, items)
	assert.Equal(t, "cluster_load_loop", items[0]["id"], "按集群关键词应把集群闭环排第一")

	// dry-run 渲染：缺必填参数时给出 missing
	plan := callTool(t, registry, "runbook_get", map[string]any{
		"id":      "cluster_load_loop",
		"dry_run": true,
	})
	renderPlan, ok := plan["plan"].(runbook.Plan)
	require.True(t, ok)
	assert.True(t, renderPlan.DryRun)
	assert.NotEmpty(t, renderPlan.Missing, "case_path 必填未传要提示")

	filled := callTool(t, registry, "runbook_get", map[string]any{
		"id":      "cluster_load_loop",
		"dry_run": true,
		"params":  map[string]string{"case_path": "cases/order.yaml", "concurrency": "300"},
	})
	filledPlan, ok := filled["plan"].(runbook.Plan)
	require.True(t, ok)
	assert.Empty(t, filledPlan.Missing)
	assert.NotEmpty(t, filledPlan.ApprovalSteps, "集群启动步骤要标记审批")
}

// 模型把 id 写成 name / workflow_id 这类别名时由统一参数校验层归一，不再白跑一次失败调用
func TestIDAliasFallback(t *testing.T) {
	registry := newClusterRegistry()

	byName := callTool(t, registry, "runbook_get", map[string]any{
		"name":    "report_attribution_loop",
		"dry_run": true,
	})
	assert.Equal(t, "report_attribution_loop", byName["runbook_id"])

	workflow := callTool(t, registry, "workflow_get", map[string]any{"name": "login_chain"})
	assert.Equal(t, "workflow_get", workflow["kind"])

	// 未知参数在进业务前写清允许的参数与候选，免得模型继续猜键名
	tool, _ := registry.Get("workflow_get")
	_, callErr := tool.Call(context.Background(), []byte(`{"workflowName":"login_chain"}`))
	require.Error(t, callErr)
	assert.Contains(t, callErr.Error(), "未知参数")
	assert.Contains(t, callErr.Error(), "允许的参数")
}

func TestTaskCheckpointTool(t *testing.T) {
	registry := newClusterRegistry()

	saved := callTool(t, registry, "task_checkpoint", map[string]any{
		"action": "save",
		"title":  "订单接口压测",
		"goal":   "验证并发 200 下 p95 ≤ 300ms",
		"target": "测试环境",
		"steps": []map[string]any{
			{"title": "生成配置", "status": "done", "evidence": "validate ok=true"},
			{"title": "小流量试跑", "status": "doing"},
		},
		"criteria": []string{"p95<=300ms"},
		"next":     []string{"试跑通过后放大到并发 200"},
	})
	card, ok := saved["card"].(checkpoint.Card)
	require.True(t, ok)
	id := card.ID
	require.NotEmpty(t, id)

	resume := callTool(t, registry, "task_checkpoint", map[string]any{"action": "resume"})
	require.Equal(t, id, resume["card"].(*checkpoint.Card).ID)
	assert.Contains(t, resume["resume_block"], "小流量试跑")

	closed := callTool(t, registry, "task_checkpoint", map[string]any{"action": "close", "id": id})
	assert.Equal(t, "done", closed["card"].(checkpoint.Card).Status)
}

func TestMemoryBridgeTools(t *testing.T) {
	registry := newClusterRegistry()

	upsert := callTool(t, registry, "memory_upsert", map[string]any{
		"text":     "订单接口压测并发 200 时 p95 稳定在 180ms 左右",
		"kind":     "conclusion",
		"evidence": "run_id=run-20261225 p95=180ms",
		"verified": true,
	})
	require.Equal(t, true, upsert["ok"])
	memoryItem, ok := upsert["memory"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(memory.ScopeGlobal), memoryItem["scope"], "未命中项目/环境词时自动归通用")

	search := callTool(t, registry, "memory_search", map[string]any{"query": "订单接口 并发 p95"})
	results, ok := search["results"].([]map[string]any)
	require.True(t, ok)
	require.NotEmpty(t, results)
	assert.Contains(t, results[0]["text"], "订单接口")

	// 默认不带 scope 显式值：写入环境类文案时自动学习为 env
	envUpsert := callTool(t, registry, "memory_upsert", map[string]any{
		"text": "预发环境网关地址是 https://pre.example.com",
		"kind": "fact",
	})
	envSaved, ok := envUpsert["memory"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, string(memory.ScopeEnv), envSaved["scope"])
}

// 新工具必须真实注册到工具表，否则助手和外部 MCP 客户端都调不到
func TestNewAgentToolsRegistered(t *testing.T) {
	registry := newClusterRegistry()
	for _, name := range []string{"runbook_list", "runbook_get", "task_checkpoint", "memory_search", "memory_upsert"} {
		_, ok := registry.Get(name)
		assert.True(t, ok, "缺少工具 %s", name)
	}
	// schema 必须能正常调用（避免描述/参数结构错误）
	tool, _ := registry.Get("task_checkpoint")
	payload, err := json.Marshal(map[string]any{"action": "list"})
	require.NoError(t, err)
	result, err := tool.Call(context.Background(), payload)
	require.NoError(t, err)
	assert.IsType(t, map[string]any{}, result)
	_ = core.Registry{}
}
