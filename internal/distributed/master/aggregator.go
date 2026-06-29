/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-24 00:06:27
 * @FilePath: \go-stress\distributed\master\aggregator.go
 * @Description: 数据聚合器
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"math"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/kamalyes/go-toolbox/pkg/mathx"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
)

// DataAggregator 数据聚合器
type DataAggregator struct {
	mu         *syncx.RWLock               // 使用 syncx.RWLock 替代 sync.RWMutex
	taskData   map[string]*TaskAggregation // task_id -> aggregation
	windowSize time.Duration
}

// TaskAggregation 任务聚合数据
type TaskAggregation struct {
	TaskID          string
	StartTime       time.Time
	LastUpdate      time.Time
	SlaveStats      map[string]*proto.SlaveStats
	TotalRequests   int64
	SuccessRequests int64
	FailedRequests  int64
	StatusCodes     map[int32]int64
	ErrorTypes      map[string]int64

	// APIStats 按 API 名跨 Slave、跨上报窗口的累计
	//
	// 用 map 而非切片：每个 Slave 每秒报一个窗口，同一个 API 会反复出现，
	// 必须按名字归并，合并口径见 common.MergeAPIStats
	APIStats map[string]*statistics.APIStat

	// FirstRequestMs / LastRequestMs 全部节点里最早请求的开始与最晚请求的完成（Unix 毫秒）
	//
	// 速率分母取这段真实施压区间；旧版 Slave 不带时间时退回按上报到达时刻估算
	FirstRequestMs int64
	LastRequestMs  int64

	// Series 整个任务的秒级时序；SlaveSeries 按节点拆分，供节点视图的趋势图使用
	Series      *taskSeries
	SlaveSeries map[string]*taskSeries
	// Txn 各节点各窗口累加的业务事务
	Txn statistics.TxnSums
	// Slow 全部节点里最慢的若干条请求，由各节点的增量合并
	Slow *statistics.SlowTop
	// Rendezvous 各接口集合点，各节点各窗口累加
	Rendezvous map[string]*statistics.RendezvousSums
	// Cache 各接口 HTTP 缓存记账，各节点各窗口累加
	Cache map[string]*statistics.CacheSums
}

// reportWindow Slave 的定时上报间隔
//
// 第一份上报到达时，它覆盖的请求早在约一个窗口之前就开始了；施压起点
// 若取「第一次收到上报」，速率分母会少算这一个窗口（60 秒压测按 59 秒折算）
const reportWindow = time.Second

// firstWindowOf 估算一份上报覆盖的秒数，用于把施压起点前推到窗口起点
//
// 窗口秒数可由「请求数 / 窗口 QPS」反推；缓冲区写满会提前刷新，此时窗口短于
// 上报间隔。Slave 空闲期间不推进窗口起点，任务的第一份窗口可能被拉得很长，
// 所以上限取上报间隔
func firstWindowOf(stats *proto.SlaveStats) time.Duration {
	if stats.Qps > 0 && stats.TotalRequests > 0 {
		if w := time.Duration(float64(stats.TotalRequests) / stats.Qps * float64(time.Second)); w > 0 && w < reportWindow {
			return w
		}
	}
	return reportWindow
}

// NewDataAggregator 创建数据聚合器
func NewDataAggregator() *DataAggregator {
	return &DataAggregator{
		mu:         syncx.NewRWLock(),
		taskData:   make(map[string]*TaskAggregation),
		windowSize: 5 * time.Second,
	}
}

// Cleanup 删除最后更新早于 before 的任务聚合，返回清理条数
//
// taskData 此前只增不减：Master 长时间运行、任务频繁创建时，
// 每个任务（连同其 per-Slave 与 per-API map）都会常驻内存，
// 与报告产物的保留期一起回收才是完整的一套
func (da *DataAggregator) Cleanup(before time.Time) int {
	removed := 0
	syncx.WithLock(da.mu, func() {
		for taskID, agg := range da.taskData {
			if agg == nil || agg.LastUpdate.IsZero() {
				continue
			}
			if agg.LastUpdate.Before(before) {
				delete(da.taskData, taskID)
				removed++
			}
		}
	})
	return removed
}

