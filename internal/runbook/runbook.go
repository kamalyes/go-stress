/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\runbook\runbook.go
 * @Description: 压测 Runbook/SOP：带参数、dry-run 计划、审批标记与步骤证据的压测闭环
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package runbook

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Runbook 状态
const (
	StatusBuiltin = "builtin"
	StatusDraft   = "draft"
	StatusCustom  = "custom"
)

// Param Runbook 参数：渲染计划时替换 {{name}} 占位符
type Param struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Default     string `json:"default,omitempty"`
}

// Step Runbook 步骤：目标、工具、参考参数、验证、证据与是否需要审批
type Step struct {
	Index    int      `json:"index"`
	Title    string   `json:"title"`
	Goal     string   `json:"goal"`
	Tools    []string `json:"tools,omitempty"`
	Params   string   `json:"params,omitempty"`
	Verify   string   `json:"verify,omitempty"`
	Evidence string   `json:"evidence,omitempty"`
	// Approval 该步涉及集群发压/高并发/复跑等影响面较大的操作，执行前必须得到用户明确同意
	Approval bool `json:"approval,omitempty"`
	Optional bool `json:"optional,omitempty"`
}

// Runbook 一条标准作业流程
type Runbook struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	Category      string    `json:"category,omitempty"`
	Scenario      string    `json:"scenario"`
	Goal          string    `json:"goal"`
	Keywords      []string  `json:"keywords,omitempty"`
	Aliases       []string  `json:"aliases,omitempty"`
	Params        []Param   `json:"params,omitempty"`
	Preconditions []string  `json:"preconditions,omitempty"`
	Steps         []Step    `json:"steps"`
	Guardrails    []string  `json:"guardrails,omitempty"`
	DoneCriteria  []string  `json:"done_criteria,omitempty"`
	Status        string    `json:"status"`
	Source        string    `json:"source,omitempty"`
	CreatedAt     time.Time `json:"created_at,omitempty"`
	UpdatedAt     time.Time `json:"updated_at,omitempty"`
}

var placeholderPattern = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

// Render 渲染计划：补默认参数、替换占位符、标出缺失必填参数与审批步骤
func (rb Runbook) Render(params map[string]string, dryRun bool) Plan {
	values := make(map[string]string, len(rb.Params))
	for _, param := range rb.Params {
		if value := strings.TrimSpace(params[param.Name]); value != "" {
			values[param.Name] = value
			continue
		}
		if param.Default != "" {
			values[param.Name] = param.Default
		}
	}

	missing := make([]string, 0, 2)
	for _, param := range rb.Params {
		if param.Required && values[param.Name] == "" {
			missing = append(missing, param.Name)
		}
	}
	sort.Strings(missing)

	replace := func(text string) string {
		return placeholderPattern.ReplaceAllStringFunc(text, func(match string) string {
			groups := placeholderPattern.FindStringSubmatch(match)
			if len(groups) < 2 {
				return match
			}
			if value, ok := values[groups[1]]; ok {
				return value
			}
			return match
		})
	}

	steps := make([]Step, 0, len(rb.Steps))
	approvalSteps := make([]int, 0, 2)
	evidence := make([]string, 0, len(rb.Steps))
	for index, step := range rb.Steps {
		rendered := Step{
			Index:    index + 1,
			Title:    replace(step.Title),
			Goal:     replace(step.Goal),
			Tools:    step.Tools,
			Params:   replace(step.Params),
			Verify:   replace(step.Verify),
			Evidence: replace(step.Evidence),
			Approval: step.Approval,
			Optional: step.Optional,
		}
		steps = append(steps, rendered)
		if rendered.Approval {
			approvalSteps = append(approvalSteps, rendered.Index)
		}
		if rendered.Evidence != "" {
			evidence = append(evidence, fmt.Sprintf("%d. %s", rendered.Index, rendered.Evidence))
		}
	}

	preconditions := make([]string, 0, len(rb.Preconditions))
	for _, item := range rb.Preconditions {
		preconditions = append(preconditions, replace(item))
	}
	doneCriteria := make([]string, 0, len(rb.DoneCriteria))
	for _, item := range rb.DoneCriteria {
		doneCriteria = append(doneCriteria, replace(item))
	}

	plan := Plan{
		RunbookID:         rb.ID,
		Title:             rb.Title,
		Scenario:          rb.Scenario,
		Goal:              replace(rb.Goal),
		DryRun:            dryRun,
		Params:            values,
		Missing:           missing,
		Preconditions:     preconditions,
		Steps:             steps,
		ApprovalSteps:     approvalSteps,
		EvidenceChecklist: evidence,
		Guardrails:        rb.Guardrails,
		DoneCriteria:      doneCriteria,
	}
	if len(missing) > 0 {
		plan.NextActions = []string{
			"缺少必填参数：" + strings.Join(missing, ", ") + "；先补齐或向用户确认，不要带着占位符执行",
		}
		return plan
	}
	if dryRun {
		plan.NextActions = []string{
			"这是 dry-run 计划：把步骤与证据清单展示给用户确认，不要执行任何发压操作",
			"确认后重新调用并传 dry_run=false，按步骤执行并逐条回填证据",
		}
		return plan
	}
	plan.NextActions = []string{
		"先用 task_plan 提交步骤清单（todo），每完成一步更新状态并写入证据",
		"涉及审批的步骤执行前说明影响面并等待用户明确同意",
		"长任务用 task_checkpoint 记录目标、run_id/task_id 与进度，便于跨会话续接",
		"收尾按「用例与校验 / 报告指标 / 是否达标 / 风险与下一步」汇总证据，数字必须来自真实报告",
	}
	return plan
}

