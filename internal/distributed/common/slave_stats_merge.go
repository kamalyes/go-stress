/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 17:05:16
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 17:28:36
 * @FilePath: \go-stress\internal\distributed\common\slave_stats_merge.go
 * @Description: 节点统计合并、克隆与 QPS 重算
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package common

import (
	"math"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"google.golang.org/protobuf/proto"
)

// RecomputeAPIQPS 按「累计请求数 / 实际耗时」重算每个 API 的 QPS
//
// 累计视图里不能把各窗口的瞬时 QPS 相加（那等于把 90 秒的速率叠成 90 倍），
// 也不能只取最后一个窗口（那丢掉了跨 Slave 的并行度）按总量除以耗时
// 得到的是整段压测的平均速率，与单机报告里 QPS 的口径完全一致
func RecomputeAPIQPS(stats []*pb.APIStatsData, seconds float64) {
	if seconds <= 0 {
		return
	}
	for _, s := range stats {
		s.Qps = float64(s.Requests) / seconds
	}
}

// MergeSlaveStats 把一个上报窗口累加进该 Slave 的累计统计
//
// 此前聚合器是 agg.SlaveStats[id] = stats 直接覆盖，存的只是最近一个窗口
// 而分布式面板跳转到实时报告时带的正是 ?slave_id=，于是页面把「最近一秒的
// 几十次请求」当成总数显示 —— Slave 自己报了三万次，Master 页面上写着 56
//
// 速率类字段（QPS/TotalQPS）不在这里处理，由 buildAggregatedStats 按耗时重算
func MergeSlaveStats(dst, src *pb.SlaveStats) {
	if dst == nil || src == nil {
		return
	}

	// 加权平均要在计数更新之前算，否则分母已经变了
	total := dst.TotalRequests + src.TotalRequests
	if total > 0 {
		dst.AvgLatency = (dst.AvgLatency*float64(dst.TotalRequests) +
			src.AvgLatency*float64(src.TotalRequests)) / float64(total)
	}

	dst.TotalRequests = total
	dst.SuccessRequests += src.SuccessRequests
	dst.FailedRequests += src.FailedRequests
	dst.ApdexSatisfied += src.ApdexSatisfied
	dst.ApdexTolerating += src.ApdexTolerating
	dst.ApdexFrustrated += src.ApdexFrustrated
	mergePhaseSums(&dst.PhaseSums, src.PhaseSums)
	MergePacingSums(&dst.Pacing, src.Pacing)
	mergeGeneratorSums(&dst.Generator, src.Generator)
	MergeRequestSpan(&dst.FirstRequestMs, &dst.LastRequestMs, src.FirstRequestMs, src.LastRequestMs)

	// Min 为 0 可能是「还没数据」也可能是「真的快到 0」，用请求数而非 0 当哨兵
	if dst.MinLatency == 0 || (src.MinLatency > 0 && src.MinLatency < dst.MinLatency) {
		dst.MinLatency = src.MinLatency
	}
	dst.MaxLatency = math.Max(dst.MaxLatency, src.MaxLatency)
	// 百分位取各窗口较大值：合并窗口的真实百分位介于各窗口之间，宁可保守也不低报
	dst.P50Latency = math.Max(dst.P50Latency, src.P50Latency)
	dst.P90Latency = math.Max(dst.P90Latency, src.P90Latency)
	dst.P95Latency = math.Max(dst.P95Latency, src.P95Latency)
	dst.P99Latency = math.Max(dst.P99Latency, src.P99Latency)

	// 有直方图时以合并后的分布重算百分位，避免跨窗口取最大值把偶发抖动永久放大
	// [EN] When histograms exist, recompute percentiles from the merged distribution so one
	// jittery window does not permanently inflate the cumulative percentile
	if len(src.LatencyBuckets) > 0 {
		if len(dst.LatencyBuckets) == 0 {
			dst.LatencyBuckets = make([]uint64, len(src.LatencyBuckets))
		}
		statistics.MergeHistogramSnapshots(dst.LatencyBuckets, src.LatencyBuckets)
		applyHistogramPercentiles(dst)
	}

	if dst.StatusCodes == nil {
		dst.StatusCodes = make(map[int32]int64, len(src.StatusCodes))
	}
	for code, n := range src.StatusCodes {
		dst.StatusCodes[code] += n
	}
	if dst.ErrorTypes == nil {
		dst.ErrorTypes = make(map[string]int64, len(src.ErrorTypes))
	}
	for msg, n := range src.ErrorTypes {
		dst.ErrorTypes[msg] += n
	}

	// per-API 走同一套合并口径；切片转 map 再摊平的开销与接口数同阶，
	// 一次压测通常只有个位数到几十个接口，不值得为此再维护一份常驻 map
	if len(src.ApiStats) > 0 || len(dst.ApiStats) > 0 {
		acc := make(map[string]*statistics.APIStat, len(dst.ApiStats)+len(src.ApiStats))
		MergeAPIStats(acc, APIStatsFromProto(dst.ApiStats))
		MergeAPIStats(acc, APIStatsFromProto(src.ApiStats))
		dst.ApiStats = APIStatsToProto(FlattenAPIStats(acc))
	}

	dst.SuccessRate = types.SuccessRatePercent(dst.SuccessRequests, dst.TotalRequests)
}