// SlaveCumulative 某节点在任务里到目前为止的累计统计（副本，不带直方图）
//
// Slave 每秒上报的是增量，结果投递需要的是累计值：单机窗口本来就是累计口径，
// 下游按累计值求速率、做计数器，两边口径一致才能放在同一张图上
func (da *DataAggregator) SlaveCumulative(taskID, slaveID string) *proto.SlaveStats {
	return syncx.WithRLockReturnValue(da.mu, func() *proto.SlaveStats {
		agg := da.taskData[mathx.IfEmpty(taskID, "default")]
		if agg == nil || agg.SlaveStats[slaveID] == nil {
			return nil
		}
		cp := common.CloneSlaveStats(agg.SlaveStats[slaveID])
		cp.LatencyBuckets = nil
		if elapsed := loadSeconds(agg); elapsed > 0 {
			cp.Qps = float64(cp.TotalRequests) / elapsed
		}
		return cp
	})
}

// Add 添加统计数据
func (da *DataAggregator) Add(stats *proto.SlaveStats) {
	syncx.WithLock(da.mu, func() {
		// 使用 mathx.IfEmpty 处理空 TaskID
		taskID := mathx.IfEmpty(stats.TaskId, "default")

		now := time.Now()
		agg, exists := da.taskData[taskID]
		if !exists {
			agg = &TaskAggregation{
				TaskID:      taskID,
				StartTime:   now.Add(-firstWindowOf(stats)),
				SlaveStats:  make(map[string]*proto.SlaveStats),
				StatusCodes: make(map[int32]int64),
				ErrorTypes:  make(map[string]int64),
				APIStats:    make(map[string]*statistics.APIStat),
				Series:      &taskSeries{trackAPIs: true},
				SlaveSeries: make(map[string]*taskSeries),
			}
			da.taskData[taskID] = agg
		}

		// 秒级时序：计入任务与节点两个视图
		sec := seriesSecondOf(stats, now)
		agg.Series.add(sec, stats)
		slaveSeries := agg.SlaveSeries[stats.SlaveId]
		if slaveSeries == nil {
			slaveSeries = &taskSeries{}
			agg.SlaveSeries[stats.SlaveId] = slaveSeries
		}
		slaveSeries.add(sec, stats)

		// 按 Slave 累加而非覆盖
		//
		// 上报是「每秒一个窗口」，覆盖的话 BySlave 里存的永远只是最近一秒；
		// 而分布式面板跳转实时报告时带的正是 ?slave_id=，页面于是把最近一秒
		// 的几十次请求当成总数显示
		if cur, ok := agg.SlaveStats[stats.SlaveId]; ok {
			common.MergeSlaveStats(cur, stats)
		} else {
			agg.SlaveStats[stats.SlaveId] = common.CloneSlaveStats(stats)
		}
		agg.LastUpdate = now
		common.MergeRequestSpan(&agg.FirstRequestMs, &agg.LastRequestMs, stats.FirstRequestMs, stats.LastRequestMs)

		// 聚合数据
		agg.TotalRequests += stats.TotalRequests
		agg.SuccessRequests += stats.SuccessRequests
		agg.FailedRequests += stats.FailedRequests

		// 聚合状态码
		for code, count := range stats.StatusCodes {
			agg.StatusCodes[code] += count
		}

		// 聚合错误类型：此前漏了这一步，于是 Master 的错误分布恒为空
		for errType, count := range stats.ErrorTypes {
			agg.ErrorTypes[errType] += count
		}

		// 聚合 per-API
		if agg.APIStats == nil {
			agg.APIStats = make(map[string]*statistics.APIStat)
		}
		common.MergeAPIStats(agg.APIStats, common.APIStatsFromProto(stats.ApiStats))
		agg.Txn.Add(common.TxnSumsFromProto(stats.Txn))
		for _, s := range common.RendezvousSumsFromProto(stats.Rendezvous) {
			if agg.Rendezvous == nil {
				agg.Rendezvous = make(map[string]*statistics.RendezvousSums)
			}
			acc := agg.Rendezvous[s.API]
			if acc == nil {
				acc = &statistics.RendezvousSums{API: s.API}
				agg.Rendezvous[s.API] = acc
			}
			acc.Add(s)
		}
		for _, s := range common.CacheSumsFromProto(stats.Cache) {
			if agg.Cache == nil {
				agg.Cache = make(map[string]*statistics.CacheSums)
			}
			acc := agg.Cache[s.API]
			if acc == nil {
				acc = &statistics.CacheSums{API: s.API}
				agg.Cache[s.API] = acc
			}
			acc.Add(s)
		}
		if len(stats.SlowSamples) > 0 {
			if agg.Slow == nil {
				agg.Slow = statistics.NewSlowTop(false)
			}
			agg.Slow.Merge(common.SlowSamplesFromProto(stats.SlowSamples))
		}
	})
}

