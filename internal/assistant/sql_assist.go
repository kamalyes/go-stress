/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 12:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 12:00:00
 * @FilePath: \go-stress\assistant\sql_assist.go
 * @Description: AI SQL 助手：把自然语言需求拼成 SQL，供数据源查询台使用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/assistant/session"
)

const (
	// sqlAssistTimeout 单次生成上限：SQL 比长文短，等太久不如重试
	sqlAssistTimeout = 60 * time.Second
	// sqlAssistMaxTables 提示词里最多带多少张表名
	sqlAssistMaxTables = 60
)

// SQLAssistInput 自然语言转 SQL 的入参
type SQLAssistInput struct {
	Question string `json:"question"`
	// Dialect mysql / postgres：分页与函数写法不一样
	Dialect string `json:"dialect"`
	// Tables 当前连接里的表名，帮模型别拼错
	Tables []string `json:"tables"`
	// CurrentSQL 编辑器里已有的 SQL，改需求 / 解释 / 优化时作为底稿
	CurrentSQL string `json:"current_sql"`
	// Mode generate（默认）/ explain 解释 / optimize 优化
	Mode string `json:"mode"`
	// Skill 选中的内置 SQL 技能名：命中后把该技能的规则拼进系统提示
	Skill string `json:"skill"`
	// SessionID 关联的助手会话：读它的历史，也把这轮问答写回去，记忆互通
	SessionID string `json:"session_id"`
	// DataSource 数据源名，由服务端填充，写回会话时用来说明来源
	DataSource string `json:"data_source,omitempty"`
}

// SQLAssistResult 生成结果
type SQLAssistResult struct {
	SQL         string `json:"sql"`
	Explanation string `json:"explanation,omitempty"`
	// Mode 本次模式：generate / explain / optimize
	Mode string `json:"mode,omitempty"`
	// SessionID 透传关联会话，前端据此提示「已写入会话」
	SessionID string `json:"session_id,omitempty"`
}

const sqlAssistPrompt = `你是一个严谨的 SQL 生成助手，服务对象是正在排查压测数据与业务库的工程师
规则：
1. 只输出一个 ` + "```sql" + ` 代码块，代码块后面可以跟一两行中文说明，不要输出别的内容
2. 只能使用用户给出的表和字段，不要编造；没给出字段时用 SELECT *
3. 方言是 %s，标识符按该方言的常规写法，不要加多余引号
4. 只生成一条可执行语句；需要分页时按该方言的分页语法写
5. 如果涉及 UPDATE / DELETE / DROP，在说明里明确写出风险`

// GenerateSQL 让模型根据描述生成一条 SQL
func (s *Service) GenerateSQL(ctx context.Context, input SQLAssistInput) (SQLAssistResult, error) {
	_, client := s.snapshot()
	if client == nil {
		return SQLAssistResult{}, errors.New("还没有配置模型，先在 AI 助手的模型设置里填端点和密钥")
	}
	mode := normalizeSQLAssistMode(input.Mode)
	question := strings.TrimSpace(input.Question)
	if question == "" && mode == sqlAssistModeGenerate {
		return SQLAssistResult{}, errors.New("先描述你想查什么")
	}
	if question == "" && strings.TrimSpace(input.CurrentSQL) == "" {
		return SQLAssistResult{}, errors.New("先把要解释 / 优化的 SQL 写进编辑器")
	}

	ctx, cancel := context.WithTimeout(ctx, sqlAssistTimeout)
	defer cancel()

	messages := s.enrichSQLAssistMessages(ctx, input, buildSQLAssistMessagesWithMode(input, question, mode))
	response, err := client.GenerateContent(ctx, messages,
		llmx.WithTemperature(0.1), llmx.WithTimeout(sqlAssistTimeout))
	if err != nil {
		return SQLAssistResult{}, fmt.Errorf("模型调用失败: %w", err)
	}
	if response == nil || len(response.Choices) == 0 {
		return SQLAssistResult{}, errors.New("模型没有返回内容")
	}

	raw := response.Choices[0].Text()
	if mode == sqlAssistModeExplain {
		text := strings.TrimSpace(raw)
		if text == "" {
			return SQLAssistResult{}, errors.New("模型没有返回解释")
		}
		sessionID := s.appendSQLSession(input, question, text)
		return SQLAssistResult{Explanation: text, Mode: mode, SessionID: sessionID}, nil
	}

	sqlText, explanation := extractSQL(raw)
	if sqlText == "" {
		return SQLAssistResult{}, errors.New("模型没有给出 SQL，换个说法再试")
	}
	turnText := sqlText
	if explanation != "" {
		turnText += "\n\n" + explanation
	}
	sessionID := s.appendSQLSession(input, question, turnText)
	return SQLAssistResult{
		SQL:         sqlText,
		Explanation: explanation,
		Mode:        mode,
		SessionID:   sessionID,
	}, nil
}

