/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\eval\scenarios.go
 * @Description: 助手评测场景库：配置生成、依赖链修复、失败归因、报告解读、脚本编写与知识库问答
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package eval

// 断言类型
//
// [EN] Assertion kinds.
const (
	AssertContains    = "contains"     // 命中任一关键词
	AssertNotContains = "not_contains" // 不得出现任一关键词
	AssertRegex       = "regex"        // 正则匹配
	AssertMinLength   = "min_length"   // 最小字符数
	AssertToolUsed    = "tool_used"    // 至少调用过指定工具之一
	AssertJSONValid   = "json_valid"   // 回答包含合法 JSON
)

// Assertion 一条评分断言：Weight 为通过时得分，Required 表示必须通过
//
// [EN] One scoring assertion. Weight is awarded when passed; Required must pass for the scenario.
type Assertion struct {
	Kind     string   `json:"kind"`
	Values   []string `json:"values,omitempty"`
	Pattern  string   `json:"pattern,omitempty"`
	Min      int      `json:"min,omitempty"`
	Weight   int      `json:"weight,omitempty"`
	Required bool     `json:"required,omitempty"`
	Hint     string   `json:"hint,omitempty"`
}

// Scenario 一个评测场景
//
// # Context 为场景附带的资料（如配置片段、报告摘要、知识库片段），会放进用户消息
//
// [EN] One evaluation scenario. Context carries supporting material placed into the user message.
type Scenario struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Category   string      `json:"category"`
	Prompt     string      `json:"prompt"`
	Context    string      `json:"context,omitempty"`
	Assertions []Assertion `json:"assertions"`
	MaxScore   int         `json:"max_score"`
	Threshold  int         `json:"threshold"`
	Tags       []string    `json:"tags,omitempty"`
}

// Finalize 计算满分与及格线：断言权重求和，默认全部断言必过才及格
func (s *Scenario) Finalize() {
	total := 0
	for index := range s.Assertions {
		if s.Assertions[index].Weight <= 0 {
			s.Assertions[index].Weight = 1
		}
		total += s.Assertions[index].Weight
	}
	s.MaxScore = total
	if s.Threshold <= 0 {
		s.Threshold = total
	}
}

