/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 17:05:16
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 17:28:36
 * @FilePath: \go-stress\distributed\common\api_stats.go
 * @Description: 按 API 名聚合的统计在分布式链路上的聚合与转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package common

import (
	"math"
	"sort"
	"strconv"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"google.golang.org/protobuf/proto"
)

// 这一组函数是 per-API 统计在 Slave → Master → 报告前端之间的唯一转换点
//
// 之所以集中在 common 而不是各写各的：报告前端（report.js）读的是
// statistics.APIStat 的 JSON 标签，单机与分布式共用同一份渲染代码
// 转换一旦在两端各写一遍，加字段时漏掉任何一处，分布式这侧的 API 汇总
// 就会静默少一块 —— 这正是此前整个 api_stats 在 Master 上消失的原因

// AggregateAPIStats 把一个上报窗口内的请求结果按 API 名聚合
//
// seconds 为该窗口的秒数，用于算每个 API 的 QPS；为 0 时 QPS 留空而不是除零
func AggregateAPIStats(results []*types.RequestResult, seconds float64) []statistics.APIStat {
	if len(results) == 0 {
		return nil
	}

	type bucket struct {
		stat       statistics.APIStat
		totalNanos int64
		hist       *statistics.LatencyHistogram
	}
	buckets := make(map[string]*bucket)

	for _, r := range results {
		name := r.APIName
		if name == "" {
			continue // 未命名的接口归不进任何一行，强行造一行反而误导
		}

		b, ok := buckets[name]
		if !ok {
			b = &bucket{
				stat: statistics.APIStat{
					Name:        name,
					StatusCodes: make(map[int]uint64),
					Errors:      make(map[string]uint64),
					MinMs:       math.MaxFloat64,
				},
				hist: statistics.NewLatencyHistogram(),
			}
			buckets[name] = b
		}

		// 方法与地址取首次出现的取值：URL 里常含变量，逐次收集会得到
		// 成千上万条互不相同的地址，对阅读毫无帮助
		if b.stat.Method == "" {
			b.stat.Method = r.Method
		}
		if b.stat.URL == "" {
			b.stat.URL = r.URL
		}

		b.stat.Requests++
		switch {
		case r.Skipped:
			b.stat.Skipped++
		case r.Success:
			b.stat.Success++
		default:
			b.stat.Failed++
		}

		if r.StatusCode > 0 {
			b.stat.StatusCodes[r.StatusCode]++
		}
		if msg := errorTextOf(r); msg != "" {
			b.stat.Errors[msg]++
		}
		if len(r.Verifications) > 0 {
			b.stat.Checks = statistics.CountChecks(b.stat.Checks, r.Verifications)
		}

		// 用纳秒换算而非 Duration.Milliseconds()：后者向下取整，
		// 亚毫秒的请求会全部变成 0，而 APIStat 的口径本就是浮点毫秒
		nanos := r.Duration.Nanoseconds()
		b.totalNanos += nanos
		b.hist.Record(r.Duration)
		ms := float64(nanos) / 1e6
		b.stat.MinMs = math.Min(b.stat.MinMs, ms)
		b.stat.MaxMs = math.Max(b.stat.MaxMs, ms)
	}

	if len(buckets) == 0 {
		return nil // 结果全都没有 API 名，与无数据同等对待
	}

	out := make([]statistics.APIStat, 0, len(buckets))
	for _, b := range buckets {
		s := b.stat
		// 百分位从直方图快照取，与 Master 合并桶后的口径一致；
		// 不再另存一份延迟切片排序（每窗口每条请求一次额外分配与 O(n log n)）
		// [EN] Percentiles come from the histogram snapshot, matching the Master's merged-bucket
		// semantics; avoids the extra per-request slice and O(n log n) sort per window
		if s.Requests > 0 {
			s.AvgMs = float64(b.totalNanos) / float64(s.Requests) / 1e6
			s.LatencyBuckets = b.hist.Snapshot()
			ps := statistics.HistogramPercentiles(s.LatencyBuckets, 50, 90, 95, 99)
			ms := float64(time.Millisecond)
			s.P50Ms = float64(ps[0]) / ms
			s.P90Ms = float64(ps[1]) / ms
			s.P95Ms = float64(ps[2]) / ms
			s.P99Ms = float64(ps[3]) / ms
		}
		if s.MinMs == math.MaxFloat64 {
			s.MinMs = 0
		}
		// 成功率的分母不含跳过：跳过不是该接口的真实结果
		s.SuccessRate = types.SuccessRatePercent(s.Success, s.Success+s.Failed)
		if seconds > 0 {
			s.QPS = float64(s.Requests) / seconds
		}
		statistics.FinalizeChecks(s.Checks)
		out = append(out, s)
	}

	sortAPIStats(out)
	return out
}

