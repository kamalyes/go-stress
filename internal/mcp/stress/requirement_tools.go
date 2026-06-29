/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\stress\requirement_tools.go
 * @Description: 需求评审与用例草稿 MCP 工具：六维评分、测试点提取与草稿生成并落盘可追溯
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/kamalyes/go-stress/internal/core/requirement"
	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/repository"
)

func registerRequirementTools(s *core.Registry) {
	store := repository.NewRequirementStore(repository.DefaultRequirementDir())

	s.Add(&core.Tool{
		Name: "requirement_review",
		Description: "对需求文本做评审：按清晰度、可测性、边界条件、依赖与数据、性能与容量、安全与权限六维打分，" +
			"输出总分等级、测试点与可追溯评审 ID；评审结果落盘，后续可用 testcase_draft 生成用例草稿",
		InputSchema: core.Object(map[string]any{
			"title":       core.Prop("string", "需求标题，留空时取正文首行"),
			"requirement": core.Prop("string", "需求正文，可包含接口路径、字段、性能目标与权限要求"),
		}, "requirement"),
		Call: func(_ context.Context, raw json.RawMessage) (any, error) {
			var in struct {
				Title       string `json:"title"`
				Requirement string `json:"requirement"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			if strings.TrimSpace(in.Requirement) == "" {
				return map[string]any{"ok": false, "error": "requirement 不能为空"}, nil
			}
			review := requirement.Analyze(in.Title, in.Requirement)
			if err := store.Save(review); err != nil {
				return map[string]any{"ok": false, "error": "保存评审结果失败: " + err.Error()}, nil
			}
			return map[string]any{
				"ok":          true,
				"review_id":   review.ID,
				"title":       review.Title,
				"total_score": review.TotalScore,
				"grade":       review.Grade,
				"dimensions":  review.Dimensions,
				"test_points": review.TestPoints,
				"draft_count": len(review.Drafts),
				"next":        "需要用例草稿时调用 testcase_draft 传 review_id",
			}, nil
		},
	})

	s.Add(&core.Tool{
		Name: "testcase_draft",
		Description: "根据需求评审生成用例草稿：每条草稿带测试类型、优先级、套件、步骤与配置骨架；" +
			"可传 review_id 复用已有评审，或直接传 requirement 现评审；人工确认后在控制台需求评审页转正式用例",
		InputSchema: core.Object(map[string]any{
			"review_id":   core.Prop("string", "已有评审 ID（与 requirement 二选一）"),
			"title":       core.Prop("string", "需求标题（现评审时使用）"),
			"requirement": core.Prop("string", "需求正文（现评审时使用）"),
		}),
		Call: func(_ context.Context, raw json.RawMessage) (any, error) {
			var in struct {
				ReviewID    string `json:"review_id"`
				Title       string `json:"title"`
				Requirement string `json:"requirement"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			var review *model.RequirementReview
			if strings.TrimSpace(in.ReviewID) != "" {
				loaded, err := store.Get(strings.TrimSpace(in.ReviewID))
				if err != nil {
					return map[string]any{"ok": false, "error": err.Error()}, nil
				}
				review = loaded
			} else if strings.TrimSpace(in.Requirement) != "" {
				review = requirement.Analyze(in.Title, in.Requirement)
				if err := store.Save(review); err != nil {
					return map[string]any{"ok": false, "error": "保存评审结果失败: " + err.Error()}, nil
				}
			} else {
				return map[string]any{"ok": false, "error": "请提供 review_id 或 requirement"}, nil
			}
			return map[string]any{
				"ok":          true,
				"review_id":   review.ID,
				"title":       review.Title,
				"drafts":      review.Drafts,
				"draft_count": len(review.Drafts),
				"note":        "草稿需人工确认后转为正式用例；可在控制台需求评审页一键转换",
			}, nil
		},
	})

	s.Add(&core.Tool{
		Name:        "requirement_list",
		Description: "列出最近的需求评审记录：ID、标题、总分等级、状态与草稿数量",
		InputSchema: core.Object(map[string]any{
			"limit": core.Prop("integer", "返回条数，默认 10"),
		}),
		Call: func(_ context.Context, raw json.RawMessage) (any, error) {
			var in struct {
				Limit int `json:"limit"`
			}
			_ = json.Unmarshal(raw, &in)
			if in.Limit <= 0 {
				in.Limit = 10
			}
			list, err := store.List(in.Limit)
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error()}, nil
			}
			items := make([]map[string]any, 0, len(list))
			for _, item := range list {
				items = append(items, map[string]any{
					"id":          item.ID,
					"title":       item.Title,
					"total_score": item.TotalScore,
					"grade":       item.Grade,
					"status":      item.Status,
					"drafts":      len(item.Drafts),
					"updated_at":  item.UpdatedAt,
				})
			}
			return map[string]any{"ok": true, "reviews": items}, nil
		},
	})
}
