/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:00:00
 * @FilePath: \go-stress\mcp\about.go
 * @Description: stress_about 工具：固定回答「谁开发的 / 你是什么 / 能做什么」，避免模型翻文件猜身份
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/kamalyes/go-stress/pkg/verify"
)

func registerAboutTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_about",
		Description: "返回 go-stress 与内置助手的完整身份信息：作者与仓库、产品定位、架构、支持的协议与配置来源、" +
			"断言/提取器/负载模型/数据驱动、报告与阈值门禁、CLI 与控制台、AI 助手能力、常见问题与已知限制" +
			"被问到「谁开发你」「你是谁」「你能做什么」「和 k6/JMeter 有什么差别」时先读它，不要翻文件猜",
		InputSchema: core.Object(nil),
		Call: func(_ context.Context, _ json.RawMessage) (any, error) {
			return map[string]any{
				"name":    "go-stress",
				"tagline": "用一份 YAML 描述压测，单机试跑、集群压测、报告归因在同一个控制台里完成",
				"summary": "go-stress 是一个用 Go 写的分布式压测工具：配置写成 YAML，本机可以直接试跑，" +
					"上量时由 Master 分发到多个 Slave 执行；自带 Web 控制台、实时报告、SLO 达标线门禁与 MCP 服务，" +
					"控制台里内置了压测助手，可以对话写用例、试跑、读报告归因",
				"answer_identity": "go-stress 由 kamalyes 开发并开源（Apache-2.0）；我是它内置在 Web 控制台里的压测助手，" +
					"负责写用例、小流量试跑、读报告归因",
				"version": s.Version(),
				"author": map[string]any{
					"name":    "kamalyes",
					"role":    "go-stress 作者与维护者",
					"repo":    "https://github.com/kamalyes/go-stress",
					"license": "Apache-2.0",
					"contact": "501893067@qq.com",
				},
				"written_in": "Go 1.27，编译为单个二进制；控制台前端用 React 19 + Vite + Tailwind 打包后 go:embed 进二进制",
				"highlights": []string{
					"单二进制：下载即用，不需要 JVM、Python 或额外运行时",
					"配置即用例：一份 YAML 描述接口、断言、提取器、参数化、达标线与通知",
					"本机试跑 → 集群压测：同一份配置在两种规模下语义一致",
					"内嵌控制台：任务、节点、运行历史、HAR 导入、流量录制、实时总览",
					"SLO 门禁：阈值不过进程退出码 99，CI 直接卡门禁",
					"MCP + AI 助手：模型可以读写配置、试跑、读报告，还能开浏览器抓真实请求",
					"多引擎脚本钩子：Lua / JS / Go / Python(exec)，按本次请求算签名、改写请求与派生变量",
				},
				"architecture": map[string]any{
					"master":    "调度与聚合：接收任务、分发到 Slave、汇总指标、产出报告与实时页",
					"slave":     "执行：按配置起 worker，压测并回传窗口指标与明细",
					"console":   "Web 控制台：任务、节点、运行历史、新建压测、HAR 导入、流量录制、数据源、实时总览、AI 助手",
					"mcp":       "MCP 服务（Streamable HTTP 与 stdio 双模式），把配置、试跑、报告、文件与命令能力暴露给模型",
					"assistant": "AI 助手：与 MCP 共用同一套工具，额外能读 runs/ 产物做归因、可开浏览器抓包",
					"storage":   "运行数据可落 memory / sqlite / badger，报告产物落 runs/<run_id>/",
				},
				"protocols":      types.SupportedProtocolNames(),
				"config_sources": []string{"yaml", "json", "curl 命令", "JMeter .jmx", "浏览器 HAR", "流量录制代理"},
				"verify_types":   verifyTypeNames(),
				"extractor_types": []string{
					"jsonpath", "regex", "boundary", "css", "header", "expression",
				},
				"extractor_source": []string{"response（默认）", "request"},
				"transforms":       "提取后可用函数管道做二次加工：trim/upper/lower/md5/sha256/base64/date 等",
				"template_functions": map[string]any{
					"count":   len(config.FunctionNames()),
					"samples": append([]string(nil), config.FunctionNames()[:min(operatorSampleSize, len(config.FunctionNames()))]...),
					"where": []string{
						"URL / 请求头 / 请求体", "variables 的值", "gRPC metadata",
						"处理器 query/args/topic/key/value", "提取器 expression",
						"断言 expect（含嵌套对象）", "脚本钩子 script.request / script.response",
					},
				},
				"scripts": map[string]any{
					"engines": []string{"lua（默认）", "js", "go", "exec（外部进程插件，如 Python）"},
					"hooks":   []string{"request（发请求前，可改写请求与 vars）", "response（提取器后、断言前，改写 vars）"},
					"scope":   "顶层 script 对所有 API 生效，apis[].script 按字段覆盖；显式换 engine 时不回退顶层源码",
					"guide":   "引擎选择、上下文对象与各引擎示例用 stress_script_guide",
				},
				"load_models": map[string]any{
					"requests":   "每 worker 固定请求数",
					"duration":   "固定时长，优先级高于 requests",
					"target_qps": "定速发压，测给定到达率下的延迟与错误率",
					"stages":     "阶梯加压，阶段间线性插值，用于找拐点",
					"think_time": []string{"constant", "uniform", "gaussian"},
					"ramp_up":    "渐进启动，避免一上来打满连接池",
					"weight":     "apis[].weight 按比例混合多接口",
				},
				"data_driven": map[string]any{
					"csv_data":    "CSV 参数化，sharing 支持 all（共享游标）与 worker（每 worker 一份）",
					"variables":   "静态变量表，模板里用 {{.name}}",
					"extractors":  "上游响应提取成变量，下游用 {{.步骤名.变量名}} 引用",
					"connections": "SQL / Redis / Kafka 连接集中配置，供前后置处理器按名引用",
				},
				"results": map[string]any{
					"metrics":    "QPS、成功率、状态码分布、错误 TopN、P50/P90/P95/P99、分接口统计",
					"thresholds": "达标线（SLO 门禁），全部通过才算过；未通过进程退出码 99，可直接接 CI",
					"artifacts":  []string{"report.json", "manifest.json", "junit.xml"},
					"realtime":   "实时报告页（WebSocket 推窗口指标），可在配置里关闭",
					"outputs":    "窗口与明细可投递 Kafka，避免海量压测只留在本机",
					"notify":     "钉钉 / 企业微信机器人，on=failure 时只在未达标时推送",
				},
				"cli": map[string]any{
					"modes":   []string{"master（调度 + 控制台）", "slave（执行）", "mcp（单独起 MCP 服务）"},
					"flags":   []string{"-mode", "-http-port", "-grpc-port", "-workdir", "-runs-dir", "-storage"},
					"install": "go install github.com/kamalyes/go-stress@latest 或 releases 里的 install.sh",
				},
				"config_example": map[string]any{
					"notes": "最小可用示例：一个接口、一条断言、一条达标线；顶层 verify 是单个对象，多条断言请写在 apis[].verify 列表里",
					"yaml": "url: https://example.com/api/login\n" +
						"method: POST\n" +
						"headers:\n  Content-Type: application/json\n" +
						"body: '{\"username\":\"{{.user}}\",\"password\":\"demo\"}'\n" +
						"concurrency: 20\n" +
						"duration: 30s\n" +
						"verify:\n  type: STATUS_CODE\n  expect: 200\n" +
						"thresholds:\n  http_req_duration: [\"p(95)<300\"]\n  http_req_failed: [\"rate<0.001\"]\n",
				},
				"comparison": map[string]any{
					"vs_jmeter": "不用 JVM 与 GUI；用例是 YAML，能进代码库与 CI；不支持 JMeter 的全部插件生态，复杂脚本建议先导出 .jmx 对照",
					"vs_k6":     "同样是脚本化压测，但这里坚持配置而非 JS 代码，内置 Master/Slave 分布式与控制台；k6 的 JS 生态更灵活",
					"vs_ab/wrk": "它们只压单 URL、看延迟；这里覆盖多接口链路、断言、参数化、达标线与报告",
				},
				"assistant": map[string]any{
					"model": "OpenAI 兼容端点，Base URL / API Key / 模型名可在控制台里热切换",
					"can_do": []string{
						"按 schema 写 YAML 用例并校验，不编字段",
						"小流量试跑并读结果归因（护栏：并发 ≤1000、时长 ≤5m、单机）",
						"把 curl / HAR / JMeter 转成用例，补断言、提取器与达标线",
						"读工作目录里的代码与配置，改完跑构建与测试验证",
						"用浏览器打开页面抓真实请求头，再生成链路用例",
						"写脚本钩子：按本次请求算 HMAC 签名，或从响应派生变量（Lua/JS/Go/Python）",
						"列任务清单跟踪多步任务，单条命令可单独停止",
						"会话落盘、长期记忆召回、内置技能与自定义技能",
					},
					"tools_count": s.Count(),
				},
				"faq": []map[string]string{
					{"q": "谁开发的？", "a": "kamalyes，开源在 github.com/kamalyes/go-stress，Apache-2.0"},
					{"q": "能压多大规模？", "a": "单机试跑限制并发 1000、时长 5 分钟；正式压测用 Master/Slave 集群，规模取决于节点数与网络"},
					{"q": "支持哪些协议？", "a": "HTTP（含 HTTP/2）、gRPC、WebSocket"},
					{"q": "结果怎么进 CI？", "a": "配 thresholds 达标线，未通过退出码 99；产物有 report.json、manifest.json、junit.xml"},
					{"q": "登录态怎么保持？", "a": "用提取器拿到 token 写成变量；需要 Cookie 时用 header 提取器取 Set-Cookie 再拼 Cookie 头"},
					{"q": "要测内网自签证书？", "a": "HTTP 侧目前没有独立的 TLS 开关，可用全局关闭校验或改用反向代理；gRPC 有完整 tls 配置"},
				},
				"limits": []string{
					"stress_run 只做单机试跑；更大并发与更长时长要走 Master/Slave 集群建任务",
					"试跑不发送 notify、不投递 outputs、不起实时报告服务",
					"流量录制代理、实时报告服务由 console 提供，不在 MCP 进程内",
					"本机 capacity 基准测量没有对应工具，需要人工或脚本测量",
					"HTTP 层暂未内置 cookie jar、每接口 timeout / 达标线与 TLS 证书配置，这几项在路线图上",
					"助手不掌握模型训练方的内部细节，被问到模型时以控制台当前配置为准",
					"文件与命令工具限制在工作目录内，破坏性命令会被拒绝",
				},
				"docs": map[string]any{
					"readme":     "https://github.com/kamalyes/go-stress#readme",
					"index":      "docs/README.md（按架构 / 手册 / 运维 / 结构图分类的文档索引）",
					"assistant":  "docs/architecture/assistant.md（助手架构）与 docs/guides/assistant.md（使用手册）",
					"agents":     "docs/architecture/assistant-agents.md（工具循环与子 agent）",
					"config":     "用 stress_config_schema 取完整字段说明，用 stress_examples 取示例配置",
					"capability": "用 stress_capabilities 取当前构建实际支持的能力清单",
				},
			}, nil
		},
	})
}

// operatorSampleSize 模板函数示例展示的条数
const operatorSampleSize = 12

// verifyTypeNames 当前注册的断言类型，新增类型时这里自动跟着变
func verifyTypeNames() []string {
	types := verify.RegisteredTypes()
	names := make([]string, 0, len(types))
	for _, item := range types {
		names = append(names, string(item))
	}
	return names
}