// Plan 渲染后的可执行计划
type Plan struct {
	RunbookID         string            `json:"runbook_id"`
	Title             string            `json:"title"`
	Scenario          string            `json:"scenario,omitempty"`
	Goal              string            `json:"goal,omitempty"`
	DryRun            bool              `json:"dry_run"`
	Params            map[string]string `json:"params,omitempty"`
	Missing           []string          `json:"missing,omitempty"`
	Preconditions     []string          `json:"preconditions,omitempty"`
	Steps             []Step            `json:"steps"`
	ApprovalSteps     []int             `json:"approval_steps,omitempty"`
	EvidenceChecklist []string          `json:"evidence_checklist,omitempty"`
	Guardrails        []string          `json:"guardrails,omitempty"`
	DoneCriteria      []string          `json:"done_criteria,omitempty"`
	NextActions       []string          `json:"next_actions,omitempty"`
}

// Builtin 返回内置 4 条压测闭环 Runbook
func Builtin() []Runbook {
	return []Runbook{
		builtinNewAPIStress(),
		builtinAssetImport(),
		builtinReportAttribution(),
		builtinClusterLoad(),
	}
}

// builtinNewAPIStress 新接口压测闭环：写用例 → 校验 → 小流量 → 放大 → 报告归因
func builtinNewAPIStress() Runbook {
	return Runbook{
		ID:       "new_api_stress_loop",
		Title:    "新接口压测闭环（写用例 → 校验 → 小流量试跑 → 放大 → 报告归因）",
		Category: "stress",
		Scenario: "用户描述接口或压测目标，需要从零写配置、校验、试跑并给出带数字的结论",
		Goal:     "把接口需求变成可执行、可复现的 go-stress 配置，并按 {{p95_ms}}ms / {{success_rate}}% 达标线给出结论",
		Keywords: []string{"压测", "接口压测", "写用例", "写配置", "生成配置", "试跑", "并发", "达标", "qps", "p95", "负载"},
		Aliases:  []string{"从零写用例", "新接口压测", "压测闭环", "接口压测闭环"},
		Params: []Param{
			{Name: "base_url", Label: "目标地址", Description: "被测服务根地址，例如 https://dev.example.com", Required: true},
			{Name: "api_path", Label: "接口路径", Description: "要压测的接口路径，例如 /api/v1/orders", Required: true},
			{Name: "method", Label: "请求方法", Default: "GET"},
			{Name: "concurrency", Label: "目标并发", Default: "50"},
			{Name: "duration", Label: "压测时长", Default: "30s"},
			{Name: "p95_ms", Label: "P95 达标线(ms)", Default: "300"},
			{Name: "success_rate", Label: "成功率达标线(%)", Default: "99.5"},
			{Name: "auth", Label: "鉴权说明", Description: "Header / Token / Cookie 获取方式，可选"},
			{Name: "env", Label: "目标环境", Default: "测试环境"},
		},
		Preconditions: []string{
			"明确 {{method}} {{base_url}}{{api_path}} 的请求体、鉴权与依赖接口；缺关键信息先问一句或采用合理默认值",
			"明确负载与达标线：并发 {{concurrency}}、时长 {{duration}}、P95 ≤ {{p95_ms}}ms、成功率 ≥ {{success_rate}}%",
			"确认目标环境 {{env}} 允许发压；集群或高并发发压需要用户明确同意",
		},
		Steps: []Step{
			{Title: "明确需求与验收线", Goal: "整理协议、目标地址、鉴权、负载与达标线", Tools: []string{"stress_config_schema", "stress_examples"}, Verify: "关键信息无缺口或已说明采用默认值", Evidence: "需求摘要与验收指标"},
			{Title: "生成压测配置", Goal: "按 {{method}} {{base_url}}{{api_path}} 生成 YAML，写入并发 {{concurrency}}、时长 {{duration}} 与达标线", Tools: []string{"stress_quick_config"}, Params: "concurrency={{concurrency}}, duration={{duration}}, p95={{p95_ms}}ms", Verify: "返回 ok=true，yaml 含断言与达标线", Evidence: "配置摘要与 suggested_path"},
			{Title: "校验配置", Goal: "确认字段、断言、达标线与依赖链合法", Tools: []string{"stress_validate_config"}, Verify: "errors 为空，ok=true", Evidence: "校验结果与关键字段摘要"},
			{Title: "小流量试跑", Goal: "以并发 1、少量请求确认链路通、断言过、变量有值", Tools: []string{"stress_run"}, Params: "concurrency=1, requests=1", Verify: "请求成功、断言通过、状态码正常", Evidence: "状态码分布、成功率、P95 与退出码"},
			{Title: "正式放大发压", Goal: "按目标负载放大并发 {{concurrency}} / 时长 {{duration}}，或提交集群任务", Tools: []string{"stress_run", "cluster_run"}, Params: "concurrency={{concurrency}}, duration={{duration}}", Approval: true, Verify: "任务启动成功并拿到 run_id / task_id", Evidence: "run_id 或 task_id 与启动参数"},
			{Title: "读报告归因", Goal: "按成功率 → 状态码分布 → 错误 TopN → P95/P99 长尾给出结论", Tools: []string{"stress_report_list", "stress_report_analyze", "stress_goal_check"}, Verify: "明确是否达标，不达标给出可执行归因", Evidence: "QPS、P95/P99、成功率、错误 TopN 与达标结论"},
			{Title: "落盘复用", Goal: "需要保留时保存到 cases/xxx.yaml 并告知路径", Tools: []string{"stress_save_config"}, Optional: true, Verify: "用户要求保存时才写文件", Evidence: "保存路径"},
		},
		Guardrails: []string{
			"未通过 stress_validate_config 不许试跑",
			"先小流量试跑再放大，不直接高并发",
			"报告数字必须来自真实 run_id，不编造",
			"用户说先别跑 / 只写配置时不调用任何 *_run 工具",
		},
		DoneCriteria: []string{
			"stress_validate_config 返回 ok=true",
			"小流量试跑通过并有状态码/成功率/P95 证据",
			"正式压测拿到 run_id / task_id 与完整报告",
			"明确回答是否达到 P95 ≤ {{p95_ms}}ms、成功率 ≥ {{success_rate}}% 并附归因",
		},
		Status: StatusBuiltin,
	}
}

