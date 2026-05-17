/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_case_preview.go
 * @Description: 用例预览模型与协议转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
)

// CasePreview 用例预览：配置解析后的结构化视图
type CasePreview struct {
	Name         string           `json:"name,omitempty"`
	Validation   CaseValidation   `json:"validation"`
	APIs         []CasePreviewAPI `json:"apis,omitempty"`
	HasScript    bool             `json:"has_script"`
	ScriptEngine string           `json:"script_engine,omitempty"`

	ScriptRequest      string              `json:"script_request,omitempty"`
	ScriptResponse     string              `json:"script_response,omitempty"`
	ScriptFile         string              `json:"script_file,omitempty"`
	ScriptResponseFile string              `json:"script_response_file,omitempty"`
	Variables          []string            `json:"variables,omitempty"`
	Thresholds         map[string][]string `json:"thresholds,omitempty"`
	Connections        []string            `json:"connections,omitempty"`
	Environments       []string            `json:"environments,omitempty"`
	RevisionCount      int                 `json:"revision_count"`
	LastTaskID         string              `json:"last_task_id,omitempty"`
	LastRunAt          time.Time           `json:"last_run_at,omitempty"`
	ReportURL          string              `json:"report_url,omitempty"`
}

// CasePreviewAPI 预览里的单个接口
type CasePreviewAPI struct {
	Name        string                 `json:"name"`
	Method      string                 `json:"method"`
	URL         string                 `json:"url"`
	Headers     map[string]string      `json:"headers,omitempty"`
	Body        string                 `json:"body,omitempty"`
	DependsOn   []string               `json:"depends_on,omitempty"`
	Weight      int                    `json:"weight,omitempty"`
	Repeat      int                    `json:"repeat,omitempty"`
	Verify      []CasePreviewVerify    `json:"verify,omitempty"`
	Once        bool                   `json:"once,omitempty"`
	Condition   string                 `json:"condition,omitempty"`
	ThinkTimeMS int64                  `json:"think_time_ms,omitempty"`
	Extractors  []CasePreviewExtractor `json:"extractors,omitempty"`
	Processors  *CasePreviewProcessors `json:"processors,omitempty"`
	Ref         string                 `json:"ref,omitempty"`
	RefVersion  int                    `json:"ref_version,omitempty"`
	RefName     string                 `json:"ref_name,omitempty"`
	RefStale    bool                   `json:"ref_stale,omitempty"`
	RefDeleted  bool                   `json:"ref_deleted,omitempty"`
}

// CasePreviewExtractor 后置提取器摘要
type CasePreviewExtractor struct {
	Name     string `json:"name"`
	Type     string `json:"type,omitempty"`
	Source   string `json:"source,omitempty"`
	JSONPath string `json:"jsonpath,omitempty"`
	Regex    string `json:"regex,omitempty"`
	Header   string `json:"header,omitempty"`
	Default  string `json:"default,omitempty"`
}

// CasePreviewProcessors 前置/后置处理器摘要
type CasePreviewProcessors struct {
	Pre  []CasePreviewProcessor `json:"pre,omitempty"`
	Post []CasePreviewProcessor `json:"post,omitempty"`
}

// CasePreviewProcessor 单个处理器摘要
type CasePreviewProcessor struct {
	Name      string `json:"name,omitempty"`
	Type      string `json:"type,omitempty"`
	OnError   string `json:"on_error,omitempty"`
	Output    string `json:"output,omitempty"`
	Statement string `json:"statement,omitempty"`
}

// CasePreviewVerify 断言规则摘要
type CasePreviewVerify struct {
	Type              string `json:"type"`
	JSONPath          string `json:"jsonpath,omitempty"`
	Operator          string `json:"operator,omitempty"`
	Expect            string `json:"expect,omitempty"`
	Description       string `json:"description,omitempty"`
	ContinueOnFailure bool   `json:"continue_on_failure,omitempty"`
}

// ToPB 预览转协议
func (p *CasePreview) ToPB() *consolepb.CasePreview {
	if p == nil {
		return nil
	}
	out := &consolepb.CasePreview{
		Name:               p.Name,
		Validation:         p.Validation.ToPB(),
		HasScript:          p.HasScript,
		ScriptEngine:       p.ScriptEngine,
		ScriptRequest:      p.ScriptRequest,
		ScriptResponse:     p.ScriptResponse,
		ScriptFile:         p.ScriptFile,
		ScriptResponseFile: p.ScriptResponseFile,
		Variables:          append([]string(nil), p.Variables...),
		Connections:        append([]string(nil), p.Connections...),
		Environments:       append([]string(nil), p.Environments...),
		RevisionCount:      int32(p.RevisionCount),
		LastTaskId:         p.LastTaskID,
		LastRunAt:          timeToPB(p.LastRunAt),
		ReportUrl:          p.ReportURL,
	}
	if len(p.Thresholds) > 0 {
		out.Thresholds = make(map[string]*consolepb.StringList, len(p.Thresholds))
		for key, values := range p.Thresholds {
			out.Thresholds[key] = &consolepb.StringList{Values: append([]string(nil), values...)}
		}
	}
	if len(p.APIs) > 0 {
		out.Apis = make([]*consolepb.CasePreviewAPI, 0, len(p.APIs))
		for i := range p.APIs {
			api := &p.APIs[i]
			item := &consolepb.CasePreviewAPI{
				Name:        api.Name,
				Method:      api.Method,
				Url:         api.URL,
				Headers:     api.Headers,
				Body:        api.Body,
				DependsOn:   append([]string(nil), api.DependsOn...),
				Weight:      int32(api.Weight),
				Repeat:      int32(api.Repeat),
				Once:        api.Once,
				Condition:   api.Condition,
				ThinkTimeMs: clampInt32(api.ThinkTimeMS),
				Ref:         api.Ref,
				RefVersion:  int32(api.RefVersion),
				RefName:     api.RefName,
				RefStale:    api.RefStale,
				RefDeleted:  api.RefDeleted,
			}
			for _, verify := range api.Verify {
				item.Verify = append(item.Verify, &consolepb.CasePreviewVerify{
					Type:              verify.Type,
					Jsonpath:          verify.JSONPath,
					Operator:          verify.Operator,
					Expect:            verify.Expect,
					Description:       verify.Description,
					ContinueOnFailure: verify.ContinueOnFailure,
				})
			}
			for _, extractor := range api.Extractors {
				item.Extractors = append(item.Extractors, &consolepb.CasePreviewExtractor{
					Name:     extractor.Name,
					Type:     extractor.Type,
					Source:   extractor.Source,
					Jsonpath: extractor.JSONPath,
					Regex:    extractor.Regex,
					Header:   extractor.Header,
					Default:  extractor.Default,
				})
			}
			if api.Processors != nil {
				item.Processors = &consolepb.CasePreviewProcessors{
					Pre:  casePreviewProcessorsToPB(api.Processors.Pre),
					Post: casePreviewProcessorsToPB(api.Processors.Post),
				}
			}
			out.Apis = append(out.Apis, item)
		}
	}
	return out
}

func casePreviewProcessorsToPB(items []CasePreviewProcessor) []*consolepb.CasePreviewProcessor {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.CasePreviewProcessor, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.CasePreviewProcessor{
			Name:      item.Name,
			Type:      item.Type,
			OnError:   item.OnError,
			Output:    item.Output,
			Statement: item.Statement,
		})
	}
	return out
}
