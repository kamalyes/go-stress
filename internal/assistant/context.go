/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:00:00
 * @FilePath: \go-stress\internal\assistant\context.go
 * @Description: 上下文组装：历史摘要、会话引用与直答
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"fmt"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/assistant/llm"
	"github.com/kamalyes/go-stress/internal/assistant/session"
)

// buildMessages 组装发给模型的消息：历史过长时把更早的轮次压成摘要
//
// 上下文按三层装配：Index（索引）→ Summary（摘要）→ Raw（最近原文）；
// 只保留最近 keepRecentTurns 条原文，其余交给 summarize；
// 摘要失败就退化成一句「已省略」，而不是让整个会话失败
func (s *Service) buildMessages(ctx context.Context, settings Settings, model llm.ChatModel, prompt string, turns []Turn) ([]llmx.Message, error) {
	messages := make([]llmx.Message, 0, len(turns)+3)
	messages = append(messages, llmx.System(prompt))
	if referenced := s.referencedSessionBlock(turns); referenced != "" {
		messages = append(messages, llmx.System(referenced))
	}
	// 索引层：把用户意图压成短列表，压缩后仍能看清「这轮对话在做什么」
	if index := buildContextIndex(turns); len(index) > 0 {
		messages = append(messages, llmx.System("【会话索引】\n- "+strings.Join(index, "\n- ")))
	}

	start := 0
	if len(turns) > keepRecentTurns {
		start = len(turns) - keepRecentTurns
		// 上下文即将压缩：先把当前进度落成检查点，后续会话或断线后可续接
		s.saveCompactionCheckpoint(ctx, turns[:start])
		summary := s.summarize(ctx, settings, model, turns[:start])
		if summary == "" {
			summary = s.persistedSummary(ctx, turns[:start])
		}
		if summary != "" {
			messages = append(messages, llmx.System("【更早的对话摘要】\n"+summary))
		} else {
			messages = append(messages, llmx.System(fmt.Sprintf("【更早的 %d 条对话因篇幅已省略】", start)))
		}
	}

	for _, turn := range turns[start:] {
		if turn.Role == string(llmx.RoleAssistant) {
			messages = append(messages, llmx.Assistant(turn.Content))
			continue
		}
		messages = append(messages, buildUserMessage(turn.Content, turn.Images))
	}
	return messages, nil
}

// buildContextIndex 从历史里抽取用户意图索引（最多 8 条、每条 60 字）
//
// 索引只描述「问过什么」，不复述答案：它用于压缩后快速定位上下文，
// 细节仍然由摘要与原文承担
//
// [EN] Extracts a short user-intent index (max 8 lines) used after compaction.
func buildContextIndex(turns []Turn) []string {
	const maxLines = 8
	const maxRunes = 60
	index := make([]string, 0, maxLines)
	for _, turn := range turns {
		if turn.Role == string(llmx.RoleAssistant) {
			continue
		}
		// 条目按 "\n- " 拼成列表，条目内不能有换行
		text := strings.Join(strings.Fields(turn.Content), " ")
		if text == "" {
			continue
		}
		text = truncateRunesText(text, maxRunes)
		index = append(index, text)
		if len(index) >= maxLines {
			break
		}
	}
	return index
}

// contextInfo 汇总当前上下文分层状态，供 SSE 下发
//
// [EN] Summarizes the current context layering for SSE events.
func (s *Service) contextInfo(ctx context.Context, turns []Turn) ContextInfo {
	info := ContextInfo{TotalTurns: len(turns), RawTurns: len(turns)}
	info.Index = buildContextIndex(turns)
	if len(turns) > keepRecentTurns {
		info.CompactedTurns = len(turns) - keepRecentTurns
		info.RawTurns = keepRecentTurns
		if id := sessionIDFromContext(ctx); id != "" {
			if summary := s.sessions.GetSummary(id); summary != nil && summary.Text != "" {
				info.Summarized = true
				info.Summary = summary.Text
				if len(summary.Index) > 0 {
					info.Index = summary.Index
				}
			}
		}
	}
	return info
}

// persistedSummary 读取落盘摘要：模型临时不可用时仍能续接上下文
//
// [EN] Falls back to the persisted summary when the model cannot summarize right now.
func (s *Service) persistedSummary(ctx context.Context, older []Turn) string {
	id := sessionIDFromContext(ctx)
	if id == "" {
		return ""
	}
	summary := s.sessions.GetSummary(id)
	if summary == nil || summary.Text == "" {
		return ""
	}
	if summary.Key != "" && summary.Key != summaryKey(older) {
		return ""
	}
	return summary.Text
}

