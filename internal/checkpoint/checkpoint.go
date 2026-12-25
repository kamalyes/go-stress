/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 05:00:00
 * @FilePath: \go-stress\internal\checkpoint\checkpoint.go
 * @Description: 任务检查点（Task Card）：长任务/上下文压缩前落盘，新会话可续接
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package checkpoint

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 任务状态
const (
	StatusOpen    = "open"
	StatusPaused  = "paused"
	StatusBlocked = "blocked"
	StatusDone    = "done"
)

// 步骤状态
const (
	StepTodo    = "todo"
	StepDoing   = "doing"
	StepDone    = "done"
	StepBlocked = "blocked"
)

const (
	fileName       = "checkpoints.json"
	maxCards       = 200
	maxTitleRunes  = 80
	maxFieldRunes  = 600
	maxItemsPerKey = 20
)

// Step 检查点里的一步：标题、状态与验证证据
type Step struct {
	Title    string `json:"title"`
	Status   string `json:"status"`
	Evidence string `json:"evidence,omitempty"`
}

// Card 任务卡片：目标、步骤、证据、决策、阻塞、下一步与危险操作态
type Card struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Goal      string `json:"goal,omitempty"`
	Project   string `json:"project,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	// Status open 进行中 / paused 暂停 / blocked 阻塞 / done 已完成
	Status string `json:"status"`
	// Source manual 手动 / tool 工具写入 / compact 上下文压缩前自动落盘
	Source string `json:"source,omitempty"`
	// Target 压测目标：环境名或被测地址
	Target string `json:"target,omitempty"`
	// RunID / TaskID 关联的压测运行或集群任务，续接时据此继续读报告
	RunID  string `json:"run_id,omitempty"`
	TaskID string `json:"task_id,omitempty"`
	// Criteria 达标线，如「p95<=300ms」「成功率>=99.5%」
	Criteria  []string `json:"criteria,omitempty"`
	Steps     []Step   `json:"steps,omitempty"`
	Evidence  []string `json:"evidence,omitempty"`
	Decisions []string `json:"decisions,omitempty"`
	Blockers  []string `json:"blockers,omitempty"`
	Next      []string `json:"next,omitempty"`
	// Danger 危险操作状态：是否有未推送提交、未回滚改动等，续接时提醒
	Danger    string    `json:"danger,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Store 检查点存储：单个 JSON 文件，读写都加锁
type Store struct {
	path string

	mu     sync.Mutex
	loaded bool
	cards  []Card
}

// DefaultPath 默认存储路径：GO_STRESS_CHECKPOINT_FILE 可覆盖
func DefaultPath() string {
	if path := strings.TrimSpace(os.Getenv("GO_STRESS_CHECKPOINT_FILE")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fileName
	}
	return filepath.Join(home, ".go-stress", fileName)
}

var (
	sharedMu sync.Mutex
	shared   *Store
)

// SharedStore 进程内共享实例：助手服务与 MCP task_checkpoint 工具共用同一份
func SharedStore() *Store {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if shared == nil {
		shared = NewStore("")
	}
	return shared
}

// NewStore 创建存储；path 为空时用默认路径，传入目录时自动落到目录下的 checkpoints.json
func NewStore(path string) *Store {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		path = filepath.Join(path, fileName)
	}
	return &Store{path: path}
}

// Path 当前存储文件路径
func (s *Store) Path() string { return s.path }

// List 列出全部卡片，最近更新的在前
func (s *Store) List() []Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	out := make([]Card, len(s.cards))
	copy(out, s.cards)
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

// Get 按 ID 取一张卡片
func (s *Store) Get(id string) (Card, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	for i := range s.cards {
		if s.cards[i].ID == id {
			return s.cards[i], true
		}
	}
	return Card{}, false
}

// LatestOpen 最近一个未完成卡片：优先同项目，没有同项目时取全局最近一条
func (s *Store) LatestOpen(project string) *Card {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	project = strings.ToLower(strings.TrimSpace(project))
	var best, projectBest *Card
	for i := range s.cards {
		card := s.cards[i]
		if card.Status == StatusDone {
			continue
		}
		copyCard := card
		if best == nil || copyCard.UpdatedAt.After(best.UpdatedAt) {
			best = &copyCard
		}
		if project != "" && strings.ToLower(card.Project) == project {
			if projectBest == nil || copyCard.UpdatedAt.After(projectBest.UpdatedAt) {
				projectBest = &copyCard
			}
		}
	}
	if projectBest != nil {
		return projectBest
	}
	return best
}

