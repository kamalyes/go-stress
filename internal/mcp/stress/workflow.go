/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 05:00:00
 * @FilePath: \go-stress\internal\mcp\stress\workflow.go
 * @Description: Agent 工作流（playbook）：背景 → 前置条件 → 编号步骤 → 通过条件 → 交付物
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

// WorkflowStep 工作流中的一步：目标、用到的工具、输入要求、预期产出与通过条件
type WorkflowStep struct {
	Step     int      `json:"step"`
	Title    string   `json:"title"`
	Goal     string   `json:"goal"`
	Tools    []string `json:"tools,omitempty"`
	Input    string   `json:"input,omitempty"`
	Expected string   `json:"expected,omitempty"`
	Gate     string   `json:"gate,omitempty"`
	Optional bool     `json:"optional,omitempty"`
}

// Workflow Agent 标准作业流程：告诉 Agent「为什么做、开工前确认什么、按什么顺序做」
type Workflow struct {
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	Category      string         `json:"category,omitempty"`
	Scenario      string         `json:"scenario"`
	Background    string         `json:"background"`
	Keywords      []string       `json:"keywords,omitempty"`
	Aliases       []string       `json:"aliases,omitempty"`
	NotFor        []string       `json:"not_for,omitempty"`
	Prerequisites []string       `json:"prerequisites"`
	Steps         []WorkflowStep `json:"steps"`
	Guardrails    []string       `json:"guardrails,omitempty"`
	Output        string         `json:"output"`
	Next          []string       `json:"next_workflows,omitempty"`
}