const (
	// sqlAssistHistoryTurns 喂给模型的历史轮数：只取最近这些，避免挤掉表结构
	sqlAssistHistoryTurns = 12
	// sqlAssistHistoryUserRunes / sqlAssistHistoryAnswerRunes 单轮截断长度
	sqlAssistHistoryUserRunes   = 800
	sqlAssistHistoryAnswerRunes = 1200
	// sqlMemoryMark SQL 工作台写回会话的固定前缀：清除记忆时按它识别
	sqlMemoryMark = "【SQL 工作台"
	// sqlDefaultSessionAlias 前端「默认组」占位值：服务端据此找到或创建默认会话
	sqlDefaultSessionAlias = "default"
	// sqlDefaultSessionTitle 默认组标题：没显式选会话的 SQL 问答都落在这里，
	// 之后在助手会话列表里能直接翻到，不会问完就丢
	sqlDefaultSessionTitle = "SQL 工作台 · 默认"
)

// enrichSQLAssistMessages 在基础提示上补三样东西：
// 选中技能的执行规则、关联会话的历史、长期记忆里与本次问题相关的结论
func (s *Service) enrichSQLAssistMessages(ctx context.Context, input SQLAssistInput, messages []llmx.Message) []llmx.Message {
	if len(messages) == 0 {
		return messages
	}
	system := messages[0].String()
	if block := s.sqlSkillBlock(input.Skill); block != "" {
		system += "\n\n" + block
	}
	if block := s.recallBlock(ctx, strings.TrimSpace(input.Question+" "+input.CurrentSQL)); block != "" {
		system += "\n\n" + block
	}
	history := s.sqlSessionHistory(s.sqlSessionID(input.SessionID, false))

	out := make([]llmx.Message, 0, len(messages)+len(history))
	out = append(out, llmx.System(system))
	out = append(out, history...)
	out = append(out, messages[1:]...)
	return out
}

// sqlSkillBlock 查选中的技能并生成提示片段；技能不存在时静默跳过
func (s *Service) sqlSkillBlock(name string) string {
	name = strings.TrimSpace(name)
	if s.skills == nil || name == "" {
		return ""
	}
	item, ok := s.skills.Find(name)
	if !ok {
		return ""
	}
	return item.PromptBlock()
}

// sqlSessionHistory 把关联会话的最近轮次转成模型消息
//
// 只取真实对话文本：工具卡片、图片与运行统计不进上下文，
// 否则一次 SQL 生成就要带上几万 token 的无关内容
func (s *Service) sqlSessionHistory(id string) []llmx.Message {
	id = strings.TrimSpace(id)
	if s.sessions == nil || id == "" {
		return nil
	}
	sess, err := s.sessions.Get(id)
	if err != nil {
		return nil
	}
	turns := sess.Turns
	if len(turns) > sqlAssistHistoryTurns {
		turns = turns[len(turns)-sqlAssistHistoryTurns:]
	}
	out := make([]llmx.Message, 0, len(turns))
	for _, turn := range turns {
		content := strings.TrimSpace(turn.Content)
		if content == "" {
			continue
		}
		switch turn.Role {
		case "user":
			out = append(out, llmx.User(firstRunes(content, sqlAssistHistoryUserRunes)))
		case "assistant":
			out = append(out, llmx.Assistant(firstRunes(content, sqlAssistHistoryAnswerRunes)))
		}
	}
	return out
}