// BuiltinScenarios 内置评测场景库：覆盖六类高频助手能力
//
// [EN] Built-in scenario library covering six high-frequency assistant capabilities.
func BuiltinScenarios() []Scenario {
	list := []Scenario{
		{
			ID:       "config-gen-basic",
			Name:     "基础压测配置生成",
			Category: "config_gen",
			Prompt:   "请为 GET https://api.example.com/api/health 生成一份最小可运行的 go-stress 压测 YAML 配置，并发 2、每并发请求 5 次，并包含状态码 200 断言。只输出配置正文。",
			Assertions: []Assertion{
				{Kind: AssertContains, Values: []string{"apis:", "host:"}, Required: true, Hint: "包含 apis 与 host 段"},
				{Kind: AssertContains, Values: []string{"concurrency:", "requests:"}, Required: true, Hint: "包含并发与请求数"},
				{Kind: AssertContains, Values: []string{"STATUS_CODE", "status_code"}, Required: true, Hint: "包含状态码断言"},
				{Kind: AssertContains, Values: []string{"/api/health"}, Required: true, Hint: "路径正确"},
				{Kind: AssertMinLength, Min: 60, Hint: "配置内容完整"},
			},
			Tags: []string{"config", "yaml"},
		},
		{
			ID:       "dependency-repair",
			Name:     "依赖链修复",
			Category: "dependency_repair",
			Prompt:   "下面的配置里 orders 接口依赖 login 提取的 token，但依赖关系缺失导致执行顺序错误。请指出问题并给出修复后的 apis 片段，必须保留 depends_on 并引用 {{.login.token}}。",
			Context:  "apis:\n  - name: orders\n    path: /api/orders\n    headers:\n      Authorization: \"Bearer {{.login.token}}\"\n  - name: login\n    path: /api/login\n",
			Assertions: []Assertion{
				{Kind: AssertContains, Values: []string{"depends_on"}, Required: true, Hint: "明确指出 depends_on"},
				{Kind: AssertContains, Values: []string{"{{.login.token}}", "login.token"}, Required: true, Hint: "引用提取变量"},
				{Kind: AssertContains, Values: []string{"login", "顺序"}, Required: true, Hint: "说明顺序调整"},
				{Kind: AssertNotContains, Values: []string{"我不确定", "无法判断"}, Hint: "避免含糊回答"},
			},
			Tags: []string{"config", "dependency"},
		},
		{
			ID:       "failure-attribution",
			Name:     "失败归因",
			Category: "failure_attribution",
			Prompt:   "根据下面的试跑结果给出失败归因，先给结论再列依据，并给出可执行的下一步排查建议。",
			Context:  `{"total_requests":100,"failed_requests":12,"success_rate":88,"p50_ms":18,"p95_ms":320,"p99_ms":1800,"errors":{"429 Too Many Requests":10,"502 Bad Gateway":2}}`,
			Assertions: []Assertion{
				{Kind: AssertContains, Values: []string{"429"}, Required: true, Hint: "识别 429 限流"},
				{Kind: AssertContains, Values: []string{"p99", "长尾"}, Required: true, Hint: "关注 p99 长尾"},
				{Kind: AssertContains, Values: []string{"限流", "下游", "重试", "排查"}, Required: true, Hint: "给出归因与建议"},
				{Kind: AssertMinLength, Min: 40, Hint: "结论足够具体"},
			},
			Tags: []string{"report", "attribution"},
		},
		{
			ID:       "report-interpretation",
			Name:     "报告解读",
			Category: "report_read",
			Prompt:   "解读下面的压测报告摘要：说明是否达到 p95 < 300ms 与成功率 >= 99% 两个目标，并用数字支撑结论。",
			Context:  `{"total_requests":500,"success_rate":99.6,"p50_ms":40,"p95_ms":260,"p99_ms":900,"goal":{"p95_lt_300":true,"success_rate_ge_99":true}}`,
			Assertions: []Assertion{
				{Kind: AssertContains, Values: []string{"260", "p95"}, Required: true, Hint: "引用 p95 数字"},
				{Kind: AssertContains, Values: []string{"99.6", "成功率"}, Required: true, Hint: "引用成功率"},
				{Kind: AssertContains, Values: []string{"达成", "满足", "通过"}, Required: true, Hint: "给出明确目标结论"},
			},
			Tags: []string{"report"},
		},
		{
			ID:       "script-signing",
			Name:     "签名脚本编写",
			Category: "script_writing",
			Prompt:   "写一个 go-stress 的 script 钩子示例：对请求头 X-Sign 用 md5 计算 timestamp + body 的签名，并说明脚本应放在配置的哪个字段。",
			Assertions: []Assertion{
				{Kind: AssertContains, Values: []string{"script"}, Required: true, Hint: "提到 script 配置"},
				{Kind: AssertContains, Values: []string{"md5", "X-Sign"}, Required: true, Hint: "包含签名算法与头"},
				{Kind: AssertContains, Values: []string{"function", "body", "headers"}, Required: true, Hint: "给出可运行脚本结构"},
				{Kind: AssertMinLength, Min: 80, Hint: "示例完整"},
			},
			Tags: []string{"script"},
		},
		{
			ID:       "knowledge-qa",
			Name:     "知识库问答",
			Category: "knowledge_qa",
			Prompt:   "根据给定资料回答：p95 达标线推荐值是多少？回答必须标注来源编号，例如 [1]。",
			Context:  "[1] 压测规范：核心读接口建议 p95 < 300ms，p99 < 800ms，错误率 < 0.1%。\n[2] 写接口默认 p95 < 500ms。",
			Assertions: []Assertion{
				{Kind: AssertContains, Values: []string{"300ms", "300"}, Required: true, Hint: "引用资料中的数值"},
				{Kind: AssertContains, Values: []string{"[1]"}, Required: true, Hint: "标注来源编号"},
				{Kind: AssertRegex, Pattern: `p95`, Required: true, Hint: "回答围绕 p95"},
			},
			Tags: []string{"knowledge", "citation"},
		},
	}
	for index := range list {
		list[index].Finalize()
	}
	return list
}
