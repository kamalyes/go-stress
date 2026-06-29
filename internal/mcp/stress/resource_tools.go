/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\stress\resource_tools.go
 * @Description: 结构化压测资源库 MCP 工具：自然语言检索与按 ID 读取模板/样例/排查清单
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/resource"
	"github.com/kamalyes/go-stress/internal/mcp/core"
)

func registerResourceTools(s *core.Registry) {
	store := resource.NewStore("")

	s.Add(&core.Tool{
		Name: "stress_resource_search",
		Description: "按自然语言检索内置压测资源库：配置模板（templates）、请求体样例（payloads）、" +
			"场景操作指引（skills）与异常排查清单（diagnostics）；返回匹配资源的 ID、描述与引用路径，" +
			"引用时标注 [资源:路径]；需要正文再用 stress_resource_read 读取",
		InputSchema: core.Object(map[string]any{
			"query": core.Prop("string", "自然语言问题或关键词，如「登录 token 依赖链 模板」「429 限流排查」"),
			"top_k": core.Prop("integer", "返回条数，默认 3，最大 10"),
		}, "query"),
		Call: func(_ context.Context, raw json.RawMessage) (any, error) {
			var in struct {
				Query string `json:"query"`
				TopK  int    `json:"top_k"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			topK := in.TopK
			if topK <= 0 {
				topK = 3
			}
			if topK > 10 {
				topK = 10
			}
			hits := store.Search(in.Query, topK)
			items := make([]map[string]any, 0, len(hits))
			for _, hit := range hits {
				items = append(items, map[string]any{
					"id":          hit.ID,
					"category":    hit.Category,
					"description": hit.Description,
					"tags":        hit.Tags,
					"usage":       hit.Usage,
					"score":       hit.Score,
					"citation":    "[资源:" + hit.Path + "]",
				})
			}
			return map[string]any{
				"query": in.Query,
				"total": len(items),
				"hits":  items,
				"note":  "引用资源时标注 [资源:路径]；需要正文用 stress_resource_read",
			}, nil
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_resource_read",
		Description: "按资源 ID（category/文件名，如 templates/login-chain.yaml）读取压测资源正文，用于复用模板或按清单排查",
		InputSchema: core.Object(map[string]any{
			"id": core.WithAliases(core.Prop("string", "资源 ID 或路径，如 templates/login-chain.yaml"), "name", "resource_id", "path"),
		}, "id"),
		Call: func(_ context.Context, raw json.RawMessage) (any, error) {
			var in struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			item, ok := store.Find(strings.TrimSpace(in.ID))
			if !ok {
				return map[string]any{
					"ok":    false,
					"error": "资源不存在: " + in.ID,
					"hint":  "先用 stress_resource_search 检索可用资源",
				}, nil
			}
			return map[string]any{
				"ok":          true,
				"id":          item.ID,
				"category":    item.Category,
				"description": item.Description,
				"usage":       item.Usage,
				"citation":    "[资源:" + item.Path + "]",
				"content":     item.Content,
			}, nil
		},
	})
}
