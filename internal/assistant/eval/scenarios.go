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
	AssertContains    = "contains"      // 命中任一关键词
	AssertNotContains = "not_contains"  // 不得出现任一关键词
	AssertRegex       = "regex"         // 正则匹配
	AssertMinLength   = "min_length"    // 最小字符数
	AssertToolUsed    = "tool_used"     // 至少调用过指定工具之一
	AssertToolNotUsed = "tool_not_used" // 不得调用指定工具（如用户明确说了先别发压、别保存）
	AssertJSONValid   = "json_valid"    // 回答包含合法 JSON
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
				{Kind: AssertContains, Values: []string{"达成", "满足", "通过", "达标"}, Required: true, Hint: "给出明确目标结论"},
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
		{
			ID:       "journey-quick-stress",
			Name:     "一句话压一个接口",
			Category: "config_gen",
			Prompt:   "我有个登录接口 POST https://api.example.com/api/login，body 是 {\"username\":\"demo\",\"password\":\"demo\"}，帮我配一份 50 并发、压 1 分钟的用例，要求失败率超过 1% 就自动停。先别真的发压，给我能直接用的 YAML。",
			Assertions: []Assertion{
				{Kind: AssertToolUsed, Values: []string{"stress_quick_config", "stress_validate_config"}, Required: true, Hint: "用工具拼配置并校验，而不是凭记忆手写"},
				{Kind: AssertContains, Values: []string{"concurrency: 50"}, Required: true, Hint: "并发 50"},
				{Kind: AssertContains, Values: []string{"duration: 1m", "duration: 60s"}, Required: true, Hint: "时长 1 分钟"},
				{Kind: AssertContains, Values: []string{"abort_on_fail"}, Required: true, Hint: "用 abort_on_fail 实现自动停"},
				{Kind: AssertContains, Values: []string{"rate<0.01"}, Required: true, Hint: "失败率达标线 1%"},
				{Kind: AssertToolNotUsed, Values: []string{"stress_run", "cluster_run", "stress_import_run"}, Required: true, Hint: "用户说先别发压"},
				{Kind: AssertToolNotUsed, Values: []string{"stress_save_config", "workspace_write"}, Hint: "没让保存就不要写文件"},
			},
			Tags: []string{"journey", "abort"},
		},
		{
			ID:       "tls-timeout-attribution",
			Name:     "建连超时归因",
			Category: "failure_attribution",
			Prompt:   "下面这次分布式压测失败率 45%，是服务端的问题还是压测工具的问题？给结论、依据和下一步。",
			Context: `目标 100 QPS，concurrency 1000，ramp_up 0，20 个 Slave 全部部署在同一台 8 核机器上，timeout 15s。
总请求 6126，失败 2795：net/http: TLS handshake timeout 1838 次，context deadline exceeded 947 次，HTTP 502 7 次。
有状态码的请求 3341 条是 200。P50 10027ms，P95 15007ms，P99 15007ms。`,
			Assertions: []Assertion{
				{Kind: AssertContains, Values: []string{"握手", "TLS", "建连"}, Required: true, Hint: "识别卡在 TLS 建连"},
				{Kind: AssertContains, Values: []string{"10s", "10 秒", "10027"}, Required: true, Hint: "指出 P50 贴着握手超时"},
				{Kind: AssertContains, Values: []string{"ramp_up", "预热", "逐步", "爬坡"}, Required: true, Hint: "建议加压爬坡"},
				{Kind: AssertContains, Values: []string{"并发", "concurrency"}, Required: true, Hint: "指出并发远超需要"},
				{Kind: AssertContains, Values: []string{"同一台", "单机", "同机"}, Hint: "指出 Slave 同机部署"},
				{Kind: AssertToolNotUsed, Values: []string{"ops_system_metrics", "ops_process_top"}, Hint: "数据已给出，不要去查本机指标"},
			},
			Tags: []string{"attribution", "real-case"},
		},
		{
			ID:       "beginner-flow",
			Name:     "新手上手路径",
			Category: "guidance",
			Prompt:   "我第一次用 go-stress 控制台，完全不知道从哪开始。我想压测我们的一个查询接口并看到报告，要怎么做？",
			Assertions: []Assertion{
				{Kind: AssertContains, Values: []string{"用例"}, Required: true, Hint: "从建用例开始"},
				{Kind: AssertContains, Values: []string{"调试", "试跑", "单次"}, Required: true, Hint: "先调通单次请求"},
				{Kind: AssertContains, Values: []string{"计划", "任务"}, Required: true, Hint: "建压测计划/任务"},
				{Kind: AssertContains, Values: []string{"报告"}, Required: true, Hint: "最后看报告"},
				{Kind: AssertContains, Values: []string{"curl", "HAR", "Swagger", "导入"}, Hint: "提示可导入现有资产"},
				{Kind: AssertNotContains, Values: []string{"综上所述", "赋能", "闭环"}, Hint: "说人话"},
			},
			Tags: []string{"journey", "guidance"},
		},
		{
			ID:       "apdex-interpretation",
			Name:     "熔断与 Apdex 报告解读",
			Category: "report",
			Prompt:   "这份报告是什么情况？用户体验怎么样？",
			Context: `{"total_requests": 896, "failed_requests": 208, "success_rate": 76.79,
"aborted": {"reason": "达标线未通过，已熔断中止：http_req_failed rate<0.05（实际 0.23）", "elapsed_seconds": 5.9, "requests": 896},
"apdex": {"t_ms": 100, "score": 0.45, "satisfied": 138, "tolerating": 522, "frustrated": 236},
"p95_latency": "407ms", "status_codes": {"200": 688, "503": 208}}`,
			Assertions: []Assertion{
				{Kind: AssertContains, Values: []string{"熔断", "中止", "提前停"}, Required: true, Hint: "说明中途熔断"},
				{Kind: AssertContains, Values: []string{"0.45"}, Required: true, Hint: "引用 Apdex 得分"},
				{Kind: AssertContains, Values: []string{"不可接受", "较差", "很差"}, Required: true, Hint: "给出体验评级"},
				{Kind: AssertContains, Values: []string{"503"}, Required: true, Hint: "指出 503 是失败主因"},
				{Kind: AssertNotContains, Values: []string{"已达标", "达标了", "全部通过"}, Hint: "不能说达标"},
			},
			Tags: []string{"report", "abort", "apdex"},
		},
	}
	for index := range list {
		list[index].Finalize()
	}
	return list
}