// sessionRefPattern 输入中的会话引用：@session:<会话 ID>
var sessionRefPattern = regexp.MustCompile(`@session:([0-9a-fA-F]{6,64})`)

// referencedSessionBlock 把 @session 引用的历史会话拼成一段上下文
//
// 只取最近 20 轮、每轮截断：引用会话是为了「接着上次的结论说」，
// 不需要把整段历史原样塞进这一轮的请求
func (s *Service) referencedSessionBlock(turns []Turn) string {
	if s.sessions == nil || len(turns) == 0 {
		return ""
	}
	matches := sessionRefPattern.FindAllStringSubmatch(lastUserTurn(turns).Content, -1)
	if len(matches) == 0 {
		return ""
	}

	var builder strings.Builder
	seen := make(map[string]bool)
	for _, match := range matches {
		id := match[1]
		if seen[id] {
			continue
		}
		seen[id] = true
		sess, err := s.sessions.Get(id)
		if err != nil {
			continue
		}
		fmt.Fprintf(&builder, "【引用会话 %s】%s\n", sess.ID, sess.Title)
		start := 0
		if len(sess.Turns) > 20 {
			start = len(sess.Turns) - 20
		}
		for _, turn := range sess.Turns[start:] {
			role := "用户"
			if turn.Role == "assistant" {
				role = "助手"
			}
			content, _ := truncateRunes(turn.Content, 400)
			fmt.Fprintf(&builder, "%s：%s\n", role, content)
		}
		builder.WriteString("\n")
	}
	return strings.TrimSpace(builder.String())
}

// 缓存很关键：长会话里每一轮都会带上同一段历史，不缓存就变成
// 每轮额外一次模型调用，延迟和成本都翻倍
func (s *Service) summarize(ctx context.Context, settings Settings, model llm.ChatModel, turns []Turn) string {
	if len(turns) == 0 {
		return ""
	}

	key := summaryKey(turns)
	s.summaryMu.Lock()
	if key == s.summaryKey && s.summaryText != "" {
		cached := s.summaryText
		s.summaryMu.Unlock()
		return cached
	}
	s.summaryMu.Unlock()
	// 落盘摘要指纹一致时直接复用：重启后不必重新调模型压缩同一段历史
	if id := sessionIDFromContext(ctx); id != "" {
		if persisted := s.sessions.GetSummary(id); persisted != nil && persisted.Key == key && persisted.Text != "" {
			s.summaryMu.Lock()
			s.summaryKey, s.summaryText = key, persisted.Text
			s.summaryMu.Unlock()
			return persisted.Text
		}
	}

	var transcript strings.Builder
	for _, turn := range turns {
		role := "用户"
		if turn.Role == string(llmx.RoleAssistant) {
			role = "助手"
		}
		content, _ := truncateRunes(turn.Content, 800)
		fmt.Fprintf(&transcript, "%s：%s\n", role, content)
	}

	timeout := settings.Timeout
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	modelStarted := time.Now()
	resp, err := model.StreamGenerateContent(ctx,
		[]llmx.Message{
			llmx.System("把下面的对话压缩成不超过 200 字的中文摘要，保留目标、约束、已确认的结论和未完成事项只输出摘要正文，不要客套话"),
			llmx.User(transcript.String()),
		},
		func(*llmx.Chunk) error { return nil },
		llmx.WithTemperature(0),
		llmx.WithTimeout(timeout),
	)
	observeModelCall(settings, modelStarted, resp, err)
	if err != nil || resp == nil || len(resp.Choices) == 0 {
		return ""
	}
	summary, _ := truncateRunes(strings.TrimSpace(resp.Choices[0].Text()), maxSummaryRunes)
	if summary == "" {
		return ""
	}

	s.summaryMu.Lock()
	s.summaryKey, s.summaryText = key, summary
	s.summaryMu.Unlock()
	// 摘要层落盘：刷新或重启后仍能按同一指纹复用
	if id := sessionIDFromContext(ctx); id != "" {
		if err := s.sessions.SetSummary(id, &session.ContextSummary{
			Key:          key,
			Text:         summary,
			Index:        buildContextIndex(turns),
			CoveredTurns: len(turns),
			UpdatedAt:    s.now(),
		}); err != nil {
			s.log.WarnKV("写入上下文摘要失败", "session_id", id, "error", err)
		}
	}
	return summary
}

// summaryKey 用历史内容算指纹，内容没变就不重新摘要
func summaryKey(turns []Turn) string {
	hash := fnv.New64a()
	for _, turn := range turns {
		_, _ = hash.Write([]byte(turn.Role))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write([]byte(turn.Content))
		_, _ = hash.Write([]byte{0})
	}
	return strconv.FormatUint(hash.Sum64(), 16)
}