// Save 新建或更新卡片：ID 为空时按 SessionID 复用未完成卡片，避免同一会话产生多张
func (s *Store) Save(card Card) (Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	card = normalizeCard(card)
	if card.Title == "" {
		return Card{}, fmt.Errorf("title 不能为空")
	}
	if card.ID == "" && card.SessionID != "" {
		// 同会话已有未完成卡片：沿用它的 ID 与创建时间
		for i := range s.cards {
			existing := &s.cards[i]
			if existing.SessionID == card.SessionID && existing.Status != StatusDone {
				card.ID = existing.ID
				card.CreatedAt = existing.CreatedAt
				break
			}
		}
	}

	now := time.Now()
	for i := range s.cards {
		existing := &s.cards[i]
		if existing.ID != card.ID {
			continue
		}
		if card.CreatedAt.IsZero() {
			card.CreatedAt = existing.CreatedAt
		}
		card.UpdatedAt = now
		s.cards[i] = card
		s.evictLocked()
		if err := s.saveLocked(); err != nil {
			return Card{}, err
		}
		return card, nil
	}

	if card.ID == "" {
		card.ID = newID()
	}
	card.CreatedAt = now
	card.UpdatedAt = now
	s.cards = append(s.cards, card)
	s.evictLocked()
	if err := s.saveLocked(); err != nil {
		return Card{}, err
	}
	return card, nil
}

// Close 把卡片标记为完成
func (s *Store) Close(id string) (Card, error) {
	card, ok := s.Get(id)
	if !ok {
		return Card{}, fmt.Errorf("检查点不存在: %s", id)
	}
	card.Status = StatusDone
	return s.Save(card)
}

// Delete 删除一张卡片
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	for i := range s.cards {
		if s.cards[i].ID != id {
			continue
		}
		s.cards = append(s.cards[:i], s.cards[i+1:]...)
		return s.saveLocked()
	}
	return fmt.Errorf("检查点不存在: %s", id)
}

// normalizeCard 规范化字段：状态缺省 open，步骤状态缺省 todo，裁剪超长内容
func normalizeCard(card Card) Card {
	card.ID = strings.TrimSpace(card.ID)
	card.Title = clip(strings.TrimSpace(card.Title), maxTitleRunes)
	card.Goal = clip(strings.TrimSpace(card.Goal), maxFieldRunes)
	card.Project = strings.TrimSpace(card.Project)
	card.SessionID = strings.TrimSpace(card.SessionID)
	card.Source = strings.TrimSpace(card.Source)
	card.Target = clip(strings.TrimSpace(card.Target), maxTitleRunes)
	card.RunID = strings.TrimSpace(card.RunID)
	card.TaskID = strings.TrimSpace(card.TaskID)
	card.Criteria = normalizeList(card.Criteria)
	card.Danger = clip(strings.TrimSpace(card.Danger), maxFieldRunes)
	switch card.Status {
	case StatusOpen, StatusPaused, StatusBlocked, StatusDone:
	default:
		card.Status = StatusOpen
	}
	steps := make([]Step, 0, len(card.Steps))
	for _, step := range card.Steps {
		title := clip(strings.TrimSpace(step.Title), maxTitleRunes)
		if title == "" {
			continue
		}
		status := strings.ToLower(strings.TrimSpace(step.Status))
		switch status {
		case StepTodo, StepDoing, StepDone, StepBlocked:
		default:
			status = StepTodo
		}
		steps = append(steps, Step{
			Title:    title,
			Status:   status,
			Evidence: clip(strings.TrimSpace(step.Evidence), maxFieldRunes),
		})
		if len(steps) >= maxItemsPerKey {
			break
		}
	}
	card.Steps = steps
	card.Evidence = normalizeList(card.Evidence)
	card.Decisions = normalizeList(card.Decisions)
	card.Blockers = normalizeList(card.Blockers)
	card.Next = normalizeList(card.Next)
	return card
}

