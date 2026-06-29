/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\distributed\master\collector.go
 * @Description: 统计数据收集器
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"context"
	"math"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
)

// StatsCollector 统计数据收集器
type StatsCollector struct {
	mu         *syncx.RWLock // 使用 syncx.RWLock 替代 sync.RWMutex
	buffer     chan *proto.SlaveStats
	cache      map[string]*proto.SlaveStats // slave_id -> stats
	bufferSize int
	aggregator *DataAggregator
	logger     logger.ILogger
	// onCumulative 每次聚合后收到该节点的累计统计，用于结果投递；在 Start 之前设置
	onCumulative func(*proto.SlaveStats)
}

// NewStatsCollector 创建统计收集器
func NewStatsCollector(bufferSize int, log logger.ILogger) *StatsCollector {
	return &StatsCollector{
		mu:         syncx.NewRWLock(),
		buffer:     make(chan *proto.SlaveStats, bufferSize),
		cache:      make(map[string]*proto.SlaveStats),
		bufferSize: bufferSize,
		aggregator: NewDataAggregator(),
		logger:     log,
	}
}

// Collect 收集统计数据
func (sc *StatsCollector) Collect(stats *proto.SlaveStats) error {
	select {
	case sc.buffer <- stats:
		return nil
	default:
		sc.logger.WarnKV("Stats buffer full, dropping data", "slave_id", stats.SlaveId)
		return nil
	}
}

// Start 启动收集器
func (sc *StatsCollector) Start(ctx context.Context) {
	sc.logger.Info("Stats collector started")

	for {
		select {
		case <-ctx.Done():
			sc.logger.Info("Stats collector stopped")
			return
		case stats := <-sc.buffer:
			sc.processStats(stats)
		}
	}
}

// processStats 处理统计数据
func (sc *StatsCollector) processStats(stats *proto.SlaveStats) {
	syncx.WithLock(sc.mu, func() {
		// 更新缓存：缓存对象会直接返回给接口调用方，清掉直方图避免响应体膨胀
		// [EN] Cache entries are returned directly to API callers; strip the histogram to keep responses small
		cached := common.CloneSlaveStats(stats)
		cached.LatencyBuckets = nil
		sc.cache[stats.SlaveId] = cached

		// 传递给聚合器
		if sc.aggregator != nil {
			sc.aggregator.Add(stats)
		}
	})
	if sc.onCumulative != nil && sc.aggregator != nil {
		if cum := sc.aggregator.SlaveCumulative(stats.TaskId, stats.SlaveId); cum != nil {
			sc.onCumulative(cum)
		}
	}
}

// GetSlaveStats 获取指定 Slave 的统计
func (sc *StatsCollector) GetSlaveStats(slaveID string) (*proto.SlaveStats, bool) {
	return syncx.WithRLockReturnWithE(sc.mu, func() (*proto.SlaveStats, bool) {
		stats, exists := sc.cache[slaveID]
		return stats, exists
	})
}

// GetAllStats 获取所有 Slave 的统计数据
func (sc *StatsCollector) GetAllStats() map[string]*proto.SlaveStats {
	return syncx.WithRLockReturnValue(sc.mu, func() map[string]*proto.SlaveStats {
		result := make(map[string]*proto.SlaveStats, len(sc.cache))
		for k, v := range sc.cache {
			result[k] = v
		}
		return result
	})
}

// GetTaskStats 获取指定任务下各 Slave 的统计数据
//
// 原先读的是一个名为 taskStats 的 map，而那个 map 只在构造与 Clear 时被赋值，
// processStats 从不往里写 —— 于是这个方法无论传什么 taskID 都返回空 map，
// 既不报错也无从察觉按任务分组的数据本就在聚合器里，直接取它
func (sc *StatsCollector) GetTaskStats(taskID string) map[string]*proto.SlaveStats {
	if sc.aggregator == nil {
		return map[string]*proto.SlaveStats{}
	}
	agg, ok := sc.aggregator.GetAggregation(taskID)
	if !ok || agg == nil {
		return map[string]*proto.SlaveStats{}
	}

	result := make(map[string]*proto.SlaveStats, len(agg.BySlave))
	for id, stats := range agg.BySlave {
		result[id] = stats
	}
	return result
}

