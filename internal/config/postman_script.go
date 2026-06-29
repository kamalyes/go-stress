/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\config\postman_script.go
 * @Description: Postman 测试脚本转断言与提取
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// extractPostmanScript 从 Postman 测试脚本里识别断言与变量提取器
func extractPostmanScript(entry *postmanEntry, ctx *postmanContext) ([]VerifyConfig, []ExtractorConfig) {
	if len(entry.events) == 0 {
		return nil, nil
	}
	verify := make([]VerifyConfig, 0)
	extractors := make([]ExtractorConfig, 0)
	seenVerify := map[string]bool{}
	seenExtractor := map[string]bool{}
	for _, event := range entry.events {
		listen := strings.ToLower(strings.TrimSpace(event.Listen))
		script := strings.TrimSpace(strings.Join(event.Script.Exec, "\n"))
		if script == "" {
			continue
		}
		switch listen {
		case "test":
			remaining := script
			// 状态码断言
			for _, match := range postmanStatusTest.FindAllStringSubmatch(script, -1) {
				code := 0
				_, _ = fmt.Sscanf(match[1], "%d", &code)
				key := fmt.Sprintf("status:%d", code)
				if code > 0 && !seenVerify[key] {
					seenVerify[key] = true
					verify = append(verify, VerifyConfig{
						Type:        VerifyTypeStatusCode,
						Operator:    "=",
						Expect:      code,
						Description: "Postman 测试脚本状态码断言",
					})
				}
			}
			remaining = postmanStatusTest.ReplaceAllString(remaining, "")
			// JSONPath 断言：pm.expect(jsonData.data.id).to.eql(1)
			for _, match := range postmanJSONPathExpect.FindAllStringSubmatch(script, -1) {
				jsonPath := postmanSelectorToJSONPath(match[1])
				operator := postmanExpectOperator(match[2])
				if jsonPath == "" || operator == "" {
					continue
				}
				expectRaw := strings.TrimSpace(match[3])
				var expect any
				if operator == "regex" {
					expect = trimPostmanRegexLiteral(expectRaw)
				} else if literal, ok := parsePostmanLiteral(expectRaw); ok {
					expect = literal
				} else {
					continue
				}
				key := fmt.Sprintf("jsonpath:%s:%s:%v", jsonPath, operator, expect)
				if seenVerify[key] {
					continue
				}
				seenVerify[key] = true
				verify = append(verify, VerifyConfig{
					Type:        VerifyTypeJSONPath,
					JSONPath:    jsonPath,
					Operator:    ExpectOperator(operator),
					Expect:      expect,
					Description: "Postman 测试脚本 JSONPath 断言",
				})
			}
			remaining = postmanJSONPathExpect.ReplaceAllString(remaining, "")
			// 响应正文包含 / 正则
			for _, match := range postmanTextInclude.FindAllStringSubmatch(script, -1) {
				text, ok := parsePostmanLiteral(match[1])
				if !ok {
					continue
				}
				expect, _ := text.(string)
				key := "contains:" + expect
				if seenVerify[key] {
					continue
				}
				seenVerify[key] = true
				verify = append(verify, VerifyConfig{
					Type:        VerifyTypeContains,
					Expect:      expect,
					Description: "Postman 测试脚本正文包含断言",
				})
			}
			remaining = postmanTextInclude.ReplaceAllString(remaining, "")
			for _, match := range postmanTextMatch.FindAllStringSubmatch(script, -1) {
				pattern := unescapePostmanRegex(match[1])
				key := "regex:" + pattern
				if seenVerify[key] {
					continue
				}
				seenVerify[key] = true
				verify = append(verify, VerifyConfig{
					Type:        VerifyTypeRegex,
					Expect:      pattern,
					Description: "Postman 测试脚本正则断言",
				})
			}
			remaining = postmanTextMatch.ReplaceAllString(remaining, "")
			// 响应头断言
			for _, match := range postmanHeaderExpect.FindAllStringSubmatch(script, -1) {
				expectRaw := strings.TrimSpace(match[3])
				literal, ok := parsePostmanLiteral(expectRaw)
				if !ok {
					literal = strings.Trim(expectRaw, `"'`)
				}
				expect := fmt.Sprint(literal)
				operator := postmanExpectOperator(match[2])
				key := "header:" + strings.ToLower(match[1]) + ":" + operator + ":" + expect
				if seenVerify[key] {
					continue
				}
				seenVerify[key] = true
				verify = append(verify, VerifyConfig{
					Type:        VerifyType("HEADER"),
					JSONPath:    match[1],
					Operator:    ExpectOperator(operator),
					Expect:      expect,
					Description: "Postman 测试脚本响应头断言",
				})
			}
			remaining = postmanHeaderExpect.ReplaceAllString(remaining, "")
			// 响应耗时断言
			for _, match := range postmanResponseTime.FindAllStringSubmatch(script, -1) {
				code := 0
				_, _ = fmt.Sscanf(match[2], "%d", &code)
				if code <= 0 {
					continue
				}
				operator := map[string]string{
					"below":    "<",
					"at.most":  "<=",
					"above":    ">",
					"at.least": ">=",
				}[match[1]]
				key := fmt.Sprintf("time:%s:%d", operator, code)
				if seenVerify[key] {
					continue
				}
				seenVerify[key] = true
				verify = append(verify, VerifyConfig{
					Type:        VerifyType("RESPONSE_TIME"),
					Operator:    ExpectOperator(operator),
					Expect:      code,
					Description: "Postman 测试脚本响应耗时断言",
				})
			}
			remaining = postmanResponseTime.ReplaceAllString(remaining, "")
			// 变量提取：pm.environment.set("token", jsonData.data.token)
			for _, match := range postmanExtractorJSONPath.FindAllStringSubmatch(script, -1) {
				name := strings.TrimSpace(match[1])
				jsonPath := postmanSelectorToJSONPath(match[2])
				if name == "" || jsonPath == "" || seenExtractor["var:"+name] {
					continue
				}
				seenExtractor["var:"+name] = true
				extractors = append(extractors, ExtractorConfig{
					Name:     name,
					Source:   ExtractorSourceResponse,
					Type:     ExtractorTypeJSONPath,
					JSONPath: jsonPath,
				})
			}
			remaining = postmanExtractorJSONPath.ReplaceAllString(remaining, "")
			for _, match := range postmanExtractorHeader.FindAllStringSubmatch(script, -1) {
				name := strings.TrimSpace(match[1])
				header := strings.TrimSpace(match[2])
				if name == "" || header == "" || seenExtractor["var:"+name] {
					continue
				}
				seenExtractor["var:"+name] = true
				extractors = append(extractors, ExtractorConfig{
					Name:   name,
					Source: ExtractorSourceResponse,
					Type:   ExtractorTypeHeader,
					Header: header,
				})
			}
			remaining = postmanExtractorHeader.ReplaceAllString(remaining, "")
			// 纯取数赋值（var jsonData = pm.response.json();）只为后续断言服务，视为已理解
			remaining = postmanJSONDataAssign.ReplaceAllString(remaining, "")
			if postmanUnmatchedScript.MatchString(remaining) {
				ctx.warnings = append(ctx.warnings, fmt.Sprintf("请求 %s 的测试脚本部分内容未自动转换，已识别常见断言与变量提取", entryLabel(entry)))
			}
		case "prerequest":
			ctx.warnings = append(ctx.warnings, fmt.Sprintf("请求 %s 的 Pre-request 脚本未自动转换，请按需迁移到脚本钩子", entryLabel(entry)))
		}
	}
	if len(verify) == 0 {
		verify = nil
	}
	if len(extractors) == 0 {
		extractors = nil
	}
	return verify, extractors
}

