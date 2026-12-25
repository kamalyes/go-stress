/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 05:00:00
 * @FilePath: \go-stress\internal\mcp\tool_meta.go
 * @Description: 工具元数据规范化：短标题与 MCP ToolAnnotations（只读/破坏性/幂等/外部网络）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

// toolTitles 工具短标题：写到 tools/list 的 title 与 annotations.title，客户端与模型据此快速认出工具用途
var toolTitles = map[string]string{
	// 压测能力域
	"stress_config_schema":    "配置字段说明",
	"stress_capabilities":     "压测能力清单",
	"stress_examples":         "示例配置",
	"stress_validate_config":  "校验配置",
	"stress_normalize_config": "规范化配置",
	"stress_plan":             "负载规划",
	"stress_quick_config":     "步骤化生成配置",
	"stress_run":              "本机小流量试跑",
	"stress_save_config":      "保存配置到文件",
	"stress_read_config":      "读取配置摘要",
	"stress_parse_curl":       "curl 转配置",
	"stress_har_analyze":      "分析 HAR",
	"stress_har_build_config": "HAR 生成配置",
	"stress_import_jmeter":    "导入 JMeter",
	"stress_export_jmeter":    "导出 JMeter",
	"stress_import_swagger":   "导入 Swagger/OpenAPI",
	"stress_import_run":       "自动导入并试跑",
	"stress_template_render":  "渲染变量模板",
	"stress_csv_inspect":      "查看 CSV 结构",
	"stress_grpc_probe":       "探测 gRPC 服务",
	"stress_script_guide":     "脚本编写指南",
	"stress_record":           "录制代理控制",
	"stress_report_list":      "列出压测报告",
	"stress_report_analyze":   "分析压测报告",
	"stress_goal_check":       "检查达标线",
	"stress_resource_search":  "搜索资源模板",
	"stress_resource_read":    "读取资源模板",
	"stress_about":            "关于 go-stress",
	// 集群与任务
	"cluster_slaves":     "查看集群节点",
	"cluster_run":        "提交集群压测任务",
	"cluster_status":     "查看任务状态",
	"cluster_stop":       "停止集群任务",
	"cluster_tasks":      "列出集群任务",
	"cluster_retry":      "重跑集群任务",
	"task_plan":          "维护任务计划",
	"workflow_list":      "列出工作流",
	"workflow_get":       "读取工作流详情",
	"workflow_match":     "识别匹配工作流",
	"pet_remind":         "小宠物提醒",
	"requirement_review": "需求评审",
	"testcase_draft":     "生成用例草稿",
	"requirement_list":   "列出需求评审",
	// 文件与命令
	"workspace_read":  "读取文件",
	"workspace_write": "写入文件",
	"workspace_edit":  "精确编辑文件",
	"workspace_list":  "列出目录",
	"workspace_grep":  "搜索文件内容",
	"shell_run":       "执行本机命令",
	// 运维与系统
	"ops_system_metrics": "系统指标",
	"ops_process_top":    "进程占用 Top",
	"ops_log_tail":       "查看日志尾部",
	"ops_net_probe":      "网络连通探测",
	"ops_dns_lookup":     "DNS 查询",
	"ops_k8s_overview":   "K8s 概览",
	"ops_k8s_resources":  "K8s 资源列表",
	"ops_k8s_events":     "K8s 事件",
	"ops_k8s_logs":       "K8s 日志",
	"ops_k8s_describe":   "K8s 资源详情",
	// 技能与生态
	"skill_list":       "列出技能",
	"skill_create":     "创建技能",
	"skill_import":     "导入技能",
	"ecosystem_search": "搜索 MCP 与技能生态",
	// 浏览器
	"browser_open":       "打开网页",
	"browser_snapshot":   "读取页面结构",
	"browser_click":      "点击页面元素",
	"browser_type":       "输入文本",
	"browser_eval":       "执行页面脚本",
	"browser_screenshot": "页面截图",
	"browser_close":      "关闭浏览器",
}

