/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:10:00
 * @FilePath: \go-stress\assistant\sessions.go
 * @Description: 助手会话存储：每次对话一个 JSON 文件，支持列表/新建/重命名/删除
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package session

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// sessionsDirName 会话目录名，与 llm.json 同放在 ~/.go-stress/ 下
	sessionsDirName = "assistant-sessions"
	// maxTurns 单个会话最多保留的轮次：上下文靠服务端摘要压缩，
	// 这里只做容量兜底，避免长会话把文件写到几十 MB
	maxTurns = 400
	// maxTitleRunes 标题最大字符数，超出截断并补省略号
	maxTitleRunes = 60
)

// Turn 落盘的一轮消息
//
// 正文之外还存了这一轮的运行统计：刷新页面后底部的「任务耗时 / 步数 / 消耗」
// 要靠它还原，否则同样一段对话刷新前后信息不一致，看起来像数据丢了
// 工具调用只留「名字 + 截断后的入参/结果」，够展开回看，又不至于把文件撑大
type Turn struct {
	Role    string    `json:"role"`
	Content string    `json:"content"`
	At      time.Time `json:"at"`
	// Images 用户上传的图片（data URL 或 http 地址），刷新后仍能回显缩略图
	Images []string `json:"images,omitempty"`

	// Steps / ToolCalls 本轮模型步数与工具调用次数
	Steps     int `json:"steps,omitempty"`
	ToolCalls int `json:"tool_calls,omitempty"`
	// ElapsedMS 本轮总耗时（毫秒）
	ElapsedMS int64 `json:"elapsed_ms,omitempty"`
	// Model 本轮使用的模型名：token 统计要按模型拆分
	// | [EN] model used by this turn, so usage can be broken down by model
	Model string `json:"model,omitempty"`
	// Usage token 用量；老会话文件里没有这个字段，读出来是 nil
	Usage *Usage `json:"usage,omitempty"`
	// Direct 内置直出回答：没调用模型，因此没有 token 消耗
	Direct bool `json:"direct,omitempty"`
	// Tools 本轮调用过的工具：刷新后仍能展开回看每一步的过程
	Tools []ToolRecord `json:"tools,omitempty"`
	// Timeline 本轮时间线：模型决策、工具调用、授权结论与耗时、token，用于回放与导出
	// | [EN] per-turn timeline for replay and export
	Timeline []TimelineEvent `json:"timeline,omitempty"`
}

// TimelineEvent 会话时间线里的一条事件
//
// # AtMS 是相对本轮开始的毫秒偏移：回放时按偏移还原节奏，导出时换算成可读时间
//
// [EN] One event on the session timeline; AtMS is the offset from the turn start.
type TimelineEvent struct {
	Seq       int    `json:"seq"`
	Type      string `json:"type"` // model / tool / approval / agent / goal / error / done
	AtMS      int64  `json:"at_ms"`
	Name      string `json:"name,omitempty"`
	Detail    string `json:"detail,omitempty"`
	OK        *bool  `json:"ok,omitempty"`
	ElapsedMS int64  `json:"elapsed_ms,omitempty"`
	Tokens    int    `json:"tokens,omitempty"`
	Decision  string `json:"decision,omitempty"` // approval: allow / deny / timeout
	Scope     string `json:"scope,omitempty"`    // approval: session / always
}