// errorTextOf 取结果的错误文本，口径与 statistics 侧的聚合键保持一致
func errorTextOf(r *types.RequestResult) string {
	if r.ErrorMsg != "" {
		return r.ErrorMsg
	}
	if r.Error != nil {
		return r.Error.Error()
	}
	return ""
}

// APIStatsToProto 转为 proto 消息（Slave 上报用）
func APIStatsToProto(stats []statistics.APIStat) []*pb.APIStatsData {
	if len(stats) == 0 {
		return nil
	}
	out := make([]*pb.APIStatsData, 0, len(stats))
	for _, s := range stats {
		indices, counts := encodeSparseHistogram(s.LatencyBuckets)
		var hist *pb.SparseLatencyHistogram
		if len(indices) > 0 {
			hist = &pb.SparseLatencyHistogram{Indices: indices, Counts: counts}
		}
		out = append(out, &pb.APIStatsData{
			Name:             s.Name,
			Method:           s.Method,
			Url:              s.URL,
			Requests:         int64(s.Requests),
			Success:          int64(s.Success),
			Failed:           int64(s.Failed),
			Skipped:          int64(s.Skipped),
			AvgMs:            s.AvgMs,
			MinMs:            s.MinMs,
			MaxMs:            s.MaxMs,
			P50Ms:            s.P50Ms,
			P90Ms:            s.P90Ms,
			P95Ms:            s.P95Ms,
			P99Ms:            s.P99Ms,
			Qps:              s.QPS,
			StatusCodes:      statusCodesToProto(s.StatusCodes),
			Errors:           countsToProto(s.Errors),
			SuccessRate:      s.SuccessRate,
			LatencyHistogram: hist,
			Checks:           checksToProto(s.Checks),
		})
	}
	return out
}

// APIStatsFromProto 从 proto 消息还原（Master 收数用）
func APIStatsFromProto(data []*pb.APIStatsData) []statistics.APIStat {
	if len(data) == 0 {
		return nil
	}
	out := make([]statistics.APIStat, 0, len(data))
	for _, d := range data {
		if d == nil {
			continue
		}
		s := statistics.APIStat{
			Name:           d.Name,
			Method:         d.Method,
			URL:            d.Url,
			Requests:       uint64(d.Requests),
			Success:        uint64(d.Success),
			Failed:         uint64(d.Failed),
			Skipped:        uint64(d.Skipped),
			AvgMs:          d.AvgMs,
			MinMs:          d.MinMs,
			MaxMs:          d.MaxMs,
			P50Ms:          d.P50Ms,
			P90Ms:          d.P90Ms,
			P95Ms:          d.P95Ms,
			P99Ms:          d.P99Ms,
			QPS:            d.Qps,
			StatusCodes:    statusCodesFromProto(d.StatusCodes),
			Errors:         countsFromProto(d.Errors),
			SuccessRate:    d.SuccessRate,
			LatencyBuckets: decodeSparseHistogram(d.LatencyHistogram),
			Checks:         checksFromProto(d.Checks),
		}
		s.SuccessRate = types.SuccessRatePercent(s.Success, s.Success+s.Failed)
		out = append(out, s)
	}
	return out
}

