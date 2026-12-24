/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 10:00:00
 * @FilePath: \go-stress\internal\mcp\stress\workflow_match.go
 * @Description: 工作流识别：用关键词/别名/标题场景给用户需求打分，推荐最匹配的 Agent 工作流
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

// schemaVersion Agent 协议版本：workflow_* / task_plan 等 Agent 类工具输出统一携带，便于客户端与模型识别
const schemaVersion = "agent/v1"

// workflowProfile 工作流元数据：分类、触发词、别名与不适用场景，集中维护避免改动流程正文
type workflowProfile struct {
	Category string
	Keywords []string
	Aliases  []string
	NotFor   []string
}

// strongKeywords 强信号触发词：资产格式、报告归因、集群与依赖链等「一眼定场景」的词额外加权，
// 避免通用词「压测用例」把 HAR / curl / 报告分析类需求抢到 write_case
var strongKeywords = map[string]bool{
	"curl": true, "har": true, "har 文件": true, "浏览器录制": true, "network 面板": true,
	"jmx": true, "jmeter": true, ".jmx": true,
	"swagger": true, "openapi": true, "接口文档": true, "批量接口": true,
	"集群": true, "分布式": true, "slave": true, "master": true, "cluster": true,
	"录制": true, "抓包": true, "代理": true, "回放": true,
	"报告": true, "归因": true, "为什么不达标": true,
	"需求评审": true, "依赖链": true, "业务链路": true,
}

// workflowProfiles 每条内置工作流的识别画像
var workflowProfiles = map[string]workflowProfile{
	"write_case": {
		Category: "case-design",
		Keywords: []string{
			"写用例", "写压测", "压测用例", "写配置", "生成配置", "新建压测", "新建用例",
			"压测脚本", "压测配置", "接口压测", "yaml", "config", "benchmark",
			"load test", "stress test", "write case",
		},
		Aliases: []string{"默认闭环", "从零写用例", "写个压测", "from scratch"},
		NotFor:  []string{"已有 curl / HAR / JMX / Swagger 资产直接导入", "单纯分析已有报告"},
	},
	"smoke_single": {
		Category: "case-design",
		Keywords: []string{
			"冒烟", "单个接口", "单接口测试", "单接口试跑", "单接口压测", "跑一下", "测一下",
			"验证接口", "能不能打", "通不通", "smoke", "quick test", "single request", "single api",
		},
		Aliases: []string{"快速试跑", "单接口试跑", "冒烟测试"},
		NotFor:  []string{"多接口依赖链", "高并发集群压测"},
	},
	"curl_to_case": {
		Category: "asset-import",
		Keywords: []string{
			"curl", "curl 命令", "命令行请求", "粘贴 curl", "-h ", "--data", "请求命令",
		},
		Aliases: []string{"curl 转用例", "curl 导入", "parse curl"},
		NotFor:  []string{"浏览器 HAR", "JMeter"},
	},
	"har_to_case": {
		Category: "asset-import",
		Keywords: []string{
			"har", "抓包文件", "har 文件", "浏览器录制", "network 面板", "导出 har",
			"录制文件", "多步骤录制", "har 分析",
		},
		Aliases: []string{"har 转用例", "har 导入", "浏览器录制转用例"},
		NotFor:  []string{"实时抓包录制代理", "curl 文本"},
	},
	"jmeter_to_case": {
		Category: "asset-import",
		Keywords: []string{
			"jmx", "jmeter", ".jmx", "压测计划文件", "jmeter 脚本", "迁移 jmeter",
		},
		Aliases: []string{"jmeter 迁移", "jmx 转用例"},
		NotFor:  []string{"HAR", "Swagger"},
	},
	"swagger_import": {
		Category: "asset-import",
		Keywords: []string{
			"swagger", "openapi", "open api", "接口文档", "api 文档", "接口定义",
			"批量接口", "批量生成", "文档导入", "接口列表",
		},
		Aliases: []string{"swagger 导入", "openapi 导入", "文档转用例"},
		NotFor:  []string{"单个接口试跑"},
	},
	"login_chain": {
		Category: "dependency-chain",
		Keywords: []string{
			"登录", "token", "鉴权", "认证", "cookie", "依赖链", "先登录", "拿 token",
			"签名", "auth", "login", "bearer", "session", "业务链路",
		},
		Aliases: []string{"登录链路", "登录依赖链", "登录后压测"},
		NotFor:  []string{"无需鉴权的单接口试跑"},
	},
	"record_play": {
		Category: "asset-import",
		Keywords: []string{
			"录制", "抓包", "代理", "边点边录", "录制回放", "回放", "录到的接口",
			"装证书", "根证书", "record", "replay", "proxy", "capture",
		},
		Aliases: []string{"录制回放", "代理录制", "流量录制"},
		NotFor:  []string{"已有 HAR 文件分析"},
	},
	"diagnose_run": {
		Category: "analysis",
		Keywords: []string{
			"报告", "归因", "分析结果", "分析报告", "为什么不达标", "为什么失败", "失败原因",
			"上次结果", "最近一次", "再跑一次", "重跑", "长尾", "p95", "p99", "错误分布",
			"达标线", "report", "diagnose", "analyze", "threshold",
		},
		Aliases: []string{"结果分析", "报告分析", "失败排查", "复跑"},
		NotFor:  []string{"从零写用例", "需求评审"},
	},
	"requirement_to_cases": {
		Category: "case-design",
		Keywords: []string{
			"需求", "需求评审", "评审", "测试点", "用例草稿", "测试用例", "验收标准",
			"需求文档", "requirement", "test case", "review",
		},
		Aliases: []string{"需求转用例", "需求拆解", "测试点设计"},
		NotFor:  []string{"已有现成接口或 curl 直接试跑"},
	},
	"cluster_load": {
		Category: "cluster-load",
		Keywords: []string{
			"集群", "分布式", "slave", "master", "多节点", "高并发", "放大并发",
			"节点发压", "集群压测", "分布式压测", "cluster", "distributed", "multi node",
		},
		Aliases: []string{"集群发压", "分布式发压", "集群放大"},
		NotFor:  []string{"本机小流量试跑"},
	},
}

