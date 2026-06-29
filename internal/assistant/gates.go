/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\assistant\gates.go
 * @Description: 内置压测门禁：把压测纪律固化成默认生效的规则，并在发压前做可执行拦截
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"net/http"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp"
)

// Gate 一条内置压测门禁：通用约束，默认对每轮会话生效
type Gate struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Trigger  string `json:"trigger"`
	Rule     string `json:"rule"`
	Evidence string `json:"evidence"`
	Builtin  bool   `json:"builtin"`
}

// builtinGates 内置通用门禁：go-stress 压测纪律，默认开启，无需用户每次重复
func builtinGates() []Gate {
	return []Gate{
		{
			ID:       "validate_before_run",
			Title:    "先校验再执行",
			Trigger:  "生成或修改压测配置后、调用任何试跑/发压工具前",
			Rule:     "配置必须先通过 stress_validate_config 校验（ok=true），再进入试跑或集群发压；校验失败先修到通过，不带着错误字段发压",
			Evidence: "校验结果 ok=true 与关键字段摘要",
			Builtin:  true,
		},
		{
			ID:       "smoke_before_scale",
			Title:    "先小流量再放大",
			Trigger:  "需要正式并发或集群发压时",
			Rule:     "先用小流量试跑（并发 1、少量请求/短时长）确认链路通、断言过、变量有值，再按目标放大并发或提交集群任务；未试跑不直接放大",
			Evidence: "试跑的状态码分布、成功率、P95 与退出码",
			Builtin:  true,
		},
		{
			ID:       "real_metrics_only",
			Title:    "结论只用真实报告数字",
			Trigger:  "汇报压测结果、达标判定或性能结论时",
			Rule:     "QPS、P95/P99、成功率、状态码分布、错误 TopN 必须来自真实 run_id 的报告或用户提供的报告/日志；没有真实执行过就说清未执行与原因，禁止编造数字",
			Evidence: "run_id / task_id 与读取到的关键指标",
			Builtin:  true,
		},
		{
			ID:       "attribute_failure",
			Title:    "未达标必须归因",
			Trigger:  "压测失败、断言失败或未达标（退出码 99）时",
			Rule:     "先区分执行失败、断言失败与达标失败，再按成功率 → 状态码分布 → 错误 TopN → P95/P99 长尾给出归因、最小修复字段与复跑方案",
			Evidence: "失败类型判断依据、关键错误与修复建议",
			Builtin:  true,
		},
		{
			ID:       "explicit_run_intent",
			Title:    "用户说先别跑就不发压",
			Trigger:  "用户说「先别跑 / 只写配置 / 先别发压」或要求只做分析时",
			Rule:     "不调用任何 stress_run / cluster_run / stress_import_run 等发压工具；集群发压或高并发发压前说明影响面，生产环境先确认",
			Evidence: "用户原话与是否会发压的判断",
			Builtin:  true,
		},
		{
			ID:       "reuse_memory_runbook",
			Title:    "先复用记忆与 Runbook",
			Trigger:  "多步压测任务开工前 / 接口压测、资产导入、报告归因、集群发压类任务",
			Rule:     "先用 memory_search 查同类接口的达标线、依赖链与踩坑，用 runbook_list / runbook_get 取参数化 SOP（支持 dry-run 计划）；长任务用 task_checkpoint 落盘目标、run_id/task_id 与进度，跨会话可续接",
			Evidence: "命中的记忆/Runbook ID 与采用的步骤",
			Builtin:  true,
		},
		{
			ID:       "evidence_summary",
			Title:    "收尾附验证证据清单",
			Trigger:  "压测任务完成或阶段性汇报时",
			Rule:     "清单写清：用例与校验结果、run_id/task_id、关键指标、是否达标、未验证或风险与下一步；结论先行，不堆套话",
			Evidence: "用例路径 + 校验结果 + 报告指标 + 达标结论",
			Builtin:  true,
		},
	}
}

