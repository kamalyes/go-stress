/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 10:00:00
 * @FilePath: \go-stress\internal\mcp\core\validate.go
 * @Description: 工具参数统一校验：按 InputSchema 归一别名、拦截未知键、补齐必填提示，避免模型传错键名白跑失败
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// builtinIDAliases 通用兜底：单实体工具的主键统一叫 id，模型常直觉传 name
var builtinIDAliases = []string{"name"}

// NormalizeArgs 按工具 InputSchema 做参数归一与校验：
//  1. 别名自动归一到规范键（如 id 的别名 name / workflow_id），模型不用为传错键名白跑一次；
//  2. 未知参数直接报错并列明允许的参数与最接近的候选，避免静默忽略导致空参数进入业务逻辑；
//  3. 必填参数缺失时给出别名与已收到参数，方便模型一次改对。
func NormalizeArgs(schema map[string]any, raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}

	// 只处理 object 型 schema；没有 properties 的工具（如无参工具）原样透传
	properties := schemaProperties(schema)
	if len(properties) == 0 {
		return trimmed, nil
	}

	var input map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &input); err != nil {
		return nil, fmt.Errorf("参数解析失败：需要 JSON 对象（形如 {\"key\":\"value\"}）")
	}
	if input == nil {
		input = map[string]json.RawMessage{}
	}

	aliasMap, aliasLabels := buildAliasMap(properties)
	allowed := make([]string, 0, len(properties))
	for key := range properties {
		allowed = append(allowed, key)
	}
	sort.Strings(allowed)

	normalized := make(map[string]json.RawMessage, len(input))
	unknown := make([]string, 0, 2)
	for key, value := range input {
		if _, ok := properties[key]; ok {
			normalized[key] = value
			continue
		}
		// 精确命中别名或大小写变体都归一（如 Name / ID）
		canonical := ""
		if target, ok := aliasMap[key]; ok {
			canonical = target
		} else if target, ok := aliasMap[strings.ToLower(key)]; ok {
			canonical = target
		}
		if canonical == "" {
			unknown = append(unknown, key)
			continue
		}
		// 规范键已有非空值时保留规范键，忽略重复传进来的别名键
		if existing, ok := normalized[canonical]; ok && !isEmptyRaw(existing) {
			continue
		}
		normalized[canonical] = value
	}

	if len(unknown) > 0 {
		sort.Strings(unknown)
		parts := make([]string, 0, len(unknown))
		for _, key := range unknown {
			hint := ""
			if suggestion := closestKey(key, allowed, aliasMap); suggestion != "" {
				hint = "（是否想传 " + suggestion + "？）"
			}
			parts = append(parts, fmt.Sprintf("%q%s", key, hint))
		}
		return nil, fmt.Errorf("参数校验失败：未知参数 %s；允许的参数：%s",
			strings.Join(parts, "、"), describeAllowed(allowed, aliasLabels))
	}

	missing := make([]string, 0, 2)
	for _, required := range schemaRequired(schema) {
		value, ok := normalized[required]
		if !ok || isEmptyRaw(value) {
			label := required
			if aliases := aliasLabels[required]; len(aliases) > 0 {
				label += "（别名：" + strings.Join(aliases, "、") + "）"
			}
			missing = append(missing, label)
		}
	}
	if len(missing) > 0 {
		received := make([]string, 0, len(input))
		for key := range input {
			received = append(received, key)
		}
		sort.Strings(received)
		receivedText := "无"
		if len(received) > 0 {
			receivedText = strings.Join(received, "、")
		}
		return nil, fmt.Errorf("参数校验失败：缺少必填参数 %s；已收到参数：%s；允许的参数：%s",
			strings.Join(missing, "、"), receivedText, describeAllowed(allowed, aliasLabels))
	}

	out, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("参数序列化失败: %w", err)
	}
	return out, nil
}

// guardCall 用 schema 校验包一层工具回调：所有调用入口都走同一套参数校验
func guardCall(tool *Tool) *Tool {
	if tool == nil || tool.Call == nil {
		return tool
	}
	call := tool.Call
	schema := tool.InputSchema
	wrapped := *tool
	wrapped.Call = func(ctx context.Context, args json.RawMessage) (any, error) {
		normalized, err := NormalizeArgs(schema, args)
		if err != nil {
			return nil, err
		}
		return call(ctx, normalized)
	}
	return &wrapped
}

// schemaProperties 取 object schema 的顶层属性定义
func schemaProperties(schema map[string]any) map[string]any {
	if schema == nil {
		return nil
	}
	properties, _ := schema["properties"].(map[string]any)
	return properties
}