// MergeAPIStats 把一批新上报的 per-API 统计并入累计表
//
// 计数类字段直接相加；延迟口径：
//   - Min / Max 取各窗口的极值，这是精确的
//   - Avg 按请求数加权，这也是精确的
//   - P50 / P95 / P99 优先按各窗口上报的延迟直方图逐桶累加后按合并分布重算；
//     缺少直方图时才退回取各窗口较大值
//
// [EN] Counter fields are summed. Latency: Min/Max are exact extremes, Avg is weighted, and
// P50/P95/P99 are recomputed from the merged latency histogram; max fallback only without histograms
func MergeAPIStats(acc map[string]*statistics.APIStat, incoming []statistics.APIStat) {
	for i := range incoming {
		in := incoming[i]
		if in.Name == "" {
			continue
		}

		cur, ok := acc[in.Name]
		if !ok {
			cp := in
			cp.StatusCodes = CopyCountMap(in.StatusCodes)
			cp.Errors = CopyCountMap(in.Errors)
			cp.Checks = append([]statistics.CheckStat(nil), in.Checks...)
			cp.LatencyBuckets = append([]uint64(nil), in.LatencyBuckets...)
			cp.QPS = 0 // 理由同下：累计视图的 QPS 由 RecomputeAPIQPS 统一给出
			acc[in.Name] = &cp
			continue
		}

		// 加权平均要在计数更新之前算，否则分母已经变了
		totalReqs := cur.Requests + in.Requests
		if totalReqs > 0 {
			cur.AvgMs = (cur.AvgMs*float64(cur.Requests) + in.AvgMs*float64(in.Requests)) / float64(totalReqs)
		}

		cur.Requests = totalReqs
		cur.Success += in.Success
		cur.Failed += in.Failed
		cur.Skipped += in.Skipped
		// QPS 刻意不累加：来源既有「同一窗口的不同 Slave」也有「同一 Slave 的
		// 不同窗口」，前者该相加、后者该取最新，一个加法无法同时表达两者
		// 累计视图下由 RecomputeAPIQPS 按「累计请求数 / 实际耗时」统一重算

		if cur.Method == "" {
			cur.Method = in.Method
		}
		if cur.URL == "" {
			cur.URL = in.URL
		}

		// MinMs 为 0 可能是「还没有数据」也可能是「真的快到 0.00ms」，
		// 用请求数判断是不是首个窗口，而不是拿 0 当哨兵
		if cur.MinMs == 0 || (in.MinMs > 0 && in.MinMs < cur.MinMs) {
			cur.MinMs = in.MinMs
		}
		cur.MaxMs = math.Max(cur.MaxMs, in.MaxMs)
		cur.P50Ms = math.Max(cur.P50Ms, in.P50Ms)
		cur.P90Ms = math.Max(cur.P90Ms, in.P90Ms)
		cur.P95Ms = math.Max(cur.P95Ms, in.P95Ms)
		cur.P99Ms = math.Max(cur.P99Ms, in.P99Ms)

		// 有直方图时按合并分布重算百分位，而不是永久保留某个抖动窗口的较大值
		// [EN] With histograms available, recompute percentiles from the merged distribution
		if len(in.LatencyBuckets) > 0 {
			if len(cur.LatencyBuckets) == 0 {
				cur.LatencyBuckets = make([]uint64, len(in.LatencyBuckets))
			}
			statistics.MergeHistogramSnapshots(cur.LatencyBuckets, in.LatencyBuckets)
			applyAPIHistogramPercentiles(cur)
		}

		if cur.StatusCodes == nil {
			cur.StatusCodes = make(map[int]uint64, len(in.StatusCodes))
		}
		for code, n := range in.StatusCodes {
			cur.StatusCodes[code] += n
		}
		if cur.Errors == nil {
			cur.Errors = make(map[string]uint64, len(in.Errors))
		}
		for msg, n := range in.Errors {
			cur.Errors[msg] += n
		}
		if len(in.Checks) > 0 {
			cur.Checks = statistics.MergeChecks(cur.Checks, in.Checks)
		}

		cur.SuccessRate = types.SuccessRatePercent(cur.Success, cur.Success+cur.Failed)
	}
}

// FlattenAPIStats 把累计表摊平成切片，按请求数降序
//
// 每个元素连同其 StatusCodes / Errors 映射一并深拷贝：返回值是给调用方
// （HTTP 响应、跨任务归并）用的快照，而累计表在 Master 上仍被后续上报写入
// 共享映射的话，一个请求正在 JSON 编码、另一个请求恰好把同一接口的状态码加一，
// 就是一次 fatal 的「concurrent map iteration and map write」
func FlattenAPIStats(acc map[string]*statistics.APIStat) []statistics.APIStat {
	if len(acc) == 0 {
		return nil
	}
	out := make([]statistics.APIStat, 0, len(acc))
	for _, s := range acc {
		cp := *s
		cp.StatusCodes = CopyCountMap(s.StatusCodes)
		cp.Errors = CopyCountMap(s.Errors)
		cp.Checks = append([]statistics.CheckStat(nil), s.Checks...)
		cp.LatencyBuckets = append([]uint64(nil), s.LatencyBuckets...)
		out = append(out, cp)
	}
	sortAPIStats(out)
	return out
}

