/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:30:00
 * @FilePath: \go-stress\assistant\agent\runner.go
 * @Description: 子 agent 执行器：独立工具循环 + 全局并发上限 + 结果回填父会话
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/mcp"
)

const (
	// defaultConcurrency 同时运行的子 agent 上限
	defaultConcurrency = 3
	// defaultMaxSteps 角色未指定步数时的兜底
	defaultMaxSteps = 14
	// compressTimeout 压缩上下文续跑时的模型调用超时
	compressTimeout = 30 * time.Second
	// defaultTimeout 单次子任务超时
	defaultTimeout = 3 * time.Minute
	// maxTimeout 单次子任务超时硬上限，角色配置不能突破
	maxTimeout = 10 * time.Minute
	// maxToolOutput 回传给子 agent 模型的工具结果上限
	maxToolOutput = 8000
	// taskToolName 子 agent 不能再派生，避免无限递归
	taskToolName = "task"
)

// Model 子 agent 需要的模型能力（*llm.Client 已实现）
type Model interface {
	GenerateContent(ctx context.Context, messages []llmx.Message, opts ...llmx.Option) (*llmx.Response, error)
}

// ToolCaller 子 agent 可用的工具集（*mcp.Server 已实现）
type ToolCaller interface {
	Specs() []mcp.ToolSpec
	CallTool(ctx context.Context, name string, args json.RawMessage) (string, bool, error)
}

// TraceEvent 子 agent 的过程事件：开始、每步模型决策、每次工具调用、结束
//
// 这里不依赖 assistant 包：由调用方决定怎么外发（SSE / 日志 / 丢弃）
type TraceEvent struct {
	// Seq 事件序号，前端拿它当列表 key
	Seq int
	// AgentID 子 agent 实例 ID，父会话据此把步骤挂到对应卡片
	AgentID string
	// Role 角色名
	Role string
	// Kind 事件类型：start / model / tool / end
	Kind string
	// Status 步骤状态：start / end；start/end 事件为空
	Status string
	// Step 第几步模型决策
	Step int
	// Tool 工具名，Kind=tool 时有值
	Tool string
	// Detail 任务描述、参数摘要或最终结论
	Detail string
	// OK 步骤是否成功，Kind=tool / end 时有意义
	OK bool
	// Err 失败原因
	Err string
	// ElapsedMS 步骤耗时
	ElapsedMS int64
	// Steps / ToolCalls 总步数与总工具调用数，仅 end 事件带
	Steps     int
	ToolCalls int
}

// Request 一次子任务
type Request struct {
	Role    Role
	Task    string
	Context string
	Model   Model
	Tools   ToolCaller
	// AgentID 实例 ID，会原样带回 TraceEvent
	AgentID string
	// Trace 过程回调；为 nil 时静默执行
	Trace func(TraceEvent)
	// MaxSteps 覆盖角色默认步数
	MaxSteps int
	Timeout  time.Duration
}

