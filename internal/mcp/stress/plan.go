/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 22:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 22:00:00
 * @FilePath: \go-stress\mcp\plan.go
 * @Description: stress_plan 工具：开跑前体检，指出用例还缺什么
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
)

// placeholderPattern 匹配 {{.变量名}}；变量名里允许点（步骤名.变量名、CSV 列）
var placeholderPattern = regexp.MustCompile(`\{\{\s*\.([A-Za-z0-9_.]+)\s*\}\}`)

// planOverrides 命令行式覆盖
type planOverrides struct {
	Concurrency *uint64
	Requests    *uint64
	Duration    string
	QPS         float64
}

// buildPlan 计算负载模型并给出用例缺口
func buildPlan(cfg *config.Config, overrides planOverrides) (map[string]any, error) {
	concurrency := cfg.Concurrency
	if overrides.Concurrency != nil {
		concurrency = *overrides.Concurrency
	}

	requests := cfg.Requests
	requestsOverridden := overrides.Requests != nil
	if requestsOverridden {
		requests = *overrides.Requests
	}

	duration := cfg.Duration
	if strings.TrimSpace(overrides.Duration) != "" {
		parsed, err := time.ParseDuration(strings.TrimSpace(overrides.Duration))
		if err != nil {
			return nil, fmt.Errorf("duration 解析失败: %w", err)
		}
		duration = parsed
	} else if cfg.Advanced != nil && len(cfg.Advanced.Stages) > 0 {
		// 未显式给时长时，分阶段用例按各有效阶段之和估算，与执行器口径一致
		// [EN] Without an explicit duration, estimate from valid staged durations like the executor.
		if total := cfg.Advanced.StagesDuration(); total > 0 {
			duration = total
		}
	}
	// 显式请求数覆盖优先于时长，避免预览结果把请求数清零
	// [EN] Explicit request-count override takes precedence over duration.
	if requestsOverridden && requests > 0 {
		duration = 0
	}

	qps := 0.0
	if cfg.Advanced != nil {
		qps = cfg.Advanced.TargetQPS
	}
	if overrides.QPS > 0 {
		qps = overrides.QPS
	}

	// 与运行时的口径保持一致：给定时长后按时间压测，不再看 requests
	if duration > 0 {
		requests = 0
	}

	var estimatedRequests any
	switch {
	case duration > 0 && qps > 0:
		estimatedRequests = uint64(math.Round(qps * duration.Seconds()))
	case duration == 0:
		estimatedRequests = concurrency * requests
	}

	// 默认每个 Slave 承担 100 个 Worker（与 workers-per-slave 默认值一致）
	suggestedSlaves := int(math.Ceil(float64(concurrency) / 100))
	if suggestedSlaves < 1 {
		suggestedSlaves = 1
	}

	checks, warnings := inspectConfig(cfg)

	steps := make([]map[string]any, 0, len(cfg.APIs))
	for _, api := range cfg.APIs {
		steps = append(steps, map[string]any{
			"name":       api.Name,
			"method":     api.Method,
			"url":        api.URL,
			"depends_on": api.DependsOn,
		})
	}

	plan := map[string]any{
		"protocol":              string(cfg.Protocol),
		"concurrency":           concurrency,
		"requests_per_worker":   requests,
		"duration":              duration.String(),
		"target_qps":            qps,
		"total_workers":         concurrency,
		"estimated_requests":    estimatedRequests,
		"suggested_slaves":      suggestedSlaves,
		"suggested_slaves_note": "按默认 workers-per-slave=100 估算；并发不到 100 时至少 1 个节点",
		"steps":                 steps,
		"checks":                checks,
		"warnings":              warnings,
	}
	return plan, nil
}

