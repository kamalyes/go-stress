/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\runbook\runbook_test.go
 * @Description: Runbook 测试：内置压测闭环、参数渲染、dry-run 计划与经验草稿
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package runbook

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuiltinRunbooks(t *testing.T) {
	list := Builtin()
	require.Len(t, list, 4)
	ids := make([]string, 0, len(list))
	for _, rb := range list {
		ids = append(ids, rb.ID)
		assert.Equal(t, StatusBuiltin, rb.Status)
		assert.NotEmpty(t, rb.Steps)
		assert.NotEmpty(t, rb.DoneCriteria)
	}
	assert.Equal(t, []string{"new_api_stress_loop", "asset_import_loop", "report_attribution_loop", "cluster_load_loop"}, ids)
}

func TestRenderSubstitutesParamsAndMarksApproval(t *testing.T) {
	store := NewStore(t.TempDir())
	rb, ok := store.Get("new_api_stress_loop")
	require.True(t, ok)

	plan := rb.Render(map[string]string{
		"base_url": "https://dev.example.com",
		"api_path": "/api/v1/orders",
	}, true)

	assert.Empty(t, plan.Missing)
	assert.True(t, plan.DryRun)
	assert.Equal(t, "50", plan.Params["concurrency"], "未传参数要用默认值")
	assert.NotEmpty(t, plan.ApprovalSteps, "集群/放大步骤应标记审批")
	assert.NotEmpty(t, plan.EvidenceChecklist)

	joined := ""
	for _, step := range plan.Steps {
		joined += step.Goal + step.Params
	}
	assert.Contains(t, joined, "https://dev.example.com/api/v1/orders")
	assert.NotContains(t, joined, "{{base_url}}", "占位符应全部替换")

	// dry-run 只出计划，提示不要执行发压
	require.NotEmpty(t, plan.NextActions)
	assert.Contains(t, plan.NextActions[0], "dry-run")

	// 缺必填参数时明确列出，且不提示执行
	missingPlan := rb.Render(nil, false)
	assert.Contains(t, missingPlan.Missing, "base_url")
	assert.Contains(t, missingPlan.Missing, "api_path")
	assert.Contains(t, missingPlan.NextActions[0], "缺少必填参数")
}

func TestGenerateDraftsFromExperiences(t *testing.T) {
	now := time.Now()
	sources := []MemorySource{
		{ID: "m1", Kind: "experience", Text: "接口压测前先并发 1 试跑确认断言与变量", Rule: "接口压测先小流量试跑", UpdatedAt: now},
		{ID: "m2", Kind: "experience", Text: "接口压测并发 200 时 p95 升高，先降低并发再定位", Rule: "并发升高 p95 时先降并发", UpdatedAt: now.Add(time.Minute)},
		{ID: "m3", Kind: "reflection", Text: "接口压测未校验配置直接放大导致全部断言失败", UpdatedAt: now.Add(2 * time.Minute)},
		{ID: "m4", Kind: "fact", Text: "测试环境地址是 https://dev.example.com"},
	}

	drafts := GenerateDrafts(sources)
	require.Len(t, drafts, 1)
	draft := drafts[0]
	assert.Equal(t, StatusDraft, draft.Status)
	assert.Equal(t, "auto:experience", draft.Source)
	assert.Equal(t, "stress", draft.Category)
	assert.Len(t, draft.Steps, 3)
	assert.NotEmpty(t, draft.Guardrails, "反思要进入护栏")

	// 同一批经验重复生成 ID 稳定，避免重复草稿
	again := GenerateDrafts(sources)
	require.Len(t, again, 1)
	assert.Equal(t, draft.ID, again[0].ID)

	// 单条经验不生成草稿
	assert.Empty(t, GenerateDrafts(sources[:1]))
}

func TestStoreDraftsLifecycle(t *testing.T) {
	store := NewStore(t.TempDir())
	draft := Runbook{
		ID: "draft-api-1", Title: "接口压测实践（经验草稿）", Status: StatusDraft,
		Steps: []Step{{Index: 1, Title: "先小流量试跑"}},
	}
	require.NoError(t, store.ReplaceDrafts([]Runbook{draft}))
	assert.Len(t, store.ListDrafts(), 1)

	approved, err := store.Approve("draft-api-1")
	require.NoError(t, err)
	assert.Equal(t, StatusCustom, approved.Status)
	assert.Empty(t, store.ListDrafts())

	// 内置不可删除、不可覆盖
	assert.Error(t, store.Delete("new_api_stress_loop"))
	_, err = store.Upsert(Runbook{ID: "cluster_load_loop", Title: "冒名", Steps: []Step{{Title: "x"}}})
	assert.Error(t, err)
}
