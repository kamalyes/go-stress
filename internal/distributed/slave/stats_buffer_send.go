/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\internal\distributed\slave\stats_buffer_send.go
 * @Description: 统计缓冲的积压重发与上报
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"context"
	"fmt"
	"math"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
)

// backlogSize 当前积压条数
func (sb *StatsBuffer) backlogSize() int {
	sb.backlogMu.Lock()
	defer sb.backlogMu.Unlock()
	return len(sb.backlog)
}

// enqueueBacklog 将发送失败的批次放入补报队列（超限丢最旧）
func (sb *StatsBuffer) enqueueBacklog(data *pb.ReportStatsRequest) {
	sb.backlogMu.Lock()
	defer sb.backlogMu.Unlock()
	if len(sb.backlog) >= maxStatsBacklog {
		dropped := sb.backlog[0]
		// 前移而不是重切片：backlog[1:] 会让底层数组的前缀一直被引用，
		// 被丢弃的批次要等到下一次扩容才可能回收
		copy(sb.backlog, sb.backlog[1:])
		sb.backlog[len(sb.backlog)-1] = nil
		sb.backlog = sb.backlog[:len(sb.backlog)-1]

		sb.droppedBacklog++
		// 每 60 次提示一条：溢出是持续状态，逐条告警没有增量信息
		if sb.droppedBacklog%60 == 1 {
			sb.logger.WarnKV("Stats backlog overflow, dropped oldest batch",
				"dropped_timestamp", dropped.Timestamp,
				"dropped_total", sb.droppedBacklog,
				"backlog_limit", maxStatsBacklog)
		}
	}
	sb.backlog = append(sb.backlog, data)
}

// flushBacklog 补报积压批次（FIFO，失败则剩余批次回到队列）
func (sb *StatsBuffer) flushBacklog() error {
	if sb.masterClient == nil {
		return nil
	}

	sb.backlogMu.Lock()
	if len(sb.backlog) == 0 {
		sb.backlogMu.Unlock()
		return nil
	}
	pending := sb.backlog
	sb.backlog = nil
	sb.backlogMu.Unlock()

	for i, data := range pending {
		if err := sb.sendToMaster(data); err != nil {
			sb.backlogMu.Lock()
			sb.backlog = append(pending[i:], sb.backlog...)
			sb.backlogMu.Unlock()
			return err
		}
	}

	if len(pending) > 0 {
		sb.logger.InfoKV("Stats backlog resent to master", "batches", len(pending))
	}
	return nil
}

// buildStatsData 将聚合结果转为 proto 消息
// 所有延迟统计字段必须完整透传，避免报告中出现 min/max/p50/p90 恒为 0
// [EN] buildStatsData converts the aggregated result to proto. Every latency field must be
// forwarded completely, otherwise min/max/p50/p90 stay zero in the final report.
func (sb *StatsBuffer) buildStatsData(stats *pb.SlaveStats) *pb.ReportStatsRequest {
	// 转换状态码格式：线格式是十进制字符串键
	statusCodes := common.StatusCodesToWire(stats.StatusCodes)

	return &pb.ReportStatsRequest{
		SlaveId: sb.slaveID,
		TaskId:  stats.TaskId,
		// 线格式约定是毫秒；此前发的是秒，与 proto 文档不符（Master 侧当时没人读这个字段）
		// 取窗口结束（刷新）时刻，Master 据此把窗口归到时序的某一秒，断线补报也不会错位
		Timestamp:       windowEndOrNow(stats.WindowEndMs),
		WindowStartMs:   stats.WindowStartMs,
		ApdexSatisfied:  stats.ApdexSatisfied,
		ApdexTolerating: stats.ApdexTolerating,
		ApdexFrustrated: stats.ApdexFrustrated,
		PhaseSums:       stats.PhaseSums,
		Pacing:          stats.Pacing,
		Generator:       stats.Generator,
		ActiveWorkers:   stats.ActiveWorkers,
		RxBytes:         stats.RxBytes,
		TxBytes:         stats.TxBytes,
		Txn:             stats.Txn,
		SlowSamples:     stats.SlowSamples,
		Rendezvous:      stats.Rendezvous,
		Cache:           stats.Cache,
		TotalRequests:   stats.TotalRequests,
		SuccessRequests: stats.SuccessRequests,
		FailedRequests:  stats.FailedRequests,
		AvgLatency:      stats.AvgLatency,
		MinLatency:      stats.MinLatency,
		MaxLatency:      stats.MaxLatency,
		P50Latency:      stats.P50Latency,
		P90Latency:      stats.P90Latency,
		P95Latency:      stats.P95Latency,
		P99Latency:      stats.P99Latency,
		Qps:             stats.Qps,
		StatusCodes:     statusCodes,
		ErrorTypes:      stats.ErrorTypes,
		ApiStats:        stats.ApiStats,
		LatencyBuckets:  stats.LatencyBuckets,
		FirstRequestMs:  stats.FirstRequestMs,
		LastRequestMs:   stats.LastRequestMs,
	}
}

