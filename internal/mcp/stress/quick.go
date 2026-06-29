/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 10:00:00
 * @FilePath: \go-stress\internal\mcp\stress\quick.go
 * @Description: stress_quick_config：用精简步骤描述快速拼出合法压测配置
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp/core"
	"gopkg.in/yaml.v3"
)

func registerQuickConfigTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_quick_config",
		Description: "把精简的接口步骤快速拼成合法 go-stress 配置（写用例首选）：只需提供 steps（method/path/headers/body/" +
			"extractors/verify），自动补默认 200 状态码断言、JSON Content-Type 与步骤名校验，" +
			"底层用真实配置 Loader 解析校验后返回规范化 YAML（或 JSON）与摘要" +
			"复杂场景（脚本钩子、数据源处理器、通知、环境层）可再用 stress_config_schema 补充完整 YAML",
		InputSchema: core.Object(map[string]any{
			"name":         core.Prop("string", "用例名称；仅用于建议保存路径与返回信息"),
			"host":         core.Prop("string", "公共基地址，如 https://api.example.com"),
			"method":       core.Prop("string", "单步快捷写法：请求方法（与 steps 二选一）"),
			"path":         core.Prop("string", "单步快捷写法：请求路径"),
			"url":          core.Prop("string", "单步快捷写法：完整 URL（优先于 path）"),
			"body":         map[string]any{"description": "单步快捷写法：请求体，支持字符串或 JSON 对象/数组"},
			"content_type": core.Prop("string", "单步快捷写法：请求 Content-Type；留空时 JSON 请求体自动补 application/json"),
			"headers": map[string]any{
				"type":                 "object",
				"description":          "公共请求头（map[string]string），如 Authorization",
				"additionalProperties": map[string]any{"type": "string"},
			},
			"variables": map[string]any{
				"type":        "object",
				"description": "静态变量（map[string]any），模板里用 {{.key}} 引用",
			},
			"concurrency": core.Prop("integer", "并发数，默认 1"),
			"requests":    core.Prop("integer", "每并发请求数；与 duration 二选一"),
			"duration":    core.Prop("string", "压测时长，如 30s / 2m；给出后 requests 置 0"),
			"timeout":     core.Prop("string", "单请求超时，如 10s，默认 30s"),
			"qps":         core.Prop("number", "定速发压目标 QPS（对应 advanced.target_qps）"),
			"steps": map[string]any{
				"type": "array",
				"description": "接口步骤列表（与单步快捷写法二选一）；每步字段：" +
					"name/method/path/url/headers/body/content_type/depends_on/status_code/" +
					"extractors/verify/think_time/weight/repeat/once/condition；未写 name 自动命名 step1、step2…",
				"items": map[string]any{"type": "object"},
			},
			"status_code": core.Prop("integer", "期望状态码，默认 200；填 0 表示不自动追加 STATUS_CODE 断言"),
			"verify": map[string]any{
				"type":        "array",
				"description": "单步快捷写法的断言列表；未提供时自动补 STATUS_CODE=200",
				"items":       map[string]any{"type": "object"},
			},
			"extractors": map[string]any{
				"type":        "array",
				"description": "单步快捷写法的提取器列表，如 [{name: token, type: jsonpath, jsonpath: $.data.token}]",
				"items":       map[string]any{"type": "object"},
			},
			"thresholds": map[string]any{
				"type":        "object",
				"description": "达标线，如 {\"http_req_duration\":[\"p(95)<300\"],\"http_req_failed\":[\"rate<0.001\"]}",
				"additionalProperties": map[string]any{
					"type":  "array",
					"items": map[string]any{"type": "string"},
				},
			},
			"think_time": map[string]any{
				"type":        "object",
				"description": "思考时间：type（constant/uniform/gaussian）+ delay/range/deviation，如 {type: constant, delay: 200ms}",
			},
			"csv": map[string]any{
				"type": "object",
				"description": "CSV 参数化快捷配置：path/variables/delimiter/sharing（all/worker）/" +
					"recycle（默认 true，false 用尽即停）/ignore_first_line/bind_row/rotate_rows",
			},
			"advanced": map[string]any{
				"type":        "object",
				"description": "高级负载快捷配置：ramp_up（如 10s）、target_qps；更多字段用完整配置",
			},
			"format": core.Prop("string", "输出格式 yaml（默认）或 json"),
		}),
		Call: core.Bind(s, quickConfigTool),
	})
}

