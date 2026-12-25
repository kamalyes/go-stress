/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 05:00:00
 * @FilePath: \go-stress\internal\mcp\stress\memory_bridge.go
 * @Description: 跨工具记忆桥：MCP 客户端可检索/写入 go-stress 长期记忆，与助手共用同一份存储
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/memory"
	"github.com/kamalyes/go-stress/internal/mcp/core"
)

func registerMemoryBridgeTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "memory_search",
		Description: "检索 go-stress 长期记忆：按关键词/向量召回与当前压测问题相关的结论、经验、反思与偏好。" +
			"开工前查同类接口的达标线、依赖链与踩坑；可按 kind / scope / status 过滤，scope 为空时不过滤。",
		InputSchema: core.Object(map[string]any{
			"query":  core.Prop("string", "检索词或问题，如「登录接口 token 依赖」「p95 达标线」"),
			"kind":   core.Prop("string", "可选：fact / preference / conclusion / experience / reflection"),
			"scope":  core.Prop("string", "可选：global / project / env / session"),
			"status": core.Prop("string", "可选：active / pending / superseded / expired，默认只召回生效条目"),
			"top_k":  core.Prop("integer", "最多返回条数，默认 5，最大 20"),
		}, "query"),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Query  string `json:"query"`
				Kind   string `json:"kind"`
				Scope  string `json:"scope"`
				Status string `json:"status"`
				TopK   int    `json:"top_k"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			query := strings.TrimSpace(in.Query)
			if query == "" {
				return nil, fmt.Errorf("query 不能为空：请输入要检索的压测问题或关键词")
			}
			topK := in.TopK
			if topK <= 0 {
				topK = 5
			}
			if topK > 20 {
				topK = 20
			}
			store := memory.SharedStore("")
			filter := memory.Filter{
				Kind:   memory.Kind(strings.TrimSpace(in.Kind)),
				Scope:  memory.Scope(strings.TrimSpace(in.Scope)),
				Status: memory.Status(strings.TrimSpace(in.Status)),
			}
			hits := store.Query(nil, query, topK, filter)
			results := make([]map[string]any, 0, len(hits))
			for _, hit := range hits {
				results = append(results, memoryView(hit.Memory, hit.Score))
			}
			return map[string]any{
				"schema_version": schemaVersion,
				"kind":           "memory_search",
				"query":          query,
				"count":          len(results),
				"results":        results,
				"hint":           "命中的经验/反思可直接复用；需要补充新结论用 memory_upsert 写入",
			}, nil
		},
	})

	s.Add(&core.Tool{
		Name: "memory_upsert",
		Description: "写入或更新 go-stress 长期记忆：相同/近似文本自动去重合并；scope 留空或 auto 时按内容自我学习归类（通用/项目/环境/会话）。" +
			"适合记录压测结论、达标线、依赖链经验与失败反思；trigger/rule/evidence 可让记忆变成可执行规则。",
		InputSchema: core.Object(map[string]any{
			"text":       core.Prop("string", "记忆正文（陈述句，120 字内最佳）"),
			"kind":       core.Prop("string", "fact / preference / conclusion / experience / reflection"),
			"scope":      core.Prop("string", "可选：auto（默认，自动学习）/ global / project / env / session"),
			"trigger":    core.Prop("string", "可选：什么场景下该想起它"),
			"rule":       core.Prop("string", "可选：一句话可执行规则/做法"),
			"evidence":   core.Prop("string", "可选：验证证据或报告数字"),
			"verified":   core.Prop("boolean", "可选：是否已真实验证"),
			"expires_at": core.Prop("string", "可选：过期时间 RFC3339，如 2027-01-01T00:00:00+08:00"),
			"status":     core.Prop("string", "可选：active / pending / superseded / expired"),
		}, "text"),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Text      string `json:"text"`
				Kind      string `json:"kind"`
				Scope     string `json:"scope"`
				Trigger   string `json:"trigger"`
				Rule      string `json:"rule"`
				Evidence  string `json:"evidence"`
				Verified  bool   `json:"verified"`
				ExpiresAt string `json:"expires_at"`
				Status    string `json:"status"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			if strings.TrimSpace(in.Text) == "" {
				return nil, fmt.Errorf("text 不能为空")
			}
			item := memory.Memory{
				Text:     in.Text,
				Kind:     memory.Kind(strings.TrimSpace(in.Kind)),
				Scope:    memory.Scope(strings.TrimSpace(in.Scope)),
				Trigger:  in.Trigger,
				Rule:     in.Rule,
				Evidence: in.Evidence,
				Verified: in.Verified,
				Status:   memory.Status(strings.TrimSpace(in.Status)),
				Source:   "mcp",
			}
			if raw := strings.TrimSpace(in.ExpiresAt); raw != "" {
				parsed, err := time.Parse(time.RFC3339, raw)
				if err != nil {
					return nil, fmt.Errorf("expires_at 需为 RFC3339 格式: %w", err)
				}
				item.ExpiresAt = &parsed
			}
			saved, err := memory.SharedStore("").Add(item)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"schema_version": schemaVersion,
				"kind":           "memory_upsert",
				"ok":             true,
				"memory":         memoryView(saved, 0),
				"hint":           "已写入共享记忆库；助手下一轮对话会按相关性召回",
			}, nil
		},
	})
}

// memoryView 记忆的跨工具展示结构
func memoryView(item memory.Memory, score float64) map[string]any {
	view := map[string]any{
		"id":         item.ID,
		"kind":       string(item.Kind),
		"text":       item.Text,
		"scope":      string(item.Scope),
		"source":     item.Source,
		"hits":       item.Hits,
		"verified":   item.Verified,
		"status":     string(item.Status),
		"updated_at": item.UpdatedAt,
	}
	if score > 0 {
		view["score"] = score
	}
	if item.Trigger != "" {
		view["trigger"] = item.Trigger
	}
	if item.Rule != "" {
		view["rule"] = item.Rule
	}
	if item.Evidence != "" {
		view["evidence"] = item.Evidence
	}
	if item.ExpiresAt != nil {
		view["expires_at"] = item.ExpiresAt
	}
	return view
}
