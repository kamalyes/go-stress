/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:10:00
 * @FilePath: \go-stress\assistant\about_format.go
 * @Description: 把 stress_about 的结构化结果排成可读说明，避免身份问题直接吐一坨 JSON
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// maxAboutRunes 说明的最大长度：内容已经够详细，再长反而没人读
const maxAboutRunes = 9000

// formatAboutContent 把 stress_about 返回的 JSON 排成中文说明
//
// 直出路径原本会把结果当 JSON 代码块贴出来，「谁开发你」这类问题就会变成
// 一屏原始字段；这里按固定顺序重排成标题、列表与示例，读起来才像回答
func formatAboutContent(content string) string {
	var data map[string]any
	if err := json.Unmarshal([]byte(content), &data); err != nil {
		return formatDirectContent(content)
	}

	var b strings.Builder
	name := aboutString(data["name"])
	tagline := aboutString(data["tagline"])
	if name != "" {
		fmt.Fprintf(&b, "**%s**", name)
		if tagline != "" {
			fmt.Fprintf(&b, " —— %s", tagline)
		}
		b.WriteString("\n\n")
	}
	if summary := aboutString(data["summary"]); summary != "" {
		b.WriteString(summary)
		b.WriteString("\n\n")
	}

	// 作者与版本：身份问题的正面回答
	if author, ok := aboutMap(data["author"]); ok {
		b.WriteString("## 作者与仓库\n")
		fmt.Fprintf(&b, "- 作者：%s（%s）\n", aboutString(author["name"]), aboutString(author["role"]))
		if repo := aboutString(author["repo"]); repo != "" {
			fmt.Fprintf(&b, "- 仓库：%s\n", repo)
		}
		if license := aboutString(author["license"]); license != "" {
			fmt.Fprintf(&b, "- 许可：%s\n", license)
		}
		if contact := aboutString(author["contact"]); contact != "" {
			fmt.Fprintf(&b, "- 联系：%s\n", contact)
		}
		if version := aboutString(data["version"]); version != "" {
			fmt.Fprintf(&b, "- 版本：%s\n", version)
		}
		if written := aboutString(data["written_in"]); written != "" {
			fmt.Fprintf(&b, "- 实现：%s\n", written)
		}
		b.WriteString("\n")
	}

	writeAboutList(&b, "亮点", data["highlights"])
	writeAboutMap(&b, "架构", data["architecture"])
	writeAboutPairs(&b, "能力清单", "支持的协议", "配置来源", data["protocols"], data["config_sources"])
	writeAboutPairs(&b, "断言与提取器", "断言类型", "提取器类型", data["verify_types"], data["extractor_types"])

	if transforms := aboutString(data["transforms"]); transforms != "" {
		b.WriteString("## 断言之外的加工\n")
		fmt.Fprintf(&b, "- 提取器来源：%s\n", strings.Join(aboutList(data["extractor_source"]), "、"))
		fmt.Fprintf(&b, "- 转换管道：%s\n\n", transforms)
	}

	writeAboutMap(&b, "负载模型", data["load_models"])
	writeAboutMap(&b, "数据驱动", data["data_driven"])
	writeAboutMap(&b, "报告与门禁", data["results"])
	writeAboutMap(&b, "CLI 与运行模式", data["cli"])

	if example, ok := aboutMap(data["config_example"]); ok {
		b.WriteString("## 最小可用配置\n")
		if note := aboutString(example["notes"]); note != "" {
			fmt.Fprintf(&b, "%s：\n\n", note)
		}
		fmt.Fprintf(&b, "```yaml\n%s```\n\n", aboutString(example["yaml"]))
	}

	if comparison, ok := aboutMap(data["comparison"]); ok {
		b.WriteString("## 和其它压测工具比\n")
		for _, key := range sortedAboutKeys(comparison) {
			fmt.Fprintf(&b, "- %s：%s\n", key, flattenAboutValue(comparison[key]))
		}
		b.WriteString("\n")
	}

	if assistant, ok := aboutMap(data["assistant"]); ok {
		b.WriteString("## 内置助手能做什么\n")
		if model := aboutString(assistant["model"]); model != "" {
			fmt.Fprintf(&b, "- 模型：%s\n", model)
		}
		for _, item := range aboutList(assistant["can_do"]) {
			fmt.Fprintf(&b, "- %s\n", item)
		}
		b.WriteString("\n")
	}

	if faq, ok := data["faq"].([]any); ok && len(faq) > 0 {
		b.WriteString("## 常见问题\n")
		for _, item := range faq {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			fmt.Fprintf(&b, "- **%s** %s\n", aboutString(entry["q"]), aboutString(entry["a"]))
		}
		b.WriteString("\n")
	}

	writeAboutList(&b, "已知限制", data["limits"])

	if docs, ok := aboutMap(data["docs"]); ok {
		b.WriteString("## 更多资料\n")
		for _, key := range sortedAboutKeys(docs) {
			fmt.Fprintf(&b, "- %s：%s\n", key, flattenAboutValue(docs[key]))
		}
		b.WriteString("\n")
	}

	text, _ := truncateRunes(strings.TrimSpace(b.String())+"\n", maxAboutRunes)
	return text
}

