/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 21:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 21:10:00
 * @FilePath: \go-stress\mcp\tools.go
 * @Description: MCP 工具集：配置 Schema/示例、校验、试跑、HAR 分析与生成、curl 解析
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
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/executor"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/verify"
)

// 试跑护栏：AI 可以反复调用，不能让一次失误把目标打崩
const (
	maxRunConcurrency = 1000
	maxRunRequests    = 2_000_000
	maxRunDuration    = 5 * time.Minute
)

func registerTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_config_schema",
		Description: "返回 go-stress 配置的完整字段说明：顶层字段、apis、verify、extractors、" +
			"think_time、script、csv_data、thresholds、notify、processors，以及变量/函数写法" +
			"写用例前先读它；按接口描述快速生成可先用 stress_quick_config",
		InputSchema: core.Object(nil),
		Call: func(_ context.Context, _ json.RawMessage) (any, error) {
			return configSchemaDoc + functionCatalogDoc(), nil
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_capabilities",
		Description: "返回当前支持的全部能力：协议、断言/提取器类型、思考时间、达标线指标、配置来源、可用工具与已知限制",
		InputSchema: core.Object(nil),
		Call: func(_ context.Context, _ json.RawMessage) (any, error) {
			verifyTypes := make([]string, 0)
			for _, item := range verify.RegisteredTypes() {
				verifyTypes = append(verifyTypes, string(item))
			}
			return map[string]any{
				"protocols":       []string{"http", "grpc", "websocket", "kafka", "redis"},
				"config_sources":  []string{"步骤化快速生成（stress_quick_config）", "yaml/json", "curl", "jmeter .jmx", "browser HAR", "swagger/openapi", "录制代理（stress_record）"},
				"verify_types":    verifyTypes,
				"extractor_types": []string{"jsonpath", "regex", "boundary", "css", "header", "expression"},
				"verify_operators": []string{"=", "!=", ">", "<", ">=", "<=",
					"eq", "ne", "gt", "gte", "lt", "lte",
					"contains", "not_contains", "has_prefix", "has_suffix", "empty", "not_empty", "regex"},
				"think_time_types":           []string{"constant", "uniform", "gaussian"},
				"csv_sharing":                []string{"all", "worker"},
				"chaos_injection":            []string{"latency", "jitter", "error_rate", "drop_rate"},
				"threshold_metrics":          []string{"http_req_duration", "http_req_failed", "http_req_success", "checks", "http_reqs", "qps"},
				"threshold_metric_selectors": []string{"api=接口名", "name=接口名（别名）"},
				"threshold_example":          `"http_req_duration{api=login}": ["p(95)<300"]`,
				"threshold_abort":            "abort_on_fail{enabled: true, delay, min_requests}",
				"breakpoint":                 "breakpoint{enabled: true, p95, error_rate, sustain, delay} + advanced.ramp_up 或 stages",
				"scenarios":                  "scenarios[{name, apis, concurrency, target_qps|stages, ramp_up, start_time, duration}]",
				"server_metrics":             "monitor{prometheus, headers, metrics[{name, query, unit}]}",
				"storage_modes":              []string{"memory", "sqlite", "badger"},
				"template_functions":         len(config.FunctionNames()),
				"script_engines":             []string{"lua", "js", "go", "exec"},
				"script_hooks": []string{
					"request（请求发出前：可改写 method/url/headers/body 与 vars）",
					"response（提取器后、断言前：可读写 vars）",
				},
				"tools": append([]string(nil), s.Names()...),
				"agent_protocol": map[string]any{
					"schema_version": schemaVersion,
					"steps": []string{
						"workflow_match（识别场景，看 recommended/confidence/matched_keywords）",
						"workflow_get（读背景/前置/步骤/gate/plan_template）",
						"task_plan（提交完整计划并逐步整表更新）",
						"按步骤执行并用工具结果对照 gate",
					},
					"workflows": workflowCatalog(),
				},
				"limitations": []string{
					"stress_run 只做单机试跑；分布式执行需要 Master/Slave 集群",
					"gRPC 发压依赖服务端反射（grpc_reflection），可用 stress_grpc_probe 先确认；" +
						"未开反射时只能确认端口连通",
					"Swagger 导入只展开静态 paths/parameters，$ref 与安全定义会跳过，需人工补鉴权头",
					"录制代理通过 stress_record 调 Master 接口（status/start/stop/analyze/run）；" +
						"MCP 进程未连上 Master 时不可用",
					"实时报告与历史报告由 Master 提供，通过 cluster_status / stress_report_* 读取",
					"本机 capacity 基准测量暂无对应 MCP 工具",
					"脚本不访问数据库/缓存：取数写数用前后置处理器，脚本只算值",
				},
			}, nil
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_examples",
		Description: "返回可直接改用的示例配置：单接口、依赖链 + 提取器、参数化 + 断言 + 达标线 + 通知",
		InputSchema: core.Object(nil),
		Call: func(_ context.Context, _ json.RawMessage) (any, error) {
			return configExamples, nil
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_validate_config",
		Description: "解析并校验 YAML/JSON 配置，返回结构化摘要（接口、断言、提取器、达标线）或具体错误",
		InputSchema: core.Object(map[string]any{
			"config": core.Prop("string", "完整配置内容（YAML 或 JSON）"),
			"path":   core.Prop("string", "配置文件路径；与 config 二选一"),
			"format": core.Prop("string", "yaml 或 json；留空自动判断"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Config string `json:"config"`
				Path   string `json:"path"`
				Format string `json:"format"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}

			text, err := s.ReadText(in.Config, in.Path, "config")
			if err != nil {
				return nil, err
			}
			cfg, err := loadConfigText(text, in.Format)
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error()}, nil
			}
			return map[string]any{"ok": true, "summary": summarizeConfig(cfg)}, nil
		},
	})

	s.Add(&core.Tool{
		Name: "stress_run",
		Description: "在本机按配置试跑一次压测并返回指标摘要（QPS、成功率、P50/P95/P99、达标线）" +
			"建议先用 concurrency=1、requests=1 验证用例，再放大；单次并发上限 1000、时长上限 5m" +
			"试跑不会发送 notify、不会投递 outputs、不会启动实时报告服务",
		InputSchema: core.Object(map[string]any{
			"config":      core.Prop("string", "完整配置内容（YAML 或 JSON）"),
			"path":        core.Prop("string", "配置文件路径；与 config 二选一"),
			"format":      core.Prop("string", "yaml 或 json；留空自动判断"),
			"concurrency": core.Prop("integer", "覆盖并发数（可选，上限 1000）"),
			"requests":    core.Prop("integer", "覆盖每并发请求数（可选）"),
			"duration":    core.Prop("string", "覆盖压测时长，如 10s / 1m（可选，上限 5m）"),
			"qps":         core.Prop("number", "覆盖目标速率（可选）；给出后按定速发压"),
		}),
		Call: core.Bind(s, runTool),
	})

	s.Add(&core.Tool{
		Name:        "stress_parse_curl",
		Description: "把 curl 命令（或 curl 文本）转成 go-stress 配置，返回 YAML 与摘要",
		InputSchema: core.Object(map[string]any{
			"curl": core.Prop("string", "完整 curl 命令，例如 curl -X POST https://x/api -H 'Content-Type: application/json' -d '{\"a\":1}'"),
			"path": core.Prop("string", "curl 文件路径；与 curl 二选一"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Curl string `json:"curl"`
				Path string `json:"path"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			text, err := s.ReadText(in.Curl, in.Path, "curl")
			if err != nil {
				return nil, err
			}

			cfg, err := config.NewCurlParser(text, logger.NewEmptyLogger())
			if err != nil {
				return nil, fmt.Errorf("解析 curl 失败: %w", err)
			}
			applyConfigDefaults(cfg)
			yamlText, err := marshalYAML(cfg)
			if err != nil {
				return nil, err
			}
			return map[string]any{"yaml": yamlText, "summary": summarizeConfig(cfg)}, nil
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_har_analyze",
		Description: "分析浏览器 HAR：按给定顺序返回步骤链（step01…）与可注入变量候选（含每个值在后续请求出现的位置）",
		InputSchema: core.Object(map[string]any{
			"har":   core.Prop("string", "HAR 文件全文（JSON）"),
			"path":  core.Prop("string", "HAR 文件路径；与 har 二选一"),
			"order": core.ArrayProp("integer", "执行顺序：数组元素是录制顺序下标（0 起）；留空沿用文件顺序"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				HAR   string `json:"har"`
				Path  string `json:"path"`
				Order []int  `json:"order"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			text, err := s.ReadText(in.HAR, in.Path, "har")
			if err != nil {
				return nil, err
			}
			analysis, err := config.AnalyzeHAR([]byte(text), in.Order, logger.NewEmptyLogger())
			if err != nil {
				return nil, err
			}
			return analysis, nil
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_har_build_config",
		Description: "按 HAR + 用户确认的步骤顺序与变量配置生成 YAML；每个注入位置可指定引用前面步骤的提取器",
		InputSchema: core.Object(map[string]any{
			"har":   core.Prop("string", "HAR 文件全文（JSON）"),
			"path":  core.Prop("string", "HAR 文件路径；与 har 二选一"),
			"order": core.ArrayProp("integer", "执行顺序（录制下标，0 起）；留空沿用文件顺序"),
			"variables": map[string]any{
				"type": "array",
				"description": "变量配置（可省略）；结构见 stress_har_analyze 的返回" +
					"每项：step_index/name/source/jsonpath/header/default/occurrences[]；occurrences 可带 ref_step_index+ref_name 指向更早步骤的变量",
				"items": map[string]any{"type": "object"},
			},
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				HAR       string                     `json:"har"`
				Path      string                     `json:"path"`
				Order     []int                      `json:"order"`
				Variables []config.HARVariableChoice `json:"variables"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			harText, err := s.ReadText(in.HAR, in.Path, "har")
			if err != nil {
				return nil, err
			}
			cfg, err := config.BuildHARConfig([]byte(harText), in.Order, in.Variables)
			if err != nil {
				return nil, err
			}
			text, err := marshalYAML(cfg)
			if err != nil {
				return nil, err
			}
			return map[string]any{"yaml": text, "steps": len(cfg.APIs)}, nil
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_normalize_config",
		Description: "解析配置并输出规范化结果：YAML、JSON 与摘要；适合把 AI 草稿转成可提交格式",
		InputSchema: core.Object(map[string]any{
			"config": core.Prop("string", "完整配置内容"),
			"path":   core.Prop("string", "配置文件路径；与 config 二选一"),
			"format": core.Prop("string", "yaml 或 json；留空自动判断"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Config string `json:"config"`
				Path   string `json:"path"`
				Format string `json:"format"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			text, err := s.ReadText(in.Config, in.Path, "config")
			if err != nil {
				return nil, err
			}
			cfg, err := loadConfigText(text, in.Format)
			if err != nil {
				return nil, err
			}
			yamlText, err := marshalYAML(cfg)
			if err != nil {
				return nil, err
			}
			jsonData, err := json.MarshalIndent(cfg, "", "  ")
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"yaml":    yamlText,
				"json":    string(jsonData),
				"summary": summarizeConfig(cfg),
			}, nil
		},
	})

	s.Add(&core.Tool{
		Name: "stress_plan",
		Description: "对配置做上线前体检：计算 worker 数、预计请求量、所需节点数，并检查断言/达标线/变量/依赖等缺口" +
			"适合在正式开跑前让 AI 补齐用例细节",
		InputSchema: core.Object(map[string]any{
			"config":      core.Prop("string", "完整配置内容"),
			"path":        core.Prop("string", "配置文件路径；与 config 二选一"),
			"format":      core.Prop("string", "yaml 或 json；留空自动判断"),
			"concurrency": core.Prop("integer", "覆盖并发数（可选）"),
			"requests":    core.Prop("integer", "覆盖每并发请求数（可选）"),
			"duration":    core.Prop("string", "覆盖时长（可选）"),
			"qps":         core.Prop("number", "覆盖目标速率（可选）"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Config      string  `json:"config"`
				Path        string  `json:"path"`
				Format      string  `json:"format"`
				Concurrency *uint64 `json:"concurrency"`
				Requests    *uint64 `json:"requests"`
				Duration    string  `json:"duration"`
				QPS         float64 `json:"qps"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			text, err := s.ReadText(in.Config, in.Path, "config")
			if err != nil {
				return nil, err
			}
			cfg, err := loadConfigText(text, in.Format)
			if err != nil {
				return nil, err
			}
			plan, err := buildPlan(cfg, planOverrides{
				Concurrency: in.Concurrency,
				Requests:    in.Requests,
				Duration:    in.Duration,
				QPS:         in.QPS,
			})
			if err != nil {
				return nil, err
			}
			return plan, nil
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_template_render",
		Description: "渲染模板，验证变量与函数写法：返回渲染结果；variables 可模拟静态变量或上游提取变量（key 可带点，如 login.token）",
		InputSchema: core.Object(map[string]any{
			"template":  core.Prop("string", "待渲染文本，如 {\"id\":\"{{randomUUID}}\",\"t\":\"{{.login.token}}\"}"),
			"variables": map[string]any{"type": "object", "description": "变量表；值会转成字符串后替换 {{.key}}"},
			"repeat":    core.Prop("integer", "渲染次数，默认 1，上限 20；用于观察随机函数每次的差异"),
		}, "template"),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Template  string         `json:"template"`
				Variables map[string]any `json:"variables"`
				Repeat    int            `json:"repeat"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			return renderTemplate(in.Template, in.Variables, in.Repeat)
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_csv_inspect",
		Description: "读取 CSV（路径或内容），返回列名、总行数与预览，帮助设计 csv_data 参数化",
		InputSchema: core.Object(map[string]any{
			"path":         core.Prop("string", "CSV 文件路径；与 content 二选一"),
			"content":      core.Prop("string", "CSV 文本内容"),
			"delimiter":    core.Prop("string", "分隔符，默认逗号"),
			"preview_rows": core.Prop("integer", "预览行数，默认 5，上限 50"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Path        string `json:"path"`
				Content     string `json:"content"`
				Delimiter   string `json:"delimiter"`
				PreviewRows int    `json:"preview_rows"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			text, err := s.ReadText(in.Content, in.Path, "csv")
			if err != nil {
				return nil, err
			}
			return inspectCSV(text, in.Delimiter, in.PreviewRows)
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_import_jmeter",
		Description: "导入 JMeter .jmx：返回转换后的 YAML、转换报告与配置摘要；存在有损项时报告会指出",
		InputSchema: core.Object(map[string]any{
			"content":     core.Prop("string", ".jmx 文件全文"),
			"path":        core.Prop("string", ".jmx 文件路径；与 content 二选一"),
			"allow_lossy": core.Prop("boolean", "true 时即使存在会改变负载的元素也继续导入"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Content    string `json:"content"`
				Path       string `json:"path"`
				AllowLossy bool   `json:"allow_lossy"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			text, err := s.ReadText(in.Content, in.Path, "content")
			if err != nil {
				return nil, err
			}
			return importJMeter(text, in.AllowLossy)
		},
	})

	s.Add(&core.Tool{
		Name:        "stress_export_jmeter",
		Description: "把 go-stress 配置导出为 JMeter .jmx：返回脚本文本与转换报告",
		InputSchema: core.Object(map[string]any{
			"config": core.Prop("string", "完整配置内容"),
			"path":   core.Prop("string", "配置文件路径；与 config 二选一"),
			"format": core.Prop("string", "yaml 或 json；留空自动判断"),
		}),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Config string `json:"config"`
				Path   string `json:"path"`
				Format string `json:"format"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, fmt.Errorf("参数解析失败: %w", err)
			}
			text, err := s.ReadText(in.Config, in.Path, "config")
			if err != nil {
				return nil, err
			}
			cfg, err := loadConfigText(text, in.Format)
			if err != nil {
				return nil, err
			}
			return exportJMeter(cfg)
		},
	})
}

// runTool 本地试跑
func runTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Config      string  `json:"config"`
		Path        string  `json:"path"`
		Format      string  `json:"format"`
		Concurrency *uint64 `json:"concurrency"`
		Requests    *uint64 `json:"requests"`
		Duration    string  `json:"duration"`
		QPS         float64 `json:"qps"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	if in.Concurrency != nil && *in.Concurrency > maxRunConcurrency {
		return nil, fmt.Errorf("并发数 %d 超过试跑上限 %d", *in.Concurrency, maxRunConcurrency)
	}
	if in.Requests != nil && *in.Requests > maxRunRequests {
		return nil, fmt.Errorf("请求数 %d 超过试跑上限 %d", *in.Requests, maxRunRequests)
	}

	var duration time.Duration
	if strings.TrimSpace(in.Duration) != "" {
		parsed, err := time.ParseDuration(strings.TrimSpace(in.Duration))
		if err != nil {
			return nil, fmt.Errorf("duration 解析失败: %w", err)
		}
		if parsed > maxRunDuration {
			return nil, fmt.Errorf("时长 %s 超过试跑上限 %s", parsed, maxRunDuration)
		}
		duration = parsed
	}

	text, err := s.ReadText(in.Config, in.Path, "config")
	if err != nil {
		return nil, err
	}
	cfg, err := loadConfigText(text, in.Format)
	if err != nil {
		return map[string]any{
			"ok":        false,
			"error":     err.Error(),
			"diagnosis": DiagnoseRunFailure(text, in.Format, err, nil),
		}, nil
	}
	if cfg.Advanced == nil {
		cfg.Advanced = &config.AdvancedConfig{}
	}
	cfg.Advanced.DisableRealtime = true
	if in.QPS > 0 {
		cfg.Advanced.TargetQPS = in.QPS
	}
	// 试跑只回答「配置是否按预期工作」，不应该真的发通知或往 Kafka 写数据
	stripped := cfg.Notify != nil || len(cfg.Outputs) > 0
	cfg.Notify = nil
	cfg.Outputs = nil

	result := executor.RunTask(executor.RunOptions{
		Logger:      logger.NewEmptyLogger(),
		ConfigFunc:  func() *config.Config { return cfg },
		StorageMode: executor.StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		Concurrency: derefUint64(in.Concurrency),
		Requests:    derefUint64(in.Requests),
		Duration:    duration,
	})
	if result.Error != nil {
		return map[string]any{
			"ok":        false,
			"error":     "压测执行失败: " + result.Error.Error(),
			"diagnosis": DiagnoseRunFailure(text, in.Format, result.Error, nil),
		}, nil
	}
	if result.Report == nil {
		return map[string]any{
			"ok":        false,
			"error":     "压测结束但没有生成报告",
			"diagnosis": DiagnoseRunFailure(text, in.Format, fmt.Errorf("压测结束但没有生成报告"), nil),
		}, nil
	}

	summary := summarizeReport(result.Report)
	summary["threshold_failed"] = result.ThresholdFailed
	if stripped {
		summary["note"] = "试跑已忽略 notify 与 outputs，避免产生外部副作用"
	}
	// 试跑跑完但有失败请求：附上诊断，供助手直接给出修复建议或补丁
	if failed, ok := summary["failed_requests"].(uint64); ok && failed > 0 {
		summary["diagnosis"] = DiagnoseRunFailure(text, in.Format, nil, summary)
	}
	return summary, nil
}

// loadConfigText 解析配置文本
func loadConfigText(text, format string) (*config.Config, error) {
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("配置不能为空")
	}

	if format == "" {
		format = "yaml"
		if strings.HasPrefix(strings.TrimSpace(text), "{") {
			format = "json"
		}
	}
	return config.NewLoader().WithLogger(logger.NewEmptyLogger()).LoadFromBytes([]byte(text), format)
}

// summarizeConfig 输出便于模型理解的结构化摘要
func summarizeConfig(cfg *config.Config) map[string]any {
	if cfg == nil {
		return nil
	}

	apis := make([]map[string]any, 0, len(cfg.APIs))
	for _, api := range cfg.APIs {
		verifies := make([]map[string]any, 0, len(api.Verify))
		for _, v := range api.Verify {
			item := map[string]any{"type": string(v.Type)}
			if v.JSONPath != "" {
				item["jsonpath"] = v.JSONPath
			}
			if v.Operator != "" {
				item["operator"] = string(v.Operator)
			}
			item["expect"] = v.Expect
			verifies = append(verifies, item)
		}

		extractors := make([]map[string]any, 0, len(api.Extractors))
		for _, e := range api.Extractors {
			item := map[string]any{"name": e.Name, "type": string(e.Type)}
			if e.JSONPath != "" {
				item["jsonpath"] = e.JSONPath
			}
			if e.Header != "" {
				item["header"] = e.Header
			}
			if e.Selector != "" {
				item["selector"] = e.Selector
			}
			if e.Attribute != "" {
				item["attribute"] = e.Attribute
			}
			extractors = append(extractors, item)
		}

		apis = append(apis, map[string]any{
			"name":       api.Name,
			"method":     api.Method,
			"url":        api.URL,
			"depends_on": api.DependsOn,
			"verify":     verifies,
			"extractors": extractors,
		})
	}

	variables := make([]string, 0, len(cfg.Variables))
	for name := range cfg.Variables {
		variables = append(variables, name)
	}
	sort.Strings(variables)

	summary := map[string]any{
		"protocol":    string(cfg.Protocol),
		"concurrency": cfg.Concurrency,
		"requests":    cfg.Requests,
		"duration":    cfg.Duration.String(),
		"timeout":     cfg.Timeout.String(),
		"apis":        apis,
		"variables":   variables,
		"thresholds":  cfg.Thresholds,
	}
	if strings.TrimSpace(cfg.URL) != "" {
		summary["url"] = cfg.URL
	}
	if strings.TrimSpace(cfg.Host) != "" {
		summary["host"] = cfg.Host
	}
	if strings.TrimSpace(cfg.Topic) != "" {
		summary["topic"] = cfg.Topic
	}
	if strings.TrimSpace(cfg.Command) != "" {
		summary["command"] = cfg.Command
	}
	if cfg.CSVData != nil {
		summary["csv_data"] = map[string]any{"path": cfg.CSVData.Path, "variables": cfg.CSVData.Variables}
	}
	if cfg.Notify != nil {
		summary["notify"] = map[string]any{"kind": cfg.Notify.Kind, "on": cfg.Notify.On}
	}
	if cfg.Advanced != nil {
		summary["advanced"] = map[string]any{
			"target_qps": cfg.Advanced.TargetQPS,
			"ramp_up":    cfg.Advanced.RampUp.String(),
			"stages":     cfg.Advanced.Stages,
		}
	}
	return summary
}

// summarizeReport 压测报告摘要
func summarizeReport(report *statistics.Report) map[string]any {
	thresholds := make([]map[string]any, 0, len(report.Thresholds))
	for _, item := range report.Thresholds {
		thresholds = append(thresholds, map[string]any{
			"metric":    item.Metric,
			"condition": item.Condition,
			"actual":    item.Actual,
			"passed":    item.Passed,
		})
	}

	goal := report.Goal
	if goal == nil {
		goal = statistics.BuildGoalResult(report.Thresholds)
	}
	return map[string]any{
		"total_requests":   report.TotalRequests,
		"success_requests": report.SuccessRequests,
		"failed_requests":  report.FailedRequests,
		"skipped_requests": report.SkippedRequests,
		"success_rate":     report.SuccessRate,
		"qps":              report.QPS,
		"avg_ms":           millis(report.AvgLatency),
		"min_ms":           millis(report.MinLatency),
		"max_ms":           millis(report.MaxLatency),
		"p50_ms":           millis(report.P50Latency),
		"p90_ms":           millis(report.P90Latency),
		"p95_ms":           millis(report.P95Latency),
		"p99_ms":           millis(report.P99Latency),
		"thresholds":       thresholds,
		"goal":             goalView(goal),
		"goal_met":         goal.Passed(),
		"status_codes":     report.StatusCodes,
		"errors":           topErrors(report.Errors, 10),
	}
}

// goalView 目标闸门的模型可读视图
//
// [EN] Model-friendly view of the goal gate.
func goalView(goal *statistics.GoalResult) map[string]any {
	if goal == nil {
		return map[string]any{"status": string(statistics.GoalStatusSkipped), "summary": "未配置目标标准"}
	}
	view := map[string]any{
		"status":  string(goal.Status),
		"summary": goal.Summary,
		"met":     goal.Passed(),
	}
	criteria := make([]map[string]any, 0, len(goal.Criteria))
	for _, item := range goal.Criteria {
		criteria = append(criteria, map[string]any{
			"metric":    item.Metric,
			"condition": item.Condition,
			"actual":    item.Actual,
			"passed":    item.Passed,
		})
	}
	if len(criteria) > 0 {
		view["criteria"] = criteria
	}
	return view
}