// GetAggregation 获取任务聚合数据
func (da *DataAggregator) GetAggregation(taskID string) (*proto.AggregatedStats, bool) {
	return syncx.WithRLockReturnWithE(da.mu, func() (*proto.AggregatedStats, bool) {
		agg, exists := da.taskData[taskID]
		if !exists {
			return nil, false
		}
		return da.buildAggregatedStats(agg), true
	})
}

// GetLatencyHistogram 任务全部节点合并后的累计延迟直方图
//
// 各节点的桶计数在 Add 时已按节点累计，这里只做跨节点相加；返回新切片，调用方可随意改写
// 没有任何节点上报直方图（旧版 Slave）时返回 nil，终态报告据此不画分布、不算 Apdex
//
// [EN] Cumulative latency histogram merged across all slaves of a task; nil when none reported one.
func (da *DataAggregator) GetLatencyHistogram(taskID string) []uint64 {
	return syncx.WithRLockReturnValue(da.mu, func() []uint64 {
		agg, exists := da.taskData[taskID]
		if !exists {
			return nil
		}
		var merged []uint64
		for _, st := range agg.SlaveStats {
			if len(st.LatencyBuckets) == 0 {
				continue
			}
			if merged == nil {
				merged = make([]uint64, len(st.LatencyBuckets))
			}
			statistics.MergeHistogramSnapshots(merged, st.LatencyBuckets)
		}
		return merged
	})
}

// GetApdexCounts 任务全部节点累加的 Apdex 精确计数
//
// 只要有一个已上报请求的节点没带计数（旧版 Slave），累加结果就是残缺的，返回 nil，
// 由调用方退回直方图估算——宁可估得保守，也不拿半数节点的数据冒充全部
//
// [EN] Exact Apdex counts summed over all slaves; nil when any slave with requests lacks them.
func (da *DataAggregator) GetApdexCounts(taskID string) *statistics.ApdexCounts {
	return syncx.WithRLockReturnValue(da.mu, func() *statistics.ApdexCounts {
		agg, exists := da.taskData[taskID]
		if !exists {
			return nil
		}
		var sum statistics.ApdexCounts
		for _, st := range agg.SlaveStats {
			c := statistics.ApdexCounts{Satisfied: st.ApdexSatisfied, Tolerating: st.ApdexTolerating, Frustrated: st.ApdexFrustrated}
			if st.TotalRequests > 0 && c.Total() == 0 {
				return nil
			}
			sum.Add(c)
		}
		if sum.Total() == 0 {
			return nil
		}
		return &sum
	})
}

// GetPhaseSums 任务全部节点累加的 HTTP 分阶段耗时；没有任何采样时返回 nil
//
// [EN] HTTP phase totals summed over all slaves of a task; nil when nothing was sampled.
func (da *DataAggregator) GetPhaseSums(taskID string) *statistics.PhaseSums {
	return syncx.WithRLockReturnValue(da.mu, func() *statistics.PhaseSums {
		agg, exists := da.taskData[taskID]
		if !exists {
			return nil
		}
		var sum statistics.PhaseSums
		for _, st := range agg.SlaveStats {
			sum.Add(common.PhaseSumsFromProto(st.PhaseSums))
		}
		if sum.Count == 0 {
			return nil
		}
		return &sum
	})
}

// GetPacingSums 任务全部节点累加的发压记账；没有任何定速记录时返回 nil
func (da *DataAggregator) GetPacingSums(taskID string) *statistics.PacingSums {
	return syncx.WithRLockReturnValue(da.mu, func() *statistics.PacingSums {
		agg, exists := da.taskData[taskID]
		if !exists {
			return nil
		}
		// 先按稀疏形式并好各节点，最后只展开一次
		var merged *proto.PacingSums
		for _, st := range agg.SlaveStats {
			common.MergePacingSums(&merged, st.Pacing)
		}
		sum := common.PacingSumsFromProto(merged)
		if sum.Issued == 0 {
			return nil
		}
		return &sum
	})
}