func normalizeList(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		text := clip(strings.TrimSpace(item), maxFieldRunes)
		if text == "" {
			continue
		}
		out = append(out, text)
		if len(out) >= maxItemsPerKey {
			break
		}
	}
	return out
}

func clip(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

func newID() string {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("cp-%x", time.Now().UnixNano())
	}
	return "cp-" + hex.EncodeToString(buf)
}

// evictLocked 超上限时丢弃最旧的已结束卡片，未完成的优先保留
func (s *Store) evictLocked() {
	if len(s.cards) <= maxCards {
		return
	}
	sort.SliceStable(s.cards, func(i, j int) bool {
		// 未完成的排前面；同状态按更新时间倒序
		openI := s.cards[i].Status != StatusDone
		openJ := s.cards[j].Status != StatusDone
		if openI != openJ {
			return openI
		}
		return s.cards[i].UpdatedAt.After(s.cards[j].UpdatedAt)
	})
	s.cards = s.cards[:maxCards]
}

// loadLocked 首次访问时读盘；损坏文件先备份再以空集启动
func (s *Store) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true

	data, err := os.ReadFile(s.path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return
		}
		return
	}
	var cards []Card
	if err := json.Unmarshal(data, &cards); err != nil {
		backup := fmt.Sprintf("%s.corrupt-%d", s.path, time.Now().Unix())
		_ = os.Rename(s.path, backup)
		return
	}
	s.cards = cards
}

// saveLocked 原子写盘
func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("创建检查点目录失败: %w", err)
	}
	data, err := json.MarshalIndent(s.cards, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化检查点失败: %w", err)
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return fmt.Errorf("保存检查点失败: %w", err)
	}
	if err := os.Rename(temp, s.path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保存检查点失败: %w", err)
	}
	return nil
}

// RenderBlock 把卡片渲染成可注入提示词的续接片段
func (c *Card) RenderBlock() string {
	if c == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("## 未完成任务检查点（跨会话续接）\n")
	b.WriteString(fmt.Sprintf("- 标题：%s\n", c.Title))
	if c.Goal != "" {
		b.WriteString(fmt.Sprintf("- 目标：%s\n", c.Goal))
	}
	b.WriteString(fmt.Sprintf("- 状态：%s；更新时间：%s\n", c.Status, c.UpdatedAt.Format("2006-01-02 15:04")))
	if c.Target != "" {
		b.WriteString("- 压测目标：" + c.Target + "\n")
	}
	if c.RunID != "" {
		b.WriteString("- run_id：" + c.RunID + "\n")
	}
	if c.TaskID != "" {
		b.WriteString("- task_id：" + c.TaskID + "\n")
	}
	if len(c.Criteria) > 0 {
		b.WriteString("- 达标线：" + strings.Join(c.Criteria, "；") + "\n")
	}
	if len(c.Steps) > 0 {
		b.WriteString("- 步骤：")
		parts := make([]string, 0, len(c.Steps))
		for _, step := range c.Steps {
			line := fmt.Sprintf("[%s] %s", step.Status, step.Title)
			if step.Evidence != "" {
				line += "（证据：" + step.Evidence + "）"
			}
			parts = append(parts, line)
		}
		b.WriteString(strings.Join(parts, "；"))
		b.WriteString("\n")
	}
	if len(c.Blockers) > 0 {
		b.WriteString("- 阻塞：" + strings.Join(c.Blockers, "；") + "\n")
	}
	if len(c.Next) > 0 {
		b.WriteString("- 下一步：" + strings.Join(c.Next, "；") + "\n")
	}
	if len(c.Decisions) > 0 {
		b.WriteString("- 已有决策：" + strings.Join(c.Decisions, "；") + "\n")
	}
	if len(c.Evidence) > 0 {
		b.WriteString("- 已验证证据：" + strings.Join(c.Evidence, "；") + "\n")
	}
	if c.Danger != "" {
		b.WriteString("- 危险操作态：" + c.Danger + "\n")
	}
	b.WriteString("- 续接规则：先向用户确认是否从上次进度继续；已完成的步骤不要重做，直接从「下一步」继续\n")
	return b.String()
}
