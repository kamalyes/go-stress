/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 17:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 17:10:00
 * @FilePath: \go-stress\config\har_analysis.go
 * @Description: HAR 分析/装配：给控制台向导提供「步骤重排 + 变量逐项确认」的能力
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/kamalyes/go-logger"
)

// 变量注入位置
const (
	harOccurrenceURL    = "url"
	harOccurrenceHeader = "header"
	harOccurrenceBody   = "body"
)

// harVarNamePattern 变量名的合法形态
//
// 变量最终会变成 {{.步骤名.变量名}} 里的标识符，带空格、点号会让占位符无法解析
var harVarNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// HARAnalysis HAR 分析结果：步骤链 + 可注入的变量候选
type HARAnalysis struct {
	Steps     []HARStepAnalysis      `json:"steps"`
	Variables []HARVariableCandidate `json:"variables"`
}

// HARStepAnalysis 一个回放步骤
type HARStepAnalysis struct {
	Index  int    `json:"index"` // 1 起，代表最终执行顺序
	Name   string `json:"name"`  // step01_POST_api_login
	Method string `json:"method"`
	URL    string `json:"url"`
	Status int    `json:"status"` // 录制到的状态码（作为断言期望）
}

// HARVariableCandidate 可注入的变量候选
type HARVariableCandidate struct {
	StepIndex     int             `json:"step_index"` // 值来自哪一步（1 起）
	StepName      string          `json:"step_name"`
	Name          string          `json:"name"`   // 建议变量名
	Source        string          `json:"source"` // jsonpath | header | boundary
	JSONPath      string          `json:"jsonpath,omitempty"`
	Header        string          `json:"header,omitempty"`
	LeftBoundary  string          `json:"left_boundary,omitempty"`  // 边界提取的左边界
	RightBoundary string          `json:"right_boundary,omitempty"` // 边界提取的右边界
	ValuePreview  string          `json:"value_preview"`            // 脱敏后的值
	Occurrences   []HAROccurrence `json:"occurrences"`              // 后续步骤里携带该值的位置
}

// HAROccurrence 某个后继步骤里出现该值的位置
type HAROccurrence struct {
	StepIndex int    `json:"step_index"`
	StepName  string `json:"step_name"`
	Location  string `json:"location"` // url | header | body
	Field     string `json:"field,omitempty"`
	Preview   string `json:"preview"` // 脱敏后的上下文
}

// HARVariableChoice 控制台向导确认后的变量配置
type HARVariableChoice struct {
	StepIndex     int                   `json:"step_index"` // 值来自哪一步（1 起）
	Name          string                `json:"name"`       // 变量名
	Source        string                `json:"source,omitempty"`
	JSONPath      string                `json:"jsonpath,omitempty"`
	Header        string                `json:"header,omitempty"`
	LeftBoundary  string                `json:"left_boundary,omitempty"`
	RightBoundary string                `json:"right_boundary,omitempty"`
	Default       string                `json:"default,omitempty"`
	Occurrences   []HAROccurrenceChoice `json:"occurrences"` // 勾选要注入的位置
}

// HAROccurrenceChoice 一条注入配置
type HAROccurrenceChoice struct {
	StepIndex int    `json:"step_index"`
	Location  string `json:"location"`
	Field     string `json:"field,omitempty"`
	// RefStepIndex / RefName 指定引用哪个提取器；留空表示引用变量自身
	RefStepIndex int    `json:"ref_step_index,omitempty"`
	RefName      string `json:"ref_name,omitempty"`
}

// AnalyzeHAR 分析 HAR：按指定顺序重排步骤，并列出可注入的变量候选
//
// order 是「录制顺序下标 → 最终执行顺序」的排列（0 起）；留空表示沿用录制顺序
// HAR 里同一页面并发发出的请求并无真实先后，哪一个算第一步只能由用户判断，
// 所以重排必须由调用方显式给出，不能靠文件顺序猜
func AnalyzeHAR(data []byte, order []int, log logger.ILogger) (*HARAnalysis, error) {
	steps, _, err := parseHARSteps(data)
	if err != nil {
		return nil, err
	}

	steps, err = reorderHARSteps(steps, order)
	if err != nil {
		return nil, err
	}

	analysis := &HARAnalysis{
		Steps:     make([]HARStepAnalysis, len(steps)),
		Variables: make([]HARVariableCandidate, 0, 8),
	}
	for i := range steps {
		api := &steps[i].api
		analysis.Steps[i] = HARStepAnalysis{
			Index:  i + 1,
			Name:   api.Name,
			Method: api.Method,
			URL:    api.URL,
			Status: harRecordedStatus(steps[i].entry),
		}
	}

	for i := range steps {
		for _, cand := range harStepCandidates(steps, i) {
			occurrences := harOccurrences(steps, i, cand.value)
			if len(occurrences) == 0 {
				continue
			}

			candidate := HARVariableCandidate{
				StepIndex:     i + 1,
				StepName:      steps[i].api.Name,
				Name:          cand.name,
				Source:        strings.ToLower(string(cand.extractor.Type)),
				JSONPath:      cand.extractor.JSONPath,
				Header:        cand.extractor.Header,
				LeftBoundary:  cand.extractor.LeftBoundary,
				RightBoundary: cand.extractor.RightBoundary,
				ValuePreview:  harMaskPreview(cand.value, cand.value, 40),
				Occurrences:   occurrences,
			}
			analysis.Variables = append(analysis.Variables, candidate)
		}
	}

	if log != nil {
		log.InfoKV("🔍 HAR 分析完成",
			"steps", len(analysis.Steps),
			"candidates", len(analysis.Variables))
	}
	return analysis, nil
}