// GetRendezvousSums 任务全部节点累加的集合点记账；没有集合点时返回 nil
func (da *DataAggregator) GetRendezvousSums(taskID string) []statistics.RendezvousSums {
	return syncx.WithRLockReturnValue(da.mu, func() []statistics.RendezvousSums {
		agg, exists := da.taskData[taskID]
		if !exists || len(agg.Rendezvous) == 0 {
			return nil
		}
		out := make([]statistics.RendezvousSums, 0, len(agg.Rendezvous))
		for _, s := range agg.Rendezvous {
			out = append(out, *s)
		}
		return out
	})
}

// GetCacheSums 任务全部节点累加的 HTTP 缓存记账；没有缓存活动时返回 nil
func (da *DataAggregator) GetCacheSums(taskID string) []statistics.CacheSums {
	return syncx.WithRLockReturnValue(da.mu, func() []statistics.CacheSums {
		agg, exists := da.taskData[taskID]
		if !exists || len(agg.Cache) == 0 {
			return nil
		}
		out := make([]statistics.CacheSums, 0, len(agg.Cache))
		for _, s := range agg.Cache {
			out = append(out, *s)
		}
		return out
	})
}

// GetTxnSums 任务全部节点累加的业务事务；没有事务时返回 nil
func (da *DataAggregator) GetTxnSums(taskID string) *statistics.TxnSums {
	return syncx.WithRLockReturnValue(da.mu, func() *statistics.TxnSums {
		agg, exists := da.taskData[taskID]
		if !exists || agg.Txn.Total == 0 {
			return nil
		}
		sum := agg.Txn
		sum.Hist = append([]uint64(nil), agg.Txn.Hist...)
		return &sum
	})
}

// GetSlowSamples 任务全部节点里最慢的若干条请求，耗时降序；没有时返回 nil
func (da *DataAggregator) GetSlowSamples(taskID string) []statistics.SlowSample {
	return syncx.WithRLockReturnValue(da.mu, func() []statistics.SlowSample {
		agg, exists := da.taskData[taskID]
		if !exists {
			return nil
		}
		return agg.Slow.Snapshot()
	})
}

// GetGeneratorSums 任务全部节点累加的压测机资源采样；没有采样时返回 nil
func (da *DataAggregator) GetGeneratorSums(taskID string) *statistics.GeneratorSums {
	return syncx.WithRLockReturnValue(da.mu, func() *statistics.GeneratorSums {
		agg, exists := da.taskData[taskID]
		if !exists {
			return nil
		}
		var sum statistics.GeneratorSums
		for _, st := range agg.SlaveStats {
			sum.Add(common.GeneratorSumsFromProto(st.Generator))
		}
		if sum.Samples == 0 {
			return nil
		}
		return &sum
	})
}

// seriesSecondOf 一个上报窗口在时序上归属的秒
//
// Slave 的刷新对齐在整秒之后几毫秒，窗口 [k, k+1) 在 k+1 刚过时结束，往前半秒落在 k，
// 与被测服务看到的逐秒流量一致按到达秒归属会让整条曲线晚一秒（实测报告第 t 秒 ≈ 服务端第 t-1 秒）；
// 按请求区间中点归属则会因相位抖动让同一节点的窗口时而挤进同一秒、时而空出一秒
// 用窗口结束时刻而不是到达时刻：断线补报的窗口到达得晚，但归属不变
//
// 不在整秒附近结束的窗口（缓冲区写满的提前刷新、任务结束时的最后一次刷新）不是完整的一秒，
// 按窗口内最晚完成的请求所在的秒归属，否则 k+0.2 秒的收尾窗口会被前推到 k-1 秒
// 旧版 Slave 没有窗口结束时刻时按到达时刻同样处理
//
// [EN] The second a report window belongs to: half a second before its end for windows aligned
// to whole seconds, otherwise the second of its latest completion.
func seriesSecondOf(stats *proto.SlaveStats, arrived time.Time) int64 {
	// 有窗口起止时按窗口中点归属：完整窗口 [k.005, k+1.005] 落在 k，收尾窗口 [k.005, k.05]
	// 与写满提前刷新切出的片段也都落在各自所在的秒；起点不早于结束前 1 秒，
	// 因为 Slave 空闲期间不推进窗口起点，任务的第一个窗口起点可能停在很久以前
	if start, end := stats.WindowStartMs, stats.WindowEndMs; start > 0 && end > start {
		if start < end-1000 {
			start = end - 1000
		}
		return (start + end) / 2 / 1000
	}

	endMs := stats.WindowEndMs
	if endMs <= 0 {
		endMs = arrived.UnixMilli()
	}
	if endMs%1000 <= alignedWindowSlackMs {
		return (endMs - 500) / 1000
	}
	if stats.LastRequestMs > 0 {
		return stats.LastRequestMs / 1000
	}
	return endMs / 1000
}

