/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-24 15:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 00:00:00
 * @FilePath: \go-stress\storage\memory.go
 * @Description: 内存存储层 - 高速无限制存储（实现 Interface）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package storage

import (
	"os"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
)

// DefaultMaxDetails 内存明细默认保留条数
//
// 内存存储此前无上限：每请求一条明细（含响应体），10k QPS 跑十分钟就是
// 六百万条，进程会被自己的明细压垮保留最近若干条足够排查问题，
// 聚合指标由 Collector 的计数器负责，不受裁剪影响
//
// 默认值取 2 万而不是 10 万：单条明细含请求/响应头、响应体与验证结果，
// 驻留内存约 1KB，10 万条就是每个 Slave 近 100MB（35 节点部署下 3GB+）
// 2 万条最近明细足以复盘问题，同时把常驻内存压到原来的五分之一；
// 需要更多可用 GO_STRESS_MAX_DETAILS 调大
const DefaultMaxDetails = 20000

// 内存明细条数上限的环境变量（0 表示不限制）
const envMaxDetails = "GO_STRESS_MAX_DETAILS"

// MemoryStorage 内存存储（按状态分类存储，高性能版本）
type MemoryStorage struct {
	// 按状态分类存储，提升查询性能
	//
	// 四个切片一律「按写入顺序追加」，即最新的在尾部查询要的是最新在前，
	// 由 pageNewestFirst 在读侧倒着取 —— 读一页只碰 limit 条，
	// 而往头部插入要重建整条切片，是逐条 O(n)
	allDetails     []*RequestResult // 全部记录（按时间正序，尾部最新）
	successDetails []*RequestResult // 成功记录
	failedDetails  []*RequestResult // 失败记录
	skippedDetails []*RequestResult // 跳过记录

	mu     *syncx.RWLock
	nodeID string // 节点ID
	logger logger.ILogger
	closed bool

	// maxDetails 每个切片最多保留的条数，0 表示不限制
	maxDetails int
	// dropped 因超限被丢弃的明细总数
	dropped atomic.Int64
	// warnOnce 首次丢弃时提示一次，避免刷屏
	warnOnce sync.Once

	// 实时计数器（O(1) 查询）
	totalCount   *syncx.Uint64
	successCount *syncx.Uint64
	failedCount  *syncx.Uint64
	skippedCount *syncx.Uint64
}

// NewMemoryStorage 创建内存存储
func NewMemoryStorage(nodeID string, log logger.ILogger) *MemoryStorage {
	log.Infof("💾 内存存储已启用 (节点: %s, 按状态分类存储)", nodeID)

	return &MemoryStorage{
		allDetails:     make([]*RequestResult, 0, 10000),
		successDetails: make([]*RequestResult, 0, 8000),
		failedDetails:  make([]*RequestResult, 0, 1000),
		skippedDetails: make([]*RequestResult, 0, 1000),
		mu:             syncx.NewRWLock(),
		nodeID:         nodeID,
		logger:         log,
		closed:         false,
		maxDetails:     maxDetailsFromEnv(),
		totalCount:     syncx.NewUint64(0),
		successCount:   syncx.NewUint64(0),
		failedCount:    syncx.NewUint64(0),
		skippedCount:   syncx.NewUint64(0),
	}
}

// maxDetailsFromEnv 读取明细保留上限，非法值回落到默认
func maxDetailsFromEnv() int {
	raw := os.Getenv(envMaxDetails)
	if raw == "" {
		return DefaultMaxDetails
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return DefaultMaxDetails
	}
	return value
}

// DroppedCount 返回因超限被丢弃的明细条数
func (m *MemoryStorage) DroppedCount() int64 {
	return m.dropped.Load()
}