// BuildHARConfig 按用户确认的顺序与变量配置装配压测配置
//
// 与 AnalyzeHAR 共用同一套步骤解析与重排规则：页面上看到的第几步，就是这里
// 生成的第几步每个变量可选择注入到哪些位置，并且可以改为引用其它已配置的
// 提取器（例如把「设备 ID」位置指向前面步骤提取出来的 session）
func BuildHARConfig(data []byte, order []int, choices []HARVariableChoice) (*Config, error) {
	steps, _, err := parseHARSteps(data)
	if err != nil {
		return nil, err
	}
	steps, err = reorderHARSteps(steps, order)
	if err != nil {
		return nil, err
	}

	// 第一遍：解析每个变量来自哪一步、值是多少、挂什么提取器
	type resolvedVar struct {
		stepIndex int
		stepName  string
		name      string
		value     string
	}
	resolved := make(map[string]resolvedVar, len(choices))

	for _, choice := range choices {
		idx := choice.StepIndex - 1
		if idx < 0 || idx >= len(steps) {
			return nil, fmt.Errorf("变量来源步骤 %d 不在导入的步骤范围内", choice.StepIndex)
		}

		name := strings.TrimSpace(choice.Name)
		if !harVarNamePattern.MatchString(name) {
			return nil, fmt.Errorf("变量名 %q 不合法：只能使用字母、数字、下划线，且不能以数字开头", choice.Name)
		}

		key := harVarKey(idx, name)
		if _, exists := resolved[key]; exists {
			return nil, fmt.Errorf("步骤 %d 里变量名 %q 重复，请改成不同的名字", choice.StepIndex, name)
		}

		cand, err := harFindCandidate(steps, idx, choice)
		if err != nil {
			return nil, err
		}

		extractor := cand.extractor
		extractor.Name = name
		extractor.Default = strings.TrimSpace(choice.Default)
		steps[idx].api.Extractors = append(steps[idx].api.Extractors, extractor)

		resolved[key] = resolvedVar{
			stepIndex: idx,
			stepName:  steps[idx].api.Name,
			name:      name,
			value:     cand.value,
		}
	}

	// 第二遍：按勾选的位置替换字面量
	for _, choice := range choices {
		sourceIdx := choice.StepIndex - 1
		sourceKey := harVarKey(sourceIdx, strings.TrimSpace(choice.Name))
		source := resolved[sourceKey]

		for _, occurrence := range choice.Occurrences {
			targetIdx := occurrence.StepIndex - 1
			if targetIdx <= sourceIdx || targetIdx >= len(steps) {
				return nil, fmt.Errorf("注入位置 %d 必须是变量来源步骤之后的步骤", occurrence.StepIndex)
			}

			ref := source
			if occurrence.RefStepIndex > 0 || strings.TrimSpace(occurrence.RefName) != "" {
				refKey := harVarKey(occurrence.RefStepIndex-1, strings.TrimSpace(occurrence.RefName))
				refVar, exists := resolved[refKey]
				if !exists {
					return nil, fmt.Errorf("步骤 %d 引用的变量 [%s] 未配置", occurrence.StepIndex, occurrence.RefName)
				}
				if refVar.stepIndex >= targetIdx {
					return nil, fmt.Errorf("步骤 %d 只能引用更早步骤的提取器 [%s]", occurrence.StepIndex, refVar.name)
				}
				ref = refVar
			}

			placeholder := "{{." + ref.stepName + "." + ref.name + "}}"
			if err := harApplyOccurrence(&steps[targetIdx].api, source.value, placeholder, occurrence); err != nil {
				return nil, err
			}
		}
	}

	return harConfigFromSteps(steps), nil
}

// harVarKey 变量在「来源步骤 + 变量名」维度上的唯一键
func harVarKey(stepIdx int, name string) string {
	return fmt.Sprintf("%d|%s", stepIdx, name)
}