// init 把识别画像合并进内置工作流；集中在一处维护，新增工作流忘记补画像时由测试兜底
func init() {
	for index := range builtinWorkflows {
		profile, ok := workflowProfiles[builtinWorkflows[index].ID]
		if !ok {
			continue
		}
		builtinWorkflows[index].Category = profile.Category
		builtinWorkflows[index].Keywords = profile.Keywords
		builtinWorkflows[index].Aliases = profile.Aliases
		builtinWorkflows[index].NotFor = profile.NotFor
	}
}

// workflowCatalog 能力清单里的工作流目录：只带 id/标题/分类，关键词等细节交给 workflow_list / workflow_match
func workflowCatalog() []map[string]any {
	out := make([]map[string]any, 0, len(builtinWorkflows))
	for _, workflow := range builtinWorkflows {
		out = append(out, map[string]any{
			"id":       workflow.ID,
			"title":    workflow.Title,
			"category": workflow.Category,
		})
	}
	return out
}

// workflowMatch 一条工作流的匹配结果
type workflowMatch struct {
	Workflow Workflow
	Score    float64
	Matched  []string
	Reason   string
}

// findWorkflow 按 id 或别名查找工作流（大小写与首尾空格不敏感）
func findWorkflow(key string) (Workflow, bool) {
	needle := strings.ToLower(strings.TrimSpace(key))
	if needle == "" {
		return Workflow{}, false
	}
	for _, workflow := range builtinWorkflows {
		if strings.ToLower(workflow.ID) == needle {
			return workflow, true
		}
		for _, alias := range workflow.Aliases {
			if strings.ToLower(strings.TrimSpace(alias)) == needle {
				return workflow, true
			}
		}
	}
	return Workflow{}, false
}