// builtinAssetImport 资产导入闭环：curl / HAR / JMeter / Swagger → 配置 → 校验 → 试跑
func builtinAssetImport() Runbook {
	return Runbook{
		ID:       "asset_import_loop",
		Title:    "压测资产导入闭环（curl / HAR / JMeter / Swagger → 配置 → 校验 → 试跑）",
		Category: "stress-asset",
		Scenario: "用户提供 curl、HAR、.jmx 或 Swagger/OpenAPI，需要转成 go-stress 配置并验证",
		Goal:     "把真实请求资产无损转换成可执行配置，校验通过并小流量试跑确认链路与变量正确",
		Keywords: []string{"curl", "har", "jmeter", "jmx", "swagger", "openapi", "录制", "导入", "转换", "回放", "抓包"},
		Aliases:  []string{"资产导入", "录制转用例", "curl 转用例", "har 转用例", "swagger 导入"},
		Params: []Param{
			{Name: "asset_type", Label: "资产类型", Description: "curl / har / jmx / swagger / auto", Default: "auto"},
			{Name: "asset", Label: "资产内容或路径", Description: "请求文本、HAR/JMX/Swagger 文件路径或 URL", Required: true},
			{Name: "concurrency", Label: "试跑并发", Default: "20"},
			{Name: "duration", Label: "试跑时长", Default: "30s"},
			{Name: "p95_ms", Label: "P95 达标线(ms)", Default: "300"},
		},
		Preconditions: []string{
			"确认资产类型 {{asset_type}} 与目标环境，动态值（token/时间戳/签名）需要变量化",
			"不要把真实密钥明文写入最终配置或回显给用户",
			"转换报告中的丢失项（如 JMeter 定时器语义）必须如实说明",
		},
		Steps: []Step{
			{Title: "解析资产并生成配置", Goal: "把 {{asset_type}} 资产转成 go-stress YAML", Tools: []string{"stress_parse_curl", "stress_har_analyze", "stress_import_jmeter", "stress_import_swagger", "stress_import_run"}, Params: "concurrency={{concurrency}}, duration={{duration}}", Verify: "得到 yaml 与转换摘要，关键请求保留", Evidence: "识别到的格式、步骤链与转换报告"},
			{Title: "变量与依赖链确认", Goal: "提取动态值为变量，确认前后步骤依赖关系", Tools: []string{"stress_har_build_config", "stress_template_render"}, Verify: "无未解析占位符，变量在后续步骤有值", Evidence: "变量清单与渲染样例"},
			{Title: "校验配置", Goal: "确认提取器、断言、依赖与变量语法合法", Tools: []string{"stress_validate_config"}, Verify: "errors 为空，ok=true", Evidence: "校验摘要"},
			{Title: "小流量试跑", Goal: "以最小负载跑通整条链路，确认状态码、断言与变量", Tools: []string{"stress_run"}, Params: "concurrency=1, requests=1", Verify: "链路成功、断言通过", Evidence: "状态码分布、成功率、P95 与退出码"},
			{Title: "放大或导出", Goal: "按需求放大并发 {{concurrency}}，必要时导出 JMX", Tools: []string{"stress_run", "stress_export_jmeter", "stress_save_config"}, Optional: true, Verify: "试跑/放大有指标，导出文件生成", Evidence: "run_id、关键指标或导出路径"},
		},
		Guardrails: []string{
			"转换前先说明格式与丢失语义，不静默丢弃",
			"Cookie / Authorization 等凭据优先变量化，不明文落盘",
			"校验通过且试跑通过后才放大",
		},
		DoneCriteria: []string{
			"资产成功转换且转换报告可解释",
			"stress_validate_config 通过",
			"小流量试跑有状态码与 P95 证据",
			"需要时导出 JMX 或保存配置并告知路径",
		},
		Status: StatusBuiltin,
	}
}

