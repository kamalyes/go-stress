/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:30:00
 * @FilePath: \go-stress\storage\batch.go
 * @Description: 批量写入的攒批缓冲：Badger 与 SQLite 两套后端共用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

package storage

import "github.com/kamalyes/go-logger"

// batchBuffer 攒批缓冲：凑满一批立即落盘，由调用方在退出时排空通道
//
// Badger 与 SQLite 的后台写协程是同一套骨架 —— 收一条攒一条、满批落盘、
// 定时兜底刷新、退出前排空通道差异只在「怎么落盘」以及落盘后的计数，
// 因此骨架收敛在这里，各后端只提供一个 persist 函数
//
// [EN] Buffers details and persists them once a full batch is reached; the caller drains the channel on shutdown.
// Both backends share the same skeleton (accumulate, flush when full, flush on a ticker, drain on exit) and differ only
// in how a batch is persisted, so the skeleton lives here and each backend supplies a persist function.
type batchBuffer struct {
	items   []*RequestResult
	size    int
	persist func([]*RequestResult) error
	logger  logger.ILogger
}

// newBatchBuffer 创建攒批缓冲
func newBatchBuffer(size int, persist func([]*RequestResult) error, log logger.ILogger) *batchBuffer {
	return &batchBuffer{
		items:   make([]*RequestResult, 0, size),
		size:    size,
		persist: persist,
		logger:  log,
	}
}

// add 收入一条明细，凑满批量即落盘
func (b *batchBuffer) add(detail *RequestResult) {
	b.items = append(b.items, detail)
	if len(b.items) >= b.size {
		b.flush()
	}
}

// flush 落盘当前批次；没有积压时什么也不做
//
// 落盘失败只记日志、不清空重试：压测过程中存储故障应当留下线索，
// 但反复重试同一批会把内存与日志一起打满，还会拖慢发压主路径
func (b *batchBuffer) flush() {
	if len(b.items) == 0 {
		return
	}
	if err := b.persist(b.items); err != nil {
		b.logger.Errorf("❌ 批量写入 %d 条记录失败: %v", len(b.items), err)
	}
	b.items = b.items[:0] // 清空但保留容量
}