// Result 子任务结果，会作为 task 工具的返回值回填父会话
type Result struct {
	Role      string `json:"role"`
	Answer    string `json:"answer"`
	Steps     int    `json:"steps"`
	ToolCalls int    `json:"tool_calls"`
	ElapsedMS int64  `json:"elapsed_ms"`
	Tokens    int    `json:"tokens,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Runner 子 agent 执行器；sem 限制同时运行的数量
type Runner struct {
	sem chan struct{}
}

// NewRunner 创建执行器；concurrency<=0 时用默认值
func NewRunner(concurrency int) *Runner {
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}
	return &Runner{sem: make(chan struct{}, concurrency)}
}

// Run 执行一个子任务；超时、步数上限与并发都在这里兜底
func (r *Runner) Run(ctx context.Context, req Request) (result Result) {
	result = Result{Role: req.Role.Name}
	started := time.Now()
	seq := 0
	trace := func(event TraceEvent) {
		if req.Trace == nil {
			return
		}
		seq++
		event.Seq = seq
		event.AgentID = req.AgentID
		event.Role = req.Role.Name
		req.Trace(event)
	}
	// 结束事件统一在这里补：无论正常返回、报错还是超时，前端都能收到收尾
	defer func() {
		if result.ElapsedMS == 0 {
			result.ElapsedMS = time.Since(started).Milliseconds()
		}
		trace(TraceEvent{
			Kind:      "end",
			Detail:    result.Answer,
			Err:       result.Error,
			OK:        result.Error == "",
			Steps:     result.Steps,
			ToolCalls: result.ToolCalls,
			ElapsedMS: result.ElapsedMS,
		})
	}()

	if strings.TrimSpace(req.Task) == "" {
		result.Error = "task 不能为空"
		return result
	}
	if req.Model == nil || req.Tools == nil {
		result.Error = "子 agent 缺少模型或工具"
		return result
	}

	select {
	case r.sem <- struct{}{}:
		defer func() { <-r.sem }()
	case <-ctx.Done():
		result.Error = "等待子 agent 并发槽位时被取消"
		return result
	}

	maxSteps := req.MaxSteps
	if maxSteps <= 0 {
		maxSteps = req.Role.MaxSteps
	}
	if maxSteps <= 0 {
		maxSteps = defaultMaxSteps
	}
	timeout := req.Timeout
	if timeout <= 0 && req.Role.TimeoutSeconds > 0 {
		timeout = time.Duration(req.Role.TimeoutSeconds) * time.Second
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if timeout > maxTimeout {
		timeout = maxTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	messages := []llmx.Message{llmx.System(req.Role.SystemPrompt)}
	userText := "任务：\n" + strings.TrimSpace(req.Task)
	if contextText := strings.TrimSpace(req.Context); contextText != "" {
		userText += "\n\n已知上下文：\n" + contextText
	}
	messages = append(messages, llmx.User(userText))

	const (
		// extendSteps 一轮预算用完后，压缩上下文再续的步数
		extendSteps = 8
		// maxExtensions 最多续几轮：防止模型用工具无限磨下去
		maxExtensions = 2
		// maxTotalSteps 总步数硬上限，含续跑
		maxTotalSteps = 32
		// minRemainForExtend 剩余时间不足就不再续，先把结论交出来
		minRemainForExtend = 25 * time.Second
	)

	defs := toolDefs(req.Tools.Specs(), req.Role.Tools)
	trace(TraceEvent{Kind: "start", Detail: strings.TrimSpace(req.Task)})

	step := 0
	budget := maxSteps
	extensions := 0
	tokens := 0
	for {
		for step < budget {
			step++
			modelStarted := time.Now()
			resp, err := req.Model.GenerateContent(runCtx, messages,
				llmx.WithTools(defs...), llmx.WithTemperature(0.2), llmx.WithTimeout(timeout))
			if err != nil {
				result.Steps = step - 1
				result.Tokens = tokens
				result.ElapsedMS = time.Since(started).Milliseconds()
				result.Error = "子 agent 调用模型失败: " + err.Error()
				return result
			}
			if len(resp.Choices) == 0 {
				result.Steps = step
				result.Tokens = tokens
				result.ElapsedMS = time.Since(started).Milliseconds()
				result.Error = "子 agent 模型没有返回内容"
				return result
			}
			tokens += resp.Usage.TotalTokens
			if req.Role.TokenBudget > 0 && tokens > req.Role.TokenBudget {
				result.Steps = step
				result.Tokens = tokens
				result.ElapsedMS = time.Since(started).Milliseconds()
				result.Error = fmt.Sprintf("子 agent token 预算超限（%d/%d）", tokens, req.Role.TokenBudget)
				return result
			}

			choice := resp.Choices[0]
			messages = append(messages, llmx.Message{Role: llmx.RoleAssistant, Content: choice.Content})
			calls := choice.ToolCalls()
			if len(calls) == 0 {
				result.Answer = choice.Text()
				result.Steps = step
				result.Tokens = tokens
				result.ElapsedMS = time.Since(started).Milliseconds()
				return result
			}
			// 只记录「要调工具」的决策步；最后给出结论那步由结束事件代表
			trace(TraceEvent{
				Kind:      "model",
				Status:    "end",
				Step:      step,
				ElapsedMS: time.Since(modelStarted).Milliseconds(),
			})

			for index, call := range calls {
				callID := call.ID
				if callID == "" {
					callID = fmt.Sprintf("sub_%d_%d", step, index)
				}
				arguments := strings.TrimSpace(call.Arguments)
				if arguments == "" {
					arguments = "{}"
				}
				result.ToolCalls++
				trace(TraceEvent{
					Kind:   "tool",
					Status: "start",
					Step:   step,
					Tool:   call.Name,
					Detail: traceDetail(arguments),
				})

				toolStarted := time.Now()
				output, _, callErr := req.Tools.CallTool(runCtx, call.Name, json.RawMessage(arguments))
				failed := callErr != nil
				if failed {
					output = callErr.Error()
				}
				trace(TraceEvent{
					Kind:      "tool",
					Status:    "end",
					Step:      step,
					Tool:      call.Name,
					OK:        !failed,
					Err:       errorText(callErr),
					ElapsedMS: time.Since(toolStarted).Milliseconds(),
				})
				if strings.TrimSpace(output) == "" {
					output = "（无输出）"
				}
				messages = append(messages, llmx.ToolResult(callID, truncate(output, maxToolOutput)))
			}
		}

		// 本轮预算用完：还有时间与轮次就把上下文压成进展说明，换一份干净上下文接着干，
		// 既不丢已完成的活，也不让历史越滚越大
		if extensions >= maxExtensions || step >= maxTotalSteps || !hasTimeLeft(runCtx, minRemainForExtend) {
			break
		}
		brief := compressProgress(runCtx, req.Model, messages, req.Task)
		if brief == "" {
			break
		}
		extensions++
		messages = []llmx.Message{
			llmx.System(req.Role.SystemPrompt),
			llmx.User("任务：\n" + strings.TrimSpace(req.Task) + "\n\n已有进展（压缩后）：\n" + brief +
				"\n\n接着做没完成的部分：不要重复已完成的工作，优先补齐缺口并尽快给出结论"),
		}
		budget = step + extendSteps
	}

	result.Steps = step
	result.Tokens = tokens
	result.ElapsedMS = time.Since(started).Milliseconds()
	result.Answer = choiceText(messages)

	// 确实跑到硬上限：再给一次不带工具的收尾机会，
	// 让它按已有信息给出「已完成/未完成/建议」，而不是甩一句不完整就结束
	messages = append(messages, llmx.User(
		"步数已用完，不要再请求工具请基于已经拿到的信息直接收尾："+
			"已完成什么、关键发现（带文件路径或证据）、还差什么、下一步建议"))
	summaryTimeout := 45 * time.Second
	summaryCtx, summaryCancel := context.WithTimeout(runCtx, summaryTimeout)
	defer summaryCancel()
	summary, summaryErr := req.Model.GenerateContent(summaryCtx, messages,
		llmx.WithTemperature(0.2), llmx.WithTimeout(summaryTimeout))
	if summaryErr == nil && len(summary.Choices) > 0 {
		result.Tokens = tokens + summary.Usage.TotalTokens
		if text := strings.TrimSpace(summary.Choices[0].Text()); text != "" {
			result.Answer = text
			return result
		}
	}
	result.Error = fmt.Sprintf("达到 %d 步上限，结论可能不完整", step)
	return result
}

// hasTimeLeft 剩余时间是否够再来一轮
func hasTimeLeft(ctx context.Context, need time.Duration) bool {
	deadline, ok := ctx.Deadline()
	if !ok {
		return true
	}
	return time.Until(deadline) > need
}

// compressProgress 把已有对话压成简短进展说明；失败或空结果返回空串
//
// 只保留「做过什么、发现了什么、还差什么」，避免续跑时把整段历史再喂一遍
func compressProgress(ctx context.Context, model Model, messages []llmx.Message, task string) string {
	compressCtx, cancel := context.WithTimeout(ctx, compressTimeout)
	defer cancel()

	prompt := []llmx.Message{
		llmx.System("你是上下文压缩器把给定的子任务对话压成不超过 1200 字的进展说明，" +
			"保留：已完成动作、关键结论与证据（文件:行号或命令输出要点）、仍未完成的事项、下一步最该做什么" +
			"不要编造没出现过的结论"),
		llmx.User("子任务：\n" + strings.TrimSpace(task) + "\n\n对话记录：\n" + flattenMessages(messages)),
	}
	resp, err := model.GenerateContent(compressCtx, prompt,
		llmx.WithTemperature(0.1), llmx.WithTimeout(compressTimeout))
	if err != nil || len(resp.Choices) == 0 {
		return ""
	}
	return strings.TrimSpace(resp.Choices[0].Text())
}

// flattenMessages 把消息压成纯文本；工具参数与结果做截断，控制压缩请求体积
func flattenMessages(messages []llmx.Message) string {
	var builder strings.Builder
	for _, message := range messages {
		for _, part := range message.Content {
			switch value := part.(type) {
			case llmx.TextPart:
				builder.WriteString(truncate(value.Text, 1500))
				builder.WriteString("\n")
			case llmx.ToolCallPart:
				fmt.Fprintf(&builder, "调用 %s %s\n", value.Name, truncate(value.Arguments, 300))
			case llmx.ToolResultPart:
				fmt.Fprintf(&builder, "结果 %s\n", truncate(value.Result, 800))
			}
		}
	}
	return truncate(builder.String(), 12000)
}

// toolDefs 按角色白名单过滤工具定义，并排除 task 自身防递归
func toolDefs(specs []mcp.ToolSpec, allowed []string) []llmx.ToolDef {
	var filter map[string]bool
	if len(allowed) > 0 {
		filter = make(map[string]bool, len(allowed))
		for _, name := range allowed {
			filter[name] = true
		}
	}

	out := make([]llmx.ToolDef, 0, len(specs))
	for _, spec := range specs {
		if spec.Name == taskToolName {
			continue
		}
		if filter != nil && !filter[spec.Name] {
			continue
		}
		out = append(out, llmx.ToolDef{
			Name:        spec.Name,
			Description: spec.Description,
			Parameters:  spec.InputSchema,
		})
	}
	return out
}

// choiceText 取最后一条 assistant 文本，用于步数耗尽时的兜底结论
func choiceText(messages []llmx.Message) string {
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if message.Role != llmx.RoleAssistant {
			continue
		}
		if text := strings.TrimSpace(message.String()); text != "" {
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

// errorText 把错误转成一句话，nil 时返回空串
func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// traceDetail 工具参数摘要：压成一行并截断，时间线里只展示一行
func traceDetail(arguments string) string {
	compact := strings.Join(strings.Fields(arguments), " ")
	runes := []rune(compact)
	if len(runes) <= 160 {
		return compact
	}
	return string(runes[:160]) + "…"
}