type quickConfigInput struct {
	Name        string              `json:"name"`
	Host        string              `json:"host"`
	Method      string              `json:"method"`
	Path        string              `json:"path"`
	URL         string              `json:"url"`
	Body        any                 `json:"body"`
	ContentType string              `json:"content_type"`
	Headers     map[string]string   `json:"headers"`
	Variables   map[string]any      `json:"variables"`
	Concurrency *uint64             `json:"concurrency"`
	Requests    *uint64             `json:"requests"`
	Duration    string              `json:"duration"`
	Timeout     string              `json:"timeout"`
	QPS         float64             `json:"qps"`
	Steps       []quickStep         `json:"steps"`
	StatusCode  *int                `json:"status_code"`
	Verify      []quickVerify       `json:"verify"`
	Extractors  []quickExtractor    `json:"extractors"`
	Thresholds  map[string][]string `json:"thresholds"`
	ThinkTime   map[string]any      `json:"think_time"`
	CSV         *quickCSV           `json:"csv"`
	Advanced    *quickAdvanced      `json:"advanced"`
	Format      string              `json:"format"`
}

type quickStep struct {
	Name        string            `json:"name"`
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers"`
	Body        any               `json:"body"`
	ContentType string            `json:"content_type"`
	DependsOn   []string          `json:"depends_on"`
	StatusCode  *int              `json:"status_code"`
	Verify      []quickVerify     `json:"verify"`
	Extractors  []quickExtractor  `json:"extractors"`
	ThinkTime   map[string]any    `json:"think_time"`
	Weight      int               `json:"weight"`
	Repeat      int               `json:"repeat"`
	Once        bool              `json:"once"`
	Condition   string            `json:"condition"`
}

type quickVerify struct {
	Type              string `json:"type"`
	JSONPath          string `json:"jsonpath"`
	Custom            string `json:"custom"`
	Operator          string `json:"operator"`
	Expect            any    `json:"expect"`
	Regex             bool   `json:"regex"`
	Description       string `json:"description"`
	ContinueOnFailure bool   `json:"continue_on_failure"`
}

type quickExtractor struct {
	Name          string           `json:"name"`
	Source        string           `json:"source"`
	Type          string           `json:"type"`
	JSONPath      string           `json:"jsonpath"`
	Regex         string           `json:"regex"`
	LeftBoundary  string           `json:"left_boundary"`
	RightBoundary string           `json:"right_boundary"`
	MatchNumber   int              `json:"match_number"`
	Header        string           `json:"header"`
	Expression    string           `json:"expression"`
	Selector      string           `json:"selector"`
	Attribute     string           `json:"attribute"`
	Default       string           `json:"default"`
	Transforms    []map[string]any `json:"transforms"`
}

type quickCSV struct {
	Path            string   `json:"path"`
	Variables       []string `json:"variables"`
	Delimiter       string   `json:"delimiter"`
	Sharing         string   `json:"sharing"`
	Recycle         *bool    `json:"recycle"`
	BindRow         bool     `json:"bind_row"`
	IgnoreFirstLine bool     `json:"ignore_first_line"`
	RotateRows      int      `json:"rotate_rows"`
}

type quickAdvanced struct {
	RampUp    string  `json:"ramp_up"`
	TargetQPS float64 `json:"target_qps"`
}

func quickConfigTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in quickConfigInput
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	draftYAML, err := buildQuickYAML(&in)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}

	// 交给真实 Loader 校验与补默认值，保证输出和运行时解析的是同一套规则
	cfg, err := loadConfigText(draftYAML, "yaml")
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "draft_yaml": draftYAML}, nil
	}
	yamlText, err := marshalYAML(cfg)
	if err != nil {
		return nil, err
	}

	format := strings.ToLower(strings.TrimSpace(in.Format))
	if format == "" {
		format = "yaml"
	}
	out := yamlText
	if format == "json" {
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("序列化 JSON 失败: %w", err)
		}
		out = string(data) + "\n"
	}

	result := map[string]any{
		"ok":             true,
		"format":         format,
		"config":         out,
		"yaml":           yamlText,
		"summary":        summarizeConfig(cfg),
		"suggested_path": quickSuggestedPath(in.Name, format),
		"next": []string{
			"stress_run 传 concurrency=1、requests=1 先试跑验证",
			"需要落盘时用 stress_save_config 写入 suggested_path",
		},
	}
	if format == "json" {
		result["json"] = out
	}
	return result, nil
}