// trimLocked 超限时丢弃最旧的一半，调用方需持写锁
//
// 一次性丢一半而不是逐条丢：逐条丢每次都要搬移整条切片，是 O(n²)；
// 丢一半后均摊到每条写入是 O(1)，且保留窗口始终是「最近的一批」
func (m *MemoryStorage) trimLocked(items []*RequestResult) []*RequestResult {
	if m.maxDetails <= 0 || len(items) <= m.maxDetails {
		return items
	}

	keep := m.maxDetails / 2
	drop := len(items) - keep

	// 置空被丢弃的槽位，避免已裁掉的记录仍被切片底层数组引用而无法回收
	for i := 0; i < drop; i++ {
		items[i] = nil
	}
	copy(items, items[drop:])
	tail := items[len(items)-drop:]
	for i := range tail {
		tail[i] = nil
	}

	m.dropped.Add(int64(drop))
	m.warnOnce.Do(func() {
		m.logger.WarnKV("内存明细已达上限，开始丢弃最旧记录",
			"limit", m.maxDetails, "env", envMaxDetails)
	})
	return items[:len(items)-drop]
}

// Write 写入详情（按状态分类存储，实现 Interface）
func (m *MemoryStorage) Write(detail *RequestResult) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return
	}

	// 追加到尾部而非插入头部
	//
	// 原先每条记录都执行 append([]*RequestResult{detail}, m.allDetails...)，
	// 这会新建一条 len+1 的切片再把已有内容整体拷过去 —— 单条写入的成本
	// 随已写入量线性增长，N 条写入总成本是 O(N²)，而且分状态切片还要再来一遍
	//
	// 实测（Apple M4，每条记录两次拷贝）：
	//   已有 1000 条 →  4.3 µs/op，  28 KB/op
	//   已有 10000 条 → 16.7 µs/op， 156 KB/op
	//   已有 50000 条 → 78.0 µs/op， 694 KB/op
	// 五万条之后写一条要拷 694KB，存储层会先于网络成为瓶颈
	//
	// 改为追加后是均摊 O(1)；查询需要的「最新在前」交给 pageNewestFirst 倒取
	m.allDetails = append(m.allDetails, detail)
	m.totalCount.Add(1)

	// 根据状态分类存储
	if detail.Skipped {
		m.skippedDetails = append(m.skippedDetails, detail)
		m.skippedCount.Add(1)
	} else if detail.Success {
		m.successDetails = append(m.successDetails, detail)
		m.successCount.Add(1)
	} else {
		m.failedDetails = append(m.failedDetails, detail)
		m.failedCount.Add(1)
	}

	// 有界保留：超限时丢弃最旧的一半
	//
	// 四个切片各自裁剪而不是只裁 allDetails：只裁总表的话，被裁掉的记录
	// 仍被分状态切片引用，内存并不会释放，等于没裁
	if m.maxDetails > 0 {
		m.allDetails = m.trimLocked(m.allDetails)
		m.successDetails = m.trimLocked(m.successDetails)
		m.failedDetails = m.trimLocked(m.failedDetails)
		m.skippedDetails = m.trimLocked(m.skippedDetails)
	}

	// 每写入10000条输出一次统计
	count := m.totalCount.Load()
	if count%10000 == 0 {
		m.logger.Debugf("📊 内存已存储 %d 条记录 (成功:%d, 失败:%d, 跳过:%d)",
			count, m.successCount.Load(), m.failedCount.Load(), m.skippedCount.Load())
	}
}

// Query 查询详情（O(1) 定位 + O(n) 过滤 + O(limit) 复制）
func (m *MemoryStorage) Query(offset, limit int, statusFilter StatusFilter, nodeID, taskID string) ([]*RequestResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	// 根据状态选择对应的切片（O(1)）
	source := m.detailsFor(statusFilter)
	return pageNewestFirst(source, offset, limit, nodeID, taskID), nil
}

// detailsFor 按状态过滤器选明细切片；未知过滤器按全部处理
//
// 返回的是内部切片且不复制，调用方必须已持有读锁
//
// [EN] Picks the detail slice for a status filter, treating an unknown filter as all. The returned slice is internal and
// not copied, so the caller must hold the read lock.
func (m *MemoryStorage) detailsFor(filter StatusFilter) []*RequestResult {
	switch filter {
	case StatusFilterSuccess:
		return m.successDetails
	case StatusFilterFailed:
		return m.failedDetails
	case StatusFilterSkipped:
		return m.skippedDetails
	default:
		return m.allDetails
	}
}