// appendSQLSession 把这轮 SQL 问答写回会话，助手聊天里接着就能看到
//
// 没指定会话时落到「默认组」，保证每次 SQL 问答都能在助手页翻到
func (s *Service) appendSQLSession(input SQLAssistInput, question, answer string) string {
	answer = strings.TrimSpace(answer)
	if s.sessions == nil || answer == "" {
		return ""
	}
	id := s.sqlSessionID(input.SessionID, true)
	if id == "" {
		return ""
	}
	label := "SQL 工作台"
	if source := strings.TrimSpace(input.DataSource); source != "" {
		label += " · " + source
	}
	ask := strings.TrimSpace(question)
	if ask == "" {
		ask = "解释 / 优化编辑器里的 SQL"
	}
	turns := []session.Turn{
		{Role: "user", Content: fmt.Sprintf("【%s】%s", label, firstRunes(ask, sqlAssistHistoryUserRunes))},
		{Role: "assistant", Content: firstRunes(answer, 2000)},
	}
	if _, err := s.sessions.Append(id, turns...); err != nil {
		if s.log != nil {
			s.log.WarnKV("AI SQL 写入会话失败", "session", id, "error", err)
		}
	}
	return id
}

// sqlSessionID 解析会话标识：空值或 "default" 都指向默认组
//
// create 为 false 时只查现有默认会话，不新建——读历史时不想凭空建文件
func (s *Service) sqlSessionID(raw string, create bool) string {
	raw = strings.TrimSpace(raw)
	if raw != "" && raw != sqlDefaultSessionAlias {
		return raw
	}
	return s.defaultSQLSessionID(create)
}

// defaultSQLSessionID 找到或创建默认组会话
func (s *Service) defaultSQLSessionID(create bool) string {
	if s.sessions == nil {
		return ""
	}
	s.sqlSessionMu.Lock()
	defer s.sqlSessionMu.Unlock()

	if metas, err := s.sessions.List(); err == nil {
		for _, meta := range metas {
			if meta.Title == sqlDefaultSessionTitle {
				return meta.ID
			}
		}
	}
	if !create {
		return ""
	}
	created, err := s.sessions.Create(sqlDefaultSessionTitle)
	if err != nil {
		if s.log != nil {
			s.log.WarnKV("创建默认 SQL 会话失败", "error", err)
		}
		return ""
	}
	return created.ID
}

// ClearSQLMemory 清掉会话里由 SQL 工作台写入的轮次，返回删除的条数
//
// 只删带固定前缀的用户轮与其紧邻的助手回复；助手自己的对话原样保留
func (s *Service) ClearSQLMemory(id string) (int, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return 0, errors.New("缺少会话 ID")
	}
	if s.sessions == nil {
		return 0, errors.New("会话存储未启用")
	}
	resolved := s.sqlSessionID(id, false)
	if resolved == "" {
		// 默认组还不存在，等于没有可清除的记忆
		return 0, nil
	}
	sess, err := s.sessions.Get(resolved)
	if err != nil {
		return 0, err
	}

	kept := make([]session.Turn, 0, len(sess.Turns))
	removed := 0
	skipAnswer := false
	for _, turn := range sess.Turns {
		content := strings.TrimSpace(turn.Content)
		if turn.Role == "user" && strings.HasPrefix(content, sqlMemoryMark) {
			removed++
			skipAnswer = true
			continue
		}
		if skipAnswer && turn.Role == "assistant" {
			// SQL 轮次后面紧跟的助手回复一起删，避免留下无主结果
			skipAnswer = false
			removed++
			continue
		}
		skipAnswer = false
		kept = append(kept, turn)
	}
	if removed == 0 {
		return 0, nil
	}
	if _, err := s.sessions.Rewrite(resolved, kept); err != nil {
		return 0, err
	}
	return removed, nil
}

