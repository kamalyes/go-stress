/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\core\schema.go
 * @Description: MCP 工具注册表与共享基建：各能力子包只依赖这里，不反向依赖 Server
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package core

import "strings"

// Object 构造只含 object 的 JSON Schema
func Object(properties map[string]any, required ...string) map[string]any {
	if properties == nil {
		properties = map[string]any{}
	}
	schema := map[string]any{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// Prop 单个属性
func Prop(typ, description string) map[string]any {
	return map[string]any{"type": typ, "description": description}
}

// ArrayProp 数组属性
func ArrayProp(itemType, description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": description,
		"items":       map[string]any{"type": itemType},
	}
}

// WithAliases 给属性声明兼容别名：模型按直觉传错键名时由参数校验层自动归一到规范键，
// 别名同时写进 description 供模型直接看到，从源头减少一次白跑
func WithAliases(prop map[string]any, aliases ...string) map[string]any {
	if prop == nil {
		return prop
	}
	cleaned := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		trimmed := strings.TrimSpace(alias)
		if trimmed == "" {
			continue
		}
		cleaned = append(cleaned, trimmed)
	}
	if len(cleaned) == 0 {
		return prop
	}
	prop["aliases"] = cleaned
	if desc, ok := prop["description"].(string); ok && desc != "" {
		prop["description"] = desc + "（别名：" + strings.Join(cleaned, "、") + "）"
	}
	return prop
}
