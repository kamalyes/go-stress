/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:30:00
 * @FilePath: \go-stress\mcp\browser\schema.go
 * @Description: 浏览器工具用的极简 JSON Schema 构造器
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

// objectSchema 构造只含 object 的 JSON Schema
func objectSchema(properties map[string]any, required ...string) map[string]any {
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

// prop 单个属性
func prop(typ, description string) map[string]any {
	return map[string]any{"type": typ, "description": description}
}
