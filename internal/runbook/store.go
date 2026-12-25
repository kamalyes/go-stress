/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 05:00:00
 * @FilePath: \go-stress\internal\runbook\store.go
 * @Description: Runbook 存储：内置流程固定只读，草稿与自定义流程落盘在 ~/.go-stress/runbooks.json
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package runbook

import (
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

const fileName = "runbooks.json"

// DefaultPath 默认存储路径：GO_STRESS_RUNBOOK_FILE 可覆盖
func DefaultPath() string {
	if path := strings.TrimSpace(os.Getenv("GO_STRESS_RUNBOOK_FILE")); path != "" {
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

// SharedStore 进程内共享实例：助手接口与 MCP runbook_* 工具读写同一份
func SharedStore() *Store {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if shared == nil {
		shared = NewStore("")
	}
	return shared
}

// Store Runbook 存储
type Store struct {
	path string

	mu     sync.Mutex
	loaded bool
	items  []Runbook
}

// NewStore 创建存储；path 为空时用默认路径，传入目录时自动落到目录下的 runbooks.json
func NewStore(path string) *Store {
	if strings.TrimSpace(path) == "" {
		path = DefaultPath()
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		path = filepath.Join(path, fileName)
	}
	return &Store{path: path}
}

// Path 存储文件路径
func (s *Store) Path() string { return s.path }

// List 列出全部流程：内置在前，草稿与自定义按更新时间倒序
func (s *Store) List() []Runbook {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	builtin := Builtin()
	out := make([]Runbook, 0, len(builtin)+len(s.items))
	out = append(out, builtin...)
	custom := make([]Runbook, len(s.items))
	copy(custom, s.items)
	sort.Slice(custom, func(i, j int) bool { return custom[i].UpdatedAt.After(custom[j].UpdatedAt) })
	out = append(out, custom...)
	return out
}

// Get 按 ID 查找：内置流程与落盘流程都支持
func (s *Store) Get(id string) (Runbook, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Runbook{}, false
	}
	for _, rb := range Builtin() {
		if strings.EqualFold(rb.ID, id) {
			return rb, true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	for i := range s.items {
		if strings.EqualFold(s.items[i].ID, id) {
			return s.items[i], true
		}
	}
	return Runbook{}, false
}

// Match 按用户需求文本给流程打分，返回最相关的前几条
func (s *Store) Match(query string, limit int) []Scored {
	query = strings.ToLower(strings.TrimSpace(query))
	if limit <= 0 {
		limit = 3
	}
	scored := make([]Scored, 0, 6)
	for _, rb := range s.List() {
		score := scoreRunbook(rb, query)
		if score <= 0 {
			continue
		}
		scored = append(scored, Scored{Runbook: rb, Score: score})
	}
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].Score > scored[j].Score })
	if len(scored) > limit {
		scored = scored[:limit]
	}
	return scored
}

// Scored 匹配结果
type Scored struct {
	Runbook Runbook `json:"runbook"`
	Score   float64 `json:"score"`
}

// scoreRunbook 关键词/别名/标题命中的简单加权打分
func scoreRunbook(rb Runbook, query string) float64 {
	if query == "" {
		return 1
	}
	score := 0.0
	haystack := strings.ToLower(rb.ID + " " + rb.Title + " " + rb.Scenario + " " + rb.Category)
	for _, keyword := range rb.Keywords {
		if strings.Contains(query, strings.ToLower(keyword)) {
			score += 3
		}
	}
	for _, alias := range rb.Aliases {
		if strings.Contains(query, strings.ToLower(alias)) {
			score += 4
		}
	}
	for _, token := range strings.Fields(query) {
		if len([]rune(token)) >= 2 && strings.Contains(haystack, token) {
			score += 1
		}
	}
	return score
}

// Upsert 新增或更新自定义/草稿流程；内置 ID 不可覆盖
func (s *Store) Upsert(rb Runbook) (Runbook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	rb.ID = strings.TrimSpace(rb.ID)
	rb.Title = strings.TrimSpace(rb.Title)
	if rb.Title == "" {
		return Runbook{}, fmt.Errorf("title 不能为空")
	}
	if len(rb.Steps) == 0 {
		return Runbook{}, fmt.Errorf("steps 不能为空")
	}
	for _, builtin := range Builtin() {
		if strings.EqualFold(builtin.ID, rb.ID) {
			return Runbook{}, fmt.Errorf("内置 Runbook 不可覆盖: %s", builtin.ID)
		}
	}
	if rb.ID == "" {
		rb.ID = fmt.Sprintf("rb-%d", time.Now().UnixNano())
	}
	if rb.Status == "" || rb.Status == StatusBuiltin {
		rb.Status = StatusCustom
	}

	now := time.Now()
	for i := range s.items {
		if s.items[i].ID != rb.ID {
			continue
		}
		rb.CreatedAt = s.items[i].CreatedAt
		rb.UpdatedAt = now
		s.items[i] = rb
		if err := s.saveLocked(); err != nil {
			return Runbook{}, err
		}
		return rb, nil
	}
	rb.CreatedAt = now
	rb.UpdatedAt = now
	s.items = append(s.items, rb)
	if err := s.saveLocked(); err != nil {
		return Runbook{}, err
	}
	return rb, nil
}

// Approve 把经验草拟的 draft 提升为正式自定义 Runbook
func (s *Store) Approve(id string) (Runbook, error) {
	rb, ok := s.Get(id)
	if !ok {
		return Runbook{}, fmt.Errorf("Runbook 不存在: %s", id)
	}
	if rb.Status == StatusBuiltin {
		return Runbook{}, fmt.Errorf("内置 Runbook 无需确认: %s", id)
	}
	rb.Status = StatusCustom
	return s.Upsert(rb)
}

// Delete 删除自定义/草稿流程
func (s *Store) Delete(id string) error {
	for _, builtin := range Builtin() {
		if strings.EqualFold(builtin.ID, id) {
			return fmt.Errorf("内置 Runbook 不可删除: %s", id)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	for i := range s.items {
		if s.items[i].ID != id {
			continue
		}
		s.items = append(s.items[:i], s.items[i+1:]...)
		return s.saveLocked()
	}
	return fmt.Errorf("Runbook 不存在: %s", id)
}

// ListDrafts 只要草稿
func (s *Store) ListDrafts() []Runbook {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	drafts := make([]Runbook, 0, len(s.items))
	for i := range s.items {
		if s.items[i].Status == StatusDraft {
			drafts = append(drafts, s.items[i])
		}
	}
	return drafts
}

// ReplaceDrafts 用新一批草稿替换旧草稿；已确认或自定义的流程保持不动
func (s *Store) ReplaceDrafts(drafts []Runbook) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	kept := make([]Runbook, 0, len(s.items)+len(drafts))
	for i := range s.items {
		if s.items[i].Status == StatusDraft {
			continue
		}
		kept = append(kept, s.items[i])
	}
	now := time.Now()
	seen := make(map[string]bool, len(drafts))
	for _, draft := range drafts {
		if draft.ID == "" || seen[draft.ID] {
			continue
		}
		seen[draft.ID] = true
		draft.Status = StatusDraft
		if draft.CreatedAt.IsZero() {
			draft.CreatedAt = now
		}
		draft.UpdatedAt = now
		kept = append(kept, draft)
	}
	s.items = kept
	return s.saveLocked()
}

// loadLocked 首次访问读盘，损坏文件先备份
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
	var items []Runbook
	if err := json.Unmarshal(data, &items); err != nil {
		backup := fmt.Sprintf("%s.corrupt-%d", s.path, time.Now().Unix())
		_ = os.Rename(s.path, backup)
		return
	}
	s.items = items
}

// saveLocked 原子落盘
func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("创建 Runbook 目录失败: %w", err)
	}
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化 Runbook 失败: %w", err)
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return fmt.Errorf("保存 Runbook 失败: %w", err)
	}
	if err := os.Rename(temp, s.path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保存 Runbook 失败: %w", err)
	}
	return nil
}
