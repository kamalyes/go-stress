/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 16:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 16:00:00
 * @FilePath: \go-stress\mcp\skill_tools.go
 * @Description: 技能自建工具：把可复用的工作方法固化成 YAML 技能，下一轮自动生效
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp/core"

	"github.com/kamalyes/go-stress/internal/assistant/skill"
)

func registerSkillTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "skill_list",
		Description: "列出当前全部技能（内置 + 自建），含名称、标题、触发词、常用工具与来源" +
			"想确认某个技能是否已经生效、或看看有哪些技能可复用，先读它",
		InputSchema: core.Object(nil),
		Call:        core.Bind(s, skillListTool),
	})

	s.Add(&core.Tool{
		Name: "skill_create",
		Description: "把一套可复用的工作方法固化成技能（写到 ~/.go-stress/skills/<name>.yaml），" +
			"之后按触发词自动命中，也可以用 /name 手动启用已经存在同名技能时需要 overwrite=true" +
			"沉淀前先问用户一句「要不要固化成技能」，得到同意再调用",
		InputSchema: core.Object(map[string]any{
			"name":         core.Prop("string", "技能名：小写字母/数字/连字符，同时是 /name 命令，如 jira-sync"),
			"title":        core.Prop("string", "中文标题，展示用，如 Jira 缺陷同步"),
			"description":  core.Prop("string", "一句话说明适用场景"),
			"triggers":     core.ArrayProp("string", "自动命中关键词：用户提问里出现这些词就自动启用该技能"),
			"tools":        core.ArrayProp("string", "该技能优先使用的工具名，如 browser_open、stress_run"),
			"instructions": core.Prop("string", "写给模型的规则正文：步骤顺序、判断标准、禁止事项；越具体越好"),
			"overwrite":    core.Prop("boolean", "同名技能已存在时是否覆盖，默认 false"),
		}, "name", "instructions"),
		Call: core.Bind(s, skillCreateTool),
	})
}

// skillListTool 列出内置与自建技能
func skillListTool(s *core.Registry, _ context.Context, _ json.RawMessage) (any, error) {
	registry := skill.NewRegistry(skill.DefaultDir())
	items, loadErrors := registry.List()

	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		_, builtin := skill.FindBuiltin(item.Name)
		source := "custom"
		if builtin {
			source = "builtin"
		}
		out = append(out, map[string]any{
			"name":        item.Name,
			"title":       item.Title,
			"description": item.Description,
			"triggers":    item.Triggers,
			"tools":       item.Tools,
			"source":      source,
		})
	}

	result := map[string]any{
		"dir":     registry.Dir(),
		"total":   len(out),
		"skills":  out,
		"hint":    "自建技能写进 dir 下的 YAML，改完按 mtime 自动热加载，下一轮对话即可用 /name 启用或按触发词命中",
		"builtin": len(skill.Builtin()),
	}
	if len(loadErrors) > 0 {
		errs := make([]map[string]string, 0, len(loadErrors))
		for _, item := range loadErrors {
			errs = append(errs, map[string]string{"file": item.File, "error": item.Error})
		}
		result["load_errors"] = errs
	}
	return result, nil
}

// skillCreateTool 校验并落盘一个自建技能
func skillCreateTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Name         string   `json:"name"`
		Title        string   `json:"title"`
		Description  string   `json:"description"`
		Triggers     []string `json:"triggers"`
		Tools        []string `json:"tools"`
		Instructions string   `json:"instructions"`
		Overwrite    bool     `json:"overwrite"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	item := skill.New(
		strings.TrimSpace(in.Name),
		strings.TrimSpace(in.Title),
		strings.TrimSpace(in.Description),
		trimList(in.Tools),
		trimList(in.Triggers),
		in.Instructions,
	)

	dir := skill.DefaultDir()
	path, err := skill.Save(dir, item, in.Overwrite)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "dir": dir}, nil
	}

	return map[string]any{
		"ok":       true,
		"name":     strings.TrimPrefix(strings.ToLower(strings.TrimSpace(item.Name)), "/"),
		"path":     path,
		"triggers": trimList(in.Triggers),
		"hint": "已生效：下一轮对话按触发词自动命中，也可以直接输入 /" +
			strings.TrimPrefix(strings.ToLower(strings.TrimSpace(item.Name)), "/") + " 手动启用",
	}, nil
}

// trimList 去掉空白项与首尾空格
func trimList(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