// harFindCandidate 在步骤的响应候选里定位用户选中的提取源
func harFindCandidate(steps []harStep, idx int, choice HARVariableChoice) (harCandidate, error) {
	jsonpath := strings.TrimSpace(choice.JSONPath)
	header := strings.TrimSpace(choice.Header)
	if jsonpath == "" && header == "" && choice.LeftBoundary == "" {
		return harCandidate{}, fmt.Errorf("步骤 %d 的变量缺少 jsonpath、header 或边界", choice.StepIndex)
	}

	for _, cand := range harStepCandidates(steps, idx) {
		if choice.LeftBoundary != "" && cand.extractor.LeftBoundary == choice.LeftBoundary &&
			cand.extractor.RightBoundary == choice.RightBoundary {
			return cand, nil
		}
		if jsonpath != "" && cand.extractor.JSONPath == jsonpath {
			return cand, nil
		}
		if header != "" && strings.EqualFold(cand.extractor.Header, header) {
			return cand, nil
		}
	}

	return harCandidate{}, fmt.Errorf("步骤 %d 的响应里找不到所选提取源（jsonpath=%q header=%q）",
		choice.StepIndex, jsonpath, header)
}

// harApplyOccurrence 把某个位置上的字面量替换成占位符
func harApplyOccurrence(api *APIConfig, oldValue, placeholder string, occurrence HAROccurrenceChoice) error {
	if oldValue == "" {
		return fmt.Errorf("注入位置 %d 的原始值为空", occurrence.StepIndex)
	}

	switch occurrence.Location {
	case harOccurrenceURL:
		replaced, ok := harReplaceURLValue(api.URL, oldValue, placeholder)
		if !ok {
			return fmt.Errorf("步骤 %d 的 URL 中找不到待替换的值", occurrence.StepIndex)
		}
		api.URL = replaced

	case harOccurrenceHeader:
		field := strings.TrimSpace(occurrence.Field)
		actual, value, ok := harHeaderValue(api.Headers, field)
		if !ok {
			return fmt.Errorf("步骤 %d 缺少请求头 [%s]", occurrence.StepIndex, field)
		}
		replaced, changed := harReplaceOutsideVars(value, oldValue, placeholder)
		if !changed {
			return fmt.Errorf("步骤 %d 的请求头 [%s] 中找不到待替换的值", occurrence.StepIndex, field)
		}
		api.Headers[actual] = replaced

	case harOccurrenceBody:
		replaced, ok := harReplaceOutsideVars(api.Body, oldValue, placeholder)
		if !ok {
			return fmt.Errorf("步骤 %d 的请求体中找不到待替换的值", occurrence.StepIndex)
		}
		api.Body = replaced

	default:
		return fmt.Errorf("未知的注入位置 %q（可选 url | header | body）", occurrence.Location)
	}

	return nil
}

// harHeaderValue 按名字取请求头，大小写不敏感，并返回 map 中的实际键名
func harHeaderValue(headers map[string]string, field string) (string, string, bool) {
	if field == "" {
		return "", "", false
	}
	if value, ok := headers[field]; ok {
		return field, value, true
	}
	for name, value := range headers {
		if strings.EqualFold(name, field) {
			return name, value, true
		}
	}
	return "", "", false
}

// harRecordedStatus 取录制到的状态码
func harRecordedStatus(entry *harEntry) int {
	if entry == nil {
		return 0
	}
	return entry.Response.Status
}

// reorderHARSteps 按用户给出的顺序重排步骤，并按新位置重新编号/串联依赖
//
// HAR 文件里的先后只代表「浏览器发出/完成记录」的顺序，同一页面的并发请求
// 甚至可能记录在后、语义在前；所以顺序由控制台向导里用户自己排，这里只负责
// 校验它是不是一个合法排列，再把 step 名与 depends_on 按新顺序重建
func reorderHARSteps(steps []harStep, order []int) ([]harStep, error) {
	if len(order) == 0 {
		return steps, nil
	}
	if len(order) != len(steps) {
		return nil, fmt.Errorf("排序项数(%d)与可导入步骤数(%d)不一致", len(order), len(steps))
	}

	seen := make([]bool, len(steps))
	out := make([]harStep, 0, len(steps))
	for _, idx := range order {
		if idx < 0 || idx >= len(steps) {
			return nil, fmt.Errorf("排序下标 %d 超出范围（0-%d）", idx, len(steps)-1)
		}
		if seen[idx] {
			return nil, fmt.Errorf("排序下标 %d 重复", idx)
		}
		seen[idx] = true
		out = append(out, steps[idx])
	}

	for i := range out {
		out[i].api.Name = harStepName(i+1, out[i].api.Method, out[i].api.URL)
		out[i].api.DependsOn = nil
		if i > 0 {
			out[i].api.DependsOn = []string{out[i-1].api.Name}
		}
	}
	return out, nil
}