// matchWorkflows 给用户需求打分并返回候选（按分数从高到低，未命中不返回）
func matchWorkflows(query string) []workflowMatch {
	normalized := strings.ToLower(strings.TrimSpace(query))
	if normalized == "" {
		return nil
	}
	tokens := asciiTokens(normalized)
	matches := make([]workflowMatch, 0, len(builtinWorkflows))
	for _, workflow := range builtinWorkflows {
		score := 0.0
		matched := make([]string, 0, 6)
		seen := make(map[string]bool, 8)
		add := func(text string, weight float64) {
			key := strings.ToLower(strings.TrimSpace(text))
			if key == "" || seen[key] {
				return
			}
			seen[key] = true
			matched = append(matched, strings.TrimSpace(text))
			score += weight
		}

		// id 直接点名权重最高
		if strings.Contains(normalized, strings.ToLower(workflow.ID)) {
			add(workflow.ID, 10)
		}
		for _, alias := range workflow.Aliases {
			if containsKeyword(normalized, alias) {
				add(alias, 4.5)
			}
		}
		for _, keyword := range workflow.Keywords {
			if containsKeyword(normalized, keyword) {
				length := float64(utf8.RuneCountInString(keyword))
				weight := 3.5 + math.Min(length, 6)*0.5
				if strongKeywords[strings.ToLower(keyword)] {
					weight += 4
				}
				add(keyword, weight)
			}
		}
		// 「写用例/写配置/写脚本」是明确的从零编写意图：避免「下单接口」被「单接口」误伤、或「先试跑」被 smoke 抢走
		if workflow.ID == "write_case" && hasWriteIntent(normalized) {
			add("写用例意图", 4)
		}
		// 标题与场景里的英文词（如 smoke / curl / har）补一点分，中文触发词已在上面覆盖
		headline := strings.ToLower(workflow.Title + " " + workflow.Scenario + " " + workflow.Background)
		for _, token := range tokens {
			if len(token) >= 3 && strings.Contains(headline, token) {
				add(token, 1.2)
			}
		}
		if score <= 0 {
			continue
		}
		reason := "命中：" + strings.Join(matched, "、")
		matches = append(matches, workflowMatch{
			Workflow: workflow,
			Score:    math.Round(score*10) / 10,
			Matched:  matched,
			Reason:   reason,
		})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		return matches[i].Score > matches[j].Score
	})
	return matches
}

// hasWriteIntent 判断是否是「从零写用例/配置/脚本」的表达
func hasWriteIntent(text string) bool {
	if !strings.Contains(text, "写") {
		return false
	}
	for _, noun := range []string{"用例", "配置", "脚本", "压测", "benchmark"} {
		if strings.Contains(text, noun) {
			return true
		}
	}
	return false
}