// postmanSelectorToJSONPath 把 Postman 的 jsonData.foo['bar'] 选择器转成 JSONPath
func postmanSelectorToJSONPath(selector string) string {
	trimmed := strings.TrimSpace(selector)
	if trimmed == "" {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("$")
	for i := 0; i < len(trimmed); i++ {
		switch trimmed[i] {
		case '\'':
			builder.WriteByte('"')
		case '"':
			builder.WriteByte('"')
		default:
			builder.WriteByte(trimmed[i])
		}
	}
	return builder.String()
}

// postmanExpectOperator 把 Postman chai 断言映射成 go-stress 操作符
func postmanExpectOperator(raw string) string {
	switch strings.TrimSpace(raw) {
	case "eql", "equal", "deep.equal":
		return "="
	case "include", "contain":
		return "contains"
	case "above":
		return ">"
	case "below":
		return "<"
	case "at.least":
		return ">="
	case "at.most":
		return "<="
	case "match":
		return "regex"
	default:
		return ""
	}
}

// trimPostmanRegexLiteral 去掉 /pattern/flags 的外层
func trimPostmanRegexLiteral(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "/") {
		if idx := strings.LastIndex(trimmed, "/"); idx > 0 {
			return unescapePostmanRegex(trimmed[1:idx])
		}
	}
	return unescapePostmanRegex(strings.Trim(trimmed, `"'`))
}

// unescapePostmanRegex 还原脚本里的正则转义
func unescapePostmanRegex(raw string) string {
	replacer := strings.NewReplacer(`\/`, `/`, `\\`, `\`)
	return replacer.Replace(raw)
}

// parsePostmanLiteral 解析 Postman 断言里的字面量（字符串 / 数字 / 布尔 / null）
func parsePostmanLiteral(raw string) (any, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}
	if strings.HasPrefix(trimmed, "'") && strings.HasSuffix(trimmed, "'") && len(trimmed) >= 2 {
		trimmed = `"` + strings.ReplaceAll(strings.Trim(trimmed, "'"), `"`, `\"`) + `"`
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err == nil {
		return value, true
	}
	if code, err := strconv.Atoi(trimmed); err == nil {
		return code, true
	}
	return nil, false
}

// collectTemplateVariables 把模板里引用的变量从候选表复制到最终变量表
func collectTemplateVariables(text string, candidates, used map[string]any) {
	if text == "" || !strings.Contains(text, "{{") {
		return
	}
	for _, match := range postmanGoStressVarPattern.FindAllStringSubmatch(text, -1) {
		name := match[1]
		if _, exists := used[name]; exists {
			continue
		}
		if value, ok := candidates[name]; ok {
			used[name] = value
		}
	}
}