// windowEndOrNow 窗口结束时刻；未记录时取当前时刻
func windowEndOrNow(endMs int64) int64 {
	if endMs > 0 {
		return endMs
	}
	return time.Now().UnixMilli()
}

// sendToMaster 发送统计数据到 Master
func (sb *StatsBuffer) sendToMaster(data *pb.ReportStatsRequest) error {
	sb.streamMu.Lock()
	defer sb.streamMu.Unlock()

	// 检查 masterClient 是否已设置
	if sb.masterClient == nil {
		return fmt.Errorf("master client not set")
	}

	// 如果流不存在，创建新的流
	if sb.reportStream == nil {
		ctx := context.Background()
		stream, err := sb.masterClient.ReportStats(ctx)
		if err != nil {
			return err
		}
		sb.reportStream = stream
	}

	// 字符串字段修成合法 UTF-8：否则整批序列化失败，坏批次还会堵在积压队首反复重发
	for _, path := range sanitizeUTF8(data) {
		if _, seen := sb.utf8Warned.LoadOrStore(path, struct{}{}); !seen {
			sb.logger.WarnKV("Stats field contains invalid UTF-8, replaced before sending", "field", path)
		}
	}

	// 发送数据
	if err := sb.reportStream.Send(data); err != nil {
		// 发送失败通常意味着流已经失效（Master 重启/主备切换），
		// 丢弃旧流让下次尝试重新建流到（可能已切换的）新 Master
		if sb.reportStream != nil {
			// 关闭旧流，忽略二次错误（连接本就断了）
			_, _ = sb.reportStream.CloseAndRecv()
			sb.reportStream = nil
		}
		return err
	}
	return nil
}

// SetMasterClient 设置 Master 客户端
func (sb *StatsBuffer) SetMasterClient(client pb.MasterServiceClient) {
	sb.streamMu.Lock()
	defer sb.streamMu.Unlock()
	sb.masterClient = client
}

// SetTaskID 设置任务 ID
func (sb *StatsBuffer) SetTaskID(taskID string) {
	sb.bufferMu.Lock()
	defer sb.bufferMu.Unlock()
	if sb.taskID != taskID {
		sb.slowTop().Reset() // 换任务：上个任务的慢请求不能混进新任务的榜单
	}
	sb.taskID = taskID
}

// ClearTaskID 仅当当前仍是 taskID 时清空：停止旧任务时不能误清已开始的新任务
func (sb *StatsBuffer) ClearTaskID(taskID string) {
	sb.bufferMu.Lock()
	defer sb.bufferMu.Unlock()
	if sb.taskID == taskID {
		sb.taskID = ""
	}
}

// CloseStream 关闭上报流
func (sb *StatsBuffer) CloseStream() error {
	sb.streamMu.Lock()
	defer sb.streamMu.Unlock()

	if sb.reportStream != nil {
		if _, err := sb.reportStream.CloseAndRecv(); err != nil {
			return err
		}
		sb.reportStream = nil
	}
	return nil
}

