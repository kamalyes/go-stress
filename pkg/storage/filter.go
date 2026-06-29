/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\storage\filter.go
 * @Description: 结果明细的 node/task 过滤判定：内存与 Badger 两套后端共用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

package storage

// matchIDs 报告一条明细是否满足 nodeID/taskID 过滤；空值表示该维度不限制
//
// 内存后端在遍历明细时用它，Badger 后端在前缀无法完全收窄时用它逐条比对；
// 两处必须是同一份口径，否则同一个查询在两个后端会数出不同的条数
//
// [EN] Reports whether one detail satisfies the node/task filter, where an empty value means no restriction. The memory
// backend applies it while walking details and the Badger backend while a prefix cannot narrow the scan; both must use
// the same rule, or one query would count differently per backend.
func matchIDs(detail *RequestResult, nodeID, taskID string) bool {
	if nodeID != "" && detail.NodeID != nodeID {
		return false
	}
	if taskID != "" && detail.TaskID != taskID {
		return false
	}
	return true
}

// matchStatus 报告一条明细是否命中状态过滤器 | [EN] Reports whether one detail matches the status filter
func matchStatus(detail *RequestResult, filter StatusFilter) bool {
	switch filter {
	case StatusFilterSuccess:
		return detail.Success && !detail.Skipped
	case StatusFilterFailed:
		return !detail.Success && !detail.Skipped
	case StatusFilterSkipped:
		return detail.Skipped
	default:
		return true
	}
}

// drainWrites 退出前把 writeChan 里剩下的明细全部交给 onItem，最后再 flush 一次
//
// 通道缓冲可能还积着上万条尚未取走的记录，只 flush 内存里那批会把它们连同最后的统计一起丢掉；
// Badger 与 SQLite 两套批量写入的后端都要这段收尾，收敛成一份避免只改一边
//
// [EN] Hands every remaining detail in writeChan to onItem and flushes once at the end. The channel buffer can still hold
// thousands of records, and flushing only the in-memory batch would drop them together with the final counts. Both the
// Badger and SQLite batch writers need this, and one copy keeps the two from drifting.
func drainWrites(writeChan <-chan *RequestResult, onItem func(*RequestResult), flush func()) {
	for {
		select {
		case detail := <-writeChan:
			onItem(detail)
		default:
			flush()
			return
		}
	}
}
