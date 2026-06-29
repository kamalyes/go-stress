/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:10:00
 * @FilePath: \go-stress\internal\assistant\session\files.go
 * @Description: 会话文件读写、编号、标题与分叉
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const DefaultTitle = "新对话"

// getLocked 调用方需持锁
func (s *Store) getLocked(id string) (*Session, error) {
	if !ValidID(id) {
		return nil, fmt.Errorf("非法会话 ID")
	}
	session, err := readSessionFile(s.pathLocked(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return session, nil
}

func (s *Store) pathLocked(id string) string {
	return filepath.Join(s.dir, id+".json")
}

// writeLocked 原子写入，避免写一半被读到
func (s *Store) writeLocked(session *Session) error {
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

// ErrNotFound 会话不存在（或已被删除）
var ErrNotFound = fmt.Errorf("会话不存在")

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
		session.Turns = []Turn{}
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

// ValidID 只允许十六进制字符，杜绝路径穿越
func ValidID(id string) bool {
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
		return DefaultTitle
	}
	return clipTitle(title)
}

// titleFromText 用首轮提问生成标题
func titleFromText(text string) string {
	title := strings.TrimSpace(text)
	if title == "" {
		return DefaultTitle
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

// Fork 从指定会话复制分支：keep 为保留轮数（负数或超界表示完整克隆）
//
// 新会话独立落盘，不修改源会话；完整克隆时保留摘要与目标，便于延续上下文
//
// [EN] Forks a session keeping the first keep turns (-1 or overflow clones everything).
// [EN] The source session is untouched; summaries and goals are carried over only on full clones.
func (s *Store) Fork(id string, keep int, title string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	source, err := s.getLocked(id)
	if err != nil {
		return nil, err
	}
	full := keep < 0 || keep >= len(source.Turns)
	if full {
		keep = len(source.Turns)
	}
	now := s.nextUpdatedAtLocked(time.Time{})
	newTitle := strings.TrimSpace(title)
	if newTitle == "" {
		newTitle = strings.TrimSpace(source.Title)
		if newTitle == "" {
			newTitle = DefaultTitle
		}
		newTitle += " · 分支"
	}
	turns := make([]Turn, keep)
	copy(turns, source.Turns[:keep])
	forked := &Session{
		ID:        newSessionID(),
		Title:     clipTitle(newTitle),
		CreatedAt: now,
		UpdatedAt: now,
		Turns:     turns,
	}
	if full {
		forked.Summary = source.Summary
		forked.Goal = source.Goal
	}
	if err := s.writeLocked(forked); err != nil {
		return nil, err
	}
	return forked, nil
}