// builtinReportAttribution 报告归因与复跑闭环
func builtinReportAttribution() Runbook {
	return Runbook{
		ID:       "report_attribution_loop",
		Title:    "压测结果归因与复跑闭环（读报告 → 判定失败类型 → 最小修复 → 复跑对比）",
		Category: "stress-report",
		Scenario: "用户问上次压测怎么样、为什么不达标、为什么失败、要不要再跑一次",
		Goal:     "基于真实报告讲清事实，区分失败类型，给出最小修复并复跑验证结果",
		Keywords: []string{"报告", "归因", "失败", "不达标", "退出码", "复跑", "重跑", "分析报告", "结果怎么样", "错误"},
		Aliases:  []string{"报告归因", "失败分析", "压测结果分析", "为什么失败"},
		Params: []Param{
			{Name: "run_id", Label: "运行 ID", Description: "要分析的 run_id，留空则取最近一次", Default: ""},
			{Name: "config_path", Label: "配置路径", Description: "需要修复时的用例文件路径，可选", Default: ""},
			{Name: "p95_ms", Label: "P95 达标线(ms)", Default: "300"},
			{Name: "success_rate", Label: "成功率达标线(%)", Default: "99.5"},
		},
		Preconditions: []string{
			"先拿到报告：已给 run_id 直接用，没给则用 stress_report_list 找最近一次",
			"用户已经贴了报告/日志时直接基于这些内容分析，不查本机系统指标代替被测系统",
			"未定位原因前不盲目放大并发或延长压测",
		},
		Steps: []Step{
			{Title: "定位运行与关键指标", Goal: "列出运行记录并读取目标报告（run_id={{run_id}}）", Tools: []string{"stress_report_list", "stress_report_analyze"}, Verify: "拿到 QPS、P95/P99、成功率、状态码分布与错误 TopN", Evidence: "run_id 与关键指标摘要"},
			{Title: "判定失败类型", Goal: "区分执行失败、断言失败与达标失败（退出码 99）", Tools: []string{"stress_goal_check", "stress_report_analyze"}, Verify: "明确失败类型与判断依据", Evidence: "失败类型与对应证据"},
			{Title: "归因分析", Goal: "按成功率 → 状态码分布 → 错误 TopN → P95/P99 长尾定位根因", Tools: []string{"stress_report_analyze"}, Verify: "结论带具体数字，指出是下游超时、限流、断言错误还是依赖失败", Evidence: "归因结论与关键错误"},
			{Title: "最小修复", Goal: "只改相关字段：超时、并发、断言、提取器或依赖顺序", Tools: []string{"workspace_read", "workspace_edit", "stress_config_schema"}, Optional: true, Verify: "修复有 diff 或明确字段变更与原因", Evidence: "变更字段与原因"},
			{Title: "验证复跑", Goal: "校验修复后小流量验证，再复跑或重试原任务", Tools: []string{"stress_validate_config", "stress_run", "cluster_retry"}, Params: "p95<={{p95_ms}}ms, success_rate>={{success_rate}}%", Approval: true, Verify: "新 run 的指标与上次对比清晰", Evidence: "新 run_id / task_id 与指标对比"},
			{Title: "结论与下一步", Goal: "说明是否达标、还差什么、建议下一步", Verify: "结论不含编造数字", Evidence: "结论清单与剩余阻塞"},
		},
		Guardrails: []string{
			"不编造未拿到的指标",
			"未定位原因前不盲目放大并发",
			"复跑 / 重试集群任务前说明影响面并征得同意",
		},
		DoneCriteria: []string{
			"明确失败类型（执行失败 / 断言失败 / 达标失败）",
			"归因有报告数字与错误 TopN 支撑",
			"修复后复跑有前后指标对比",
			"给出明确结论与下一步",
		},
		Status: StatusBuiltin,
	}
}

