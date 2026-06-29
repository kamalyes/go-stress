/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:00:00
 * @FilePath: \go-stress\internal\assistant\session_run.go
 * @Description: 一轮对话的执行：工具调用循环、收尾与并行判定
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/assistant/skill"
	"github.com/kamalyes/go-stress/internal/infra/metrics"
)

// RunSession 运行一轮会话（不带技能），终端 chat 走这条
func (s *Service) RunSession(ctx context.Context, turns []Turn, emit func(Event)) error {
	return s.runSession(ctx, turns, "", emit)
}

// RunSessionWithSkill 带内置技能运行：技能规则会追加进系统提示词
func (s *Service) RunSessionWithSkill(ctx context.Context, turns []Turn, skillName string, emit func(Event)) error {
	return s.runSession(ctx, turns, skillName, emit)
}

func (s *Service) runSession(ctx context.Context, turns []Turn, skillName string, emit func(Event)) error {
	settings, model := s.snapshot()
	if model == nil {
		return fmt.Errorf("模型未配置")
	}
	// 工具执行时可能需要人工授权，把本轮 emit 带进 context
	ctx = withEmit(ctx, emit)
	// 用户原话进 context：审批前的可执行门禁据此判断「用户是否明确要求 push / 强推 / 删 CI」
	ctx = withUserRequest(ctx, lastUserInput(turns))

	prompt := buildSystemPromptForLanguage(s.toolNames(), s.tools.RunsDir(), s.now(), s.clusterContext(ctx), settings.Language)
	// 内置门禁默认生效：把通用约束固化进每轮提示词
	prompt += "\n\n" + gateBlock() + "\n"
	// 用户没指定技能时按提问自动选一个：省掉「先 /技能 再提问」这一步
	if strings.TrimSpace(skillName) == "" {
		if matched, ok := s.skills.Match(lastUserInput(turns)); ok {
			skillName = matched.Name
			emit(Event{Type: "meta", Skill: matched.Name, SkillAuto: true})
		}
	}
	// 技能规则按需注入：只有选中时才占 token；声明了沙箱的技能同时进入沙箱上下文
	if sk, ok := s.skills.Find(skillName); ok {
		ctx = skill.WithActive(ctx, sk)
		if block := sk.PromptBlock(); block != "" {
			prompt += "\n\n" + block + "\n"
		}
		if sk.Sandbox != nil {
			emit(Event{Type: "sandbox", Skill: sk.Name, Sandbox: sk.Sandbox})
		}
	}
	// 长期记忆按相关性召回；检索失败就当作没有记忆，不阻塞对话
	if block := s.recallBlock(ctx, recallQuery(turns)); block != "" {
		prompt += "\n\n" + block + "\n"
	}
	// 知识库按相关性召回：团队文档优先于模型臆测，回答里要求标注来源
	if block := s.knowledgeBlock(ctx, recallQuery(turns)); block != "" {
		prompt += "\n\n" + block + "\n"
	}
	// 资源库按相关性召回：模板、样例与排查清单直接可用，引用时标注 [资源:路径]
	if block := s.resourceBlock(recallQuery(turns)); block != "" {
		prompt += "\n\n" + block + "\n"
	}
	// 未完成任务检查点：新会话自动续接上次进度
	if block := s.checkpointBlock(ctx); block != "" {
		prompt += "\n\n" + block + "\n"
	}

	// 只读意图直出：命中规则就跳过「模型选工具」这一步，
	// 先给确定结果，再决定要不要模型补一句结论
	if settings.DirectRoute {
		if route, ok := matchDirectRoute(lastUserInput(turns)); ok {
			return s.runDirect(ctx, settings, model, prompt, turns, route, emit)
		}
	}

	messages, err := s.buildMessages(ctx, settings, model, prompt, turns)
	if err != nil {
		return err
	}
	// 历史被压缩时下发分层状态：前端据此展示「摘要 + 原文」的上下文占用
	if info := s.contextInfo(ctx, turns); info.CompactedTurns > 0 {
		emit(Event{Type: "context", Context: &info})
	}

	defs := make([]llmx.ToolDef, 0, 24)
	// 工具路由裁剪：按当前意图与技能选择子集，工具不多时保持全量
	specs := s.tools.Specs()
	allNames := make([]string, 0, len(specs))
	for _, spec := range specs {
		allNames = append(allNames, spec.Name)
	}
	var skillTools []string
	if active, ok := skill.ActiveFromContext(ctx); ok {
		skillTools = active.Tools
	}
	selected := s.toolRouter.Select(allNames, lastUserInput(turns), skillTools, toolSubsetLimit)
	selectedSet := make(map[string]bool, len(selected))
	for _, name := range selected {
		selectedSet[name] = true
	}
	for _, spec := range specs {
		if !selectedSet[spec.Name] {
			continue
		}
		defs = append(defs, llmx.ToolDef{
			Name:        spec.Name,
			Description: spec.Description,
			Parameters:  spec.InputSchema,
		})
	}
	// 子 agent：模型可用 task 把独立子任务派出去，避免主线被细节拖长
	if s.agents != nil {
		defs = append(defs, s.taskToolDef())
	}

	var totalUsage Usage
	totalCalls := 0
	steps := settings.MaxSteps
	if steps <= 0 {
		steps = 8
	}

	stepStarted := time.Now()
	for step := 0; step < steps; step++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		// 轮数放宽后要防呆：总时长兜底，避免一轮会话无限试探
		if time.Since(stepStarted) > maxSessionDuration {
			emit(Event{Type: "error", Message: "本轮会话超过 15 分钟，已停止；可以继续追问或缩小范围"})
			return nil
		}

		// 中途插话：用户在这一轮跑着时补的要求，下一步之前并进上下文
		for _, text := range steerFromContext(ctx) {
			messages = append(messages, buildUserMessage(text, nil))
			emit(Event{Type: "steer", Message: text})
		}

		modelStarted := time.Now()
		resp, err := model.StreamGenerateContent(ctx, messages, func(chunk *llmx.Chunk) error {
			if chunk.Content != "" {
				emit(Event{Type: "text", Delta: chunk.Content})
			}
			if chunk.Reasoning != "" {
				emit(Event{Type: "reasoning", Delta: chunk.Reasoning})
			}
			return nil
		}, llmx.WithTools(defs...), llmx.WithTemperature(0.3), llmx.WithTimeout(settings.Timeout))
		observeModelCall(settings, modelStarted, resp, err)
		if err != nil {
			return err
		}
		if len(resp.Choices) == 0 {
			return fmt.Errorf("模型没有返回内容")
		}

		choice := resp.Choices[0]
		totalUsage.PromptTokens += resp.Usage.PromptTokens
		totalUsage.CompletionTokens += resp.Usage.CompletionTokens
		totalUsage.TotalTokens += resp.Usage.TotalTokens
		// 单轮预算：超过上限立刻收口，不再继续下一轮工具调用
		if settings.SessionTokenLimit > 0 && totalUsage.TotalTokens > settings.SessionTokenLimit {
			emit(Event{Type: "error", Message: fmt.Sprintf(
				"本轮 token 用量超过上限（%d/%d），已停止", totalUsage.TotalTokens, settings.SessionTokenLimit)})
			emit(Event{Type: "done", Answer: choice.Text(), Model: settings.Model,
				Steps: step + 1, ToolCalls: totalCalls, Usage: &totalUsage})
			return nil
		}
		messages = append(messages, llmx.Message{Role: llmx.RoleAssistant, Content: choice.Content})

		calls := choice.ToolCalls()
		if len(calls) == 0 {
			usage := totalUsage
			emit(Event{
				Type:      "done",
				Answer:    choice.Text(),
				Model:     settings.Model,
				Steps:     step + 1,
				ToolCalls: totalCalls,
				Usage:     &usage,
			})
			return nil
		}

		// 一轮里的工具调用：多个 task 并发跑（子 agent 本就是为并行准备的），其余保持串行
		prepared := make([]pendingCall, 0, len(calls))
		for _, call := range calls {
			if settings.MaxToolCalls > 0 && totalCalls >= settings.MaxToolCalls {
				// 本轮模型发起的调用都要有结果，否则下一次请求的消息序列不合法
				for _, pending := range calls {
					messages = append(messages, llmx.ToolResult(pending.ID, "未执行：本轮工具调用次数已达上限"))
				}
				return s.concludeWithoutTools(ctx, model, settings, messages, emit, step+1, totalCalls, &totalUsage,
					fmt.Sprintf("工具调用已达 %d 次上限（GO_STRESS_LLM_MAX_TOOL_CALLS 可调）", settings.MaxToolCalls))
			}
			totalCalls++

			id := call.ID
			if id == "" {
				id = fmt.Sprintf("call_%d", s.toolSeq.Add(1))
			}
			arguments := strings.TrimSpace(call.Arguments)
			if arguments == "" {
				arguments = "{}"
			}
			prepared = append(prepared, pendingCall{id: id, name: call.Name, arguments: arguments})
		}

		if parallelTasks(prepared) {
			results := make([]toolCallResult, len(prepared))
			var wg sync.WaitGroup
			var emitMu sync.Mutex
			guarded := func(event Event) {
				emitMu.Lock()
				defer emitMu.Unlock()
				emit(event)
			}
			for index, item := range prepared {
				wg.Add(1)
				go func(index int, item pendingCall) {
					defer wg.Done()
					guarded(Event{Type: "tool_start", ID: item.id, Name: item.name, Arguments: item.arguments})
					started := time.Now()
					content, isErr, callErr := s.callTool(ctx, item.id, item.name, item.arguments)
					results[index] = s.collectToolResult(item.id, item.name, content, isErr, callErr,
						time.Since(started).Milliseconds())
					guarded(results[index].event)
				}(index, item)
			}
			wg.Wait()
			// 回填给模型时按模型给出的调用顺序排，避免结果与 tool_call_id 错位
			for _, result := range results {
				messages = append(messages, result.message)
			}
			continue
		}

		for _, item := range prepared {
			emit(Event{Type: "tool_start", ID: item.id, Name: item.name, Arguments: item.arguments})
			started := time.Now()
			content, isErr, callErr := s.callTool(ctx, item.id, item.name, item.arguments)
			result := s.collectToolResult(item.id, item.name, content, isErr, callErr,
				time.Since(started).Milliseconds())
			emit(result.event)
			messages = append(messages, result.message)
		}
	}

	return s.concludeWithoutTools(ctx, model, settings, messages, emit, steps, totalCalls, &totalUsage,
		fmt.Sprintf("工具循环已达 %d 轮上限", steps))
}

