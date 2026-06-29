/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\task_plan.go
 * @Description: task_plan 工具：把多步任务的清单与进度交给控制台渲染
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
)

// taskPlanStatuses 步骤状态白名单：todo 未开始 / doing 进行中 / done 已完成
var taskPlanStatuses = map[string]bool{"todo": true, "doing": true, "done": true}

func registerTaskPlanTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "task_plan",
		Description: "维护当前任务的 Agent 计划：标题、背景（为什么做/目标/约束）、前置条件清单、按顺序编号的步骤（整表替换）。" +
			"步骤带 status（todo/doing/done）；3 步以上或需要前置确认的任务开工前先列计划，" +
			"每完成一步就整表重提交一次；控制台右侧任务面板按「背景 → 前置 → 第1步/第2步」展示。简单问答不要调用",
		InputSchema: core.Object(map[string]any{
			"title":      core.Prop("string", "任务标题（可选），如「HAR 转压测用例」"),
			"background": core.Prop("string", "背景（可选但推荐）：为什么做、目标与约束，1~2 句"),
			"prerequisites": map[string]any{
				"type":        "array",
				"description": "前置条件清单（可省略）：开工前必须确认/完成的事项，例如「Master 节点在线」「已有登录态」「用户允许小流量发压」",
				"items":       map[string]any{"type": "string"},
			},
			"items": map[string]any{
				"type":        "array",
				"description": "完整步骤清单（整表替换，不是增量）；按执行顺序编号，每步一件事、有明确产出",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"text":   core.Prop("string", "一步一句话，说清楚这一步要做什么"),
						"status": core.Prop("string", "todo 未开始 / doing 进行中 / done 已完成"),
					},
					"required": []string{"text", "status"},
				},
			},
		}, "items"),
		Call: core.Bind(s, taskPlanTool),
	})
}

// taskPlanItem 单步
type taskPlanItem struct {
	Text   string `json:"text"`
	Status string `json:"status"`
}

func taskPlanTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Title         string         `json:"title"`
		Background    string         `json:"background"`
		Prerequisites []string       `json:"prerequisites"`
		Items         []taskPlanItem `json:"items"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	if len(in.Items) == 0 {
		return nil, fmt.Errorf("items 不能为空：请提交完整的步骤清单")
	}

	items := make([]taskPlanItem, 0, len(in.Items))
	done := 0
	for index, item := range in.Items {
		text := strings.TrimSpace(item.Text)
		if text == "" {
			return nil, fmt.Errorf("items[%d].text 不能为空", index)
		}
		status := strings.ToLower(strings.TrimSpace(item.Status))
		if status == "" {
			status = "todo"
		}
		if !taskPlanStatuses[status] {
			return nil, fmt.Errorf("items[%d].status 只能是 todo / doing / done，收到 %q", index, item.Status)
		}
		if status == "done" {
			done++
		}
		items = append(items, taskPlanItem{Text: text, Status: status})
	}
	prerequisites := make([]string, 0, len(in.Prerequisites))
	for _, prerequisite := range in.Prerequisites {
		if trimmed := strings.TrimSpace(prerequisite); trimmed != "" {
			prerequisites = append(prerequisites, trimmed)
		}
	}

	result := map[string]any{
		"schema_version": schemaVersion,
		"kind":           "task_plan",
		"ok":             true,
		"items":          items,
		"prerequisites":  prerequisites,
		"total":          len(items),
		"done":           done,
		"pending":        len(items) - done,
	}
	if title := strings.TrimSpace(in.Title); title != "" {
		result["title"] = title
	}
	if background := strings.TrimSpace(in.Background); background != "" {
		result["background"] = background
	}
	return result, nil
}