// applyHistogramPercentiles 从累计直方图重算 P50/P90/P95/P99（毫秒）
//
// 直方图布局与单机 statistics.LatencyHistogram 一致，误差上界约 0.78%
// [EN] applyHistogramPercentiles recomputes P50/P90/P95/P99 in milliseconds from the merged
// histogram; layout matches statistics.LatencyHistogram with ≤0.78% relative error
func applyHistogramPercentiles(stats *pb.SlaveStats) {
	if stats == nil || len(stats.LatencyBuckets) == 0 || stats.TotalRequests <= 0 {
		return
	}
	ps := statistics.HistogramPercentiles(stats.LatencyBuckets, 50, 90, 95, 99)
	ms := float64(time.Millisecond)
	stats.P50Latency = float64(ps[0]) / ms
	stats.P90Latency = float64(ps[1]) / ms
	stats.P95Latency = float64(ps[2]) / ms
	stats.P99Latency = float64(ps[3]) / ms
}

// CloneSlaveStats 深拷贝，供累计表接管首个窗口时使用
//
// 必须复制：直接持有上报对象的话，后续窗口的累加会写穿到调用方的数据上
// MergeRequestSpan 把一段 [first, last] 请求时间并入累计区间：开始取最早、完成取最晚
//
// 0 表示该窗口没带时间（旧版 Slave 或空窗口），不参与合并
//
// [EN] Merges a [first, last] request span into the accumulated one; 0 means absent.
func MergeRequestSpan(first, last *int64, srcFirst, srcLast int64) {
	if srcFirst > 0 && (*first == 0 || srcFirst < *first) {
		*first = srcFirst
	}
	if srcLast > *last {
		*last = srcLast
	}
}

func CloneSlaveStats(src *pb.SlaveStats) *pb.SlaveStats {
	if src == nil {
		return nil
	}
	cp := proto.Clone(src).(*pb.SlaveStats)
	cp.StatusCodes = CopyCountMap(src.StatusCodes)
	cp.ErrorTypes = CopyCountMap(src.ErrorTypes)
	if len(src.ApiStats) > 0 {
		acc := make(map[string]*statistics.APIStat, len(src.ApiStats))
		MergeAPIStats(acc, APIStatsFromProto(src.ApiStats))
		cp.ApiStats = APIStatsToProto(FlattenAPIStats(acc))
	}
	return cp
}

// FlattenAPIStatsToProto 把累计表摊平成 proto 切片
//
// 聚合器内部按名字归并（map），交出去的模型统一是 proto：内存里的模型
// 只有一套，HTTP / gRPC 两条出口序列化的是同一份结构
//
// [EN] Flattens the accumulation table into proto messages. Aggregation works on a map keyed by name, while the
// [EN] models handed out are proto, so both the HTTP and gRPC exits serialize one and the same structure.
func FlattenAPIStatsToProto(acc map[string]*statistics.APIStat) []*pb.APIStatsData {
	return APIStatsToProto(FlattenAPIStats(acc))
}
