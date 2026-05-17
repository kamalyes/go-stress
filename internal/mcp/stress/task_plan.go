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
		Description: "维护当前任务的步骤清单：每次提交完整清单（整表替换），每步带 status（todo/doing/done）" +
			"3 步以上的任务开工前先列 3~6 步，每推进一步就整表重提交一次；" +
			"控制台会把清单渲染成可折叠的进度卡片，简单问答不要调用",
		InputSchema: core.Object(map[string]any{
			"items": map[string]any{
				"type":        "array",
				"description": "完整步骤清单（整表替换，不是增量）；按执行顺序排列",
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
		Items []taskPlanItem `json:"items"`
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

	return map[string]any{
		"ok":      true,
		"items":   items,
		"total":   len(items),
		"done":    done,
		"pending": len(items) - done,
	}, nil
}