// pageNewestFirst 从尾部倒着取一页，返回最新在前的副本
//
// 返回副本而不是 source[a:b]：原实现把内部切片的一个窗口直接交出去，
// 调用方拿到的是存储自己的底层数组，而锁在 Query 返回时就已释放
//
// 无过滤条件时用下标直接定位，只触碰 limit 条；
// 带过滤时无法预知命中位置，只能从尾向前扫，但依旧在凑满一页后立刻停
func pageNewestFirst(source []*RequestResult, offset, limit int, nodeID, taskID string) []*RequestResult {
	if limit <= 0 || offset < 0 || len(source) == 0 {
		return []*RequestResult{}
	}

	if nodeID == "" && taskID == "" {
		if offset >= len(source) {
			return []*RequestResult{}
		}
		n := len(source) - offset
		if n > limit {
			n = limit
		}
		out := make([]*RequestResult, n)
		for i := 0; i < n; i++ {
			out[i] = source[len(source)-1-offset-i]
		}
		return out
	}

	out := make([]*RequestResult, 0, limit)
	skipped := 0
	for i := len(source) - 1; i >= 0; i-- {
		detail := source[i]
		if !matchIDs(detail, nodeID, taskID) {
			continue
		}
		if skipped < offset {
			skipped++
			continue
		}
		out = append(out, detail)
		if len(out) == limit {
			break
		}
	}
	return out
}

// Count 统计总数（支持 nodeID 和 taskID 过滤）
func (m *MemoryStorage) Count(statusFilter StatusFilter, nodeID, taskID string) (int, error) {
	// 如果没有 nodeID/taskID 过滤，直接从原子计数器读取（O(1)）
	if nodeID == "" && taskID == "" {
		switch statusFilter {
		case StatusFilterSuccess:
			return int(m.successCount.Load()), nil
		case StatusFilterFailed:
			return int(m.failedCount.Load()), nil
		case StatusFilterSkipped:
			return int(m.skippedCount.Load()), nil
		case StatusFilterAll:
			return int(m.totalCount.Load()), nil
		default:
			return int(m.totalCount.Load()), nil
		}
	}

	// 有 nodeID/taskID 过滤时，需要遍历计数
	m.mu.RLock()
	defer m.mu.RUnlock()

	source := m.detailsFor(statusFilter)

	count := 0
	for _, detail := range source {
		if !matchIDs(detail, nodeID, taskID) {
			continue
		}
		count++
	}

	return count, nil
}

// Close 关闭存储（实现 Interface）
func (m *MemoryStorage) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return nil
	}

	m.closed = true

	// 输出最终统计
	total := m.totalCount.Load()
	success := m.successCount.Load()
	failed := m.failedCount.Load()
	skipped := m.skippedCount.Load()

	m.logger.Infof("✅ 内存存储已关闭")
	m.logger.Infof("   📝 总记录: %d 条 (成功:%d, 失败:%d, 跳过:%d)", total, success, failed, skipped)
	// 驻留内存由保留明细决定而非累计写入量：高吞吐下累计条数可达百万级，
	// 但切片裁剪后真正占内存的只有最近保留的若干条
	retained := len(m.allDetails)
	if m.maxDetails > 0 {
		m.logger.Infof("   📦 明细驻留: %d 条 (上限:%d)", retained, m.maxDetails)
	} else {
		m.logger.Infof("   📦 明细驻留: %d 条 (不限)", retained)
	}

	return nil
}

// GetNodeID 获取节点ID（实现 Interface）
func (m *MemoryStorage) GetNodeID() string {
	return m.nodeID
}

// GetStats 获取存储统计信息
func (m *MemoryStorage) GetStats() (total, success, failed, skipped uint64) {
	return m.totalCount.Load(),
		m.successCount.Load(),
		m.failedCount.Load(),
		m.skippedCount.Load()
}