// ToolRecord 落盘的一次工具调用
//
// 只留展示需要的字段，入参与结果都截断：完整输出动辄几十 KB，
// 全存进会话文件既慢又没必要
type ToolRecord struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Arguments string `json:"arguments,omitempty"`
	OK        bool   `json:"ok"`
	Content   string `json:"content,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	ElapsedMS int64  `json:"elapsed_ms,omitempty"`
}

// Usage token 用量（与 SSE 事件里的口径一致）
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// GoalCriterion 目标闸门的一条判定项
//
// [EN] One criterion of the session goal gate.
type GoalCriterion struct {
	Metric    string  `json:"metric"`
	Condition string  `json:"condition"`
	Actual    float64 `json:"actual"`
	Passed    bool    `json:"passed"`
}

// Goal 会话级目标闸门状态
//
// 由 stress_run / stress_goal_check 的工具结果推导而来，结束时写入会话文件，
// 刷新后仍能看到这一轮压测是否达成验收目标
//
// [EN] Session-level goal gate derived from stress tool results and persisted with the session.
type Goal struct {
	Status    string          `json:"status"` // met / unmet / skipped
	Summary   string          `json:"summary,omitempty"`
	Criteria  []GoalCriterion `json:"criteria,omitempty"`
	RunID     string          `json:"run_id,omitempty"`
	UpdatedAt time.Time       `json:"updated_at,omitempty"`
}

// ContextSummary 会话上下文摘要层：Index + Summary 取代被压缩的旧轮次
//
// # Key 是被压缩内容的指纹：内容没变时直接复用，不必每轮重新调模型
//
// [EN] Context summary layer replacing compacted older turns. Key fingerprints the covered
// [EN] content so unchanged history is reused without another model call.
type ContextSummary struct {
	Key          string    `json:"key,omitempty"`
	Text         string    `json:"text,omitempty"`
	Index        []string  `json:"index,omitempty"`
	CoveredTurns int       `json:"covered_turns,omitempty"`
	UpdatedAt    time.Time `json:"updated_at,omitempty"`
}

// Session 一次完整对话
type Session struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Archived 归档标记：归档后收进侧边栏「已归档」，可随时恢复
	// | [EN] archived sessions collapse into the sidebar archive until restored
	Archived bool   `json:"archived,omitempty"`
	Turns    []Turn `json:"turns"`
	// Goal 会话级目标闸门：最近一次压测工具返回的目标判定
	// | [EN] latest goal verdict reported by stress tools
	Goal *Goal `json:"goal,omitempty"`
	// Summary 上下文摘要层：旧轮次压缩后的摘要与索引，刷新后仍能续接
	// | [EN] persisted summary and index of compacted older turns
	Summary *ContextSummary `json:"summary,omitempty"`
}

// Meta 侧边栏列表项：不带正文，避免一次拉全部历史
type Meta struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Archived  bool      `json:"archived,omitempty"`
	Turns     int       `json:"turns"`
}

// Store 会话存储
type Store struct {
	dir string
	mu  sync.Mutex
	// lastUpdated 本实例最近一次写入的更新时间，用于保证时间戳严格递增
	lastUpdated time.Time
}

// defaultSessionsDir 会话目录：GO_STRESS_ASSISTANT_SESSIONS 可覆盖
func defaultSessionsDir() string {
	if dir := strings.TrimSpace(os.Getenv("GO_STRESS_ASSISTANT_SESSIONS")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return sessionsDirName
	}
	return filepath.Join(home, ".go-stress", sessionsDirName)
}

// NewStore 创建会话存储
func NewStore(dir string) *Store {
	if strings.TrimSpace(dir) == "" {
		dir = defaultSessionsDir()
	}
	return &Store{dir: dir}
}

// Dir 会话目录，便于测试与日志排查
func (s *Store) Dir() string { return s.dir }

// List 列出全部会话，按更新时间倒序（侧边栏最近在前）
func (s *Store) List() ([]Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []Meta{}, nil
		}
		return nil, fmt.Errorf("读取会话目录失败: %w", err)
	}

	metas := make([]Meta, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		session, err := readSessionFile(filepath.Join(s.dir, entry.Name()))
		if err != nil {
			// 单个文件损坏不应让整个列表不可用
			continue
		}
		metas = append(metas, Meta{
			ID:        session.ID,
			Title:     session.Title,
			CreatedAt: session.CreatedAt,
			UpdatedAt: session.UpdatedAt,
			Archived:  session.Archived,
			Turns:     len(session.Turns),
		})
	}

	sort.Slice(metas, func(i, j int) bool {
		if !metas[i].UpdatedAt.Equal(metas[j].UpdatedAt) {
			return metas[i].UpdatedAt.After(metas[j].UpdatedAt)
		}
		if !metas[i].CreatedAt.Equal(metas[j].CreatedAt) {
			return metas[i].CreatedAt.After(metas[j].CreatedAt)
		}
		return metas[i].ID < metas[j].ID
	})
	return metas, nil
}

// nextUpdatedAtLocked 生成严格递增的更新时间，调用方需持锁
//
// Windows 时钟粒度较粗时，连续操作（如新建后立即追加）可能拿到同一时刻，
// 导致「最近更新排最前」出现并列；这里同时与本次会话旧值、本实例最近写入值比较，
// 不晚于它们时推进 1ns，保证顺序稳定
func (s *Store) nextUpdatedAtLocked(prev time.Time) time.Time {
	now := time.Now()
	if !now.After(prev) {
		now = prev.Add(time.Nanosecond)
	}
	if !now.After(s.lastUpdated) {
		now = s.lastUpdated.Add(time.Nanosecond)
	}
	s.lastUpdated = now
	return now
}

// Create 新建会话；title 为空时用「新对话」占位，首轮提问后自动改名
func (s *Store) Create(title string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nextUpdatedAtLocked(time.Time{})
	session := &Session{
		ID:        newSessionID(),
		Title:     normalizeTitle(title),
		CreatedAt: now,
		UpdatedAt: now,
		Turns:     []Turn{},
	}
	if err := s.writeLocked(session); err != nil {
		return nil, err
	}
	return session, nil
}

// Get 读取单个会话
func (s *Store) Get(id string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getLocked(id)
}

// Rename 重命名会话
func (s *Store) Rename(id, title string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, err := s.getLocked(id)
	if err != nil {
		return nil, err
	}
	session.Title = normalizeTitle(title)
	session.UpdatedAt = s.nextUpdatedAtLocked(session.UpdatedAt)
	if err := s.writeLocked(session); err != nil {
		return nil, err
	}
	return session, nil
}

// SetArchived 归档或恢复会话：只改归档标记与更新时间，不动对话内容
//
// [EN] Toggles the archived flag without touching conversation turns.
func (s *Store) SetArchived(id string, archived bool) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, err := s.getLocked(id)
	if err != nil {
		return nil, err
	}
	if session.Archived == archived {
		return session, nil
	}
	session.Archived = archived
	session.UpdatedAt = s.nextUpdatedAtLocked(session.UpdatedAt)
	if err := s.writeLocked(session); err != nil {
		return nil, err
	}
	return session, nil
}

// Rewind 截断到前 keep 轮：重试 / 编辑重发时先回退，再按新提问重跑
//
// keep 小于 0 按 0 处理，超过现有轮数时不动；截断后顺手刷新更新时间
func (s *Store) Rewind(id string, keep int) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, err := s.getLocked(id)
	if err != nil {
		return nil, err
	}
	if keep < 0 {
		keep = 0
	}
	if keep >= len(session.Turns) {
		return session, nil
	}
	session.Turns = append([]Turn(nil), session.Turns[:keep]...)
	session.UpdatedAt = s.nextUpdatedAtLocked(session.UpdatedAt)
	if err := s.writeLocked(session); err != nil {
		return nil, err
	}
	return session, nil
}

// SetGoal 写入会话级目标闸门状态
//
// 目标由工具结果推导，属于运行结论而非用户输入：覆盖写入，不改动轮次
//
// [EN] Overwrites the session goal verdict without touching conversation turns.
func (s *Store) SetGoal(id string, goal *Goal) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, err := s.getLocked(id)
	if err != nil {
		return nil, err
	}
	if goal == nil {
		return session, nil
	}
	cp := *goal
	if len(goal.Criteria) > 0 {
		cp.Criteria = append([]GoalCriterion(nil), goal.Criteria...)
	}
	cp.UpdatedAt = s.nextUpdatedAtLocked(session.UpdatedAt)
	session.Goal = &cp
	session.UpdatedAt = cp.UpdatedAt
	if err := s.writeLocked(session); err != nil {
		return nil, err
	}
	return session, nil
}

// SetSummary 写入上下文摘要层
//
// 摘要属于上下文运行状态：覆盖写入，不改变轮次与标题
//
// [EN] Overwrites the persisted context summary without touching turns or title.
func (s *Store) SetSummary(id string, summary *ContextSummary) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, err := s.getLocked(id)
	if err != nil {
		return err
	}
	if summary == nil {
		session.Summary = nil
	} else {
		cp := *summary
		if len(summary.Index) > 0 {
			cp.Index = append([]string(nil), summary.Index...)
		}
		cp.UpdatedAt = s.nextUpdatedAtLocked(session.UpdatedAt)
		session.Summary = &cp
		session.UpdatedAt = cp.UpdatedAt
	}
	return s.writeLocked(session)
}

// GetSummary 读取上下文摘要层；没有时返回 nil
//
// [EN] Returns the persisted context summary, or nil.
func (s *Store) GetSummary(id string) *ContextSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, err := s.getLocked(id)
	if err != nil || session == nil || session.Summary == nil {
		return nil
	}
	cp := *session.Summary
	cp.Index = append([]string(nil), session.Summary.Index...)
	return &cp
}

// Delete 删除会话
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.getLocked(id); err != nil {
		return err
	}
	if err := os.Remove(s.pathLocked(id)); err != nil {
		return fmt.Errorf("删除会话失败: %w", err)
	}
	return nil
}

// Rewrite 用给定轮次整体替换会话内容
//
// 用于删除中间片段（例如清空 SQL 工作台写入的记忆）：
// Rewind 只能从尾部截断，做不到按来源挑着删
func (s *Store) Rewrite(id string, turns []Turn) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, err := s.getLocked(id)
	if err != nil {
		return nil, err
	}
	now := s.nextUpdatedAtLocked(session.UpdatedAt)
	clean := make([]Turn, 0, len(turns))
	for _, turn := range turns {
		if turn.At.IsZero() {
			turn.At = now
		}
		clean = append(clean, turn)
	}
	session.Turns = clean
	session.UpdatedAt = now
	if err := s.writeLocked(session); err != nil {
		return nil, err
	}
	return session, nil
}

// Append 追加一轮问答；首轮用户提问时顺带把标题定下来
func (s *Store) Append(id string, turns ...Turn) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, err := s.getLocked(id)
	if err != nil {
		return nil, err
	}

	now := s.nextUpdatedAtLocked(session.UpdatedAt)
	for _, turn := range turns {
		if turn.At.IsZero() {
			turn.At = now
		}
		session.Turns = append(session.Turns, turn)
		if turn.Role == "user" && (session.Title == "" || session.Title == DefaultTitle) {
			session.Title = titleFromText(turn.Content)
		}
	}
	if len(session.Turns) > maxTurns {
		session.Turns = session.Turns[len(session.Turns)-maxTurns:]
	}
	session.UpdatedAt = now

	if err := s.writeLocked(session); err != nil {
		return nil, err
	}
	return session, nil
}