// sortAPIStats 请求数多的排前面，长尾接口不至于被挤到看不见
// 请求数相同时按名称排，保证同一份数据每次渲染的顺序一致
func sortAPIStats(stats []statistics.APIStat) {
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].Requests != stats[j].Requests {
			return stats[i].Requests > stats[j].Requests
		}
		return stats[i].Name < stats[j].Name
	})
}

// ---- 小工具 ----

// encodeSparseHistogram 把完整桶快照压缩为稀疏表示（仅保留非零桶）
// [EN] encodeSparseHistogram compresses a full bucket snapshot into sparse indices/counts
func encodeSparseHistogram(snapshot []uint64) (indices []uint32, counts []uint64) {
	for i, c := range snapshot {
		if c > 0 {
			indices = append(indices, uint32(i))
			counts = append(counts, c)
		}
	}
	return indices, counts
}

// decodeSparseHistogram 把稀疏桶还原为完整快照；空输入返回 nil
// [EN] decodeSparseHistogram expands sparse indices/counts back to a full snapshot
func decodeSparseHistogram(hist *pb.SparseLatencyHistogram) []uint64 {
	if hist == nil || len(hist.Indices) == 0 || len(hist.Counts) == 0 {
		return nil
	}
	snapshot := make([]uint64, statistics.HistogramBucketCount)
	n := len(hist.Indices)
	if len(hist.Counts) < n {
		n = len(hist.Counts)
	}
	for i := 0; i < n; i++ {
		idx := int(hist.Indices[i])
		if idx >= 0 && idx < len(snapshot) {
			snapshot[idx] += hist.Counts[i]
		}
	}
	return snapshot
}

// MergeSparseHistogram 合并两份稀疏直方图（下标升序），结果是新对象，不改动入参；两份都空时返回 nil
func MergeSparseHistogram(a, b *pb.SparseLatencyHistogram) *pb.SparseLatencyHistogram {
	ai, ac := a.GetIndices(), a.GetCounts()
	bi, bc := b.GetIndices(), b.GetCounts()
	na, nb := min(len(ai), len(ac)), min(len(bi), len(bc))
	if na+nb == 0 {
		return nil
	}
	out := &pb.SparseLatencyHistogram{Indices: make([]uint32, 0, na+nb), Counts: make([]uint64, 0, na+nb)}
	i, j := 0, 0
	for i < na || j < nb {
		switch {
		case j >= nb || (i < na && ai[i] < bi[j]):
			out.Indices, out.Counts = append(out.Indices, ai[i]), append(out.Counts, ac[i])
			i++
		case i >= na || bi[j] < ai[i]:
			out.Indices, out.Counts = append(out.Indices, bi[j]), append(out.Counts, bc[j])
			j++
		default:
			out.Indices, out.Counts = append(out.Indices, ai[i]), append(out.Counts, ac[i]+bc[j])
			i++
			j++
		}
	}
	return out
}

// applyAPIHistogramPercentiles 从累计直方图重算接口级 P50/P95/P99（毫秒）
// [EN] applyAPIHistogramPercentiles recomputes per-API P50/P95/P99 in ms from its histogram
func applyAPIHistogramPercentiles(api *statistics.APIStat) {
	if api == nil || len(api.LatencyBuckets) == 0 || api.Requests == 0 {
		return
	}
	ps := statistics.HistogramPercentiles(api.LatencyBuckets, 50, 90, 95, 99)
	ms := float64(time.Millisecond)
	api.P50Ms = float64(ps[0]) / ms
	api.P90Ms = float64(ps[1]) / ms
	api.P95Ms = float64(ps[2]) / ms
	api.P99Ms = float64(ps[3]) / ms
}

func statusCodesToProto(m map[int]uint64) map[string]int64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]int64, len(m))
	for code, n := range m {
		out[strconv.Itoa(code)] = int64(n)
	}
	return out
}

func statusCodesFromProto(m map[string]int64) map[int]uint64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[int]uint64, len(m))
	for code, n := range m {
		// 解析失败的键直接丢弃：状态码不是数字说明上游数据已经坏了，
		// 塞进 0 这一桶只会在报告里多出一行看不懂的 "0"
		if c, err := strconv.Atoi(code); err == nil {
			out[c] += uint64(n)
		}
	}
	return out
}

