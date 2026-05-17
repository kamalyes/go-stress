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
package assistant

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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
	// maxSessionTurns 单个会话最多保留的轮次：上下文靠服务端摘要压缩，
	// 这里只做容量兜底，避免长会话把文件写到几十 MB
	maxSessionTurns = 400
	// maxTitleRunes 标题最大字符数，超出截断并补省略号
	maxTitleRunes = 60
)

// SessionTurn 落盘的一轮消息
//
// 故意只存角色与文本：工具卡片属于展示层的临时态，重放时由模型重新决策，
// 把工具入参/结果也存下来会让文件迅速膨胀且难以迁移
type SessionTurn struct {
	Role    string    `json:"role"`
	Content string    `json:"content"`
	At      time.Time `json:"at"`
}

// Session 一次完整对话
type Session struct {
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
	Turns     []SessionTurn `json:"turns"`
}

// SessionMeta 侧边栏列表项：不带正文，避免一次拉全部历史
type SessionMeta struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Turns     int       `json:"turns"`
}

// SessionStore 会话存储
type SessionStore struct {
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

// NewSessionStore 创建会话存储
func NewSessionStore(dir string) *SessionStore {
	if strings.TrimSpace(dir) == "" {
		dir = defaultSessionsDir()
	}
	return &SessionStore{dir: dir}
}

// Dir 会话目录，便于测试与日志排查
func (s *SessionStore) Dir() string { return s.dir }

// List 列出全部会话，按更新时间倒序（侧边栏最近在前）
func (s *SessionStore) List() ([]SessionMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []SessionMeta{}, nil
		}
		return nil, fmt.Errorf("读取会话目录失败: %w", err)
	}

	metas := make([]SessionMeta, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		session, err := readSessionFile(filepath.Join(s.dir, entry.Name()))
		if err != nil {
			// 单个文件损坏不应让整个列表不可用
			continue
		}
		metas = append(metas, SessionMeta{
			ID:        session.ID,
			Title:     session.Title,
			CreatedAt: session.CreatedAt,
			UpdatedAt: session.UpdatedAt,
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
func (s *SessionStore) nextUpdatedAtLocked(prev time.Time) time.Time {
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
func (s *SessionStore) Create(title string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nextUpdatedAtLocked(time.Time{})
	session := &Session{
		ID:        newSessionID(),
		Title:     normalizeTitle(title),
		CreatedAt: now,
		UpdatedAt: now,
		Turns:     []SessionTurn{},
	}
	if err := s.writeLocked(session); err != nil {
		return nil, err
	}
	return session, nil
}

// Get 读取单个会话
func (s *SessionStore) Get(id string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getLocked(id)
}

// Rename 重命名会话
func (s *SessionStore) Rename(id, title string) (*Session, error) {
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

// Delete 删除会话
func (s *SessionStore) Delete(id string) error {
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

// Append 追加一轮问答；首轮用户提问时顺带把标题定下来
func (s *SessionStore) Append(id string, turns ...SessionTurn) (*Session, error) {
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
		if turn.Role == "user" && (session.Title == "" || session.Title == defaultSessionTitle) {
			session.Title = titleFromText(turn.Content)
		}
	}
	if len(session.Turns) > maxSessionTurns {
		session.Turns = session.Turns[len(session.Turns)-maxSessionTurns:]
	}
	session.UpdatedAt = now

	if err := s.writeLocked(session); err != nil {
		return nil, err
	}
	return session, nil
}

const defaultSessionTitle = "新对话"

// getLocked 调用方需持锁
func (s *SessionStore) getLocked(id string) (*Session, error) {
	if !validSessionID(id) {
		return nil, fmt.Errorf("非法会话 ID")
	}
	session, err := readSessionFile(s.pathLocked(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrSessionNotFound
		}
		return nil, err
	}
	return session, nil
}

func (s *SessionStore) pathLocked(id string) string {
	return filepath.Join(s.dir, id+".json")
}

// writeLocked 原子写入，避免写一半被读到
func (s *SessionStore) writeLocked(session *Session) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("创建会话目录失败: %w", err)
	}
	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化会话失败: %w", err)
	}
	path := s.pathLocked(session.ID)
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return fmt.Errorf("写入会话失败: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保存会话失败: %w", err)
	}
	return nil
}

// ErrSessionNotFound 会话不存在（或已被删除）
var ErrSessionNotFound = fmt.Errorf("会话不存在")

// readSessionFile 读取并校验会话文件
func readSessionFile(path string) (*Session, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var session Session
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, fmt.Errorf("解析会话失败: %w", err)
	}
	if session.Turns == nil {
		session.Turns = []SessionTurn{}
	}
	return &session, nil
}

// newSessionID 生成 16 位十六进制 ID
func newSessionID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		// 兜底：时间戳保证唯一性要求不高的本地场景可用
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// validSessionID 只允许十六进制字符，杜绝路径穿越
func validSessionID(id string) bool {
	if id == "" || len(id) > 32 {
		return false
	}
	for _, ch := range id {
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') && (ch < 'A' || ch > 'F') {
			return false
		}
	}
	return true
}

// normalizeTitle 标题归一：去空白、截断
func normalizeTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return defaultSessionTitle
	}
	return clipTitle(title)
}

// titleFromText 用首轮提问生成标题
func titleFromText(text string) string {
	title := strings.TrimSpace(text)
	if title == "" {
		return defaultSessionTitle
	}
	// 只取第一行，避免多行提问把标题撑爆
	if idx := strings.IndexAny(title, "\r\n"); idx >= 0 {
		title = strings.TrimSpace(title[:idx])
	}
	return clipTitle(title)
}

// clipTitle 按字符截断标题并补省略号
func clipTitle(text string) string {
	runes := []rune(text)
	if len(runes) <= maxTitleRunes {
		return text
	}
	return string(runes[:maxTitleRunes]) + "…"
}
