/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\notify\center.go
 * @Description: 控制台通知中心：有界保留最近 200 条，支持未读过滤、已读与移除，并发安全
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package notify

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// MaxNotifications 内存里保留的通知条数上限，超出后丢弃最旧的
	// [EN] Maximum notifications kept in memory; oldest entries are trimmed.
	MaxNotifications = 200

	// 通知级别
	LevelInfo    = "info"
	LevelWarn    = "warn"
	LevelError   = "error"
	LevelSuccess = "success"
)

// Notification 一条控制台通知
//
// [EN] One console notification entry.
type Notification struct {
	ID      string    `json:"id"`
	Level   string    `json:"level"`
	Source  string    `json:"source,omitempty"`
	Title   string    `json:"title"`
	Message string    `json:"message,omitempty"`
	At      time.Time `json:"at"`
	Read    bool      `json:"read"`
	Link    string    `json:"link,omitempty"`
}

// Center 有界通知中心：可选落盘到 JSON 文件，重启后保留未读状态
//
// [EN] Bounded notification center optionally persisted to a JSON file across restarts.
type Center struct {
	mu sync.Mutex
	// items 按时间从旧到新保存；列表输出时倒序取最新
	items []Notification
	seq   uint64
	now   func() time.Time
	// path 为空时仅内存保存；非空时每次变更原子写盘
	// | [EN] empty path keeps notifications in memory; otherwise every mutation is atomically saved
	path string
}

// New 创建通知中心
//
// [EN] Creates a notification center.
func New() *Center {
	return &Center{now: time.Now}
}

// Open 打开或创建落盘通知中心：文件不存在时从空列表开始，损坏时报错
//
// [EN] Opens or creates a persisted center; missing files start empty and corrupt files error.
func Open(path string) (*Center, error) {
	center := &Center{now: time.Now, path: strings.TrimSpace(path)}
	if center.path == "" {
		return center, nil
	}
	data, err := os.ReadFile(center.path)
	if err != nil {
		if os.IsNotExist(err) {
			return center, nil
		}
		return nil, fmt.Errorf("读取通知文件失败: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return center, nil
	}
	var snapshot persistedCenter
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, fmt.Errorf("解析通知文件失败: %w", err)
	}
	center.seq = snapshot.Seq
	center.items = snapshot.Items
	for i := range center.items {
		center.items[i].Level = normalizeLevel(center.items[i].Level)
	}
	if len(center.items) > MaxNotifications {
		drop := len(center.items) - MaxNotifications
		center.items = append([]Notification(nil), center.items[drop:]...)
	}
	return center, nil
}

// persistedCenter 落盘结构：序列号与通知列表
type persistedCenter struct {
	Seq   uint64         `json:"seq"`
	Items []Notification `json:"items"`
}

var (
	defaultMu     sync.Mutex
	defaultCenter *Center
)

// Default 返回进程级默认通知中心：配置 GO_STRESS_NOTIFY_FILE 时自动落盘
//
// [EN] Returns the process-wide default center, persisted when GO_STRESS_NOTIFY_FILE is set.
func Default() *Center {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	if defaultCenter == nil {
		if path := strings.TrimSpace(os.Getenv("GO_STRESS_NOTIFY_FILE")); path != "" {
			if center, err := Open(path); err == nil {
				defaultCenter = center
			}
		}
		if defaultCenter == nil {
			defaultCenter = New()
		}
	}
	return defaultCenter
}

// EnablePersistence 将进程级默认通知中心切换为指定文件落盘
//
// [EN] Switches the process-wide default center to file persistence at path.
func EnablePersistence(path string) error {
	center, err := Open(path)
	if err != nil {
		return err
	}
	defaultMu.Lock()
	defaultCenter = center
	defaultMu.Unlock()
	return nil
}

// saveLocked 原子写盘，调用方需持锁；失败不影响内存状态
func (c *Center) saveLocked() {
	if c.path == "" {
		return
	}
	data, err := json.MarshalIndent(persistedCenter{Seq: c.seq, Items: c.items}, "", "  ")
	if err != nil {
		return
	}
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	temp := c.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return
	}
	if err := os.Rename(temp, c.path); err != nil {
		_ = os.Remove(temp)
	}
}

// Publish 发布一条通知：自动分配 ID 与时间，超出上限时丢弃最旧的
//
// [EN] Publishes a notification, assigning ID/time and trimming the oldest when full.
func (c *Center) Publish(item Notification) Notification {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	item.ID = fmt.Sprintf("ntf-%d", c.seq)
	item.Level = normalizeLevel(item.Level)
	if c.now != nil {
		item.At = c.now()
	} else {
		item.At = time.Now()
	}
	c.items = append(c.items, item)
	if len(c.items) > MaxNotifications {
		drop := len(c.items) - MaxNotifications
		copy(c.items, c.items[drop:])
		clear(c.items[len(c.items)-drop:])
		c.items = c.items[:MaxNotifications]
	}
	c.saveLocked()
	return item
}

// List 按最新优先返回通知；limit<=0 表示不额外限制，unreadOnly 只返回未读
//
// [EN] Lists notifications newest-first; limit<=0 means no extra cap, unreadOnly filters unread.
func (c *Center) List(limit int, unreadOnly bool) []Notification {
	c.mu.Lock()
	defer c.mu.Unlock()
	if limit <= 0 || limit > len(c.items) {
		limit = len(c.items)
	}
	out := make([]Notification, 0, limit)
	for index := len(c.items) - 1; index >= 0 && len(out) < limit; index-- {
		item := c.items[index]
		if unreadOnly && item.Read {
			continue
		}
		out = append(out, item)
	}
	return out
}

// MarkRead 标记单条通知为已读；找到返回 true
//
// [EN] Marks one notification read; returns true when found.
func (c *Center) MarkRead(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for index := range c.items {
		if c.items[index].ID == id {
			c.items[index].Read = true
			c.saveLocked()
			return true
		}
	}
	return false
}

// MarkAllRead 全部标记已读，返回本次从未读变为已读的条数
//
// [EN] Marks all notifications read and returns how many changed from unread.
func (c *Center) MarkAllRead() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	changed := 0
	for index := range c.items {
		if !c.items[index].Read {
			c.items[index].Read = true
			changed++
		}
	}
	if changed > 0 {
		c.saveLocked()
	}
	return changed
}

// Dismiss 移除一条通知；找到并删除返回 true
//
// [EN] Removes one notification; returns true when found and deleted.
func (c *Center) Dismiss(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for index := range c.items {
		if c.items[index].ID == id {
			copy(c.items[index:], c.items[index+1:])
			clear(c.items[len(c.items)-1:])
			c.items = c.items[:len(c.items)-1]
			c.saveLocked()
			return true
		}
	}
	return false
}

// normalizeLevel 归一化通知级别，空值或未知值回退为 info
func normalizeLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case LevelInfo:
		return LevelInfo
	case LevelWarn:
		return LevelWarn
	case LevelError:
		return LevelError
	case LevelSuccess:
		return LevelSuccess
	default:
		return LevelInfo
	}
}
