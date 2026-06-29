/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-15 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-15 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\cases_preview.go
 * @Description: 用例预览与接口筛选
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/model"
)

// Preview 解析用例并给出结构化预览
func (s *Store) Preview(id string) (*model.CasePreview, error) {
	validation, err := s.Validate(id)
	if err != nil {
		return nil, err
	}
	preview := &model.CasePreview{Validation: *validation}
	if c, ok := s.Get(id); ok {
		preview.Name = c.Name
		preview.LastTaskID = c.LastTaskID
		preview.LastRunAt = c.LastRunAt
	}
	preview.RevisionCount = len(s.loadRevisions(id))

	entry, err := s.EntryPath(id)
	if err != nil {
		return nil, err
	}
	cfg, loadErr := config.NewLoader().LoadFromFile(entry)
	if loadErr != nil {
		// 解析失败时 validation 里已经有原因，这里只返回空结构
		return preview, nil
	}

	for i := range cfg.APIs {
		api := cfg.APIs[i]
		item := model.CasePreviewAPI{
			Name:      api.Name,
			Method:    api.Method,
			URL:       api.URL,
			Headers:   api.Headers,
			Body:      api.Body,
			DependsOn: api.DependsOn,
			Weight:    api.Weight,
			Repeat:    api.Repeat,
		}
		// 场景编排字段：仅一次 / 条件 / 等待时间（毫秒）
		item.Once = api.Once
		item.Condition = api.Condition
		if api.ThinkTime != nil {
			item.ThinkTimeMS = api.ThinkTime.Delay.Milliseconds()
		}
		// 接口没写 verify 时按公共断言展示：任务执行也是这个优先级
		rules := api.Verify
		if len(rules) == 0 && cfg.Verify != nil {
			rules = []config.VerifyConfig{*cfg.Verify}
		}
		item.Verify = previewVerifyRules(rules)
		item.Extractors = previewExtractors(api.Extractors)
		item.Processors = previewProcessors(cfg, &cfg.APIs[i])
		item.Ref = api.Ref
		item.RefVersion = api.RefVersion
		preview.APIs = append(preview.APIs, item)
	}
	if cfg.Script != nil && cfg.Script.Enabled() {
		preview.HasScript = true
		preview.ScriptEngine = cfg.Script.EngineName()
		// 脚本源码回给调试页：用户要看得到「调试时到底会跑哪段脚本」
		preview.ScriptRequest = cfg.Script.Request
		preview.ScriptResponse = cfg.Script.Response
		preview.ScriptFile = cfg.Script.File
		preview.ScriptResponseFile = cfg.Script.ResponseFile
	}
	for _, name := range sortedKeys(cfg.Variables) {
		preview.Variables = append(preview.Variables, name)
	}
	if len(cfg.Thresholds) > 0 {
		preview.Thresholds = cfg.Thresholds
	}
	for _, name := range sortedKeys(cfg.Connections) {
		preview.Connections = append(preview.Connections, name)
	}
	// 环境名给调试页做下拉：同一份用例换环境只换一个名字
	for _, name := range cfg.EnvironmentNames() {
		preview.Environments = append(preview.Environments, name)
	}
	return preview, nil
}

// FormatAssertValue 把期望值渲染成一行文本：对象/数组按 JSON 展开
//
// 预览与调试页都要展示断言期望值，这里的渲染规则是唯一的：
// 数字去掉多余小数位，对象/数组按 JSON 输出
//
// [EN] Renders an expected value as one line: numbers lose trailing zeros and
// [EN] objects/arrays fall back to JSON. Both the preview and the debug page use it.
func FormatAssertValue(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		if v == float64(int64(v)) {
			return fmt.Sprintf("%d", int64(v))
		}
		return fmt.Sprintf("%v", v)
	case int, int64, bool:
		return fmt.Sprintf("%v", v)
	default:
		if data, err := json.Marshal(v); err == nil {
			return string(data)
		}
		return fmt.Sprintf("%v", v)
	}
}