// concludeTimeout 预算用完后收尾回答的超时：只是总结已有信息，不该比一轮正常回答更久
const concludeTimeout = 90 * time.Second

// concludeWithoutTools 工具预算用完时让模型不带工具再答一轮
//
// 以前只发一条「达到上限」的错误，用户看到的是查了一堆资料却没有结论；
// 现在明确告诉模型不能再调工具，基于已拿到的信息给结论，信息不全就说清缺什么、下一步做什么
func (s *Service) concludeWithoutTools(ctx context.Context, model llmx.Model, settings Settings, messages []llmx.Message,
	emit func(Event), steps, toolCalls int, usage *Usage, reason string) error {
	emit(Event{Type: "meta", Message: reason + "，基于已获得的信息直接给出结论"})
	messages = append(messages, llmx.User("（系统提示）"+reason+"：不要再调用任何工具，"+
		"直接基于上面已经获得的信息回答用户；信息不全时说明还缺什么、建议的下一步是什么。"))
	timeout := settings.Timeout
	if timeout <= 0 || timeout > concludeTimeout {
		timeout = concludeTimeout
	}
	resp, err := model.StreamGenerateContent(ctx, messages, func(chunk *llmx.Chunk) error {
		if chunk.Content != "" {
			emit(Event{Type: "text", Delta: chunk.Content})
		}
		return nil
	}, llmx.WithTemperature(0.3), llmx.WithTimeout(timeout))
	if err != nil {
		emit(Event{Type: "error", Message: reason + "，收尾回答失败：" + err.Error()})
		return nil
	}
	answer := ""
	if resp != nil {
		usage.PromptTokens += resp.Usage.PromptTokens
		usage.CompletionTokens += resp.Usage.CompletionTokens
		usage.TotalTokens += resp.Usage.TotalTokens
		if len(resp.Choices) > 0 {
			answer = resp.Choices[0].Text()
		}
	}
	final := *usage
	emit(Event{Type: "done", Answer: answer, Model: settings.Model, Steps: steps + 1, ToolCalls: toolCalls, Usage: &final})
	return nil
}