// mutatingTools 会改变本机/浏览器/会话状态或触发外部动作的工具；未列出的按只读处理
var mutatingTools = map[string]bool{
	"shell_run":          true,
	"workspace_write":    true,
	"workspace_edit":     true,
	"stress_run":         true,
	"stress_import_run":  true,
	"stress_record":      true,
	"stress_save_config": true,
	"cluster_run":        true,
	"cluster_stop":       true,
	"cluster_retry":      true,
	"task_plan":          true,
	"pet_remind":         true,
	"requirement_review": true,
	"testcase_draft":     true,
	"skill_create":       true,
	"skill_import":       true,
	"browser_open":       true,
	"browser_click":      true,
	"browser_type":       true,
	"browser_eval":       true,
	"browser_close":      true,
}

// destructiveTools 可能覆盖/删除数据或向被测系统发压的工具
var destructiveTools = map[string]bool{
	"shell_run":       true,
	"workspace_write": true,
	"workspace_edit":  true,
	"stress_record":   true,
	"stress_run":      true,
	"cluster_stop":    true,
}

// idempotentMutating 写工具里「重复执行结果一致」的那些
var idempotentMutating = map[string]bool{
	"workspace_write": true,
	"workspace_edit":  true,
	"task_plan":       true,
	"cluster_stop":    true,
}

// openWorldTools 会访问外部网络/集群的工具（需要目标可达、结果依赖外部状态）
var openWorldTools = map[string]bool{
	"shell_run":             true,
	"stress_run":            true,
	"stress_import_run":     true,
	"stress_import_swagger": true,
	"stress_grpc_probe":     true,
	"stress_record":         true,
	"cluster_run":           true,
	"cluster_status":        true,
	"cluster_stop":          true,
	"cluster_tasks":         true,
	"cluster_retry":         true,
	"cluster_slaves":        true,
	"ops_net_probe":         true,
	"ops_dns_lookup":        true,
	"ecosystem_search":      true,
	"ops_k8s_overview":      true,
	"ops_k8s_resources":     true,
	"ops_k8s_events":        true,
	"ops_k8s_logs":          true,
	"ops_k8s_describe":      true,
}

// toolTitle 取工具短标题；未收录时返回空串（调用方决定是否省略 title）
func toolTitle(tool *core.Tool) string {
	if tool.Title != "" {
		return tool.Title
	}
	return toolTitles[tool.Name]
}

// toolAnnotations 组装 MCP ToolAnnotations；显式声明优先，否则按工具名推断
func toolAnnotations(tool *core.Tool) map[string]any {
	title := toolTitle(tool)
	if tool.Annotations != nil {
		annotations := make(map[string]any, len(tool.Annotations)+1)
		for key, value := range tool.Annotations {
			annotations[key] = value
		}
		if title != "" {
			if _, exists := annotations["title"]; !exists {
				annotations["title"] = title
			}
		}
		return annotations
	}

	name := tool.Name
	openWorld := openWorldTools[name] ||
		strings.HasPrefix(name, "browser_") ||
		strings.HasPrefix(name, remoteToolPrefix)
	// 远程工具行为不可预知：按最保守的「非只读 + 可能破坏 + 外部网络」标注
	if strings.HasPrefix(name, remoteToolPrefix) {
		annotations := map[string]any{
			"readOnlyHint":    false,
			"destructiveHint": true,
			"idempotentHint":  false,
			"openWorldHint":   true,
		}
		if title != "" {
			annotations["title"] = title
		}
		return annotations
	}
	readOnly := !mutatingTools[name]
	annotations := map[string]any{
		"readOnlyHint":    readOnly,
		"destructiveHint": destructiveTools[name],
		"idempotentHint":  readOnly || idempotentMutating[name],
		"openWorldHint":   openWorld,
	}
	if title != "" {
		annotations["title"] = title
	}
	return annotations
}
