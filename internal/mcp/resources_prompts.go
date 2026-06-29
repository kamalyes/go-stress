/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\resources_prompts.go
 * @Description: MCP resources 与 prompts 能力：暴露压测资源库与内置提示词模板
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/resource"
)

// 资源 URI 前缀
const resourceURIPrefix = "go-stress://resources/"

// mcpPrompt 内置提示词模板
type mcpPrompt struct {
	Name        string
	Description string
	Arguments   []map[string]any
	Build       func(args map[string]string) string
}

// builtinPrompts MCP prompts 模板：面向常见压测任务，参数化后可被任意 MCP 客户端复用
var builtinPrompts = []mcpPrompt{
	{
		Name:        "stress-case-design",
		Description: "根据接口描述设计压测用例与达标线",
		Arguments: []map[string]any{
			{"name": "target", "description": "被测接口或服务描述", "required": true},
			{"name": "goal", "description": "目标 QPS / 并发 / 达标线", "required": false},
		},
		Build: func(args map[string]string) string {
			return fmt.Sprintf("请为以下目标设计 go-stress 压测配置：%s\n目标：%s\n"+
				"先读 stress_config_schema 与 stress_resource_search 的模板，再用 stress_quick_config 生成，最后 stress_validate_config 校验。",
				args["target"], firstNonEmptyArg(args["goal"], "未指定，先给最小冒烟配置并给出达标线建议"))
		},
	},
	{
		Name:        "report-attribution",
		Description: "对压测报告做失败归因与长尾分析",
		Arguments: []map[string]any{
			{"name": "run_id", "description": "报告 run_id", "required": true},
		},
		Build: func(args map[string]string) string {
			return fmt.Sprintf("请分析报告 %s：先 stress_report_analyze 读摘要，再按「成功率 → 状态码分布 → 错误 TopN → p95/p99 长尾」给出归因，"+
				"结论必须带数字，并给出可执行的下一步排查建议。", args["run_id"])
		},
	},
	{
		Name:        "failure-diagnosis",
		Description: "诊断试跑失败原因并给出最小修复补丁",
		Arguments: []map[string]any{
			{"name": "error", "description": "失败现象或错误信息", "required": true},
			{"name": "config", "description": "相关配置片段", "required": false},
		},
		Build: func(args map[string]string) string {
			return fmt.Sprintf("试跑失败：%s\n配置片段：%s\n请归类失败原因（变量未定义/断言不匹配/依赖顺序/脚本异常/目标不可达），"+
				"给出只改相关字段的最小修复 diff，并说明如何验证。", args["error"], firstNonEmptyArg(args["config"], "未提供"))
		},
	},
	{
		Name:        "agent-workflow",
		Description: "按 go-stress Agent 工作流执行任务：背景 → 前置条件 → 编号步骤 → 验证与回报",
		Arguments: []map[string]any{
			{"name": "goal", "description": "用户目标或接口/压测场景描述", "required": true},
			{"name": "workflow", "description": "可选指定工作流 id（来自 workflow_list，如 write_case / har_to_case / diagnose_run）", "required": false},
		},
		Build: func(args map[string]string) string {
			workflow := firstNonEmptyArg(args["workflow"], "未指定：先把目标原文交给 workflow_match 识别（看 recommended.confidence），低置信度再用 workflow_list 对比")
			return fmt.Sprintf("请按 Agent 工作流完成以下任务：\n目标：%s\n指定工作流：%s\n"+
				"执行方式：1) 先用 workflow_match 把目标原文打分识别工作流，再用 workflow_get 读取背景、前置条件、步骤、gate 与 plan_template；"+
				"2) 先用 task_plan 提交 title/background/prerequisites/编号步骤（status=todo）；"+
				"3) 按 steps 顺序执行，每步完成后用 gate 校验并整表更新 task_plan（doing/done），未过 gate 先修复再继续；"+
				"4) 最终回报：已完成哪些步骤、关键数字（QPS/成功率/P95/退出码）、结论与下一步建议。", args["goal"], workflow)
		},
	},
}

// firstNonEmptyArg 取第一个非空参数
func firstNonEmptyArg(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// resourceStore 资源库读取器：优先用户目录落盘，缺失时退回内置资源
func (s *Server) resourceStore() *resource.Store {
	return resource.NewStore(resource.DefaultDir())
}

// listResources resources/list 结果
func (s *Server) listResources() map[string]any {
	list, _ := s.resourceStore().List()
	items := make([]map[string]any, 0, len(list))
	for _, item := range list {
		items = append(items, map[string]any{
			"uri":         resourceURIPrefix + item.ID,
			"name":        item.Name,
			"description": item.Description,
			"mimeType":    resourceMimeType(item.Name),
		})
	}
	return map[string]any{"resources": items}
}

// readResource resources/read 结果
func (s *Server) readResource(params json.RawMessage) (any, *rpcErrorBody) {
	var p struct {
		URI string `json:"uri"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcErrorBody{Code: codeInvalidParams, Message: "resources/read 参数解析失败: " + err.Error()}
	}
	id := strings.TrimPrefix(strings.TrimSpace(p.URI), resourceURIPrefix)
	item, ok := s.resourceStore().Find(id)
	if !ok {
		return nil, &rpcErrorBody{Code: codeInvalidParams, Message: "资源不存在: " + p.URI}
	}
	return map[string]any{
		"contents": []map[string]any{{
			"uri":      resourceURIPrefix + item.ID,
			"mimeType": resourceMimeType(item.Name),
			"text":     item.Content,
		}},
	}, nil
}

// resourceMimeType 按扩展名推断 MIME 类型
func resourceMimeType(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".json"):
		return "application/json"
	case strings.HasSuffix(lower, ".yaml"), strings.HasSuffix(lower, ".yml"):
		return "application/yaml"
	case strings.HasSuffix(lower, ".md"):
		return "text/markdown"
	default:
		return "text/plain"
	}
}

// listPrompts prompts/list 结果
func (s *Server) listPrompts() map[string]any {
	items := make([]map[string]any, 0, len(builtinPrompts))
	for _, prompt := range builtinPrompts {
		items = append(items, map[string]any{
			"name":        prompt.Name,
			"description": prompt.Description,
			"arguments":   prompt.Arguments,
		})
	}
	return map[string]any{"prompts": items}
}

// getPrompt prompts/get 结果
func (s *Server) getPrompt(params json.RawMessage) (any, *rpcErrorBody) {
	var p struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcErrorBody{Code: codeInvalidParams, Message: "prompts/get 参数解析失败: " + err.Error()}
	}
	for _, prompt := range builtinPrompts {
		if prompt.Name != strings.TrimSpace(p.Name) {
			continue
		}
		text := prompt.Build(p.Arguments)
		return map[string]any{
			"description": prompt.Description,
			"messages": []map[string]any{{
				"role":    "user",
				"content": map[string]any{"type": "text", "text": text},
			}},
		}, nil
	}
	return nil, &rpcErrorBody{Code: codeInvalidParams, Message: "提示词不存在: " + p.Name}
}