// writeAboutMap 渲染一个「键：值」小节
func writeAboutMap(b *strings.Builder, title string, value any) {
	section, ok := aboutMap(value)
	if !ok || len(section) == 0 {
		return
	}
	b.WriteString("## ")
	b.WriteString(title)
	b.WriteString("\n")
	for _, key := range sortedAboutKeys(section) {
		fmt.Fprintf(b, "- %s：%s\n", key, flattenAboutValue(section[key]))
	}
	b.WriteString("\n")
}

// writeAboutList 渲染一个列表小节
func writeAboutList(b *strings.Builder, title string, value any) {
	items := aboutList(value)
	if len(items) == 0 {
		return
	}
	b.WriteString("## ")
	b.WriteString(title)
	b.WriteString("\n")
	for _, item := range items {
		fmt.Fprintf(b, "- %s\n", item)
	}
	b.WriteString("\n")
}

// writeAboutPairs 把两个列表并排成一小节，省得占两屏
func writeAboutPairs(b *strings.Builder, title, leftTitle, rightTitle string, left, right any) {
	leftItems := aboutList(left)
	rightItems := aboutList(right)
	if len(leftItems) == 0 && len(rightItems) == 0 {
		return
	}
	b.WriteString("## ")
	b.WriteString(title)
	b.WriteString("\n")
	if len(leftItems) > 0 {
		fmt.Fprintf(b, "- %s：%s\n", leftTitle, strings.Join(leftItems, "、"))
	}
	if len(rightItems) > 0 {
		fmt.Fprintf(b, "- %s：%s\n", rightTitle, strings.Join(rightItems, "、"))
	}
	b.WriteString("\n")
}

// flattenAboutValue 把任意值压成一行文本
func flattenAboutValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "是"
		}
		return "否"
	case float64:
		if typed == float64(int64(typed)) {
			return fmt.Sprintf("%d", int64(typed))
		}
		return fmt.Sprintf("%.2f", typed)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := flattenAboutValue(item); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "、")
	case map[string]any:
		parts := make([]string, 0, len(typed))
		for _, key := range sortedAboutKeys(typed) {
			parts = append(parts, fmt.Sprintf("%s=%s", key, flattenAboutValue(typed[key])))
		}
		return strings.Join(parts, "；")
	default:
		return fmt.Sprint(typed)
	}
}

func aboutString(value any) string {
	text, _ := value.(string)
	return text
}

func aboutMap(value any) (map[string]any, bool) {
	section, ok := value.(map[string]any)
	return section, ok
}

func aboutList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text := flattenAboutValue(item); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func sortedAboutKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