// aggregate 聚合统计数据；windowSec 为本批所覆盖的秒数
func (sb *StatsBuffer) aggregate(results []*types.RequestResult, taskID string, windowSec float64) *pb.SlaveStats {
	stats := &pb.SlaveStats{
		SlaveId:     sb.slaveID,
		TaskId:      taskID,
		StatusCodes: make(map[int32]int64),
		ErrorTypes:  make(map[string]int64),
	}

	if len(results) == 0 {
		return stats
	}

	// 窗口内延迟直方图：上报给 Master 后按桶累加，跨窗口/跨节点合并百分位才准确
	// [EN] Per-window latency histogram: Master accumulates buckets across windows and slaves
	// so merged percentiles stay statistically accurate instead of taking max values
	latencyHist := statistics.NewLatencyHistogram()
	// 累计纳秒、最小/最大耗时在一次遍历里算完，不再另存一份延迟切片再排序
	// [EN] Accumulate nanos/min/max in the same pass instead of keeping a latency slice to sort
	var totalNanos int64
	minNanos := int64(math.MaxInt64)
	maxNanos := int64(0)
	// 窗口内最早请求的开始与最晚请求的完成（Unix 毫秒）：Master 据此求施压时长
	// Timestamp 是完成时刻，开始时刻 = 完成 - 耗时
	// [EN] Earliest request start and latest completion in the window, for the Master's load duration
	var firstMs, lastMs int64
	// Apdex 逐条归类：失败（含跳过，与本窗口的失败计数同口径）一律不满意
	var apdex statistics.ApdexCounts
	apdexT := time.Duration(sb.apdexT.Load())
	var phases statistics.PhaseSums

	slow := sb.slowTop()
	for _, r := range results {
		slow.Offer(r)
		apdex.Record(r.Success, r.Duration, apdexT)
		phases.Record(r.Timing)
		stats.TotalRequests++
		if r.Success {
			stats.SuccessRequests++
		} else {
			stats.FailedRequests++
			// 收集错误类型
			if r.Error != nil {
				stats.ErrorTypes[r.Error.Error()]++
			}
		}
		nanos := r.Duration.Nanoseconds()
		totalNanos += nanos
		if nanos < minNanos {
			minNanos = nanos
		}
		if nanos > maxNanos {
			maxNanos = nanos
		}
		latencyHist.Record(r.Duration)
		if !r.Timestamp.IsZero() {
			end := r.Timestamp.UnixMilli()
			start := r.Timestamp.Add(-r.Duration).UnixMilli()
			if firstMs == 0 || start < firstMs {
				firstMs = start
			}
			if end > lastMs {
				lastMs = end
			}
		}
		// 状态码 0 表示连接失败、连响应都没拿到，不是一种状态码
		// 单机报告的 Collector 同样只统计 >0 的码，这里不设条件的话，
		// 分布式报告会凭空多出一行 "0"，与 Slave 自己的页面互相矛盾
		if r.StatusCode > 0 {
			stats.StatusCodes[int32(r.StatusCode)]++
		}
	}

	// 计算延迟统计：min/max/avg 用纳秒精确值，百分位从本窗口直方图取
	//
	// 与 Master 合并桶后的口径一致（同布局、同取上界算法），不再先排序一份
	// 原始延迟再另外算一遍百分位
	// [EN] Min/max/avg come from exact nanos; percentiles come from this window's histogram,
	// matching how the Master recomputes them from merged buckets
	stats.FirstRequestMs = firstMs
	stats.LastRequestMs = lastMs
	stats.ApdexSatisfied = apdex.Satisfied
	stats.ApdexTolerating = apdex.Tolerating
	stats.ApdexFrustrated = apdex.Frustrated
	stats.PhaseSums = common.PhaseSumsToProto(phases)
	stats.Pacing = common.PacingSumsToProto(sb.pacingDelta())
	stats.Generator = common.GeneratorSumsToProto(sb.sampleHost())
	sb.pacingMu.Lock()
	readWorkers := sb.workersRead
	sb.pacingMu.Unlock()
	if readWorkers != nil {
		stats.ActiveWorkers = readWorkers()
	}
	stats.RxBytes, stats.TxBytes = sb.netDelta()
	stats.Txn = common.TxnSumsToProto(sb.txnDelta())
	stats.Rendezvous = common.RendezvousSumsToProto(sb.rendezvousDelta())
	stats.Cache = common.CacheSumsToProto(sb.cacheDelta())
	stats.SlowSamples = common.SlowSamplesToProto(slow.Drain())
	if stats.TotalRequests > 0 {
		stats.MinLatency = float64(minNanos) / 1e6
		stats.MaxLatency = float64(maxNanos) / 1e6
		stats.AvgLatency = float64(totalNanos) / float64(stats.TotalRequests) / 1e6
		stats.LatencyBuckets = latencyHist.Snapshot()
		ps := statistics.HistogramPercentiles(stats.LatencyBuckets, 50, 90, 95, 99)
		stats.P50Latency = float64(ps[0]) / float64(time.Millisecond)
		stats.P90Latency = float64(ps[1]) / float64(time.Millisecond)
		stats.P95Latency = float64(ps[2]) / float64(time.Millisecond)
		stats.P99Latency = float64(ps[3]) / float64(time.Millisecond)
	}

	// 计算成功率和 QPS
	stats.SuccessRate = types.SuccessRatePercent(stats.SuccessRequests, stats.TotalRequests)
	// 按真实窗口秒数折算，而不是拿条数当 QPS（理由见 lastFlush 字段注释）
	// 窗口非正只可能是时钟回拨，此时宁可留空也不报一个荒谬的数
	if windowSec > 0 {
		stats.Qps = float64(stats.TotalRequests) / windowSec
	}
	stats.TotalQps = stats.Qps

	// 按 API 名聚合：Master 侧的 API 汇总与下钻全靠这一层
	stats.ApiStats = common.APIStatsToProto(common.AggregateAPIStats(results, windowSec))

	return stats
}