// Clear 清空缓存
func (sc *StatsCollector) Clear() {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	sc.cache = make(map[string]*proto.SlaveStats)
}

// GetAggregator 获取聚合器
func (sc *StatsCollector) GetAggregator() *DataAggregator {
	return sc.aggregator
}

// GetAggregatedStats 获取聚合统计数据（所有任务）
func (sc *StatsCollector) GetAggregatedStats() *proto.AggregatedStats {
	if sc.aggregator == nil {
		return &proto.AggregatedStats{}
	}

	// 获取所有任务的聚合数据
	allAggs := sc.aggregator.GetAllAggregations()

	// 如果没有数据,返回空统计
	if len(allAggs) == 0 {
		return &proto.AggregatedStats{}
	}

	// 如果只有一个任务,直接返回
	if len(allAggs) == 1 {
		for _, agg := range allAggs {
			return agg
		}
	}

	// 多个任务时,合并所有统计
	merged := &proto.AggregatedStats{
		StatusCodes: make(map[int32]int64),
		ErrorTypes:  make(map[string]int64),
		BySlave:     make(map[string]*proto.SlaveStats),
	}
	// 跨任务再归并一次 per-API：同一个接口名可能出现在多个任务里
	mergedAPIs := make(map[string]*statistics.APIStat)

	weightedLatency := 0.0

	for _, agg := range allAggs {
		merged.TotalRequests += agg.TotalRequests
		merged.SuccessRequests += agg.SuccessRequests
		merged.FailedRequests += agg.FailedRequests
		merged.TotalQps += agg.TotalQps
		merged.TotalAgents += agg.TotalAgents

		// 延迟字段必须一起归并：此前只累加请求数，任务数一多整块延迟就归零，
		// 报告页的最小/最大/分位会突然全部变成 0.00ms
		if merged.MinLatency == 0 || (agg.MinLatency > 0 && agg.MinLatency < merged.MinLatency) {
			merged.MinLatency = agg.MinLatency
		}
		merged.MaxLatency = math.Max(merged.MaxLatency, agg.MaxLatency)
		merged.P50Latency = math.Max(merged.P50Latency, agg.P50Latency)
		merged.P90Latency = math.Max(merged.P90Latency, agg.P90Latency)
		merged.P95Latency = math.Max(merged.P95Latency, agg.P95Latency)
		merged.P99Latency = math.Max(merged.P99Latency, agg.P99Latency)
		weightedLatency += agg.AvgLatency * float64(agg.TotalRequests)

		// 合并状态码
		for code, count := range agg.StatusCodes {
			merged.StatusCodes[code] += count
		}

		// 合并错误类型
		for errType, count := range agg.ErrorTypes {
			merged.ErrorTypes[errType] += count
		}

		// 合并 Slave 数据
		for slaveID, stats := range agg.BySlave {
			merged.BySlave[slaveID] = stats
		}

		common.MergeAPIStats(mergedAPIs, common.APIStatsFromProto(agg.ApiStats))
	}

	merged.ApiStats = common.FlattenAPIStatsToProto(mergedAPIs)

	// 平均延迟按请求数加权，与聚合器内跨 Slave 的口径一致
	if merged.TotalRequests > 0 {
		merged.AvgLatency = weightedLatency / float64(merged.TotalRequests)
	}

	// 重新计算成功率
	merged.SuccessRate = types.SuccessRatePercent(merged.SuccessRequests, merged.TotalRequests)

	return merged
}

// CollectorStats 收集器统计摘要（用于 Master 状态查询）
type CollectorStats struct {
	Complete int // 已完成的请求数
	Failed   int // 失败的请求数
}

// GetStats 获取收集器统计摘要
func (sc *StatsCollector) GetStats() *CollectorStats {
	agg := sc.GetAggregatedStats()
	return &CollectorStats{
		Complete: int(agg.SuccessRequests),
		Failed:   int(agg.FailedRequests),
	}
}