// builtinWorkflows 内置 Agent 工作流目录
var builtinWorkflows = []Workflow{
	{
		ID:       "write_case",
		Title:    "从需求到可执行压测用例（默认闭环）",
		Scenario: "用户描述接口或压测目标，需要从零写配置、校验、试跑并给出结论",
		Background: "目标是把自然语言需求变成可执行、可复现的 go-stress 配置：" +
			"先跑通最小可用版本，再补断言、变量、达标线；任何配置在真实执行前都必须通过校验与小流量试跑。",
		Prerequisites: []string{
			"明确协议、地址、方法、Header/鉴权、请求体；缺关键信息先问一句，用户说「随便造一个」时按合理默认值直接做",
			"复杂字段（脚本钩子、数据源、chaos、setup/hook、通知）先查 stress_config_schema / stress_examples，不凭记忆编字段",
			"集群发压前用 cluster_slaves 确认 Master 与节点在线；本机试跑不需要",
			"用户说「先别跑 / 先别发压」时，只产出与校验配置，不调用任何 *_run 工具",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "明确背景与目标", Goal: "整理协议、目标地址、鉴权、负载（并发/时长/QPS）与验收线，列出还缺的信息", Expected: "一份可执行的需求摘要", Gate: "关键信息无缺口，或已明确说明采用默认值"},
			{Step: 2, Title: "生成配置", Goal: "用 quick_config 按步骤生成规范 YAML；多接口依赖链把 token 提取到变量供后续步骤引用", Tools: []string{"stress_quick_config", "stress_config_schema", "stress_examples"}, Input: "需求摘要", Expected: "YAML 与 suggested_path", Gate: "返回 ok=true，steps/断言/变量已写入"},
			{Step: 3, Title: "校验配置", Goal: "调用校验器确认字段、断言、达标线与依赖链合法", Tools: []string{"stress_validate_config"}, Input: "上一步 YAML", Expected: "ok=true 与规范化摘要", Gate: "errors 为空；有错改到通过为止"},
			{Step: 4, Title: "小流量试跑", Goal: "本机以 concurrency=1、requests=1 先确认链路通、断言过、变量有值", Tools: []string{"stress_run", "stress_plan"}, Input: "已校验 YAML", Expected: "状态码分布、成功率、P95 与退出码", Gate: "请求成功且断言通过；失败先定位原因再继续"},
			{Step: 5, Title: "放大 / 集群压测", Goal: "按目标负载放大并发或提交集群发压任务", Tools: []string{"cluster_run", "cluster_status", "stress_plan"}, Optional: true, Input: "试跑通过的配置与目标负载", Expected: "task_id 与任务状态", Gate: "任务已启动；集群节点健康"},
			{Step: 6, Title: "读报告归因", Goal: "读取报告，按成功率 → 状态码分布 → 错误 TopN → P95/P99 长尾 → 达标线给出结论", Tools: []string{"stress_report_list", "stress_report_analyze", "stress_goal_check", "cluster_status"}, Expected: "带具体数字的结论与下一步建议", Gate: "明确是否达标，不达标给出可执行归因"},
			{Step: 7, Title: "落盘复用", Goal: "需要保留时保存到 cases/xxx.yaml 并告知路径", Tools: []string{"stress_save_config"}, Optional: true, Expected: "保存后的文件路径", Gate: "用户要求保存时才写文件"},
		},
		Guardrails: []string{"未通过 stress_validate_config 不许试跑", "先小流量再放大", "用户说先别跑就不调用 *_run", "同一个操作失败两次就停下来换方案或问用户"},
		Output:     "可执行的 go-stress YAML、试跑/压测结果与带数字的归因结论",
		Next:       []string{"diagnose_run", "cluster_load"},
	},
	{
		ID:       "smoke_single",
		Title:    "单接口快速试跑",
		Scenario: "用户只给了一个接口或 curl，快速验证能不能打、返回什么",
		Background: "最小成本验证接口连通性与断言：优先快、可回滚，不做无意义的高并发；" +
			"试跑成功后用户想放大再进入 write_case 或 cluster_load。",
		Prerequisites: []string{
			"确认 URL、方法、必要 Header/Body；属敏感接口先确认是否允许小流量探测",
			"用户明确说不要发压时只生成配置不执行",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "生成并校验配置", Goal: "用 quick_config 生成单接口 YAML，再调用校验器", Tools: []string{"stress_quick_config", "stress_validate_config"}, Gate: "校验 ok=true"},
			{Step: 2, Title: "小流量试跑", Goal: "以 1 并发 1 请求试跑，观察状态码、响应时间与断言", Tools: []string{"stress_run"}, Expected: "请求成功、断言结果与响应摘要", Gate: "返回结果且无断言失败"},
			{Step: 3, Title: "给出结论与建议", Goal: "汇总状态码、耗时、断言是否通过，并给出是否可放大的建议", Expected: "简洁结论，附数字", Gate: "结论中不含编造数据"},
		},
		Output: "一次最小试跑结果与是否可放大的建议",
		Next:   []string{"write_case", "cluster_load"},
	},
	{
		ID:       "curl_to_case",
		Title:    "curl 转压测用例并试跑",
		Scenario: "用户贴了 curl 命令或 curl 文件",
		Background: "curl 里已包含地址、方法、Header 与 Body，只需要补齐最小负载参数并校验；" +
			"单请求配置走顶层 url/method，不走 apis 列表。",
		Prerequisites: []string{
			"确认 curl 不是重复/测试数据（如 token 过期可在 answers 里提示替换为变量）",
			"需要参数化时确认哪些值适合抽成变量",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "解析 curl", Goal: "把 curl 转成 go-stress YAML（自动补 concurrency/requests/timeout 默认值）", Tools: []string{"stress_parse_curl", "stress_import_run"}, Input: "curl 文本或 path", Expected: "yaml 与 summary（含 url/并发）", Gate: "解析成功，summary.url 非空"},
			{Step: 2, Title: "校验配置", Goal: "确认转换结果合法、断言合理", Tools: []string{"stress_validate_config"}, Gate: "ok=true"},
			{Step: 3, Title: "小流量试跑与汇报", Goal: "先 1 并发 1 请求试跑，再汇报数字；需要放大时再按目标调整", Tools: []string{"stress_run", "stress_plan"}, Gate: "试跑有明确结果与数字"},
		},
		Guardrails: []string{"不要把 curl 里的真实密钥原样回显给用户或写入报告", "试跑失败先定位 URL/Header/证书问题"},
		Output:     "curl 对应的 YAML 与试跑结论",
		Next:       []string{"write_case", "cluster_load"},
	},
	{
		ID:         "har_to_case",
		Title:      "HAR 录制转依赖链用例",
		Scenario:   "用户贴了浏览器 HAR 内容或文件，想还原成多步骤压测",
		Background: "HAR 里通常存在登录态、token/Cookie 与请求先后依赖；直接全量顺序重放容易把动态值写死，必须先分析变量再注入。",
		Prerequisites: []string{
			"确认要保留哪些录制请求及顺序（order），去掉静态资源与无关域名",
			"识别动态值（token/时间戳/签名）作为变量候选，确认注入位置",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "分析 HAR", Goal: "返回步骤链与变量候选（含值在后续请求出现的位置）", Tools: []string{"stress_har_analyze"}, Input: "HAR 原文或 path", Expected: "steps 与 variables 候选", Gate: "步骤顺序符合业务意图"},
			{Step: 2, Title: "注入变量并生成配置", Goal: "把选中的变量写入 variables，生成依赖链配置", Tools: []string{"stress_har_build_config", "stress_import_run"}, Input: "上一步步骤与变量配置", Expected: "可校验 YAML", Gate: "变量在后续步骤被正确引用，无未解析占位符"},
			{Step: 3, Title: "校验配置", Goal: "确认提取器、依赖、断言与变量语法都能通过加载器", Tools: []string{"stress_validate_config"}, Gate: "ok=true"},
			{Step: 4, Title: "小流量试跑", Goal: "1 并发 1 请求确认依赖链能完整跑通，再决定是否放大", Tools: []string{"stress_run", "stress_plan"}, Gate: "整条链成功且变量命中"},
		},
		Guardrails: []string{"不要把 HAR 里的 Cookie/Authorization 明文写进最终配置，优先替换为变量", "跳过无关静态资源请求，保持步骤可读"},
		Output:     "带变量注入的多步骤压测配置与试跑结果",
		Next:       []string{"write_case", "cluster_load"},
	},
	{
		ID:         "jmeter_to_case",
		Title:      "JMeter .jmx 迁移到 go-stress",
		Scenario:   "用户提供 .jmx 文件或内容，想迁移成 go-stress 配置",
		Background: "JMeter 中有部分元素会改变负载模型（定时器、前置/后置处理器、断言等），迁移必须如实给出转换报告，不能静默丢语义。",
		Prerequisites: []string{
			"确认是否允许 lossy 导入；不允许时遇到无法等价转换的元素应停止并汇报",
			"核对并发、循环次数、持续时间与目标地址是否与原计划一致",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "解析 jmx", Goal: "按格式转换并输出转换报告", Tools: []string{"stress_import_jmeter", "stress_import_run"}, Input: "JMX 内容或 path", Expected: "yaml、摘要与报告", Gate: "转换成功且报告中的丢失项可解释"},
			{Step: 2, Title: "校验并进行最小试跑", Goal: "确认配置合法，小流量验证请求与断言", Tools: []string{"stress_validate_config", "stress_run"}, Gate: "链通或明确说明差异"},
			{Step: 3, Title: "回归与说明", Goal: "汇报与原 JMeter 计划的差异、转换报告与压测建议", Expected: "差异清单与后续建议", Gate: "不隐瞒无法等价转换的部分"},
		},
		Output: "迁移后的 YAML、转换报告与差异说明",
		Next:   []string{"cluster_load"},
	},
	{
		ID:         "swagger_import",
		Title:      "Swagger / OpenAPI 批量生成用例",
		Scenario:   "用户提供 Swagger/OpenAPI 文档地址或内容，需要批量生成接口配置",
		Background: "接口文档字段多、容易重复造轮子；先用导入工具统一解析与命名，再挑选需要压测的接口做校验与试跑。",
		Prerequisites: []string{
			"确认文档可访问、BaseURL 与鉴权方式",
			"确认这次要压测哪些接口，避免把全部接口一次跑满",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "导入 OpenAPI", Goal: "生成每个接口的基础配置与 yaml", Tools: []string{"stress_import_swagger"}, Input: "文档 URL/内容/path", Expected: "api_count、apis、yaml 与下一步提示", Gate: "ok=true 且目标接口在列表中"},
			{Step: 2, Title: "校验与筛选", Goal: "校验生成的配置，按目标筛选要执行的接口并补鉴权/变量", Tools: []string{"stress_validate_config", "stress_quick_config"}, Gate: "所选接口校验通过"},
			{Step: 3, Title: "小流量试跑", Goal: "对关键接口做最小负载验证再放量", Tools: []string{"stress_run", "stress_plan"}, Gate: "关键接口有明确结果"},
		},
		Output: "批量接口配置与重点接口试跑结论",
		Next:   []string{"write_case", "cluster_load"},
	},
	{
		ID:         "login_chain",
		Title:      "登录 → 业务依赖链压测",
		Scenario:   "需要先登录拿 token/签名，再压后续业务接口",
		Background: "依赖链的关键是前置步骤的提取器与变量传递；直接把 token 写死会导致压测很快就失败。",
		Prerequisites: []string{
			"确认登录接口的请求字段与 token 返回结构（JSONPath 或 Header）",
			"确认后续接口如何携带 token（Header/Cookie/Query）以及 token 是否过期",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "拆分步骤链", Goal: "按登录 → 下单/查询等业务编排步骤，标注 depends_on", Tools: []string{"stress_quick_config", "stress_config_schema"}, Gate: "每步都有 name、依赖关系明确"},
			{Step: 2, Title: "提取器与变量注入", Goal: "在登录步骤配置 extractors，后续步骤用 {{.token}} 引用", Tools: []string{"stress_template_render"}, Expected: "渲染样例中变量有值", Gate: "变量名一致、无未定义占位符"},
			{Step: 3, Title: "校验 + 小流量验证链路", Goal: "确认整条依赖链能顺序跑通再放量", Tools: []string{"stress_validate_config", "stress_run"}, Gate: "依赖链全步骤成功"},
		},
		Guardrails: []string{"不要把真实账号密码写入最终配置，优先用凭据/变量", "token 过期要先确认压测时长与刷新策略"},
		Output:     "依赖链 YAML 与整链试跑结果",
		Next:       []string{"cluster_load", "diagnose_run"},
	},
	{
		ID:         "record_play",
		Title:      "流量录制 → 分析 → 回放压测",
		Scenario:   "用户想边操作页面边录制真实请求，再按录制结果压测",
		Background: "录制工具通过代理捕获真实请求，HTTPS 需安装本机根证书；录完不要直接放大，先分析步骤链与变量再小流量回放。",
		Prerequisites: []string{
			"确认录制开关 status，必要时 start；HTTPS 场景确认客户端已信任 CA",
			"确认录制目标与操作路径，避免把无关请求混进录制",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "开启录制并确认状态", Goal: "用 stress_record 的 status/start/stop 管理录制并查看已录请求", Tools: []string{"stress_record"}, Gate: "status 显示已录到请求或已就绪"},
			{Step: 2, Title: "分析录制", Goal: "分析步骤链与动态变量，必要时生成配置", Tools: []string{"stress_record", "stress_validate_config"}, Gate: "得到可校验配置"},
			{Step: 3, Title: "回放试跑", Goal: "先小流量回放确认步骤与断言，再按目标放大", Tools: []string{"stress_record", "stress_run", "cluster_run"}, Gate: "回放成功且有指标"},
		},
		Guardrails: []string{"录制会捕获真实凭据，回显与保存前要脱敏", "录制产生副作用（下单/支付）前先确认是否允许"},
		Output:     "录制步骤链与回放压测结果",
		Next:       []string{"login_chain", "write_case"},
	},
	{
		ID:         "diagnose_run",
		Title:      "压测结果归因与复跑",
		Scenario:   "用户问「上次压测怎么样 / 为什么失败 / 为什么不达标 / 再跑一次」",
		Background: "先基于已有报告讲清楚事实，再判断是执行失败还是未达标（退出码 99），最后给出最小修复与复跑方案。",
		Prerequisites: []string{
			"先找 run_id（用户给了就直接用；没给就 stress_report_list 找最近一次）",
			"确认用户给的是已有报告/日志时，不要盲目查本机系统指标代替被测系统",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "找到运行与摘要", Goal: "列出历史运行并读取目标报告", Tools: []string{"stress_report_list", "stress_report_analyze"}, Gate: "拿到指标、状态码分布与错误 TopN"},
			{Step: 2, Title: "判定失败类型", Goal: "区分执行失败、断言失败、达标失败与目标系统故障，按成功率→延迟→错误归因", Tools: []string{"stress_goal_check", "cluster_status"}, Gate: "结论带具体数字和证据"},
			{Step: 3, Title: "最小修复", Goal: "只改相关字段（超时、并发、断言、提取器、依赖顺序）并解释原因", Tools: []string{"stress_validate_config", "workspace_edit"}, Optional: true, Gate: "修复有 diff 或明确字段变更"},
			{Step: 4, Title: "验证复跑", Goal: "小流量验证修复后再复跑或重试原任务", Tools: []string{"stress_run", "cluster_retry", "cluster_run"}, Optional: true, Gate: "复跑结果与预期对比清晰"},
		},
		Guardrails: []string{"不要编造未拿到的指标", "未定位原因前不要盲目放大并发或延长压测"},
		Output:     "带数字的归因结论与可执行修复/复跑建议",
		Next:       []string{"write_case"},
	},
	{
		ID:         "requirement_to_cases",
		Title:      "需求评审 → 测试点 → 用例草稿 → 可执行配置",
		Scenario:   "用户给了一段需求/接口说明，想要系统化产出压测用例",
		Background: "先把需求拆成可验证的测试点与用例，再落到 go-stress 配置，避免只写一个孤立脚本。",
		Prerequisites: []string{
			"确认需求目标、验收指标（QPS/P95/成功率）与限制条件",
			"确认是否已有历史评审可复用（requirement_list）",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "需求评审", Goal: "提取风险点、验收门槛与测试范围并生成评审记录", Tools: []string{"requirement_review", "requirement_list"}, Gate: "有明确的测试目标与通过标准"},
			{Step: 2, Title: "测试点与用例草稿", Goal: "生成测试点与用例草稿清单", Tools: []string{"testcase_draft"}, Gate: "覆盖主流程、边界与异常"},
			{Step: 3, Title: "落地配置并校验", Goal: "把优先用例转成 quick_config，并校验通过", Tools: []string{"stress_quick_config", "stress_validate_config"}, Gate: "配置合法"},
			{Step: 4, Title: "小流量验证", Goal: "选一条主流程小流量试跑验证", Tools: []string{"stress_run", "stress_plan"}, Gate: "试跑有明确通过/失败结论"},
		},
		Output: "评审记录、用例草稿与可执行配置",
		Next:   []string{"cluster_load", "write_case"},
	},
	{
		ID:         "cluster_load",
		Title:      "分布式集群放大压测",
		Scenario:   "需要高并发/多节点执行，或用户提到集群、Slave、Master 发压",
		Background: "集群压测会真正消耗节点资源，必须先确认节点健康、配置校验与试跑通过，再提交任务并在结束后回收报告。",
		Prerequisites: []string{
			"cluster_slaves 确认节点在线且数量满足目标负载",
			"已有通过校验与小流量试跑的配置；明确并发、时长/请求数、达标线",
			"确认这是用户期望的正式压测而非先看看配置",
		},
		Steps: []WorkflowStep{
			{Step: 1, Title: "检查集群节点", Goal: "确认 Master 与 Slave 状态、负载能力", Tools: []string{"cluster_slaves"}, Expected: "在线节点列表与状态", Gate: "有可用健康节点"},
			{Step: 2, Title: "确认配置与负载", Goal: "校验配置并核对并发/时长/区域节点选择", Tools: []string{"stress_validate_config", "stress_plan", "stress_capabilities"}, Gate: "配置合法且负载在护栏内"},
			{Step: 3, Title: "创建并启动任务", Goal: "cluster_run 提交跑批并拿到 task_id", Tools: []string{"cluster_run"}, Expected: "task_id 与启动结果", Gate: "任务已进入运行态"},
			{Step: 4, Title: "观察与回收报告", Goal: "定时看 cluster_status，结束后读取报告并给出结论", Tools: []string{"cluster_status", "stress_report_analyze", "stress_goal_check"}, Gate: "有完整报告与明确达标结论"},
		},
		Guardrails: []string{"没有通过校验与小流量试跑不要直接集群放大", "未确认节点健康不要启动", "并行发压注意节点资源与出口瓶颈"},
		Output:     "集群任务状态、报告与带数字的达标结论",
		Next:       []string{"diagnose_run"},
	},
}