// alignedWindowSlackMs 窗口结束落在整秒之后多少毫秒内视为对齐窗口
//
// Slave 的刷新在整秒后 5ms 触发，再加上调度与聚合耗时；200ms 足够宽，又远小于半秒
const alignedWindowSlackMs = 200

// loadSeconds 速率分母：真实施压区间的秒数
//
// 优先用节点上报的「最早请求开始 ~ 最晚请求完成」，与被测服务看到的流量窗口一致；
// 按上报到达时刻估算会被刷新相位带偏：首个窗口里流量可能只占零点几秒，
// 前推一整个上报间隔就把 30 秒压测算成 30.9 秒（QPS 低报 3%）
//
// [EN] Load duration for rates: the real request span when slaves report it, otherwise
// estimated from report arrival times.
func loadSeconds(agg *TaskAggregation) float64 {
	if agg.FirstRequestMs > 0 && agg.LastRequestMs > agg.FirstRequestMs {
		return float64(agg.LastRequestMs-agg.FirstRequestMs) / 1000
	}
	return agg.LastUpdate.Sub(agg.StartTime).Seconds()
}

// GetTimeSeries 取任务（slaveID 为空）或任务内某个节点的秒级时序
//
// 不足两个点或任务不存在时返回 nil
//
// [EN] Returns the per-second series of a task, or of one slave within it.
func (da *DataAggregator) GetTimeSeries(taskID, slaveID string) *proto.TimeSeriesData {
	return syncx.WithRLockReturnValue(da.mu, func() *proto.TimeSeriesData {
		agg, exists := da.taskData[taskID]
		if !exists {
			return nil
		}
		if slaveID == "" {
			return agg.Series.snapshot()
		}
		return agg.SlaveSeries[slaveID].snapshot()
	})
}

// GetAllAggregations 获取所有任务的聚合数据
func (da *DataAggregator) GetAllAggregations() map[string]*proto.AggregatedStats {
	return syncx.WithRLockReturnValue(da.mu, func() map[string]*proto.AggregatedStats {
		result := make(map[string]*proto.AggregatedStats, len(da.taskData))
		for taskID, agg := range da.taskData {
			result[taskID] = da.buildAggregatedStats(agg)
		}
		return result
	})
}