// StatusCodesToInt32 上报窗口的状态码表（字符串键）转成模型里的 int32 键
//
// Slave 上报用的是 HTTP 报文里的字符串键，内存模型用的是 int32：
// 解析失败的键直接丢弃，塞进 0 只会在报告里多出一行看不懂的 "0"
func StatusCodesToInt32(m map[string]int64) map[int32]int64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[int32]int64, len(m))
	for code, n := range m {
		if c, err := strconv.Atoi(code); err == nil {
			out[int32(c)] += n
		}
	}
	return out
}

// StatusCodesToWire 内存模型的状态码表（int32 键）转回线格式的十进制字符串键
func StatusCodesToWire(m map[int32]int64) map[string]int64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]int64, len(m))
	for code, n := range m {
		out[strconv.Itoa(int(code))] = n
	}
	return out
}

func checksToProto(checks []statistics.CheckStat) []*pb.CheckStatData {
	if len(checks) == 0 {
		return nil
	}
	out := make([]*pb.CheckStatData, 0, len(checks))
	for _, c := range checks {
		out = append(out, &pb.CheckStatData{
			Type:        c.Type,
			Field:       c.Field,
			Operator:    c.Operator,
			Description: c.Description,
			Pass:        int64(c.Pass),
			Fail:        int64(c.Fail),
			PassRate:    c.PassRate,
		})
	}
	return out
}

func checksFromProto(data []*pb.CheckStatData) []statistics.CheckStat {
	if len(data) == 0 {
		return nil
	}
	out := make([]statistics.CheckStat, 0, len(data))
	for _, d := range data {
		if d == nil {
			continue
		}
		out = append(out, statistics.CheckStat{
			CheckKey: statistics.CheckKey{Type: d.Type, Field: d.Field, Operator: d.Operator, Description: d.Description},
			Pass:     uint64(d.Pass),
			Fail:     uint64(d.Fail),
		})
	}
	statistics.FinalizeChecks(out)
	return out
}

func countsToProto(m map[string]uint64) map[string]int64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]int64, len(m))
	for k, n := range m {
		out[k] = int64(n)
	}
	return out
}

func countsFromProto(m map[string]int64) map[string]uint64 {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]uint64, len(m))
	for k, n := range m {
		out[k] = uint64(n)
	}
	return out
}

// CopyCountMap 深拷贝计数表，nil 入参返回 nil，与「没有数据」保持同义
//
// 状态码（int 键）与错误文本（string 键）、uint64 与 int64 两张口径此前各有一个
// 复制函数，逻辑完全相同，泛型版一份即可；Master 侧聚合器也复用它
//
// [EN] Deep-copies a count map, returning nil for nil input. The four previous copies (int/string keys,
// uint64/int64 values) were logically identical; the Master aggregator reuses it as well.
func CopyCountMap[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return nil
	}
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// ---- 验证结果的 proto 转换 ----
//
// 放在这里与 per-API 统计同处：两者都是「Slave 算、Master 显示」的数据，
// 转换点同样必须唯一

// VerificationsToProto 转为 proto 消息（Slave 返回明细用）
func VerificationsToProto(rules []types.VerificationResult) []*pb.VerificationData {
	if len(rules) == 0 {
		return nil
	}
	out := make([]*pb.VerificationData, 0, len(rules))
	for _, v := range rules {
		out = append(out, &pb.VerificationData{
			Type:        string(v.Type),
			Success:     v.Success,
			Skipped:     v.Skipped,
			Message:     v.Message,
			Expect:      v.Expect,
			Actual:      v.Actual,
			Field:       v.Field,
			Operator:    v.Operator,
			Description: v.Description,
		})
	}
	return out
}

// VerificationsFromProto 从 proto 消息还原（Master 透传明细用）
func VerificationsFromProto(data []*pb.VerificationData) []types.VerificationResult {
	if len(data) == 0 {
		return nil
	}
	out := make([]types.VerificationResult, 0, len(data))
	for _, d := range data {
		if d == nil {
			continue
		}
		out = append(out, types.VerificationResult{
			Type:        types.VerifyType(d.Type),
			Success:     d.Success,
			Skipped:     d.Skipped,
			Message:     d.Message,
			Expect:      d.Expect,
			Actual:      d.Actual,
			Field:       d.Field,
			Operator:    d.Operator,
			Description: d.Description,
		})
	}
	return out
}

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