// pendingCall 本轮待执行的一条工具调用：ID 在派发前就定好，并发时也不会串号
type pendingCall struct {
	id        string
	name      string
	arguments string
}

// toolCallResult 一条工具调用的两种表示：推给前端的事件与回填给模型的消息
type toolCallResult struct {
	event   Event
	message llmx.Message
}

// parallelTasks 只有整轮都是 task 时才并发：其他工具可能互相影响（改文件、跑命令）
func parallelTasks(calls []pendingCall) bool {
	if len(calls) < 2 {
		return false
	}
	for _, call := range calls {
		if call.name != taskToolName {
			return false
		}
	}
	return true
}

// collectToolResult 统一做空输出兜底与两档截断，串行/并发两条路径共用
func (s *Service) collectToolResult(
	id, name, content string,
	isErr bool,
	callErr error,
	elapsed int64,
) toolCallResult {
	ok := !isErr && callErr == nil
	if callErr != nil {
		content = callErr.Error()
	}
	if strings.TrimSpace(content) == "" {
		content = "（无输出）"
	}

	// 记录工具调用结果，供路由权重与工具裁剪使用
	s.toolRouter.Record(name, ok, elapsed)
	var metricErr error
	if callErr != nil {
		metricErr = callErr
	} else if isErr {
		metricErr = fmt.Errorf("工具返回错误")
	}
	metrics.DefaultRegistry().RecordToolCall(name, time.Duration(elapsed)*time.Millisecond, metricErr)
	forClient, clientTruncated := truncateRunes(content, maxToolOutputForClient)
	forModel, modelTruncated := truncateRunes(content, maxToolOutputForModel)
	if modelTruncated {
		forModel += "\n（结果过长已截断；完整内容已展示给用户）"
	}
	return toolCallResult{
		event: Event{
			Type:      "tool_end",
			ID:        id,
			Name:      name,
			OK:        &ok,
			Content:   forClient,
			Truncated: clientTruncated,
			ElapsedMS: elapsed,
		},
		message: llmx.ToolResult(id, forModel),
	}
}