// buildAggregatedStats 构建聚合统计
//
// 返回的是深拷贝快照：聚合表本身在锁外仍会被 Add 持续写入（每秒每 Slave 一窗口）
// 若把内部 map 与 *SlaveStats 直接交出去，调用方在 HTTP 响应里遍历它们的同一时刻，
// 只要有新的上报进来就会触发 fatal 的「concurrent map iteration and map write」
func (da *DataAggregator) buildAggregatedStats(agg *TaskAggregation) *proto.AggregatedStats {
	bySlave := make(map[string]*proto.SlaveStats, len(agg.SlaveStats))
	for id, s := range agg.SlaveStats {
		bySlave[id] = common.CloneSlaveStats(s)
	}

	stats := &proto.AggregatedStats{
		TaskId:          agg.TaskID,
		TimeRange:       &proto.TimeRange{Start: tsOf(agg.StartTime), End: tsOf(agg.LastUpdate)},
		TotalAgents:     int32(len(agg.SlaveStats)),
		TotalRequests:   agg.TotalRequests,
		SuccessRequests: agg.SuccessRequests,
		FailedRequests:  agg.FailedRequests,
		BySlave:         bySlave,
		StatusCodes:     common.CopyCountMap(agg.StatusCodes),
		ErrorTypes:      common.CopyCountMap(agg.ErrorTypes),
		ApiStats:        common.FlattenAPIStatsToProto(agg.APIStats),
	}

	// 计算成功率
	stats.SuccessRate = types.SuccessRatePercent(stats.SuccessRequests, stats.TotalRequests)

	// 跨 Slave 汇总延迟
	//
	// 原先的做法是把每个 Slave 的 avg/p95/p99 三个数倒进一个切片，再对这个
	// 混合池求百分位 —— MinLatency 于是成了「各 Slave 的 avg/p95/p99 里最小的
	// 那一个」，跟最小延迟毫无关系改为按各自的语义归并：极值取极值，
	// 均值按请求数加权，百分位取各 Slave 的较大者（宁可保守也不低报）
	var weighted float64
	var totalHist []uint64
	for _, slaveStats := range bySlave {
		if len(slaveStats.LatencyBuckets) > 0 {
			if len(totalHist) == 0 {
				totalHist = make([]uint64, len(slaveStats.LatencyBuckets))
			}
			statistics.MergeHistogramSnapshots(totalHist, slaveStats.LatencyBuckets)
		}
		if stats.MinLatency == 0 || (slaveStats.MinLatency > 0 && slaveStats.MinLatency < stats.MinLatency) {
			stats.MinLatency = slaveStats.MinLatency
		}
		stats.MaxLatency = math.Max(stats.MaxLatency, slaveStats.MaxLatency)
		stats.P50Latency = math.Max(stats.P50Latency, slaveStats.P50Latency)
		stats.P90Latency = math.Max(stats.P90Latency, slaveStats.P90Latency)
		stats.P95Latency = math.Max(stats.P95Latency, slaveStats.P95Latency)
		stats.P99Latency = math.Max(stats.P99Latency, slaveStats.P99Latency)
		weighted += slaveStats.AvgLatency * float64(slaveStats.TotalRequests)
	}
	if stats.TotalRequests > 0 {
		stats.AvgLatency = weighted / float64(stats.TotalRequests)
	}

	// 有直方图时按全量分布重算百分位，与单机报告口径一致；无直方图数据退回各节点较大值
	// [EN] Recompute percentiles from the merged histogram when available (same semantics as
	// single-node reports); fall back to the conservative max when no histogram exists
	if len(totalHist) > 0 && stats.TotalRequests > 0 {
		ps := statistics.HistogramPercentiles(totalHist, 50, 90, 95, 99)
		ms := float64(time.Millisecond)
		stats.P50Latency = float64(ps[0]) / ms
		stats.P90Latency = float64(ps[1]) / ms
		stats.P95Latency = float64(ps[2]) / ms
		stats.P99Latency = float64(ps[3]) / ms
	}

	// 速率按「累计请求数 / 实际耗时」折算
	//
	// 累加各窗口的瞬时 QPS 会把 90 秒的速率叠成 90 倍，只取最后一个窗口
	// 又丢掉跨 Slave 的并行度；按总量除以耗时得到整段压测的平均速率，
	// 与单机报告里 QPS 的口径一致
	//
	// 重算写在快照副本上：此前直接改 agg.SlaveStats 里的对象，
	// 而这段是在读锁内执行的，两个并发读取会同时写同一字段
	elapsed := loadSeconds(agg)
	if elapsed > 0 {
		stats.TotalQps = float64(stats.TotalRequests) / elapsed
		for _, slaveStats := range bySlave {
			slaveStats.Qps = float64(slaveStats.TotalRequests) / elapsed
			common.RecomputeAPIQPS(slaveStats.ApiStats, elapsed)
		}
		common.RecomputeAPIQPS(stats.ApiStats, elapsed)
	}

	// 直方图仅用于内部合并，快照里清掉避免 HTTP 响应携带数千个桶
	// [EN] Histograms are only needed for internal merging; strip them from the snapshot
	// so HTTP responses do not carry thousands of bucket counts
	for _, slaveStats := range bySlave {
		slaveStats.LatencyBuckets = nil
	}

	return stats
}

// Clear 清空指定任务的数据
func (da *DataAggregator) Clear(taskID string) {
	syncx.WithLock(da.mu, func() {
		delete(da.taskData, taskID)
	})
}

// ClearAll 清空所有数据
func (da *DataAggregator) ClearAll() {
	syncx.WithLock(da.mu, func() {
		da.taskData = make(map[string]*TaskAggregation)
	})
}