// buildQuickYAML 把精简入参拼成配置 YAML 草稿
func buildQuickYAML(in *quickConfigInput) (string, error) {
	if in == nil {
		return "", fmt.Errorf("参数不能为空")
	}

	steps := append([]quickStep(nil), in.Steps...)
	if len(steps) == 0 {
		if strings.TrimSpace(in.Path) == "" && strings.TrimSpace(in.URL) == "" {
			return "", fmt.Errorf("steps 与单步快捷写法（path/url）至少提供一种")
		}
		steps = []quickStep{{
			Name:        "request",
			Method:      in.Method,
			Path:        in.Path,
			URL:         in.URL,
			Body:        in.Body,
			ContentType: in.ContentType,
			StatusCode:  in.StatusCode,
			Verify:      in.Verify,
			Extractors:  in.Extractors,
		}}
	}

	names, err := validateQuickSteps(steps)
	if err != nil {
		return "", err
	}

	doc := map[string]any{}
	if host := strings.TrimSpace(in.Host); host != "" {
		doc["host"] = host
	}
	if len(in.Headers) > 0 {
		doc["headers"] = in.Headers
	}
	if len(in.Variables) > 0 {
		doc["variables"] = in.Variables
	}
	if in.Concurrency != nil {
		doc["concurrency"] = *in.Concurrency
	}
	if in.Requests != nil {
		doc["requests"] = *in.Requests
	}
	if duration := strings.TrimSpace(in.Duration); duration != "" {
		doc["duration"] = duration
	}
	if timeout := strings.TrimSpace(in.Timeout); timeout != "" {
		doc["timeout"] = timeout
	}
	if len(in.Thresholds) > 0 {
		doc["thresholds"] = in.Thresholds
	}
	if len(in.ThinkTime) > 0 {
		doc["think_time"] = in.ThinkTime
	}
	if in.CSV != nil {
		if err := validateQuickCSV(in.CSV); err != nil {
			return "", err
		}
		doc["csv_data"] = quickCSVMap(in.CSV)
	}

	advanced := map[string]any{}
	if in.Advanced != nil {
		if rampUp := strings.TrimSpace(in.Advanced.RampUp); rampUp != "" {
			advanced["ramp_up"] = rampUp
		}
		if in.Advanced.TargetQPS > 0 {
			advanced["target_qps"] = in.Advanced.TargetQPS
		}
	}
	if in.QPS > 0 {
		advanced["target_qps"] = in.QPS
	}
	if len(advanced) > 0 {
		doc["advanced"] = advanced
	}

	apis := make([]map[string]any, 0, len(steps))
	for i := range steps {
		step := &steps[i]
		api, err := quickStepMap(step, names[i], in.Headers)
		if err != nil {
			return "", err
		}
		apis = append(apis, api)
	}
	doc["apis"] = apis

	data, err := yaml.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("生成 YAML 失败: %w", err)
	}
	return string(data), nil
}

// validateQuickSteps 补默认步骤名并检查重名、缺失依赖与循环依赖
func validateQuickSteps(steps []quickStep) ([]string, error) {
	names := make([]string, len(steps))
	index := make(map[string]int, len(steps))
	for i := range steps {
		name := strings.TrimSpace(steps[i].Name)
		if name == "" {
			name = fmt.Sprintf("step%d", i+1)
		}
		if _, exists := index[name]; exists {
			return nil, fmt.Errorf("steps[%d] 步骤名 %q 重复：步骤名必须唯一，依赖链靠它定位", i+1, name)
		}
		index[name] = i
		names[i] = name
	}

	deps := make(map[string][]string, len(steps))
	for i := range steps {
		for _, raw := range steps[i].DependsOn {
			dep := strings.TrimSpace(raw)
			if dep == "" {
				continue
			}
			if dep == names[i] {
				return nil, fmt.Errorf("steps[%d](%s).depends_on 不能依赖自己", i+1, names[i])
			}
			if _, ok := index[dep]; !ok {
				return nil, fmt.Errorf("steps[%d](%s).depends_on 引用了不存在的步骤 %q", i+1, names[i], dep)
			}
			deps[names[i]] = append(deps[names[i]], dep)
		}
	}

	// 三色标记检测环：环会让运行时拓扑排序失败，提前拦下
	state := make(map[string]int, len(steps))
	var visit func(string) bool
	visit = func(name string) bool {
		state[name] = 1
		for _, dep := range deps[name] {
			if state[dep] == 1 {
				return false
			}
			if state[dep] == 0 && !visit(dep) {
				return false
			}
		}
		state[name] = 2
		return true
	}
	for _, name := range names {
		if state[name] == 0 && !visit(name) {
			return nil, fmt.Errorf("steps 的 depends_on 存在循环依赖")
		}
	}
	return names, nil
}
