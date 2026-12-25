/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:56:17
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 02:11:52
 * @FilePath: \go-stress\assistant\memory_api.go
 * @Description: 记忆接口与召回注入：列表/新增/删除，运行时按相关问题拼进系统提示词
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/assistant/memory"
)

const (
	maxMemoryBody = 64 << 10
	// recallTopK 每次最多注入的记忆条数：过多会挤占上下文
	recallTopK = 5
	// recallMaxRunes 注入提示词的记忆总长度上限，超出就截断，避免把真正的问题上下文挤掉
	recallMaxRunes = 1200
	// recallQueryTurnRunes 拼召回查询词时每条提问的最大长度
	recallQueryTurnRunes = 200
	// recallTimeout 召回超时；检索失败就当没有记忆，不影响对话
	recallTimeout = 3 * time.Second
	// embedWriteTimeout 写入记忆时的向量化超时：embedding 普遍比对话慢，用召回超时会大量丢向量
	// embedWriteTimeout is longer than recallTimeout because embedding writes are not on the reply path
	embedWriteTimeout = 12 * time.Second

	// memorySourceAuto / memorySourceManual 记忆来源标记：自动提炼与手动补录
	memorySourceAuto   = "auto"
	memorySourceManual = "manual"

	// autoMemoryMax 单轮最多提取几条记忆
	autoMemoryMax = 3
	// autoMemoryTimeout 提取调用超时；失败就当这轮没有值得记的内容
	autoMemoryTimeout = 25 * time.Second
	// autoMemoryMinQuestion / autoMemoryMinAnswer 太短的一轮不值得提取
	autoMemoryMinQuestion = 4
	autoMemoryMinAnswer   = 20
	// autoMemoryMinText 单条记忆的最短长度
	autoMemoryMinText = 6
	// autoMemoryTextRunes 单条记忆的长度上限
	autoMemoryTextRunes = 200
)

// autoMemoryPrompt 记忆提取提示词；%d 是最多条数
const autoMemoryPrompt = `你是压测助手的长期记忆整理器，从一轮问答与执行过程里挑出值得跨会话记住的 go-stress 压测信息
只输出 JSON 数组，元素形如 {"kind":"fact","text":"...","trigger":"...","rule":"...","evidence":"..."}，kind 取：
- fact（目标环境与接口事实，如地址、协议、鉴权方式） / preference（用户偏好与压测约定）
- conclusion（可复用结论，如某接口在并发下的 p95 表现）
- experience（可复用经验：跑通的做法、关键参数、依赖链、排查路径）
- reflection（反思：失败原因、未达标教训、下次先做什么）
可选字段：trigger（什么场景下该想起它）、rule（一句话可执行规则/做法）、evidence（验证证据或报告数字）
规则：
- 最多 %d 条，text 不超过 120 字，用陈述句；scope 不用填，系统会按内容自动归类
- 本轮有工具失败或未达标时，优先提炼 reflection；顺利跑通且步骤较多时，优先提炼 experience
- 不记录寒暄、一次性的命令、临时中间结果、密钥与密码、页面上随手读到的数据
- 这轮只是在提问、没有形成可复用信息时，输出 []`

// AutoMemoryDigest 一轮运行的完整摘要：除了问答，还带上过程信号供提炼经验与反思
type AutoMemoryDigest struct {
	Question    string
	Answer      string
	Steps       int
	ToolCalls   int
	ElapsedMS   int64
	ToolNames   []string
	FailedTools []string
	GoalStatus  string
	GoalSummary string
}