// builtinClusterLoad 集群发压闭环：查节点 → 校验 → 试跑 → 启动 → 观察 → 回收报告
func builtinClusterLoad() Runbook {
	return Runbook{
		ID:       "cluster_load_loop",
		Title:    "集群发压闭环（节点检查 → 校验 → 启动任务 → 观察进度 → 回收报告）",
		Category: "stress-cluster",
		Scenario: "需要高并发/多节点执行，或用户提到集群、Slave、Master 发压",
		Goal:     "在节点健康、配置校验与试跑通过的前提下提交集群任务，观察至结束并回收报告给出达标结论",
		Keywords: []string{"集群", "分布式", "slave", "master", "cluster", "节点", "任务", "task_id", "高并发", "多节点"},
		Aliases:  []string{"集群压测", "分布式压测", "集群放量"},
		Params: []Param{
			{Name: "case_path", Label: "用例配置", Description: "要提交的配置路径或 YAML", Required: true},
			{Name: "concurrency", Label: "目标并发", Default: "200"},
			{Name: "duration", Label: "压测时长", Default: "60s"},
			{Name: "slaves", Label: "指定节点", Description: "需要限定节点时填写，可选", Default: ""},
			{Name: "p95_ms", Label: "P95 达标线(ms)", Default: "300"},
			{Name: "success_rate", Label: "成功率达标线(%)", Default: "99.5"},
		},
		Preconditions: []string{
			"用 cluster_slaves 确认节点在线且数量满足并发 {{concurrency}} 的目标负载",
			"配置已通过校验与小流量试跑；明确时长 {{duration}} 与达标线",
			"确认这是用户期望的正式集群压测；用户说先别跑时不发压",
		},
		Steps: []Step{
			{Title: "检查集群节点", Goal: "确认 Master 与 Slave 状态、在线数量与负载能力", Tools: []string{"cluster_slaves"}, Verify: "在线健康节点满足目标负载", Evidence: "节点列表与状态"},
			{Title: "校验配置与负载规划", Goal: "校验 {{case_path}} 并核对并发 {{concurrency}}、时长 {{duration}} 与节点选择", Tools: []string{"stress_validate_config", "stress_plan"}, Verify: "配置合法且负载在护栏内", Evidence: "校验摘要与负载规划"},
			{Title: "小流量试跑", Goal: "先单机低并发确认链路与断言通过", Tools: []string{"stress_run"}, Params: "concurrency=1, requests=1", Verify: "试跑通过，状态码与断言正常", Evidence: "试跑状态码、成功率与退出码"},
			{Title: "创建并启动集群任务", Goal: "提交 {{case_path}} 到集群（并发 {{concurrency}}、时长 {{duration}}）", Tools: []string{"cluster_run"}, Params: "concurrency={{concurrency}}, duration={{duration}}", Approval: true, Verify: "返回 task_id 且任务进入运行态", Evidence: "task_id 与启动参数"},
			{Title: "观察任务进度", Goal: "查询任务状态与进度，异常时定位原因", Tools: []string{"cluster_status", "cluster_tasks"}, Verify: "任务状态/进度可查，结束后可回收报告", Evidence: "task_id、状态与进度"},
			{Title: "回收报告与达标判定", Goal: "读取完整报告并判断是否达到 P95 ≤ {{p95_ms}}ms、成功率 ≥ {{success_rate}}%", Tools: []string{"stress_report_list", "stress_report_analyze", "stress_goal_check"}, Verify: "结论带真实指标与是否达标", Evidence: "报告关键指标与达标结论"},
			{Title: "异常重试或收尾", Goal: "失败时按归因处理，必要时重试并说明原因", Tools: []string{"cluster_retry"}, Approval: true, Optional: true, Verify: "重试或收尾结论明确", Evidence: "重试 task_id 或阻塞说明"},
		},
		Guardrails: []string{
			"没有通过校验与小流量试跑不直接集群放大",
			"集群发压前必须得到用户明确同意（审批步骤）",
			"并行发压注意节点资源与出口瓶颈",
			"报告数字必须来自真实任务，不编造",
		},
		DoneCriteria: []string{
			"节点检查与配置校验通过",
			"集群任务有 task_id 且状态流转完整",
			"报告回收成功并明确达标/未达标结论",
			"给出下一步（达标收尾或按归因修复复跑）",
		},
		Status: StatusBuiltin,
	}
}