// asciiTokens 抽出查询里的英文/数字词，用于标题与场景兜底匹配
func asciiTokens(text string) []string {
	out := make([]string, 0, 8)
	seen := make(map[string]bool, 8)
	var builder strings.Builder
	flush := func() {
		token := builder.String()
		builder.Reset()
		if len(token) < 2 || seen[token] {
			return
		}
		seen[token] = true
		out = append(out, token)
	}
	for _, r := range text {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-') {
			builder.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return out
}

// containsKeyword 关键词匹配：中文按子串；英文按词边界，避免 har 命中 share、auth 命中 author 之类误判
func containsKeyword(text, keyword string) bool {
	needle := strings.ToLower(strings.TrimSpace(keyword))
	if needle == "" {
		return false
	}
	haystack := strings.ToLower(text)
	if !isASCII(needle) {
		return strings.Contains(haystack, needle)
	}
	for start := 0; start < len(haystack); {
		offset := strings.Index(haystack[start:], needle)
		if offset < 0 {
			return false
		}
		position := start + offset
		beforeOK := position == 0 || !isWordByte(haystack[position-1])
		afterIndex := position + len(needle)
		afterOK := afterIndex >= len(haystack) || !isWordByte(haystack[afterIndex])
		if beforeOK && afterOK {
			return true
		}
		start = position + 1
	}
	return false
}

func isASCII(text string) bool {
	for index := 0; index < len(text); index++ {
		if text[index] >= 128 {
			return false
		}
	}
	return true
}

func isWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func registerWorkflowMatchTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "workflow_match",
		Description: "工作流识别器：把用户的原始需求整句丢进来，按触发词、别名与标题场景打分，" +
			"返回最匹配的 workflow（recommended：id/title/category/score/confidence/matched_keywords/reason）与候选列表。" +
			"多步任务开工前先调它识别场景；confidence=high 直接 workflow_get，medium 可对照候选或 workflow_list，low/空则按 write_case 默认闭环或先问用户。",
		InputSchema: core.Object(map[string]any{
			"query": core.Prop("string", "用户需求原文或一句话目标，例如「把浏览器 HAR 里的登录链路做成压测用例」"),
			"limit": map[string]any{
				"type":        "integer",
				"description": "最多返回几个候选，默认 3，最大 5",
			},
			"include_plan": core.Prop("boolean", "是否附带推荐工作流的 plan_template（可直接传给 task_plan），默认 false"),
		}, "query"),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Query       string `json:"query"`
				Limit       int    `json:"limit"`
				IncludePlan bool   `json:"include_plan"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			query := strings.TrimSpace(in.Query)
			if query == "" {
				return nil, fmt.Errorf("query 不能为空：请输入用户需求原文或一句话目标")
			}
			limit := in.Limit
			if limit <= 0 {
				limit = 3
			}
			if limit > 5 {
				limit = 5
			}

			all := matchWorkflows(query)
			result := map[string]any{
				"schema_version": schemaVersion,
				"kind":           "workflow_match",
				"query":          query,
				"recommended":    nil,
				"candidates":     []map[string]any{},
				"next_actions": []string{
					"拿到 recommended.id 后调用 workflow_get 读取完整背景、前置条件、步骤、gate 与 plan_template",
					"开工前用 task_plan 提交 title/background/prerequisites 与编号步骤（全 todo），每推进一步整表更新",
				},
			}
			if len(all) == 0 {
				result["confidence"] = "low"
				result["hint"] = "没有命中内置工作流：普通问答直接回答；多步任务可调用 workflow_list 浏览全部，或按 write_case 默认闭环拆解"
				return result, nil
			}

			top := all[0]
			confidence := "low"
			second := 0.0
			if len(all) > 1 {
				second = all[1].Score
			}
			switch {
			case top.Score >= 7 && (second == 0 || top.Score-second >= 2.5):
				confidence = "high"
			case top.Score >= 4:
				confidence = "medium"
			}
			result["confidence"] = confidence

			candidates := make([]map[string]any, 0, limit)
			for index, match := range all {
				if index >= limit {
					break
				}
				candidates = append(candidates, map[string]any{
					"id":               match.Workflow.ID,
					"title":            match.Workflow.Title,
					"category":         match.Workflow.Category,
					"score":            match.Score,
					"matched_keywords": match.Matched,
					"reason":           match.Reason,
					"step_count":       len(match.Workflow.Steps),
					"next_workflows":   match.Workflow.Next,
				})
			}
			result["candidates"] = candidates

			// 分数太接近噪音时不硬推，交给调用方看候选或走 workflow_list
			if top.Score >= 3 {
				result["recommended"] = map[string]any{
					"id":               top.Workflow.ID,
					"title":            top.Workflow.Title,
					"category":         top.Workflow.Category,
					"scenario":         top.Workflow.Scenario,
					"score":            top.Score,
					"confidence":       confidence,
					"matched_keywords": top.Matched,
					"reason":           top.Reason,
					"step_count":       len(top.Workflow.Steps),
					"next_workflows":   top.Workflow.Next,
				}
				if in.IncludePlan {
					result["plan_template"] = workflowPlanTemplate(top.Workflow)
				}
			} else {
				result["hint"] = "匹配度较低，建议先用 workflow_list 浏览全部工作流，或把需求补充得更具体（资产类型、是否需要登录、是否集群发压）"
			}
			return result, nil
		},
	})
}
