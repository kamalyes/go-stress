/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\mcp\stress\runbook.go
 * @Description: 压测 Runbook 工具：按需求匹配 SOP、按参数渲染 dry-run 计划与步骤证据
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/kamalyes/go-stress/internal/runbook"
)

func registerRunbookTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "runbook_list",
		Description: "压测 Runbook/SOP 目录：内置 4 条闭环（新接口压测 / 资产导入 / 报告归因 / 集群发压）与经验自动草稿。" +
			"支持按需求关键词匹配排序；多步压测任务开工前先看这里，再 runbook_get 取参数化步骤与证据清单。",
		InputSchema: core.Object(map[string]any{
			"query": core.Prop("string", "可选需求原文或关键词（如 报告归因、集群、HAR、压测用例）"),
			"limit": core.Prop("integer", "最多返回条数，默认 10，最大 30"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			if len(strings.TrimSpace(string(args))) > 0 {
				if err := json.Unmarshal(args, &in); err != nil {
					return nil, fmt.Errorf("参数解析失败: %w", err)
				}
			}
			store := runbook.SharedStore()
			query := strings.TrimSpace(in.Query)
			list := make([]map[string]any, 0, 8)
			if query != "" {
				for _, match := range store.Match(query, 10) {
					list = append(list, runbookSummary(match.Runbook, match.Score))
				}
			} else {
				for _, rb := range store.List() {
					list = append(list, runbookSummary(rb, 0))
				}
			}
			if in.Limit > 0 {
				if in.Limit > 30 {
					in.Limit = 30
				}
				if len(list) > in.Limit {
					list = list[:in.Limit]
				}
			}
			return map[string]any{
				"schema_version": schemaVersion,
				"kind":           "runbook_list",
				"query":          query,
				"count":          len(list),
				"runbooks":       list,
				"hint":           "拿到 id 后调用 runbook_get，传 params 与 dry_run=true 先看渲染后的计划与证据清单",
			}, nil
		},
	})

	s.Add(&core.Tool{
		Name: "runbook_get",
		Description: "读取压测 Runbook 并渲染参数化计划：补默认参数、替换 {{占位符}}、标出缺失必填参数、审批步骤与每步证据清单。" +
			"默认 dry_run=true 只出计划；用户确认后再 dry_run=false 按步骤执行并用 task_plan / task_checkpoint 跟踪进度与证据。",
		InputSchema: core.Object(map[string]any{
			"id": core.WithAliases(core.Prop("string", "Runbook ID，来自 runbook_list，如 new_api_stress_loop / asset_import_loop / report_attribution_loop / cluster_load_loop"),
				"name", "runbook", "runbook_id"),
			"params": map[string]any{
				"type":                 "object",
				"description":          "参数键值对，键名见 Runbook 的 params 定义（如 base_url、api_path、concurrency、run_id）",
				"additionalProperties": map[string]any{"type": "string"},
			},
			"dry_run": core.Prop("boolean", "是否只出计划，默认 true；确认后才传 false"),
		}, "id"),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				ID     string            `json:"id"`
				Params map[string]string `json:"params"`
				DryRun *bool             `json:"dry_run"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			id := strings.TrimSpace(in.ID)
			if id == "" {
				return nil, fmt.Errorf("id 不能为空：先用 runbook_list 查看可用 Runbook")
			}
			store := runbook.SharedStore()
			rb, ok := store.Get(id)
			if !ok {
				all := store.List()
				ids := make([]string, 0, len(all))
				for _, item := range all {
					ids = append(ids, item.ID)
				}
				return nil, fmt.Errorf("Runbook 不存在: %s；可用 runbook_list 查询，候选：%s", id, strings.Join(ids, ", "))
			}
			dryRun := true
			if in.DryRun != nil {
				dryRun = *in.DryRun
			}
			plan := rb.Render(in.Params, dryRun)
			result := map[string]any{
				"schema_version": schemaVersion,
				"kind":           "runbook_get",
				"runbook_id":     rb.ID,
				"title":          rb.Title,
				"status":         rb.Status,
				"plan":           plan,
			}
			if rb.Source != "" {
				result["source"] = rb.Source
			}
			return result, nil
		},
	})
}

// runbookSummary 列表用的精简视图
func runbookSummary(rb runbook.Runbook, score float64) map[string]any {
	params := make([]string, 0, len(rb.Params))
	for _, param := range rb.Params {
		label := param.Name
		if param.Required {
			label += "*"
		}
		params = append(params, label)
	}
	summary := map[string]any{
		"id":            rb.ID,
		"title":         rb.Title,
		"category":      rb.Category,
		"status":        rb.Status,
		"scenario":      rb.Scenario,
		"goal":          rb.Goal,
		"keywords":      rb.Keywords,
		"params":        params,
		"step_count":    len(rb.Steps),
		"guardrails":    rb.Guardrails,
		"done_criteria": rb.DoneCriteria,
	}
	if score > 0 {
		summary["score"] = score
	}
	return summary
}