// memoryInput 新增记忆入参：scope 可省略或传 auto，由存储按文案与已学词自动归类
type memoryInput struct {
	Text      string     `json:"text"`
	Kind      string     `json:"kind"`
	Scope     string     `json:"scope,omitempty"`
	Trigger   string     `json:"trigger,omitempty"`
	Rule      string     `json:"rule,omitempty"`
	Evidence  string     `json:"evidence,omitempty"`
	Verified  bool       `json:"verified,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Status    string     `json:"status,omitempty"`
}

// HandleMemory GET 列表、POST 新增、DELETE 删除（?id=）
func (s *Service) HandleMemory(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "记忆未启用"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		filter := memory.Filter{
			Kind:   memory.Kind(strings.TrimSpace(r.URL.Query().Get("kind"))),
			Scope:  memory.Scope(strings.TrimSpace(r.URL.Query().Get("scope"))),
			Status: memory.Status(strings.TrimSpace(r.URL.Query().Get("status"))),
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"memories": s.memory.ListFiltered(filter),
			"dir":      s.memory.Dir(),
			"embed":    s.embedder.Model(),
			"stats":    s.memoryStatsView(s.memory.Stats()),
			// 质量体检与作用域预设：看板与清理入口都靠它
			"health":  s.memory.Health(),
			"scopes":  memory.BuiltinScopes(),
			"learned": s.memory.LearnedScopeHints(),
		})

	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, maxMemoryBody))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败"})
			return
		}
		var input memoryInput
		if err := json.Unmarshal(body, &input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败"})
			return
		}
		saved, err := s.rememberStructured(r.Context(), memory.Memory{
			Text:      input.Text,
			Kind:      memory.Kind(strings.TrimSpace(input.Kind)),
			Scope:     memory.Scope(strings.TrimSpace(input.Scope)),
			Trigger:   input.Trigger,
			Rule:      input.Rule,
			Evidence:  input.Evidence,
			Verified:  input.Verified,
			ExpiresAt: input.ExpiresAt,
			Status:    memory.Status(strings.TrimSpace(input.Status)),
		})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, saved)

	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 id"})
			return
		}
		if err := s.memory.Delete(id); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST / DELETE"})
	}
}

// remember 写入一条记忆，有 embedder 时顺带算向量
func (s *Service) remember(ctx context.Context, text string, kind memory.Kind) (memory.Memory, error) {
	return s.rememberStructured(ctx, memory.Memory{Text: text, Kind: kind})
}

// rememberStructured 写入结构化记忆：空作用域/auto 交给存储自我学习归类
func (s *Service) rememberStructured(ctx context.Context, item memory.Memory) (memory.Memory, error) {
	item.Text = strings.TrimSpace(item.Text)
	if item.Text == "" {
		return memory.Memory{}, errEmptyMemory
	}
	if item.Kind == "" {
		item.Kind = memory.KindFact
	}
	item.Kind = normalizeKind(item.Kind)
	item.Source = memorySourceManual

	if vectors := s.embedTexts(ctx, embedWriteTimeout, []string{item.Text}); len(vectors) == 1 {
		item.Vector = vectors[0]
	}
	return s.memory.Add(item)
}

// normalizeKind 只接受内置五类，拼错或空值一律按事实处理
// normalizeKind maps unknown kinds to fact so recall filters stay predictable
func normalizeKind(kind memory.Kind) memory.Kind {
	switch memory.Kind(strings.ToLower(strings.TrimSpace(string(kind)))) {
	case memory.KindPreference:
		return memory.KindPreference
	case memory.KindConclusion:
		return memory.KindConclusion
	case memory.KindExperience:
		return memory.KindExperience
	case memory.KindReflection:
		return memory.KindReflection
	default:
		return memory.KindFact
	}
}

// embedTexts 批量向量化：失败只累计一次指标，调用方自动退化为关键词召回
// embedTexts vectorizes a batch; failures are counted and callers fall back to keyword recall
func (s *Service) embedTexts(ctx context.Context, timeout time.Duration, texts []string) [][]float32 {
	if s.embedder == nil || len(texts) == 0 {
		return nil
	}
	s.memStats.embedCalls.Add(1)

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	vectors, err := s.embedder.Embed(ctx, texts)
	if err != nil {
		s.memStats.embedFailures.Add(1)
		s.log.WarnKV("记忆向量化失败，按关键词处理", "error", err, "texts", len(texts))
		return nil
	}
	if len(vectors) != len(texts) {
		s.memStats.embedFailures.Add(1)
		return nil
	}
	return vectors
}

// recallBlock 召回相关记忆并拼成提示词片段；没有命中时返回空串
func (s *Service) recallBlock(ctx context.Context, query string) string {
	if s.memory == nil || strings.TrimSpace(query) == "" {
		return ""
	}

	var vec []float32
	if vectors := s.embedTexts(ctx, recallTimeout, []string{query}); len(vectors) == 1 {
		vec = vectors[0]
	}

	hits := s.memory.Search(vec, query, recallTopK)
	if len(hits) == 0 {
		return ""
	}
	s.memStats.recallBlocks.Add(1)

	var b strings.Builder
	b.WriteString("## 长期记忆（与本次问题相关的历史结论，优先复用，冲突时以用户当前说法为准）\n")
	used := 0
	for _, hit := range hits {
		line := formatMemoryHit(hit.Memory)
		length := len([]rune(line))
		if used > 0 && used+length > recallMaxRunes {
			break
		}
		b.WriteString(line)
		b.WriteString("\n")
		used += length
	}
	return b.String()
}

// formatMemoryHit 渲染一条召回记忆：带作用域/类别前缀，规则型条目附带触发条件与证据
func formatMemoryHit(item memory.Memory) string {
	text := strings.TrimSpace(item.Text)
	if rule := strings.TrimSpace(item.Rule); rule != "" {
		if trigger := strings.TrimSpace(item.Trigger); trigger != "" {
			text = "触发「" + trigger + "」→ " + rule
		} else {
			text = rule
		}
		if item.Verified && strings.TrimSpace(item.Evidence) != "" {
			text += "（已验证：" + firstRunes(item.Evidence, 60) + "）"
		}
	}
	label := scopeLabel(item.Scope) + "·" + kindLabel(item.Kind)
	return "- [" + label + "] " + text
}

func scopeLabel(scope memory.Scope) string {
	switch scope {
	case memory.ScopeProject:
		return "项目"
	case memory.ScopeEnv:
		return "环境"
	case memory.ScopeSession:
		return "会话"
	default:
		return "通用"
	}
}

func kindLabel(kind memory.Kind) string {
	switch kind {
	case memory.KindPreference:
		return "偏好"
	case memory.KindConclusion:
		return "结论"
	case memory.KindExperience:
		return "经验"
	case memory.KindReflection:
		return "反思"
	default:
		return "事实"
	}
}

// recallQuery 召回查询词：追问常省略主语，带上最近两条用户输入更稳
// recallQuery joins the last two user messages so pronoun-style follow-ups still recall context
func recallQuery(turns []Turn) string {
	parts := make([]string, 0, 2)
	for i := len(turns) - 1; i >= 0 && len(parts) < 2; i-- {
		if turns[i].Role != "user" {
			continue
		}
		content := strings.TrimSpace(turns[i].Content)
		if content == "" {
			continue
		}
		parts = append(parts, firstRunes(content, recallQueryTurnRunes))
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, "\n")
}

// MemorySummary 终端展示用的记忆摘要
type MemorySummary struct {
	Kind string
	Text string
	Hits int
}

// Memories 取最近的记忆摘要；未启用记忆时返回 nil
func (s *Service) Memories(limit int) []MemorySummary {
	if s.memory == nil {
		return nil
	}
	items := s.memory.List()
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	output := make([]MemorySummary, 0, len(items))
	for _, item := range items {
		output = append(output, MemorySummary{Kind: string(item.Kind), Text: item.Text, Hits: item.Hits})
	}
	return output
}

// AutoRemember 会话结束后的自动记忆入口：HTTP 与终端复用同一套提取逻辑
func (s *Service) AutoRemember(question, answer string) {
	s.autoRememberDigest(context.Background(), AutoMemoryDigest{Question: question, Answer: answer})
}

// autoRememberDigest 一轮结束后让模型自己判断该记什么
//
// 除了问答，还把工具成功/失败、步数与目标判定一并交给模型：
// 顺利跑通提炼 experience，翻车或未达标提炼 reflection，
// 不再整段存「问 + 答」，避免把日志式内容灌进长期记忆
func (s *Service) autoRememberDigest(ctx context.Context, digest AutoMemoryDigest) {
	if s.memory == nil || !autoMemoryEnabled() {
		return
	}
	question := strings.TrimSpace(digest.Question)
	answer := strings.TrimSpace(digest.Answer)
	if len([]rune(question)) < autoMemoryMinQuestion || len([]rune(answer)) < autoMemoryMinAnswer {
		return
	}

	_, model := s.snapshot()
	if model == nil {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, autoMemoryTimeout)
	defer cancel()

	messages := []llmx.Message{
		llmx.System(fmt.Sprintf(autoMemoryPrompt, autoMemoryMax)),
		llmx.User(buildAutoMemoryInput(digest)),
	}
	response, err := model.GenerateContent(ctx, messages,
		llmx.WithTemperature(0), llmx.WithTimeout(autoMemoryTimeout))
	if err != nil {
		s.log.WarnKV("自动提取记忆失败，本轮跳过", "error", err)
		return
	}
	if len(response.Choices) == 0 {
		return
	}

	items := parseAutoMemories(response.Choices[0].Text())
	if len(items) == 0 {
		return
	}
	s.memStats.autoExtracted.Add(int64(len(items)))

	// 一批只调一次 embedding：逐条调用在慢端点上会把整轮写记忆拖到超时
	texts := make([]string, len(items))
	for i, item := range items {
		texts[i] = item.Text
	}
	vectors := s.embedTexts(ctx, embedWriteTimeout, texts)

	for i, item := range items {
		if len(vectors) == len(items) {
			item.Vector = vectors[i]
		}
		if _, err := s.memory.Add(item); err != nil {
			s.log.WarnKV("保存自动记忆失败", "error", err)
			continue
		}
		s.memStats.autoSaved.Add(1)
	}
}

// appendUniqueString 有序去重追加：保持工具首次出现顺序，同工具多次调用只记一次
func appendUniqueString(items []string, value string) []string {
	if strings.TrimSpace(value) == "" {
		return items
	}
	for _, item := range items {
		if item == value {
			return items
		}
	}
	return append(items, value)
}

// buildAutoMemoryInput 拼提炼输入：问答正文 + 过程信号（步数、工具成败、目标判定）
func buildAutoMemoryInput(digest AutoMemoryDigest) string {
	var b strings.Builder
	b.WriteString("用户提问：\n")
	b.WriteString(firstRunes(strings.TrimSpace(digest.Question), 400))
	b.WriteString("\n\n助手回答：\n")
	b.WriteString(firstRunes(strings.TrimSpace(digest.Answer), 1200))

	// 过程信号只在真的产生了工具调用或目标判定时追加，纯问答不占额外 token
	process := make([]string, 0, 5)
	if digest.Steps > 0 {
		process = append(process, fmt.Sprintf("模型步数 %d", digest.Steps))
	}
	if digest.ToolCalls > 0 {
		process = append(process, fmt.Sprintf("工具调用 %d 次", digest.ToolCalls))
	}
	if len(digest.ToolNames) > 0 {
		process = append(process, "调用成功: "+strings.Join(digest.ToolNames, "、"))
	}
	if len(digest.FailedTools) > 0 {
		process = append(process, "调用失败: "+strings.Join(digest.FailedTools, "、"))
	}
	if digest.GoalStatus != "" {
		goal := "目标判定: " + digest.GoalStatus
		if strings.TrimSpace(digest.GoalSummary) != "" {
			goal += "（" + firstRunes(strings.TrimSpace(digest.GoalSummary), 160) + "）"
		}
		process = append(process, goal)
	}
	if len(process) > 0 {
		b.WriteString("\n\n本轮过程：\n")
		b.WriteString(strings.Join(process, "；"))
	}
	return b.String()
}

// parseAutoMemories 解析模型输出的记忆数组；容忍代码围栏与数组前后的说明文字
func parseAutoMemories(raw string) []memory.Memory {
	array := extractJSONArray(raw)
	if array == "" {
		return nil
	}

	var items []struct {
		Kind     string `json:"kind"`
		Text     string `json:"text"`
		Trigger  string `json:"trigger"`
		Rule     string `json:"rule"`
		Evidence string `json:"evidence"`
	}
	if err := json.Unmarshal([]byte(array), &items); err != nil {
		return nil
	}

	output := make([]memory.Memory, 0, len(items))
	for _, item := range items {
		content := strings.TrimSpace(item.Text)
		if len([]rune(content)) < autoMemoryMinText {
			continue
		}
		kind := normalizeKind(memory.Kind(item.Kind))
		output = append(output, memory.Memory{
			Kind:     kind,
			Text:     firstRunes(content, autoMemoryTextRunes),
			Trigger:  firstRunes(strings.TrimSpace(item.Trigger), 80),
			Rule:     firstRunes(strings.TrimSpace(item.Rule), autoMemoryTextRunes),
			Evidence: firstRunes(strings.TrimSpace(item.Evidence), 120),
			Verified: strings.TrimSpace(item.Evidence) != "",
			Source:   memorySourceAuto,
		})
		if len(output) >= autoMemoryMax {
			break
		}
	}
	return output
}

// extractJSONArray 取出第一个完整的 JSON 数组
//
// 模型常在数组前后附带说明或代码围栏，按括号配平截取比「首尾中括号」更稳
// extractJSONArray returns the first balanced JSON array from raw model output
func extractJSONArray(raw string) string {
	text := strings.TrimSpace(raw)
	start := strings.Index(text, "[")
	if start < 0 {
		return ""
	}

	depth := 0
	inString := false
	for i := start; i < len(text); i++ {
		ch := text[i]
		if inString {
			switch ch {
			case '\\':
				i++ // 跳过被转义的字符，避免把 \" 当成字符串结束
			case '"':
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return text[start : i+1]
			}
		}
	}
	return ""
}

// memoryCounters 助手侧记忆指标：原子累加，读取时无需再加锁
// memoryCounters keeps service-side memory metrics, updated atomically
type memoryCounters struct {
	embedCalls    atomic.Int64
	embedFailures atomic.Int64
	recallBlocks  atomic.Int64
	autoExtracted atomic.Int64
	autoSaved     atomic.Int64
}

// memoryStatsView 存储指标 + 助手指标合并后的返回结构
// memoryStatsView merges store-side and assistant-side memory metrics
type memoryStatsView struct {
	memory.Stats
	EmbedCalls    int64 `json:"embed_calls"`
	EmbedFailures int64 `json:"embed_failures"`
	RecallBlocks  int64 `json:"recall_blocks"`
	AutoExtracted int64 `json:"auto_extracted"`
	AutoSaved     int64 `json:"auto_saved"`
}

// memoryStatsView 合并两侧指标：召回是否降级、自动提炼是否在产出，一眼能看到
func (s *Service) memoryStatsView(base memory.Stats) memoryStatsView {
	return memoryStatsView{
		Stats:         base,
		EmbedCalls:    s.memStats.embedCalls.Load(),
		EmbedFailures: s.memStats.embedFailures.Load(),
		RecallBlocks:  s.memStats.recallBlocks.Load(),
		AutoExtracted: s.memStats.autoExtracted.Load(),
		AutoSaved:     s.memStats.autoSaved.Load(),
	}
}

var errEmptyMemory = &memoryError{"记忆内容不能为空"}

type memoryError struct{ msg string }

func (e *memoryError) Error() string { return e.msg }

func firstRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

// memoryEnabled 记忆开关：默认开启，GO_STRESS_MEMORY=false/off/0 可关闭
func memoryEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("GO_STRESS_MEMORY"))) {
	case "false", "off", "0", "no":
		return false
	default:
		return true
	}
}

// autoMemoryEnabled 自动提取开关：默认开启，GO_STRESS_MEMORY_AUTO=false/off/0 可关闭
func autoMemoryEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("GO_STRESS_MEMORY_AUTO"))) {
	case "false", "off", "0", "no":
		return false
	default:
		return true
	}
}

// envOr 环境变量优先，为空时回退到默认值（通常是对话模型的端点与密钥）
func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