// inspectConfig 统计用例细节并列出缺口
func inspectConfig(cfg *config.Config) (map[string]any, []string) {
	apiCount := len(cfg.APIs)
	if apiCount == 0 {
		apiCount = 1 // 单接口模式
	}

	verifyRules := 0
	apiVerifyRules := 0
	extractorCount := 0
	dependencyCount := 0
	apisWithVerify := 0

	addVerify := func(list []config.VerifyConfig) {
		verifyRules += len(list)
	}
	if cfg.Verify != nil {
		addVerify([]config.VerifyConfig{*cfg.Verify})
		apisWithVerify++
	}
	for _, api := range cfg.APIs {
		if len(api.Verify) > 0 {
			apisWithVerify++
			apiVerifyRules += len(api.Verify)
		}
		addVerify(api.Verify)
		extractorCount += len(api.Extractors)
		dependencyCount += len(api.DependsOn)
	}

	knownVars := make(map[string]bool)
	for name := range cfg.Variables {
		knownVars[name] = true
	}
	if cfg.CSVData != nil {
		for _, column := range cfg.CSVData.Variables {
			knownVars[column] = true
		}
	}
	for _, api := range cfg.APIs {
		for _, extractor := range api.Extractors {
			knownVars[api.Name+"."+extractor.Name] = true
		}
	}
	knownVars["response_body"] = true
	knownVars["response_status"] = true

	usedPlaceholders := make(map[string]bool)
	unknownPlaceholders := make(map[string]bool)

	collect := func(text string) {
		for _, match := range placeholderPattern.FindAllStringSubmatch(text, -1) {
			name := match[1]
			usedPlaceholders[name] = true
			if !knownVars[name] {
				unknownPlaceholders[name] = true
			}
		}
	}
	collect(cfg.URL)
	collect(cfg.Body)
	for _, value := range cfg.Headers {
		collect(value)
	}
	for _, api := range cfg.APIs {
		collect(api.URL)
		collect(api.Path)
		collect(api.Body)
		for _, value := range api.Headers {
			collect(value)
		}
	}

	warnings := make([]string, 0, 8)
	if verifyRules == 0 {
		warnings = append(warnings, "没有任何断言：压测只能看到状态码/错误，无法确认业务结果正确")
	} else if len(cfg.APIs) > 0 && apiVerifyRules == 0 &&
		cfg.Verify != nil && cfg.Verify.Type == config.VerifyTypeStatusCode && fmt.Sprint(cfg.Verify.Expect) == "200" {
		// DefaultConfig 自带「状态码 200」顶层断言，多接口场景下容易让人误以为已经配了断言
		warnings = append(warnings, "只有默认的状态码 200 断言，建议在 apis[].verify 里补业务断言（JSONPATH / JSON_SUBSET 等）")
	}
	if len(cfg.Thresholds) == 0 {
		warnings = append(warnings, "没有 thresholds 达标线：跑完无法自动判定是否达标")
	}
	if len(unknownPlaceholders) > 0 {
		names := make([]string, 0, len(unknownPlaceholders))
		for name := range unknownPlaceholders {
			names = append(names, name)
		}
		sort.Strings(names)
		warnings = append(warnings, "占位符未定义（变量表 / CSV 列 / 提取器都没有）: {{."+strings.Join(names, "}}、{{.")+"}}")
	}

	unusedExtractors := make([]string, 0, 2)
	for _, api := range cfg.APIs {
		for _, extractor := range api.Extractors {
			key := api.Name + "." + extractor.Name
			if !usedPlaceholders[key] {
				unusedExtractors = append(unusedExtractors, key)
			}
		}
	}
	if len(unusedExtractors) > 0 {
		sort.Strings(unusedExtractors)
		warnings = append(warnings, "提取变量没有被下游引用: "+strings.Join(unusedExtractors, ", "))
	}

	// 依赖目标是否存在
	apiNames := make(map[string]bool, len(cfg.APIs))
	for _, api := range cfg.APIs {
		if api.Name == "" {
			warnings = append(warnings, "存在没有 name 的 API：依赖与变量都无法定位")
			continue
		}
		if apiNames[api.Name] {
			warnings = append(warnings, "API 名称重复: "+api.Name)
		}
		apiNames[api.Name] = true
	}
	for _, api := range cfg.APIs {
		for _, dep := range api.DependsOn {
			if !apiNames[dep] {
				warnings = append(warnings, api.Name+" 依赖的步骤不存在: "+dep)
			}
		}
	}

	if cfg.Timeout > 30*time.Second {
		warnings = append(warnings, fmt.Sprintf("单请求超时 %s 偏长，失败会拖慢整轮压测", cfg.Timeout))
	}
	if cfg.CSVData != nil && cfg.CSVData.Path != "" {
		if _, err := os.Stat(cfg.CSVData.Path); err != nil {
			warnings = append(warnings, "csv_data.path 不可读: "+cfg.CSVData.Path)
		}
	}

	checks := map[string]any{
		"apis":             apiCount,
		"verify_rules":     verifyRules,
		"apis_with_verify": apisWithVerify,
		"extractors":       extractorCount,
		"dependencies":     dependencyCount,
		"has_thresholds":   len(cfg.Thresholds) > 0,
		"has_csv":          cfg.CSVData != nil,
		"has_think_time":   cfg.ThinkTime != nil || hasAPISpecificThinkTime(cfg),
		"has_notify":       cfg.Notify != nil,
		"has_stages":       cfg.Advanced != nil && len(cfg.Advanced.Stages) > 0,
	}
	return checks, warnings
}

// hasAPISpecificThinkTime 是否有任意 API 配了思考时间
func hasAPISpecificThinkTime(cfg *config.Config) bool {
	for _, api := range cfg.APIs {
		if api.ThinkTime != nil {
			return true
		}
	}
	return false
}