// gateBlock 生成注入系统提示词的门禁片段：内置通用约束每轮默认生效
func gateBlock() string {
	var b strings.Builder
	b.WriteString("## 内置门禁（默认生效，用户明确解除时才放宽）\n")
	for _, gate := range builtinGates() {
		b.WriteString("- ")
		b.WriteString(gate.Title)
		b.WriteString("：")
		b.WriteString(gate.Rule)
		b.WriteString("\n")
	}
	b.WriteString("- 工具选择：多步压测先 `runbook_list` / `runbook_get` 取参数化 SOP；长任务用 `task_checkpoint` 记录 run_id/task_id 与进度；跨工具协作可用 `memory_search` / `memory_upsert` 查写记忆\n")
	return b.String()
}

// userRequestKey 当前轮用户原话放进 context，供门禁判断「用户是否明确要求发压」
type userRequestKey struct{}

// withUserRequest 绑定本轮用户原话
func withUserRequest(ctx context.Context, text string) context.Context {
	if strings.TrimSpace(text) == "" {
		return ctx
	}
	return context.WithValue(ctx, userRequestKey{}, strings.ToLower(strings.TrimSpace(text)))
}

// userRequestFromContext 取本轮用户原话；非会话场景为空
func userRequestFromContext(ctx context.Context) string {
	text, _ := ctx.Value(userRequestKey{}).(string)
	return text
}

// gateCheckResult 门禁拦截结果：命中时给出原因，调用方直接拒绝并回传给模型
type gateCheckResult struct {
	Gate    string
	Message string
}

// runToolNames 会真正发压的工具：用户说先别跑时必须拦住
var runToolNames = map[string]bool{
	"stress_run":        true,
	"stress_import_run": true,
	"cluster_run":       true,
	"cluster_retry":     true,
}

// clusterToolNames 集群类发压工具
var clusterToolNames = map[string]bool{
	"cluster_run":   true,
	"cluster_retry": true,
}

// noRunMarkers 用户明确表达「先别跑 / 只出配置」的说法
var noRunMarkers = []string{
	"先别跑", "先不要跑", "不要跑", "别跑", "先别压", "先不要压", "不要压", "别压",
	"先别发压", "不要发压", "别发压", "只写配置", "只生成配置", "只看配置", "只要配置",
	"先不执行", "别执行", "先别执行", "dry run", "dry-run", "只校验",
}

// noClusterMarkers 用户明确表达「只本机、不要集群」的说法
var noClusterMarkers = []string{
	"只本机", "本机试跑", "不要集群", "别集群", "不集群", "不用集群", "只跑本机",
}

// evaluateRunGate 可执行门禁：对发压工具做硬拦截，不依赖模型自觉
func evaluateRunGate(userText, toolName string) *gateCheckResult {
	if !runToolNames[toolName] {
		return nil
	}
	userText = strings.ToLower(strings.TrimSpace(userText))
	if containsAnyText(userText, noRunMarkers...) {
		return &gateCheckResult{
			Gate: "explicit_run_intent",
			Message: "门禁拦截：用户要求先别跑 / 只出配置；" +
				"本轮只做配置生成、校验或分析，不调用任何发压工具",
		}
	}
	if clusterToolNames[toolName] && containsAnyText(userText, noClusterMarkers...) {
		return &gateCheckResult{
			Gate: "explicit_run_intent",
			Message: "门禁拦截：用户要求只跑本机 / 不集群；" +
				"改用 stress_run 本机试跑，不要提交集群发压任务",
		}
	}
	return nil
}

func containsAnyText(text string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

// evaluateGate 审批入口前统一检查门禁
func evaluateGate(ctx context.Context, request mcp.ApprovalRequest) *gateCheckResult {
	if request.Tool == "" {
		return nil
	}
	return evaluateRunGate(userRequestFromContext(ctx), request.Tool)
}

// HandleGates 内置门禁清单：前端「内置规则」展示与审计使用
func (s *Service) HandleGates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"gates": builtinGates(),
	})
}
