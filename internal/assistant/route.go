/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\assistant\route.go
 * @Description: 只读意图的规则路由：命中就直调 MCP 工具，省掉一次模型决策
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"bytes"
	"encoding/json"
	"strings"
)

// maxRouteRunes 参与路由匹配的最大长度
//
// 长需求往往带多个目标，硬规则容易误判；超过这个长度直接交给模型，
// 宁可多花一次调用，也不要绕过模型自作主张
const maxRouteRunes = 200

// maxDirectRunes 直出内容的展示上限
const maxDirectRunes = 6000

// Route 一次命中的直出路由
type Route struct {
	Tool      string
	Arguments string
	// Reason 命中的关键词，便于日志与调试
	Reason string
}

// directRule 一条只读意图规则；只收录无参数、结果确定的工具
//
// 带自由参数的工具（stress_run / stress_validate_config）不进来：
// 参数抽错比多问一次模型代价高得多固定参数的录制开关除外——
// 用哪个 action 由关键词唯一确定，不需要模型再判断一轮
type directRule struct {
	tool string
	// arguments 固定入参；为空表示 {}
	arguments string
	// mutating 会改变系统状态的规则：命中要更保守，避免把「为什么开始录制失败」当成命令执行
	mutating bool
	keywords []string
}

// directRules 顺序即优先级
//
// 「分析报告」比「列出报告」更具体，必须排在前面，
// 否则「分析一下最近的报告」会先被 report_list 截走；
// 身份类问题放最前面：答案固定，不该让模型翻文件去猜作者是谁
var directRules = []directRule{
	{
		tool: "stress_about",
		keywords: []string{
			"谁开发你", "谁开发的", "谁写的", "作者是谁", "你是谁的", "你是谁",
			"你是什么", "介绍下你自己", "介绍一下你自己", "你叫什么",
		},
	},
	{
		tool: "stress_report_analyze",
		keywords: []string{
			"最近一次报告", "上次报告", "上一次报告", "刚才的报告", "刚跑的报告",
			"最近的报告", "分析报告", "报告分析", "报告怎么样", "结果怎么样",
		},
	},
	{
		tool: "stress_report_list",
		keywords: []string{
			"历史报告", "报告列表", "列出报告", "有哪些报告", "跑过哪些",
			"运行记录", "最近的运行", "几次运行",
		},
	},
	{
		tool: "cluster_tasks",
		keywords: []string{
			"任务列表", "有哪些任务", "在跑的任务", "正在跑的任务", "最近的任务", "跑了哪些任务",
		},
	},
	{
		tool: "stress_capabilities",
		keywords: []string{
			"有哪些工具", "能做什么", "支持什么", "能力清单", "工具列表", "你会什么",
		},
	},
	{
		tool: "stress_config_schema",
		keywords: []string{
			"配置怎么写", "配置字段", "yaml 怎么写", "yaml怎么写", "配置格式", "配置模板",
		},
	},
	// 录制代理的开关与查看：语义唯一，直接调工具比让模型猜动作快
	{
		tool:      "stress_record",
		arguments: `{"action":"start"}`,
		mutating:  true,
		keywords:  []string{"开始录制", "开启录制", "开始抓包", "帮我录制", "录制一下", "抓个包"},
	},
	{
		tool:      "stress_record",
		arguments: `{"action":"stop"}`,
		mutating:  true,
		keywords:  []string{"停止录制", "停止抓包", "结束录制", "关闭录制"},
	},
	{
		tool:      "stress_record",
		arguments: `{"action":"clear"}`,
		mutating:  true,
		keywords:  []string{"清空录制", "清空抓包", "删除录制内容"},
	},
	{
		tool:      "stress_record",
		arguments: `{"action":"status"}`,
		keywords:  []string{"录制状态", "录到了什么", "录了哪些", "抓到了什么", "抓包结果", "录到了哪些"},
	},
	{
		tool:      "stress_record",
		arguments: `{"action":"ca"}`,
		keywords:  []string{"录制证书", "根证书", "安装证书", "录制代理怎么配"},
	},
	{
		tool:      "stress_record",
		arguments: `{"action":"analyze"}`,
		keywords:  []string{"分析录制", "录制分析", "录制的接口", "录到的接口", "刚才录的接口"},
	},
}

// matchDirectRoute 判断输入是否命中只读工具规则
func matchDirectRoute(input string) (Route, bool) {
	text := strings.ToLower(strings.TrimSpace(input))
	if text == "" || len([]rune(text)) > maxRouteRunes {
		return Route{}, false
	}

	for _, rule := range directRules {
		// 会改状态的规则遇到「为什么/怎么/失败」这类提问就不接管，交给模型判断
		if rule.mutating && looksLikeTroubleshooting(text) {
			continue
		}
		for _, keyword := range rule.keywords {
			if strings.Contains(text, strings.ToLower(keyword)) {
				args := rule.arguments
				if args == "" {
					args = "{}"
				}
				return Route{Tool: rule.tool, Arguments: args, Reason: keyword}, true
			}
		}
	}
	return Route{}, false
}

// looksLikeTroubleshooting 判断输入是在问问题/报故障，而不是下指令
func looksLikeTroubleshooting(text string) bool {
	for _, marker := range []string{
		"为什么", "为何", "怎么", "如何", "没反应", "失败", "报错", "错误", "不了", "不能", "吗", "？", "?",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// formatDirectContent 把工具结果包成 Markdown，供终端与 Web 直接展示
//
// JSON 会重排缩进后用 json 代码块包起来；其它内容按纯文本处理
// 不在这里做业务格式化：结果结构由工具自己定义，助手只负责原样呈现
func formatDirectContent(content string) string {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return "（工具没有返回内容）"
	}

	code := ""
	if json.Valid([]byte(trimmed)) && len([]rune(trimmed)) <= maxDirectRunes {
		var buffer bytes.Buffer
		if err := json.Indent(&buffer, []byte(trimmed), "", "  "); err == nil {
			code = buffer.String()
		}
	}
	isJSON := code != ""
	if !isJSON {
		code = trimmed
	}

	code, truncated := truncateRunes(code, maxDirectRunes)
	if isJSON {
		return "```json\n" + code + "\n```"
	}
	if truncated {
		return code
	}
	return "```text\n" + code + "\n```"
}