// schemaRequired 取 required 列表；兼容 []string 与 []any 两种写法
func schemaRequired(schema map[string]any) []string {
	if schema == nil {
		return nil
	}
	switch raw := schema["required"].(type) {
	case []string:
		return raw
	case []any:
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if name, ok := item.(string); ok {
				out = append(out, name)
			}
		}
		return out
	default:
		return nil
	}
}

// buildAliasMap 构造 别名（小写）→ 规范键 映射，同时收集每个规范键的别名展示列表
func buildAliasMap(properties map[string]any) (map[string]string, map[string][]string) {
	aliasMap := make(map[string]string, len(properties))
	labels := make(map[string][]string, len(properties))
	for canonical, rawProp := range properties {
		prop, _ := rawProp.(map[string]any)
		aliases := make([]string, 0, 2)
		if prop != nil {
			aliases = append(aliases, propAliases(prop)...)
		}
		// id 主键自动支持 name 别名：模型常按直觉把 id 写成 name
		if canonical == "id" {
			hasName := false
			for _, alias := range aliases {
				if strings.EqualFold(alias, "name") {
					hasName = true
					break
				}
			}
			if !hasName {
				aliases = append(aliases, builtinIDAliases...)
			}
		}
		deduped := make([]string, 0, len(aliases))
		for _, alias := range aliases {
			lower := strings.ToLower(strings.TrimSpace(alias))
			if lower == "" || lower == strings.ToLower(canonical) {
				continue
			}
			if _, exists := properties[alias]; exists {
				continue
			}
			if _, taken := aliasMap[lower]; taken {
				continue
			}
			aliasMap[lower] = canonical
			deduped = append(deduped, alias)
		}
		if len(deduped) > 0 {
			labels[canonical] = deduped
		}
	}
	return aliasMap, labels
}

// propAliases 读取属性上声明的 aliases，兼容 []string 与 []any
func propAliases(prop map[string]any) []string {
	switch raw := prop["aliases"].(type) {
	case []string:
		return raw
	case []any:
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if alias, ok := item.(string); ok {
				out = append(out, alias)
			}
		}
		return out
	default:
		return nil
	}
}

// isEmptyRaw 判断原始 JSON 值是否等于「未填写」：空串、null、空对象、空数组
func isEmptyRaw(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return true
	}
	switch string(trimmed) {
	case `""`, "null", "{}", "[]":
		return true
	}
	return false
}

// describeAllowed 拼接允许参数清单，带别名的写成 id（别名 name）
func describeAllowed(allowed []string, labels map[string][]string) string {
	parts := make([]string, 0, len(allowed))
	for _, key := range allowed {
		if aliases := labels[key]; len(aliases) > 0 {
			parts = append(parts, key+"（别名 "+strings.Join(aliases, "、")+"）")
			continue
		}
		parts = append(parts, key)
	}
	return strings.Join(parts, "、")
}

// closestKey 在允许参数与别名里找最接近的候选，用于「是否想传 xxx」提示
func closestKey(input string, allowed []string, aliasMap map[string]string) string {
	target := strings.ToLower(strings.TrimSpace(input))
	if target == "" {
		return ""
	}
	best := ""
	bestDistance := 3
	check := func(candidate, canonical string) {
		distance := editDistance(target, strings.ToLower(candidate))
		if distance < bestDistance {
			bestDistance = distance
			best = canonical
		}
	}
	for _, key := range allowed {
		check(key, key)
	}
	for alias, canonical := range aliasMap {
		check(alias, canonical)
	}
	// 前缀/包含关系也视为接近（如 workflow → workflow_id）
	if best == "" {
		for _, key := range allowed {
			lower := strings.ToLower(key)
			if strings.Contains(lower, target) || strings.Contains(target, lower) {
				return key
			}
		}
	}
	return best
}

// editDistance 经典 Levenshtein 距离
func editDistance(left, right string) int {
	leftRunes := []rune(left)
	rightRunes := []rune(right)
	if len(leftRunes) == 0 {
		return len(rightRunes)
	}
	if len(rightRunes) == 0 {
		return len(leftRunes)
	}
	prev := make([]int, len(rightRunes)+1)
	curr := make([]int, len(rightRunes)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(leftRunes); i++ {
		curr[0] = i
		for j := 1; j <= len(rightRunes); j++ {
			cost := 1
			if leftRunes[i-1] == rightRunes[j-1] {
				cost = 0
			}
			curr[j] = min3(curr[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(rightRunes)]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}