const (
	// sqlAssistModeGenerate 按描述生成 SQL
	sqlAssistModeGenerate = "generate"
	// sqlAssistModeExplain 解释现有 SQL
	sqlAssistModeExplain = "explain"
	// sqlAssistModeOptimize 优化现有 SQL
	sqlAssistModeOptimize = "optimize"
)

// normalizeSQLAssistMode 收窄模式，未知值按生成处理
func normalizeSQLAssistMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case sqlAssistModeExplain:
		return sqlAssistModeExplain
	case sqlAssistModeOptimize:
		return sqlAssistModeOptimize
	}
	return sqlAssistModeGenerate
}

// buildSQLAssistMessagesWithMode 按模式换提示词
func buildSQLAssistMessagesWithMode(input SQLAssistInput, question, mode string) []llmx.Message {
	switch mode {
	case sqlAssistModeExplain:
		system := `你的任务是解释一条 SQL：用中文给同事讲清楚它在做什么
要求：
1. 用中文、分点说明：查了哪些表、过滤条件、聚合/连接方式、排序与分页
2. 指出可能的性能风险（全表扫描、缺索引、隐式类型转换等），没有就直说不明显
3. 不要重写 SQL，不要输出代码块`
		current := strings.TrimSpace(input.CurrentSQL)
		prompt := "请解释这条 SQL：\n" + firstRunes(current, 3000)
		if question != "" {
			prompt += "\n\n补充问题：\n" + question
		}
		return []llmx.Message{llmx.System(system), llmx.User(prompt)}

	case sqlAssistModeOptimize:
		base := buildSQLAssistMessages(input, question)
		base[0] = llmx.System(base[0].String() + `
6. 这是「优化」任务：保持语义不变，给出改写后的 SQL，并在说明里列出关键改动与预期收益`)
		return base
	}
	return buildSQLAssistMessages(input, question)
}

// buildSQLAssistMessages 拼系统提示与本轮问题
func buildSQLAssistMessages(input SQLAssistInput, question string) []llmx.Message {
	dialect := strings.TrimSpace(input.Dialect)
	if dialect == "" {
		dialect = "mysql"
	}
	system := fmt.Sprintf(sqlAssistPrompt, dialect)

	tables := make([]string, 0, len(input.Tables))
	for _, name := range input.Tables {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			tables = append(tables, trimmed)
		}
		if len(tables) >= sqlAssistMaxTables {
			break
		}
	}
	if len(tables) > 0 {
		system += "\n\n可用表：\n" + strings.Join(tables, "\n")
	}

	if current := strings.TrimSpace(input.CurrentSQL); current != "" {
		question += "\n\n编辑器里现有的 SQL（可在它基础上改）：\n" + firstRunes(current, 2000)
	}
	return []llmx.Message{llmx.System(system), llmx.User(question)}
}

// extractSQL 从模型输出里取出 SQL 与附带说明；容忍没有围栏的情况
func extractSQL(raw string) (string, string) {
	text := strings.TrimSpace(raw)
	if start := strings.Index(text, "```"); start >= 0 {
		rest := text[start+3:]
		if newline := strings.Index(rest, "\n"); newline >= 0 {
			// 去掉围栏后的语言标记，如 sql / SQL / sqlite
			rest = rest[newline+1:]
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			sqlText := strings.TrimSpace(rest[:end])
			before := strings.TrimSpace(text[:start])
			after := strings.TrimSpace(rest[end+3:])
			explanation := strings.TrimSpace(strings.Join([]string{before, after}, " "))
			return sqlText, explanation
		}
	}
	return text, ""
}
