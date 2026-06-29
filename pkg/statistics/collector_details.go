/*
* @Author: kamalyes 501893067@qq.com
* @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 11:15:22
 * @FilePath: \go-stress\pkg\statistics\collector_details.go
 * @Description: 请求明细查询与样本
*
* Copyright (c) 2025 by kamalyes, All Rights Reserved.
*/
package statistics

// GetStatusCodes 获取状态码统计
func (c *Collector) GetStatusCodes() map[int]uint64 {
	return c.statusCodes.ToMap()
}

// GetRequestDetails 获取请求明细（支持分页和筛选）
func (c *Collector) GetRequestDetails(offset, limit int, statusFilter StatusFilter, nodeID, taskID string) []*RequestResult {
	return c.queryDetails(offset, limit, statusFilter, nodeID, taskID)
}

// GetRequestDetailsWithFilter 获取请求明细（分布式模式下按 nodeID/taskID 过滤）
//
// 与 GetRequestDetails 参数、行为完全一致，只是历史上按「带过滤」语义另起了一个名字
// 此前两处各写一份实现，改其中一处就会漏掉另一处，现在统一收敛到 queryDetails
//
// [EN] Same parameters and behavior as GetRequestDetails; both names now share one implementation.
func (c *Collector) GetRequestDetailsWithFilter(offset, limit int, statusFilter StatusFilter, nodeID, taskID string) []*RequestResult {
	return c.queryDetails(offset, limit, statusFilter, nodeID, taskID)
}

// queryDetails 明细查询的唯一实现
func (c *Collector) queryDetails(offset, limit int, statusFilter StatusFilter, nodeID, taskID string) []*RequestResult {
	// 即使 Collector 已关闭，依然允许读取已存储的数据
	if c.storage == nil {
		c.logger.Warn("⚠️  存储未初始化")
		return []*RequestResult{}
	}

	details, err := c.storage.Query(offset, limit, statusFilter, nodeID, taskID)
	if err == nil {
		return details
	}

	// 记录错误（除非已关闭）
	if !c.closed.Load() {
		c.logger.Warnf("⚠️  从存储读取失败: %v", err)
	}

	// 降级：返回空切片
	return []*RequestResult{}
}

// GetRequestDetailsCount 获取请求明细总数
func (c *Collector) GetRequestDetailsCount(statusFilter StatusFilter, nodeID, taskID string) int {
	return c.countDetails(statusFilter, nodeID, taskID)
}

// GetRequestDetailsCountWithFilter 获取请求明细总数（分布式模式下按 nodeID/taskID 过滤）
//
// 与 GetRequestDetailsCount 共用 countDetails，理由同 GetRequestDetailsWithFilter
func (c *Collector) GetRequestDetailsCountWithFilter(statusFilter StatusFilter, nodeID, taskID string) int {
	return c.countDetails(statusFilter, nodeID, taskID)
}

// countDetails 明细计数的唯一实现
func (c *Collector) countDetails(statusFilter StatusFilter, nodeID, taskID string) int {
	// 即使 Collector 已关闭，依然允许读取已存储的数据计数
	if c.storage == nil {
		c.logger.Warn("⚠️  存储未初始化")
		return 0
	}

	count, err := c.storage.Count(statusFilter, nodeID, taskID)
	if err == nil {
		return count
	}

	// 记录错误（除非已关闭）
	if !c.closed.Load() {
		c.logger.Warnf("⚠️  统计总数失败: %v", err)
	}

	// 降级：返回0
	return 0
}

// SlowSamples 整场最慢的若干条请求，耗时降序
func (c *Collector) SlowSamples() []SlowSample {
	return c.slow.Snapshot()
}

// FailureSamples 最近的失败请求样本（按时间先后，最早在前）
func (c *Collector) FailureSamples() []*RequestResult {
	if c == nil {
		return nil
	}
	return c.failureSamples.snapshot()
}
