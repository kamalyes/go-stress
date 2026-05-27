/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_egress.go
 * @Description: 出口回执仓储：进程内固定容量环形缓冲，避免高频请求无限增长
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"fmt"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// EgressReceiptCapacity 默认出口回执环容量
//
// [EN] Default capacity of the in-memory egress receipt ring.
const EgressReceiptCapacity = 500

// EgressReceiptStore 出口回执仓储：固定容量环形缓冲
//
// [EN] In-memory fixed-capacity ring store for egress receipts.
type EgressReceiptStore struct {
	mu   sync.RWMutex
	ring []model.EgressReceipt
	seq  uint64
	max  int
}

// NewEgressReceiptStore 创建回执仓储；max<=0 时使用默认容量
//
// [EN] Creates a receipt store; max<=0 falls back to the default capacity.
func NewEgressReceiptStore(max int) *EgressReceiptStore {
	if max <= 0 {
		max = EgressReceiptCapacity
	}
	return &EgressReceiptStore{max: max}
}

// Record 记录一条出口回执；超过容量时丢弃最旧的一条
func (s *EgressReceiptStore) Record(receipt model.EgressReceipt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	if receipt.ID == "" {
		receipt.ID = fmt.Sprintf("eg_%d", s.seq)
	}
	if receipt.Mode == "" {
		receipt.Mode = "direct"
	}
	if receipt.At.IsZero() {
		receipt.At = time.Now()
	}
	s.ring = append(s.ring, receipt)
	if len(s.ring) > s.max {
		s.ring = s.ring[len(s.ring)-s.max:]
	}
}

// List 返回最近 limit 条回执，按时间倒序；limit<=0 返回全部
func (s *EgressReceiptStore) List(limit int) []model.EgressReceipt {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.EgressReceipt, 0, len(s.ring))
	for i := len(s.ring) - 1; i >= 0; i-- {
		out = append(out, s.ring[i])
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// Reset 清空回执环（测试用）
func (s *EgressReceiptStore) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ring = nil
	s.seq = 0
}

// defaultEgressReceipts 进程级默认回执仓储：协议层与查询接口共享同一份回执
//
// [EN] Process-wide default receipt store shared by the protocol layer and query API.
var defaultEgressReceipts = NewEgressReceiptStore(EgressReceiptCapacity)

// DefaultEgressReceiptStore 返回默认回执仓储
//
// [EN] Returns the process-wide default receipt store.
func DefaultEgressReceiptStore() *EgressReceiptStore {
	return defaultEgressReceipts
}
