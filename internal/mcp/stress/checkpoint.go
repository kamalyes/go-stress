/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 05:00:00
 * @FilePath: \go-stress\internal\mcp\stress\checkpoint.go
 * @Description: task_checkpoint 工具：长任务/压测任务进度落盘，跨会话可续接
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/checkpoint"
	"github.com/kamalyes/go-stress/internal/mcp/core"
)

func registerCheckpointTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "task_checkpoint",
		Description: "压测任务检查点（Task Card）：保存/查询/续接多步任务进度，跨会话或上下文压缩后可继续。" +
			"必填 action：save 保存（同会话未完成卡片自动复用）、get 按 id 查、list 列表、latest 最近未完成、resume 续接视图、close 标记完成、delete 删除。" +
			"多步压测（写用例→校验→试跑→放大→归因）建议每完成一步保存一次，带上目标、达标线、run_id/task_id、步骤证据与下一步。",
		InputSchema: core.Object(map[string]any{
			"action":     core.Prop("string", "save / get / list / latest / resume / close / delete"),
			"id":         core.WithAliases(core.Prop("string", "卡片 ID（get/close/delete 必填）"), "card_id", "checkpoint_id"),
			"title":      core.Prop("string", "任务标题（save 必填）"),
			"goal":       core.Prop("string", "任务目标"),
			"target":     core.Prop("string", "压测目标（环境名或被测地址）"),
			"project":    core.Prop("string", "项目名，可选"),
			"session_id": core.Prop("string", "会话 ID，可选；同会话未完成卡片自动复用"),
			"status":     core.Prop("string", "open / paused / blocked / done，默认 open"),
			"run_id":     core.Prop("string", "关联的压测 run_id"),
			"task_id":    core.Prop("string", "关联的集群 task_id"),
			"criteria":   core.ArrayProp("string", "达标线清单，如 p95<=300ms、成功率>=99.5%"),
			"steps": map[string]any{
				"type":        "array",
				"description": "步骤清单：title 必填，status 为 todo/doing/done/blocked，evidence 为验证证据",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"title":    core.Prop("string", "步骤标题"),
						"status":   core.Prop("string", "todo / doing / done / blocked"),
						"evidence": core.Prop("string", "该步的验证证据（命令结果或指标）"),
					},
					"required": []string{"title"},
				},
			},
			"evidence":  core.ArrayProp("string", "已验证的证据清单（如关键指标、报告摘要）"),
			"decisions": core.ArrayProp("string", "已做的关键决策"),
			"blockers":  core.ArrayProp("string", "当前阻塞"),
			"next":      core.ArrayProp("string", "下一步行动清单"),
			"danger":    core.Prop("string", "危险/进行中状态提醒，如集群任务运行中或生产发压未确认"),
		}, "action"),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Action    string            `json:"action"`
				ID        string            `json:"id"`
				Title     string            `json:"title"`
				Goal      string            `json:"goal"`
				Target    string            `json:"target"`
				Project   string            `json:"project"`
				SessionID string            `json:"session_id"`
				Status    string            `json:"status"`
				RunID     string            `json:"run_id"`
				TaskID    string            `json:"task_id"`
				Criteria  []string          `json:"criteria"`
				Steps     []checkpoint.Step `json:"steps"`
				Evidence  []string          `json:"evidence"`
				Decisions []string          `json:"decisions"`
				Blockers  []string          `json:"blockers"`
				Next      []string          `json:"next"`
				Danger    string            `json:"danger"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			store := checkpoint.SharedStore()
			action := strings.ToLower(strings.TrimSpace(in.Action))

			switch action {
			case "save":
				card, err := store.Save(checkpoint.Card{
					ID:        strings.TrimSpace(in.ID),
					Title:     in.Title,
					Goal:      in.Goal,
					Project:   in.Project,
					SessionID: in.SessionID,
					Status:    in.Status,
					Source:    "tool",
					Target:    in.Target,
					RunID:     in.RunID,
					TaskID:    in.TaskID,
					Criteria:  in.Criteria,
					Steps:     in.Steps,
					Evidence:  in.Evidence,
					Decisions: in.Decisions,
					Blockers:  in.Blockers,
					Next:      in.Next,
					Danger:    in.Danger,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"schema_version": schemaVersion,
					"kind":           "task_checkpoint",
					"ok":             true,
					"card":           card,
					"hint":           "检查点已保存；新会话会自动注入未完成检查点，也可用 action=resume 查看续接提示",
				}, nil
			case "get":
				card, ok := store.Get(strings.TrimSpace(in.ID))
				if !ok {
					return nil, fmt.Errorf("检查点不存在: %s", in.ID)
				}
				return map[string]any{
					"schema_version": schemaVersion,
					"kind":           "task_checkpoint",
					"card":           card,
				}, nil
			case "list":
				return map[string]any{
					"schema_version": schemaVersion,
					"kind":           "task_checkpoint",
					"cards":          store.List(),
				}, nil
			case "latest", "resume":
				card := store.LatestOpen(strings.TrimSpace(in.Project))
				result := map[string]any{
					"schema_version": schemaVersion,
					"kind":           "task_checkpoint",
					"card":           card,
				}
				if card != nil {
					result["resume_block"] = card.RenderBlock()
				} else {
					result["hint"] = "没有未完成的检查点"
				}
				return result, nil
			case "close":
				card, err := store.Close(strings.TrimSpace(in.ID))
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"schema_version": schemaVersion,
					"kind":           "task_checkpoint",
					"ok":             true,
					"card":           card,
				}, nil
			case "delete":
				if err := store.Delete(strings.TrimSpace(in.ID)); err != nil {
					return nil, err
				}
				return map[string]any{
					"schema_version": schemaVersion,
					"kind":           "task_checkpoint",
					"ok":             true,
				}, nil
			default:
				return nil, fmt.Errorf("action 只支持 save / get / list / latest / resume / close / delete，收到 %q", in.Action)
			}
		},
	})
}