// workflowSummaries 列表用的精简视图
func workflowSummaries(list []Workflow) []map[string]any {
	out := make([]map[string]any, 0, len(list))
	for _, workflow := range list {
		outline := make([]string, 0, len(workflow.Steps))
		for _, step := range workflow.Steps {
			outline = append(outline, fmt.Sprintf("%d. %s", step.Step, step.Title))
		}
		out = append(out, map[string]any{
			"id":                 workflow.ID,
			"title":              workflow.Title,
			"category":           workflow.Category,
			"scenario":           workflow.Scenario,
			"background":         workflow.Background,
			"keywords":           workflow.Keywords,
			"aliases":            workflow.Aliases,
			"not_for":            workflow.NotFor,
			"prerequisite_count": len(workflow.Prerequisites),
			"step_count":         len(workflow.Steps),
			"step_outline":       outline,
		})
	}
	return out
}

// workflowPlanTemplate 把工作流转成可直接传给 task_plan 的计划模板
func workflowPlanTemplate(workflow Workflow) map[string]any {
	items := make([]map[string]any, 0, len(workflow.Steps))
	for _, step := range workflow.Steps {
		items = append(items, map[string]any{
			"text":   fmt.Sprintf("%s：%s", step.Title, step.Goal),
			"status": "todo",
		})
	}
	return map[string]any{
		"title":         workflow.Title,
		"background":    workflow.Background,
		"prerequisites": workflow.Prerequisites,
		"items":         items,
	}
}

func registerWorkflowTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "workflow_list",
		Description: "Agent 工作流目录：列出 go-stress 内置的标准作业流程（每条含背景、前置需求、步骤大纲与用到的工具）。" +
			"用户任务超过两步或需求模糊时，先看这里再选一条 workflow_get 按步骤执行；支持按关键词过滤。" +
			"不是压测工具本身，是给 Agent 的任务导航。",
		InputSchema: core.Object(map[string]any{
			"query": core.Prop("string", "可选关键词，匹配 id/title/scenario/background（如 har、curl、登录、报告、集群）"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Query string `json:"query"`
			}
			if len(strings.TrimSpace(string(args))) > 0 {
				if err := json.Unmarshal(args, &in); err != nil {
					return nil, fmt.Errorf("参数解析失败: %w", err)
				}
			}
			query := strings.ToLower(strings.TrimSpace(in.Query))
			filtered := make([]Workflow, 0, len(builtinWorkflows))
			for _, workflow := range builtinWorkflows {
				if query == "" {
					filtered = append(filtered, workflow)
					continue
				}
				// 同时匹配正文与触发词/别名/分类，并按命中强度排序，便于按关键词快速定位工作流
				haystack := strings.ToLower(workflow.ID + " " + workflow.Title + " " + workflow.Category + " " +
					workflow.Scenario + " " + workflow.Background + " " + strings.Join(workflow.Keywords, " ") + " " +
					strings.Join(workflow.Aliases, " "))
				if strings.Contains(haystack, query) {
					filtered = append(filtered, workflow)
				}
			}
			// 有 query 时按匹配分从高到低排，避免只是正文里顺手提了一句的工作流排到前面
			if query != "" {
				scores := make(map[string]float64, len(filtered))
				for _, match := range matchWorkflows(in.Query) {
					scores[match.Workflow.ID] = match.Score
				}
				sort.SliceStable(filtered, func(i, j int) bool {
					return scores[filtered[i].ID] > scores[filtered[j].ID]
				})
			}
			return map[string]any{
				"schema_version": schemaVersion,
				"kind":           "workflow_list",
				"count":          len(filtered),
				"workflows":      workflowSummaries(filtered),
				"hint":           "拿到 id 后调用 workflow_get 获取完整背景、前置条件、逐步操作与通过条件；不确定选哪条就先用 workflow_match 让系统按需求打分推荐。",
			}, nil
		},
	})

	s.Add(&core.Tool{
		Name: "workflow_get",
		Description: "读取一条 Agent 工作流的完整定义：背景、前置条件、第 1/2/3 步（目标、工具、输入、产出、通过条件）、护栏、交付物，" +
			"并附带可直接传给 task_plan 的 plan_template。多步任务开工前先调用它，把 background/prerequisites/步骤写进 task_plan 再逐条执行与验证。",
		InputSchema: core.Object(map[string]any{
			"id": core.WithAliases(core.Prop("string", "工作流 ID，来自 workflow_list，如 write_case / har_to_case / diagnose_run / cluster_load"),
				"name", "workflow", "workflow_id"),
		}, "id"),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			id := strings.ToLower(strings.TrimSpace(in.ID))
			if id == "" {
				return nil, fmt.Errorf("id 不能为空：先用 workflow_list 或 workflow_match 查看可用工作流")
			}
			workflow, ok := findWorkflow(id)
			if !ok {
				suggestions := make([]string, 0, 3)
				for _, match := range matchWorkflows(in.ID) {
					if len(suggestions) >= 3 {
						break
					}
					suggestions = append(suggestions, match.Workflow.ID)
				}
				ids := make([]string, 0, len(builtinWorkflows))
				for _, item := range builtinWorkflows {
					ids = append(ids, item.ID)
				}
				hint := ""
				if len(suggestions) > 0 {
					hint = "；按你的描述最接近：" + strings.Join(suggestions, ", ")
				}
				return nil, fmt.Errorf("工作流不存在: %s%s；可用 workflow_list 查询，候选：%s", in.ID, hint, strings.Join(ids, ", "))
			}
			return map[string]any{
				"schema_version": schemaVersion,
				"kind":           "workflow_get",
				"workflow":       workflow,
				"plan_template":  workflowPlanTemplate(workflow),
				"next_actions": []string{
					"先按 prerequisites 逐项确认，缺的信息先补齐或问用户",
					"调用 task_plan 提交 title/background/prerequisites 与编号步骤（全为 todo）",
					"按 steps 顺序执行，每步用 gate 校验通过后再整表更新 task_plan",
				},
			}, nil
		},
	})
}