// FirstNonEmpty 返回第一个非空白的字符串，用于「入参优先、配置兜底」的取值顺序
// [EN] Returns the first non-blank string, the usual "input first, config fallback" order
func FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// previewVerifyRules 把断言规则压成前端展示用的摘要
func previewVerifyRules(rules []config.VerifyConfig) []model.CasePreviewVerify {
	if len(rules) == 0 {
		return nil
	}
	out := make([]model.CasePreviewVerify, 0, len(rules))
	for _, rule := range rules {
		out = append(out, model.CasePreviewVerify{
			Type:              string(rule.Type),
			JSONPath:          rule.JSONPath,
			Operator:          string(rule.Operator),
			Expect:            FormatAssertValue(rule.Expect),
			Description:       rule.Description,
			ContinueOnFailure: rule.ContinueOnFailure,
		})
	}
	return out
}

// previewProcessors 汇总前置/后置处理器：顶层与接口级合并，与执行期顺序一致
func previewProcessors(cfg *config.Config, api *config.APIConfig) *model.CasePreviewProcessors {
	if cfg == nil || api == nil {
		return nil
	}
	pre := append(append([]config.ProcessorConfig{}, cfg.PreProcessors...), api.PreProcessors...)
	post := append(append([]config.ProcessorConfig{}, cfg.PostProcessors...), api.PostProcessors...)
	if len(pre) == 0 && len(post) == 0 {
		return nil
	}
	out := &model.CasePreviewProcessors{Pre: summarizeProcessors(pre), Post: summarizeProcessors(post)}
	return out
}

// summarizeProcessors 单个处理器只留展示需要的几项
func summarizeProcessors(list []config.ProcessorConfig) []model.CasePreviewProcessor {
	if len(list) == 0 {
		return nil
	}
	out := make([]model.CasePreviewProcessor, 0, len(list))
	for _, item := range list {
		// 处理器类型不同，能代表「做什么」的字段也不同，取第一个非空即可
		statement := FirstNonEmpty(item.Query, item.Command, item.Topic)
		out = append(out, model.CasePreviewProcessor{
			Name:      item.Name,
			Type:      string(item.Type),
			OnError:   string(item.OnError),
			Output:    item.Output,
			Statement: statement,
		})
	}
	return out
}

// previewExtractors 把后置提取器压成前端回显用的摘要
func previewExtractors(list []config.ExtractorConfig) []model.CasePreviewExtractor {
	if len(list) == 0 {
		return nil
	}
	out := make([]model.CasePreviewExtractor, 0, len(list))
	for _, item := range list {
		out = append(out, model.CasePreviewExtractor{
			Name:     item.Name,
			Type:     string(item.Type),
			Source:   string(item.Source),
			JSONPath: item.JSONPath,
			Regex:    item.Regex,
			Header:   item.Header,
			Default:  item.Default,
		})
	}
	return out
}

// filterAPIsByName 只保留指定接口及其依赖链
//
// 「用这个接口压测」不是简单地把 APIs 切成一条：被压的接口可能需要先拿到
// 登录态或上游 ID，依赖链一起留下才跑得通，其余接口才真正剔除
func FilterAPIsByName(cfg *config.Config, name string) error {
	if len(cfg.APIs) == 0 {
		return fmt.Errorf("用例没有 apis 段，无法按接口压测")
	}
	byName := make(map[string]config.APIConfig, len(cfg.APIs))
	for _, api := range cfg.APIs {
		byName[api.Name] = api
	}
	if _, ok := byName[name]; !ok {
		return fmt.Errorf("用例里没有名为 %s 的接口", name)
	}

	keep := make(map[string]struct{}, len(cfg.APIs))
	var walk func(current string)
	walk = func(current string) {
		if _, ok := keep[current]; ok {
			return
		}
		api, ok := byName[current]
		if !ok {
			return
		}
		keep[current] = struct{}{}
		for _, dep := range api.DependsOn {
			walk(dep)
		}
	}
	walk(name)

	filtered := make([]config.APIConfig, 0, len(keep))
	for _, api := range cfg.APIs {
		if _, ok := keep[api.Name]; ok {
			filtered = append(filtered, api)
		}
	}
	cfg.APIs = filtered
	return nil
}
