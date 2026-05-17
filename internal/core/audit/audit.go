/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\distributed\master\audit.go
 * @Description: 管理操作审计（内存环形缓冲）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package audit

import (
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// auditRepository 审计的持久化出口：入库后可以按时间回溯，
// 内存环形缓冲只保留当前会话最近的操作
type auditRepository interface {
	append(e model.AuditEntry) error
	list(limit int) ([]model.AuditEntry, error)
}

// AuditLog 固定容量的操作审计
//
// 内存部分保证控制台「刚刚发生了什么」随手可查；
// 接了数据库时再追加一份到 ops.audit_log，重启后仍能回溯
type AuditLog struct {
	mu      sync.Mutex
	entries []model.AuditEntry
	cap     int
	repo    auditRepository
}

// NewAuditLog 创建纯内存的审计缓冲
func NewAuditLog(capacity int) *AuditLog {
	if capacity <= 0 {
		capacity = 200
	}
	return &AuditLog{entries: make([]model.AuditEntry, 0, capacity), cap: capacity}
}

// newAuditLog 由具体存储实现构造审计
func newAuditLog(capacity int, repo auditRepository) *AuditLog {
	log := NewAuditLog(capacity)
	log.repo = repo
	return log
}

// Add 追加一条记录，超出容量时丢弃最旧的
func (a *AuditLog) Add(e model.AuditEntry) {
	if a == nil {
		return
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	a.mu.Lock()
	if len(a.entries) >= a.cap {
		copy(a.entries, a.entries[1:])
		a.entries = a.entries[:len(a.entries)-1]
	}
	a.entries = append(a.entries, e)
	a.mu.Unlock()

	// 入库失败不影响控制台操作：审计是旁路，不能反过来阻塞业务
	if a.repo != nil {
		_ = a.repo.append(e)
	}
}

// List 返回最近 limit 条，按时间倒序；limit <= 0 时返回全部
func (a *AuditLog) List(limit int) []model.AuditEntry {
	if a == nil {
		return nil
	}
	if a.repo != nil {
		if entries, err := a.repo.list(limit); err == nil && len(entries) > 0 {
			return entries
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	n := len(a.entries)
	if limit <= 0 || limit > n {
		limit = n
	}
	out := make([]model.AuditEntry, 0, limit)
	for i := n - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, a.entries[i])
	}
	return out
}