// lastUserInput 取最后一条用户输入，供路由匹配
func lastUserInput(turns []Turn) string {
	for index := len(turns) - 1; index >= 0; index-- {
		if turns[index].Role != string(llmx.RoleAssistant) {
			return turns[index].Content
		}
	}
	return ""
}

// runDirect 直出路径：执行工具 → 原样展示结果 → 可选让模型补结论
func (s *Service) runDirect(ctx context.Context, settings Settings, model llm.ChatModel, prompt string, turns []Turn, route Route, emit func(Event)) error {
	arguments := route.Arguments
	if strings.TrimSpace(arguments) == "" {
		arguments = "{}"
	}
	id := "direct_" + route.Tool
	emit(Event{Type: "tool_start", ID: id, Name: route.Tool, Arguments: arguments})

	started := time.Now()
	content, isErr, callErr := s.callTool(ctx, id, route.Tool, arguments)
	elapsed := time.Since(started).Milliseconds()

	ok := !isErr && callErr == nil
	if callErr != nil {
		content = callErr.Error()
	}
	if strings.TrimSpace(content) == "" {
		content = "（无输出）"
	}

	forClient, clientTruncated := truncateRunes(content, maxToolOutputForClient)
	emit(Event{
		Type: "tool_end", ID: id, Name: route.Tool, OK: &ok,
		Content: forClient, Truncated: clientTruncated,
		ElapsedMS: elapsed, Direct: true,
	})

	// 直出：工具结果本身就是答案，先完整给出来
	// 身份类工具返回的是结构化信息，直接贴 JSON 很难读，这里换成排版好的说明
	direct := formatDirectContent(content)
	if route.Tool == "stress_about" {
		direct = formatAboutContent(content)
	}

	streamDirectText(ctx, direct, emit)

	if !settings.DirectSummary {
		// Direct=true：这一轮没走模型，前端据此把消耗显示成 0，而不是留空白
		emit(Event{Type: "done", Answer: content, Steps: 1, ToolCalls: 1, Direct: true})
		return nil
	}

	messages, err := s.buildMessages(ctx, settings, model, prompt, turns)
	if err != nil {
		emit(Event{Type: "error", Message: "补充结论失败：" + err.Error()})
		emit(Event{Type: "done", Answer: content, Model: settings.Model, Steps: 1, ToolCalls: 1})
		return nil
	}
	// 结果放进用户消息，并明确禁止再调工具：这一轮只是让模型「读结果说话」
	messages = append(messages, llmx.User(fmt.Sprintf(
		"我已经直接调用了工具 %s，结果如下：\n\n%s\n\n请基于以上结果用中文给出结论和下一步建议，3-5 句；"+
			"不要重复原始数据，不要再调用工具", route.Tool, truncateRunesText(content, maxToolOutputForModel))))

	var usage Usage
	modelStarted := time.Now()
	resp, err := model.StreamGenerateContent(ctx, messages, func(chunk *llmx.Chunk) error {
		if chunk.Content != "" {
			emit(Event{Type: "text", Delta: chunk.Content})
		}
		return nil
	}, llmx.WithTemperature(0.3), llmx.WithTimeout(settings.Timeout))
	observeModelCall(settings, modelStarted, resp, err)
	if err != nil {
		emit(Event{Type: "error", Message: "补充结论失败：" + err.Error()})
		emit(Event{Type: "done", Answer: content, Model: settings.Model, Steps: 1, ToolCalls: 1})
		return nil
	}
	usage.PromptTokens = resp.Usage.PromptTokens
	usage.CompletionTokens = resp.Usage.CompletionTokens
	usage.TotalTokens = resp.Usage.TotalTokens

	answer := content
	if len(resp.Choices) > 0 {
		if text := strings.TrimSpace(resp.Choices[0].Text()); text != "" {
			answer = text
		}
	}
	emit(Event{Type: "done", Answer: answer, Model: settings.Model, Steps: 1, ToolCalls: 1, Usage: &usage})
	return nil
}

// splitRunes 按字符数切块，避免一次性 emit 巨量文本
func splitRunes(text string, size int) []string {
	if size <= 0 || text == "" {
		return []string{text}
	}
	runes := []rune(text)
	chunks := make([]string, 0, len(runes)/size+1)
	for start := 0; start < len(runes); start += size {
		end := start + size
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, string(runes[start:end]))
	}
	return chunks
}

func (s *Service) toolNames() []string {
	specs := s.tools.Specs()
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Name)
	}
	return names
}
