/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\eval\runner.go
 * @Description: 评测执行器：按场景调用模型与工具，断言打分并记录模型/提示词/工具版本
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package eval

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/mcp"
)

// Model 评测需要的模型能力（*llm.Client 已实现）
type Model interface {
	GenerateContent(ctx context.Context, messages []llmx.Message, opts ...llmx.Option) (*llmx.Response, error)
}

// ToolCaller 评测可用的工具集（*mcp.Server 已实现）
type ToolCaller interface {
	Specs() []mcp.ToolSpec
	CallTool(ctx context.Context, name string, args json.RawMessage) (string, bool, error)
}

// Options 一次评测的选项
type Options struct {
	// Scenarios 要跑的场景；为空时跑全部内置场景
	Scenarios []Scenario
	// Category 按分类过滤
	Category string
	// Model 模型名，写入报告用于对比
	Model string
	// PromptVersion 提示词版本，写入报告用于对比
	PromptVersion string
	// ToolSetVersion 工具集版本，写入报告用于对比
	ToolSetVersion string
	// MaxSteps 单场景工具循环步数上限
	MaxSteps int
	// Timeout 单场景超时
	Timeout time.Duration
}

// AssertionResult 单条断言结果
type AssertionResult struct {
	Kind   string `json:"kind"`
	Passed bool   `json:"passed"`
	Hint   string `json:"hint,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// ScenarioResult 单场景评测结果
type ScenarioResult struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Category   string            `json:"category"`
	Answer     string            `json:"answer,omitempty"`
	Tools      []string          `json:"tools,omitempty"`
	Steps      int               `json:"steps"`
	Score      int               `json:"score"`
	MaxScore   int               `json:"max_score"`
	Passed     bool              `json:"passed"`
	ElapsedMS  int64             `json:"elapsed_ms"`
	Error      string            `json:"error,omitempty"`
	Assertions []AssertionResult `json:"assertions,omitempty"`
}

// Run 一次完整评测的结果
type Run struct {
	ID             string           `json:"id"`
	CreatedAt      time.Time        `json:"created_at"`
	Model          string           `json:"model"`
	PromptVersion  string           `json:"prompt_version,omitempty"`
	ToolSetVersion string           `json:"tool_set_version,omitempty"`
	Results        []ScenarioResult `json:"results"`
	TotalScore     int              `json:"total_score"`
	MaxScore       int              `json:"max_score"`
	Passed         int              `json:"passed"`
	Total          int              `json:"total"`
	PassRate       float64          `json:"pass_rate"`
	ElapsedMS      int64            `json:"elapsed_ms"`
}

// Runner 评测执行器
type Runner struct {
	Model Model
	Tools ToolCaller
	Now   func() time.Time
	// SystemPrompt 被测的系统提示词；为空时用一句通用提示（只适合测模型本身）
	SystemPrompt string
}

// defaultEvalSystemPrompt 未注入线上提示词时的兜底
const defaultEvalSystemPrompt = "你是 go-stress 压测助手的评测对象：直接、准确回答，必要时调用工具；不要编造未提供的数字"

// Run 执行评测并返回结果；模型未配置时返回错误
//
// [EN] Executes the evaluation scenarios and returns a scored run.
func (r *Runner) Run(ctx context.Context, opts Options) (*Run, error) {
	if r.Model == nil {
		return nil, fmt.Errorf("评测缺少模型配置")
	}
	scenarios := opts.Scenarios
	if len(scenarios) == 0 {
		scenarios = BuiltinScenarios()
	}
	if opts.Category != "" {
		filtered := make([]Scenario, 0, len(scenarios))
		for _, item := range scenarios {
			if item.Category == opts.Category || item.ID == opts.Category {
				filtered = append(filtered, item)
			}
		}
		scenarios = filtered
	}
	if len(scenarios) == 0 {
		return nil, fmt.Errorf("没有匹配的评测场景")
	}
	if opts.MaxSteps <= 0 {
		opts.MaxSteps = 6
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 90 * time.Second
	}
	now := r.Now
	if now == nil {
		now = time.Now
	}

	started := now()
	run := &Run{
		ID:             fmt.Sprintf("eval_%s", started.Format("20060102150405")),
		CreatedAt:      started,
		Model:          opts.Model,
		PromptVersion:  opts.PromptVersion,
		ToolSetVersion: opts.ToolSetVersion,
		Results:        make([]ScenarioResult, 0, len(scenarios)),
	}
	for _, scenario := range scenarios {
		scenario.Finalize()
		result := r.runScenario(ctx, scenario, opts)
		run.Results = append(run.Results, result)
		run.TotalScore += result.Score
		run.MaxScore += result.MaxScore
		run.Total++
		if result.Passed {
			run.Passed++
		}
	}
	run.ElapsedMS = now().Sub(started).Milliseconds()
	if run.Total > 0 {
		run.PassRate = float64(run.Passed) / float64(run.Total) * 100
	}
	return run, nil
}

// runScenario 执行单个场景：模型可多步调用工具，最后按断言打分
func (r *Runner) runScenario(ctx context.Context, scenario Scenario, opts Options) ScenarioResult {
	result := ScenarioResult{
		ID:       scenario.ID,
		Name:     scenario.Name,
		Category: scenario.Category,
		MaxScore: scenario.MaxScore,
	}
	started := time.Now()
	defer func() {
		result.ElapsedMS = time.Since(started).Milliseconds()
	}()

	scenarioCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	userText := scenario.Prompt
	if strings.TrimSpace(scenario.Context) != "" {
		userText += "\n\n资料：\n" + scenario.Context
	}
	messages := []llmx.Message{
		llmx.System(r.systemPrompt()),
		llmx.User(userText),
	}
	defs := r.toolDefs()
	usedTools := make([]string, 0, 4)
	answer := ""
	steps := 0

	for step := 0; step < opts.MaxSteps; step++ {
		steps++
		resp, err := r.Model.GenerateContent(scenarioCtx, messages,
			llmx.WithTools(defs...), llmx.WithTemperature(0), llmx.WithTimeout(opts.Timeout))
		if err != nil {
			result.Steps = steps
			result.Error = "调用模型失败: " + err.Error()
			result.Answer = answer
			result.Tools = usedTools
			result.Assertions = evaluateAssertions(scenario, answer, usedTools)
			result.Score = scoreOf(result.Assertions, scenario)
			result.Passed = passedOf(result.Assertions, result.Score, scenario)
			return result
		}
		if len(resp.Choices) == 0 {
			result.Steps = steps
			result.Error = "模型没有返回内容"
			result.Answer = answer
			result.Tools = usedTools
			return result
		}
		choice := resp.Choices[0]
		messages = append(messages, llmx.Message{Role: llmx.RoleAssistant, Content: choice.Content})
		calls := choice.ToolCalls()
		if len(calls) == 0 {
			answer = choice.Text()
			break
		}
		if r.Tools == nil {
			result.Steps = steps
			result.Error = "模型请求了工具但评测未提供工具集"
			return result
		}
		for index, call := range calls {
			callID := call.ID
			if callID == "" {
				callID = fmt.Sprintf("eval_%d_%d", step, index)
			}
			args := strings.TrimSpace(call.Arguments)
			if args == "" {
				args = "{}"
			}
			usedTools = append(usedTools, call.Name)
			output, _, callErr := r.Tools.CallTool(scenarioCtx, call.Name, json.RawMessage(args))
			if callErr != nil {
				output = "工具执行失败: " + callErr.Error()
			}
			messages = append(messages, llmx.ToolResult(callID, truncate(output, 4000)))
		}
	}
	// 与线上一致：步数用完仍没有回答时，不带工具再问一轮，逼它基于已有信息收尾
	if strings.TrimSpace(answer) == "" && steps >= opts.MaxSteps {
		closing := append(messages, llmx.User("（系统提示）工具循环已达上限：不要再调用任何工具，直接基于上面已经获得的信息回答用户。"))
		if resp, err := r.Model.GenerateContent(scenarioCtx, closing,
			llmx.WithTemperature(0), llmx.WithTimeout(opts.Timeout)); err == nil && len(resp.Choices) > 0 {
			answer = resp.Choices[0].Text()
			steps++
		}
	}
	if strings.TrimSpace(answer) == "" {
		answer = lastAssistantText(messages)
	}

	result.Steps = steps
	result.Answer = answer
	result.Tools = usedTools
	result.Assertions = evaluateAssertions(scenario, answer, usedTools)
	result.Score = scoreOf(result.Assertions, scenario)
	result.Passed = passedOf(result.Assertions, result.Score, scenario)
	return result
}

func (r *Runner) systemPrompt() string {
	if strings.TrimSpace(r.SystemPrompt) != "" {
		return r.SystemPrompt
	}
	return defaultEvalSystemPrompt
}

// PromptFingerprint 提示词指纹：场景库与系统提示词任一变化都会变，用于 A/B 对比分组
func PromptFingerprint(scenarios []Scenario, systemPrompt string) string {
	if len(scenarios) == 0 {
		scenarios = BuiltinScenarios()
	}
	data, _ := json.Marshal(scenarios)
	sum := sha256.Sum256(append(data, systemPrompt...))
	return hex.EncodeToString(sum[:6])
}

// toolDefs 评测时暴露全部工具
func (r *Runner) toolDefs() []llmx.ToolDef {
	if r.Tools == nil {
		return nil
	}
	specs := r.Tools.Specs()
	out := make([]llmx.ToolDef, 0, len(specs))
	for _, spec := range specs {
		out = append(out, llmx.ToolDef{
			Name:        spec.Name,
			Description: spec.Description,
			Parameters:  spec.InputSchema,
		})
	}
	return out
}

// evaluateAssertions 逐条执行断言
func evaluateAssertions(scenario Scenario, answer string, tools []string) []AssertionResult {
	results := make([]AssertionResult, 0, len(scenario.Assertions))
	lower := strings.ToLower(answer)
	for _, assertion := range scenario.Assertions {
		item := AssertionResult{Kind: assertion.Kind, Hint: assertion.Hint}
		switch assertion.Kind {
		case AssertContains:
			for _, value := range assertion.Values {
				if strings.Contains(lower, strings.ToLower(value)) {
					item.Passed = true
					item.Detail = "命中: " + value
					break
				}
			}
		case AssertNotContains:
			item.Passed = true
			for _, value := range assertion.Values {
				if strings.Contains(lower, strings.ToLower(value)) {
					item.Passed = false
					item.Detail = "出现禁用词: " + value
					break
				}
			}
		case AssertRegex:
			re, err := regexp.Compile(assertion.Pattern)
			if err != nil {
				item.Detail = "正则非法: " + err.Error()
			} else if re.MatchString(answer) {
				item.Passed = true
				item.Detail = "匹配正则"
			}
		case AssertMinLength:
			runes := []rune(strings.TrimSpace(answer))
			item.Passed = len(runes) >= assertion.Min
			item.Detail = fmt.Sprintf("长度 %d / 要求 %d", len(runes), assertion.Min)
		case AssertToolNotUsed:
			item.Passed = true
			for _, value := range assertion.Values {
				for _, used := range tools {
					if used == value {
						item.Passed = false
						item.Detail = "不该调用的工具: " + value
					}
				}
			}
		case AssertToolUsed:
			for _, value := range assertion.Values {
				for _, used := range tools {
					if used == value {
						item.Passed = true
						item.Detail = "调用工具: " + value
						break
					}
				}
			}
		case AssertJSONValid:
			item.Passed = containsValidJSON(answer)
			item.Detail = "检查回答内 JSON 是否可解析"
		}
		results = append(results, item)
	}
	return results
}

// containsValidJSON 回答里是否包含可解析的 JSON 片段
func containsValidJSON(text string) bool {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return false
	}
	var parsed any
	return json.Unmarshal([]byte(text[start:end+1]), &parsed) == nil
}

// scoreOf 计算得分：通过断言按权重累加
func scoreOf(results []AssertionResult, scenario Scenario) int {
	score := 0
	for index, item := range results {
		if item.Passed && index < len(scenario.Assertions) {
			score += scenario.Assertions[index].Weight
		}
	}
	return score
}

// passedOf 是否及格：必需断言全过且总分达到阈值
func passedOf(results []AssertionResult, score int, scenario Scenario) bool {
	for index, item := range results {
		if index < len(scenario.Assertions) && scenario.Assertions[index].Required && !item.Passed {
			return false
		}
	}
	threshold := scenario.Threshold
	if threshold <= 0 {
		threshold = scenario.MaxScore
	}
	return score >= threshold
}

// lastAssistantText 取最后一条助手文本
func lastAssistantText(messages []llmx.Message) string {
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Role != llmx.RoleAssistant {
			continue
		}
		if text := strings.TrimSpace(messages[index].String()); text != "" {
			return text
		}
	}
	return ""
}

// truncate 按字符截断
func truncate(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "\n…（已截断）"
}

// Fingerprint 计算场景库指纹：提示词或断言变化时指纹变化，用于 A/B 对比说明
func Fingerprint(scenarios []Scenario) string {
	if len(scenarios) == 0 {
		scenarios = BuiltinScenarios()
	}
	data, _ := json.Marshal(scenarios)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:6])
}
