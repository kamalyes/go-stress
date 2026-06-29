/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 15:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 15:20:00
 * @FilePath: \go-stress\assistant\sessions_export.go
 * @Description: 会话读写出口：终端 REPL 也要能列出历史会话、切回去继续聊
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/memory"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/assistant/skill"
)

// ToolRecord 终端与 Web 共用的落盘工具记录
type ToolRecord = session.ToolRecord

// SkillSummary 终端列技能 / 手动启用用的摘要
type SkillSummary struct {
	Name        string
	Title       string
	Description string
	Triggers    []string
	Builtin     bool
}

// ListSkills 列出当前可用技能（内置 + 自定义），与 Web 斜杠面板同源
func (s *Service) ListSkills() []SkillSummary {
	if s.skills == nil {
		return nil
	}
	items, _ := s.skills.List()
	out := make([]SkillSummary, 0, len(items))
	for _, item := range items {
		_, builtin := skill.FindBuiltin(item.Name)
		out = append(out, SkillSummary{
			Name:        item.Name,
			Title:       item.Title,
			Description: item.Description,
			Triggers:    item.Triggers,
			Builtin:     builtin,
		})
	}
	return out
}

// FindSkill 按名称查技能：终端 /技能名 手动启用与控制台斜杠面板共用同一份注册表
func (s *Service) FindSkill(name string) (SkillSummary, bool) {
	if s.skills == nil {
		return SkillSummary{}, false
	}
	item, ok := s.skills.Find(name)
	if !ok {
		return SkillSummary{}, false
	}
	_, builtin := skill.FindBuiltin(item.Name)
	return SkillSummary{
		Name:        item.Name,
		Title:       item.Title,
		Description: item.Description,
		Triggers:    item.Triggers,
		Builtin:     builtin,
	}, true
}

// Remember 手动写入一条长期记忆：Web 的 /remember 与终端共用同一份存储
func (s *Service) Remember(text, kind string) (MemorySummary, error) {
	if s.memory == nil {
		return MemorySummary{}, fmt.Errorf("长期记忆未启用")
	}
	saved, err := s.remember(context.Background(), text, memory.Kind(kind))
	if err != nil {
		return MemorySummary{}, err
	}
	return MemorySummary{Kind: string(saved.Kind), Text: saved.Text, Hits: saved.Hits}, nil
}

// CollectToolRecord 把一轮流式事件收进落盘工具记录，Web 与终端共用同一套截断规则
func CollectToolRecord(records *[]ToolRecord, pending map[string]string, event Event) {
	collectToolRecord(records, pending, event)
}

// ListSessions 列出历史会话（终端与控制台共用同一份落盘）
func (s *Service) ListSessions() ([]session.Meta, error) {
	return s.sessions.List()
}

// SessionTurns 读出某个会话的全部轮次，供终端切回去继续聊
func (s *Service) SessionTurns(id string) ([]Turn, error) {
	saved, err := s.sessions.Get(id)
	if err != nil {
		return nil, err
	}
	turns := make([]Turn, 0, len(saved.Turns))
	for _, item := range saved.Turns {
		turns = append(turns, Turn{Role: item.Role, Content: item.Content, Images: item.Images})
	}
	return turns, nil
}

// DeleteSession 删除一个会话：终端标签栏的 × 与控制台 DELETE 共用
func (s *Service) DeleteSession(id string) error {
	return s.sessions.Delete(id)
}

// SessionTurnInput 终端落盘一轮会话所需的完整信息
//
// 与 Web 的会话结构对齐：除了问答正文，还保留图片、步数、耗时、token 与工具过程，
// 这样终端聊过的会话在控制台打开时信息不会整块缺失
type SessionTurnInput struct {
	Question  string
	Images    []string
	Answer    string
	Steps     int
	ToolCalls int
	ElapsedMS int64
	Usage     *Usage
	Direct    bool
	Tools     []ToolRecord
}

// AppendSessionResult 把一轮完整问答写进会话；sessionID 为空时新建一个
func (s *Service) AppendSessionResult(sessionID string, input SessionTurnInput) (*session.Session, error) {
	id := strings.TrimSpace(sessionID)
	if id == "" {
		created, err := s.sessions.Create("")
		if err != nil {
			return nil, err
		}
		id = created.ID
	}
	userTurn := session.Turn{Role: "user", Content: input.Question, Images: input.Images}
	assistantTurn := session.Turn{
		Role:      "assistant",
		Content:   input.Answer,
		Steps:     input.Steps,
		ToolCalls: input.ToolCalls,
		ElapsedMS: input.ElapsedMS,
		Direct:    input.Direct,
		Tools:     input.Tools,
	}
	if input.Usage != nil {
		assistantTurn.Usage = &session.Usage{
			PromptTokens:     input.Usage.PromptTokens,
			CompletionTokens: input.Usage.CompletionTokens,
			TotalTokens:      input.Usage.TotalTokens,
		}
	}
	return s.sessions.Append(id, userTurn, assistantTurn)
}

// AppendSessionTurn 把一轮问答写进会话；sessionID 为空时新建一个
//
// 终端原本完全不落盘，于是 /sessions 里只有控制台聊出来的会话；
// 现在命令行聊过的也能在两边看到并互相切换
func (s *Service) AppendSessionTurn(sessionID, question, answer string) (*session.Session, error) {
	return s.AppendSessionResult(sessionID, SessionTurnInput{Question: question, Answer: answer})
}
