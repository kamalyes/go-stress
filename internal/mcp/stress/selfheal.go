/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\stress\selfheal.go
 * @Description: 试跑失败自愈：按错误特征归类并生成最小修复补丁，保留原配置快照供回滚
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/kamalyes/go-stress/internal/config"
)

// 自愈诊断分类
//
// [EN] Self-healing diagnosis categories.
const (
	HealVariableUndefined = "variable_undefined"
	HealAssertionMismatch = "assertion_mismatch"
	HealDependencyOrder   = "dependency_order"
	HealScriptError       = "script_error"
	HealTargetUnreachable = "target_unreachable"
	HealThresholdFailed   = "threshold_failed"
	HealUnknown           = "unknown"
)

// HealPatch 一条最小修复补丁：只描述相关字段的前后差异
//
// [EN] One minimal patch describing the before/after of a single field.
type HealPatch struct {
	Field  string `json:"field"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	Reason string `json:"reason"`
}

// HealDiagnosis 试跑失败诊断结果
//
// # SnapshotConfig 是原始配置快照：应用补丁后仍可据此回滚
//
// [EN] Diagnosis of a failed dry run. SnapshotConfig keeps the original config for rollback.
type HealDiagnosis struct {
	Category       string      `json:"category"`
	Summary        string      `json:"summary"`
	Evidence       []string    `json:"evidence,omitempty"`
	Patches        []HealPatch `json:"patches,omitempty"`
	Diff           string      `json:"diff,omitempty"`
	PatchedConfig  string      `json:"patched_config,omitempty"`
	SnapshotConfig string      `json:"snapshot_config,omitempty"`
	Format         string      `json:"format,omitempty"`
	AutoFixable    bool        `json:"auto_fixable"`
}

// healVarPattern 从错误文案里提取变量名
var healVarPattern = regexp.MustCompile(`(?:变量|variable)\s*["'` + "`" + `]?([A-Za-z_][A-Za-z0-9_.-]*)["'` + "`" + `]?`)

// healTemplateVarPattern 匹配模板里的变量引用 {{.name}} 或 {{name}}
var healTemplateVarPattern = regexp.MustCompile(`\{\{\s*\.?([A-Za-z_][A-Za-z0-9_.-]*)\s*\}\}`)

// DiagnoseRunFailure 根据试跑错误或失败摘要给出诊断与最小补丁
//
// runErr 为执行期错误；summary 为试跑成功但存在失败请求时的摘要；
// 两者至少给一个，返回的诊断一定带分类与说明
//
// [EN] Diagnoses a failed dry run from either the execution error or the failure summary.
func DiagnoseRunFailure(configText, format string, runErr error, summary map[string]any) *HealDiagnosis {
	diagnosis := &HealDiagnosis{
		Category:       HealUnknown,
		Format:         format,
		SnapshotConfig: configText,
	}
	var evidence []string
	if runErr != nil {
		evidence = append(evidence, runErr.Error())
	}
	if summary != nil {
		for key, value := range summary {
			switch key {
			case "errors", "error_groups", "failure_samples", "status_codes", "goal", "thresholds":
				if text := formatEvidenceValue(value); text != "" {
					evidence = append(evidence, text)
				}
			}
		}
	}
	diagnosis.Evidence = evidence

	text := strings.ToLower(strings.Join(evidence, "\n"))
	if runErr != nil {
		diagnosis.Category = classifyHealError(text)
	} else {
		diagnosis.Category = classifyHealSummary(text, summary)
	}

	switch diagnosis.Category {
	case HealVariableUndefined:
		diagnosis.Summary = "配置引用了未定义的变量，模板渲染阶段就会失败"
		diagnosis.applyVariablePatch(configText, format, evidence)
	case HealDependencyOrder:
		diagnosis.Summary = "API 依赖顺序不满足执行顺序（depends_on 指向的接口在后面或缺失）"
		diagnosis.applyDependencyPatch(configText, format)
	case HealAssertionMismatch:
		diagnosis.Summary = "响应断言与实际返回不匹配，请求失败集中在断言校验"
	case HealScriptError:
		diagnosis.Summary = "脚本钩子执行异常，需检查 script 内容与入参"
	case HealTargetUnreachable:
		diagnosis.Summary = "目标地址不可达，检查 host / 端口 / 网络连通性"
	case HealThresholdFailed:
		diagnosis.Summary = "压测已执行完成但未达成目标标准（达标线 / 目标闸门）"
	default:
		diagnosis.Summary = "未能从错误信息中自动定位原因，请结合证据人工排查"
	}
	if diagnosis.Summary == "" {
		diagnosis.Summary = "试跑失败"
	}
	return diagnosis
}

// classifyHealError 按错误文案归类
func classifyHealError(text string) string {
	switch {
	case containsAny(text, "goja", "sobek", "脚本", "script"):
		return HealScriptError
	case containsAny(text, "connection refused", "dial tcp", "no such host", "i/o timeout", "context deadline exceeded", "目标不可达"):
		return HealTargetUnreachable
	case containsAny(text, "循环依赖", "依赖", "depends_on"):
		return HealDependencyOrder
	case containsAny(text, "变量", "undefined variable", "variable not defined", "未定义"):
		return HealVariableUndefined
	case containsAny(text, "断言", "verify", "jsonpath", "期望", "expect"):
		return HealAssertionMismatch
	}
	return HealUnknown
}

// classifyHealSummary 按失败摘要归类
func classifyHealSummary(text string, summary map[string]any) string {
	if containsAny(text, "connection refused", "dial tcp", "no such host", "i/o timeout") {
		return HealTargetUnreachable
	}
	if containsAny(text, "assert", "verify", "jsonpath", "状态码", "期望") {
		return HealAssertionMismatch
	}
	if containsAny(text, "goja", "script", "脚本") {
		return HealScriptError
	}
	if summary != nil {
		if failed, ok := summary["failed_requests"].(uint64); ok && failed > 0 {
			return HealAssertionMismatch
		}
		if met, ok := summary["goal_met"].(bool); ok && !met {
			return HealThresholdFailed
		}
		if failed, ok := summary["threshold_failed"].(bool); ok && failed {
			return HealThresholdFailed
		}
	}
	return HealUnknown
}

// containsAny 命中任一关键字
func containsAny(text string, keywords ...string) bool {
	for _, keyword := range keywords {
		if strings.Contains(text, keyword) {
			return true
		}
	}
	return false
}

// formatEvidenceValue 把摘要里的证据字段压成一行文本
func formatEvidenceValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		var b strings.Builder
		for _, key := range keys {
			fmt.Fprintf(&b, "%s=%v ", key, typed[key])
		}
		return strings.TrimSpace(b.String())
	default:
		return fmt.Sprintf("%v", typed)
	}
}

// applyVariablePatch 为未定义变量生成补丁：在 variables 里补空值占位
func (d *HealDiagnosis) applyVariablePatch(configText, format string, evidence []string) {
	cfg, err := loadConfigText(configText, format)
	if err != nil || cfg == nil {
		return
	}
	missing := detectMissingVariables(cfg, configText, evidence)
	if len(missing) == 0 {
		return
	}
	if cfg.Variables == nil {
		cfg.Variables = map[string]any{}
	}
	for _, name := range missing {
		cfg.Variables[name] = ""
		d.Patches = append(d.Patches, HealPatch{
			Field:  "variables." + name,
			After:  `""`,
			Reason: "补齐未定义变量占位，避免模板渲染失败；请替换成真实值或由前序步骤提取",
		})
	}
	d.applyPatchedConfig(cfg, configText, format)
}

// detectMissingVariables 找出模板引用但未定义的变量
func detectMissingVariables(cfg *config.Config, configText string, evidence []string) []string {
	seen := map[string]bool{}
	missing := make([]string, 0, 4)
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || strings.Contains(name, ".") || seen[name] {
			return
		}
		if _, exists := cfg.Variables[name]; exists {
			return
		}
		seen[name] = true
		missing = append(missing, name)
	}
	for _, text := range evidence {
		for _, match := range healVarPattern.FindAllStringSubmatch(text, -1) {
			add(match[1])
		}
	}
	// 错误里没点名变量时，兜底扫描模板引用与变量表做差集
	if len(missing) == 0 {
		for _, match := range healTemplateVarPattern.FindAllStringSubmatch(configText, -1) {
			add(match[1])
		}
	}
	sort.Strings(missing)
	return missing
}

// applyDependencyPatch 按依赖关系重排 apis：被依赖的接口排前面
func (d *HealDiagnosis) applyDependencyPatch(configText, format string) {
	cfg, err := loadConfigText(configText, format)
	if err != nil || cfg == nil || len(cfg.APIs) < 2 {
		return
	}
	original := make([]string, 0, len(cfg.APIs))
	for _, api := range cfg.APIs {
		original = append(original, api.Name)
	}
	reordered, changed := topoSortAPIs(cfg.APIs)
	if !changed {
		return
	}
	cfg.APIs = reordered
	after := make([]string, 0, len(reordered))
	for _, api := range reordered {
		after = append(after, api.Name)
	}
	d.Patches = append(d.Patches, HealPatch{
		Field:  "apis",
		Before: strings.Join(original, ", "),
		After:  strings.Join(after, ", "),
		Reason: "按 depends_on 拓扑排序，保证被依赖接口先执行",
	})
	d.applyPatchedConfig(cfg, configText, format)
}

// topoSortAPIs 稳定拓扑排序：同层保持原顺序；存在未知依赖或环时不动
func topoSortAPIs(apis []config.APIConfig) ([]config.APIConfig, bool) {
	byName := make(map[string]config.APIConfig, len(apis))
	order := make(map[string]int, len(apis))
	for index, api := range apis {
		byName[api.Name] = api
		order[api.Name] = index
	}
	visited := make(map[string]int, len(apis)) // 0 未访问 1 访问中 2 完成
	out := make([]config.APIConfig, 0, len(apis))
	var visit func(name string) bool
	visit = func(name string) bool {
		state := visited[name]
		if state == 2 {
			return true
		}
		if state == 1 {
			return false
		}
		visited[name] = 1
		api, ok := byName[name]
		if !ok {
			return false
		}
		for _, dep := range api.DependsOn {
			if _, exists := byName[dep]; !exists {
				return false
			}
			if !visit(dep) {
				return false
			}
		}
		visited[name] = 2
		out = append(out, api)
		return true
	}
	for _, api := range apis {
		if !visit(api.Name) {
			return apis, false
		}
	}
	changed := false
	for index := range apis {
		if apis[index].Name != out[index].Name {
			changed = true
			break
		}
	}
	return out, changed
}

// applyPatchedConfig 序列化修复后的配置并生成差异
func (d *HealDiagnosis) applyPatchedConfig(cfg *config.Config, configText, format string) {
	patched, err := marshalYAML(cfg)
	if err != nil || strings.TrimSpace(patched) == "" {
		return
	}
	d.PatchedConfig = patched
	d.Format = "yaml"
	d.Diff = buildHealDiff(configText, patched)
	d.AutoFixable = len(d.Patches) > 0
}

// buildHealDiff 生成只覆盖变化区域的简单 diff：先去掉相同前后缀，再逐行标 -/+
func buildHealDiff(before, after string) string {
	if before == after {
		return ""
	}
	beforeLines := strings.Split(strings.ReplaceAll(before, "\r\n", "\n"), "\n")
	afterLines := strings.Split(strings.ReplaceAll(after, "\r\n", "\n"), "\n")
	prefix := 0
	for prefix < len(beforeLines) && prefix < len(afterLines) && beforeLines[prefix] == afterLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(beforeLines)-prefix && suffix < len(afterLines)-prefix &&
		beforeLines[len(beforeLines)-1-suffix] == afterLines[len(afterLines)-1-suffix] {
		suffix++
	}
	var b strings.Builder
	b.WriteString("--- 原配置\n")
	b.WriteString("+++ 修复后配置\n")
	for index := prefix; index < len(beforeLines)-suffix; index++ {
		b.WriteString("-")
		b.WriteString(beforeLines[index])
		b.WriteString("\n")
	}
	for index := prefix; index < len(afterLines)-suffix; index++ {
		b.WriteString("+")
		b.WriteString(afterLines[index])
		b.WriteString("\n")
	}
	return b.String()
}
