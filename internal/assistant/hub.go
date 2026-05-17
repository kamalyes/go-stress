/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:00:00
 * @FilePath: \go-stress\assistant\hub.go
 * @Description: Agent Hub：跨会话总览谁在跑、谁在等授权、最近聊过什么
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

const (
	// hubRecentSessions Hub 里「最近会话」的条数
	hubRecentSessions = 8
	// hubQuestionChars 提问摘要上限：卡片只显示一行
	hubQuestionChars = 120
	// hubTokenTTL 今日 token 聚合的缓存时长：Hub 每 3 秒轮询，没必要每次重读会话文件
	hubTokenTTL = 30 * time.Second
	// hubTokenScan 统计今日 token 时最多扫描的会话数
	hubTokenScan = 60
)

// HubRun Hub 上的一行运行态
type HubRun struct {
	SessionID string `json:"session_id"`
	Title     string `json:"title"`
	Question  string `json:"question"`
	// Activity 最近一个动作：执行某工具、等授权、派发子 agent
	Activity       string    `json:"activity"`
	StartedAt      time.Time `json:"started_at"`
	ElapsedSeconds int       `json:"elapsed_seconds"`
	// PendingSteers 还没被模型取走的中途插话条数
	PendingSteers int `json:"pending_steers"`
}

// HubApproval Hub 上的一条待审批
type HubApproval struct {
	ID        string   `json:"id"`
	SessionID string   `json:"session_id"`
	Kind      string   `json:"kind"`
	Tool      string   `json:"tool,omitempty"`
	Host      string   `json:"host,omitempty"`
	Command   string   `json:"command,omitempty"`
	Path      string   `json:"path,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`

	CreatedAt      time.Time `json:"created_at"`
	WaitingSeconds int       `json:"waiting_seconds"`
	// TimeoutSeconds 多久后按拒绝处理，前端据此显示倒计时
	TimeoutSeconds int `json:"timeout_seconds"`
}

// HubSession Hub 的「最近会话」：只带列表需要的字段
type HubSession struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	UpdatedAt time.Time `json:"updated_at"`
	Turns     int       `json:"turns"`
}

// HubSnapshot Agent Hub 一次快照
type HubSnapshot struct {
	Runs      []HubRun      `json:"runs"`
	Approvals []HubApproval `json:"approvals"`
	Sessions  []HubSession  `json:"sessions"`

	Running      int       `json:"running"`
	Pending      int       `json:"pending_approvals"`
	TodayTokens  int       `json:"today_tokens"`
	ApprovalMode string    `json:"approval_mode"`
	GeneratedAt  time.Time `json:"generated_at"`
}

// HandleHub GET /api/v1/assistant/hub：跨会话总览，控制台 Agent Hub 页轮询它
func (s *Service) HandleHub(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	writeJSON(w, http.StatusOK, s.HubSnapshot())
}

// HubSnapshot 汇总当前集群里的助手运行态
func (s *Service) HubSnapshot() HubSnapshot {
	now := time.Now()
	snapshot := HubSnapshot{
		Runs:         s.activeRuns(now),
		Approvals:    s.pendingApprovals(now),
		Sessions:     s.recentSessions(),
		ApprovalMode: s.ApprovalMode(),
		TodayTokens:  s.todayTokens(now),
		GeneratedAt:  now,
	}
	snapshot.Running = len(snapshot.Runs)
	snapshot.Pending = len(snapshot.Approvals)
	return snapshot
}

// activeRuns 取全部在跑的轮次，先起的排前面
//
// 存储不可用时的临时会话没有可跳转的会话页，Hub 上不展示
func (s *Service) activeRuns(now time.Time) []HubRun {
	s.runMu.Lock()
	runs := make([]*sessionRun, 0, len(s.runs))
	for _, run := range s.runs {
		runs = append(runs, run)
	}
	s.runMu.Unlock()

	items := make([]HubRun, 0, len(runs))
	for _, run := range runs {
		if run == nil || run.sessionID == "" {
			continue
		}
		items = append(items, run.hubInfo(now))
	}
	sort.Slice(items, func(i, j int) bool { return items[i].StartedAt.Before(items[j].StartedAt) })
	return items
}

// pendingApprovals 把挂起的授权压成列表，等得最久的排前面
func (s *Service) pendingApprovals(now time.Time) []HubApproval {
	s.approvalMu.Lock()
	items := make([]HubApproval, 0, len(s.approvals))
	for _, waiter := range s.approvals {
		if waiter == nil || waiter.prompt == nil {
			continue
		}
		prompt := waiter.prompt
		createdAt := waiter.createdAt
		if createdAt.IsZero() {
			createdAt = now
		}
		items = append(items, HubApproval{
			ID:             prompt.ID,
			SessionID:      waiter.sessionID,
			Kind:           prompt.Kind,
			Tool:           prompt.Tool,
			Host:           prompt.Host,
			Command:        prompt.Command,
			Path:           prompt.Path,
			Warnings:       prompt.Warnings,
			CreatedAt:      createdAt,
			WaitingSeconds: int(now.Sub(createdAt).Seconds()),
			TimeoutSeconds: prompt.TimeoutSeconds,
		})
	}
	s.approvalMu.Unlock()

	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt.Before(items[j].CreatedAt) })
	return items
}

// recentSessions 最近聊过的会话：会话存储本身按更新时间倒序
func (s *Service) recentSessions() []HubSession {
	if s.sessions == nil {
		return nil
	}
	metas, err := s.sessions.List()
	if err != nil {
		s.log.WarnKV("读取会话列表失败", "error", err)
		return nil
	}
	if len(metas) > hubRecentSessions {
		metas = metas[:hubRecentSessions]
	}
	items := make([]HubSession, 0, len(metas))
	for _, meta := range metas {
		items = append(items, HubSession{
			ID:        meta.ID,
			Title:     meta.Title,
			UpdatedAt: meta.UpdatedAt,
			Turns:     meta.Turns,
		})
	}
	return items
}

// todayTokens 今日累计 token：带短缓存，避免 3 秒轮询反复读会话文件
func (s *Service) todayTokens(now time.Time) int {
	s.hubTokenMu.Lock()
	defer s.hubTokenMu.Unlock()

	if !s.hubTokenAt.IsZero() && now.Sub(s.hubTokenAt) < hubTokenTTL {
		return s.hubTokenSum
	}

	total := 0
	if s.sessions != nil {
		metas, err := s.sessions.List()
		if err == nil {
			for index, meta := range metas {
				// 列表按更新时间倒序：遇到第一条不是今天的就可以停
				if index >= hubTokenScan || !sameDay(meta.UpdatedAt, now) {
					break
				}
				sess, err := s.sessions.Get(meta.ID)
				if err != nil {
					continue
				}
				for _, turn := range sess.Turns {
					if turn.Usage != nil && sameDay(turn.At, now) {
						total += turn.Usage.TotalTokens
					}
				}
			}
		}
	}

	s.hubTokenAt, s.hubTokenSum = now, total
	return total
}

// sameDay 判断两个时间是否落在同一天（按本地时区）
func sameDay(at, now time.Time) bool {
	y1, m1, d1 := at.In(now.Location()).Date()
	y2, m2, d2 := now.Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

// clipLine 压成一行并截断：Hub 卡片只显示一行摘要
func clipLine(text string, max int) string {
	line := firstLine(text)
	runes := []rune(line)
	if len(runes) <= max {
		return line
	}
	return string(runes[:max]) + "…"
}

// firstLine 取第一行非空内容
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
