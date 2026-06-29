/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:10:00
 * @FilePath: \go-stress\internal\assistant\session\usage.go
 * @Description: 会话用量统计
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package session

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// UsageTotals token 用量聚合结果
//
// [EN] Aggregated token usage across sessions.
type UsageTotals struct {
	Sessions         int              `json:"sessions"`
	Turns            int              `json:"turns"`
	PromptTokens     int              `json:"prompt_tokens"`
	CompletionTokens int              `json:"completion_tokens"`
	TotalTokens      int              `json:"total_tokens"`
	TodayTokens      int              `json:"today_tokens"`
	MonthTokens      int              `json:"month_tokens"`
	ByModel          map[string]Usage `json:"by_model,omitempty"`
	TopSessions      []SessionUsage   `json:"top_sessions,omitempty"`
}

// SessionUsage 单个会话的 token 用量
//
// [EN] Token usage of one session.
type SessionUsage struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	TotalTokens int    `json:"total_tokens"`
	Turns       int    `json:"turns"`
}

// UsageRecord 一条助手轮次的 token 用量明细
//
// 供用量与成本分析按时间区间、模型与供应商聚合；会话文件里没有的字段不回填
//
// [EN] One assistant turn's token usage detail used for time-range, model and provider analytics.
type UsageRecord struct {
	SessionID        string
	SessionTitle     string
	Model            string
	At               time.Time
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// UsageRecords 读取全部会话里带 token 用量的助手轮次
//
// 只统计带 Usage 的助手轮次：直出回答不消耗 token，不计入分母
//
// [EN] Reads every assistant turn with token usage across all sessions.
func (s *Store) UsageRecords() []UsageRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.usageRecordsLocked()
}

// usageRecordsLocked 在已持锁状态下扫描会话目录
//
// [EN] Scans the session directory while the lock is held.
func (s *Store) usageRecordsLocked() []UsageRecord {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil
	}
	records := make([]UsageRecord, 0, len(entries))
	for _, file := range entries {
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		sess, readErr := readSessionFile(filepath.Join(s.dir, file.Name()))
		if readErr != nil || sess == nil {
			continue
		}
		for _, turn := range sess.Turns {
			if turn.Usage == nil || turn.Usage.TotalTokens <= 0 {
				continue
			}
			model := strings.TrimSpace(turn.Model)
			if model == "" {
				model = "unknown"
			}
			records = append(records, UsageRecord{
				SessionID:        sess.ID,
				SessionTitle:     sess.Title,
				Model:            model,
				At:               turn.At,
				PromptTokens:     turn.Usage.PromptTokens,
				CompletionTokens: turn.Usage.CompletionTokens,
				TotalTokens:      turn.Usage.TotalTokens,
			})
		}
	}
	return records
}

// UsageTotals 聚合全部会话的 token 用量：按模型拆分、今日用量与用量最高的会话
//
// 只统计带 Usage 的助手轮次：直出回答不消耗 token，不计入分母
//
// [EN] Aggregates token usage across all sessions: per model, today and top sessions.
func (s *Store) UsageTotals() UsageTotals {
	records := s.UsageRecords()
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	totals := UsageTotals{ByModel: make(map[string]Usage)}
	perSession := make([]SessionUsage, 0, 8)
	sessionIndex := make(map[string]int, 8)

	for _, record := range records {
		totals.PromptTokens += record.PromptTokens
		totals.CompletionTokens += record.CompletionTokens
		totals.TotalTokens += record.TotalTokens
		totals.Turns++
		entry := totals.ByModel[record.Model]
		entry.PromptTokens += record.PromptTokens
		entry.CompletionTokens += record.CompletionTokens
		entry.TotalTokens += record.TotalTokens
		totals.ByModel[record.Model] = entry
		if !record.At.Before(today) {
			totals.TodayTokens += record.TotalTokens
		}
		if !record.At.Before(monthStart) {
			totals.MonthTokens += record.TotalTokens
		}
		if index, ok := sessionIndex[record.SessionID]; ok {
			perSession[index].TotalTokens += record.TotalTokens
			perSession[index].Turns++
			continue
		}
		sessionIndex[record.SessionID] = len(perSession)
		perSession = append(perSession, SessionUsage{
			ID: record.SessionID, Title: record.SessionTitle, TotalTokens: record.TotalTokens, Turns: 1,
		})
	}
	totals.Sessions = len(perSession)
	sort.SliceStable(perSession, func(i, j int) bool {
		return perSession[i].TotalTokens > perSession[j].TotalTokens
	})
	if len(perSession) > 5 {
		perSession = perSession[:5]
	}
	totals.TopSessions = perSession
	return totals
}
