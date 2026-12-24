/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-24 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-24 00:00:00
 * @FilePath: \go-stress\statistics\distribution.go
 * @Description: 延迟分布（对数分档）与 Apdex 满意度
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"math"
	"time"
)

// DefaultApdexT Apdex 的满意阈值 T 默认值
//
// 500ms 是 Apdex 联盟与多数 APM 产品给 Web 请求的默认值；接口型服务通常更严，用 apdex_t 覆盖
const DefaultApdexT = 500 * time.Millisecond

// distEdgesPerDecade 每个十倍区间的分档：1、2、3、5，与人读刻度的习惯一致
var distEdgesPerDecade = []float64{1, 2, 3, 5}

// LatencyBin 延迟分布的一档：(上一档上界, LeMs] 毫秒区间内的请求数
//
// # Open 为 true 的是兜底档（超过最大刻度，没有上界），此时 LeMs 为 0
//
// [EN] One latency bin: requests in (previous upper bound, LeMs] milliseconds; Open marks the unbounded tail.
type LatencyBin struct {
	LeMs  float64 `json:"le_ms"`
	Open  bool    `json:"open,omitempty"`
	Count uint64  `json:"count"`
}

// ApdexResult Apdex 满意度
//
// Score = (满意 + 容忍/2) / 总数；满意 ≤T，容忍 (T, 4T]，挫败 >4T 与失败请求
//
// [EN] Apdex score: (satisfied + tolerating/2) / total.
type ApdexResult struct {
	TMs        float64 `json:"t_ms"`
	Score      float64 `json:"score"`
	Satisfied  uint64  `json:"satisfied"`
	Tolerating uint64  `json:"tolerating"`
	Frustrated uint64  `json:"frustrated"`
}

// BuildLatencyDistribution 把 HDR 直方图快照合并成对数刻度的展示分档
//
// 约 8700 个原始桶直接画出来是一片噪点；按 1-2-3-5 刻度合并后，双峰、长尾
// 一眼可见。首尾的空档会被裁掉，中间的空档保留，否则两个峰之间的「空谷」就看不出来了
// 桶按上界归档（与百分位取上界一致），所以每一档的计数是「不超过该档上界」的那部分
//
// [EN] Folds an HDR snapshot into 1-2-3-5 log-scale bins for display.
func BuildLatencyDistribution(snapshot []uint64) []LatencyBin {
	if len(snapshot) == 0 {
		return nil
	}
	edges := distributionEdges()
	counts := make([]uint64, len(edges))
	for idx, n := range snapshot {
		if n == 0 {
			continue
		}
		ms := float64(histUpperBound(idx)) / 1000
		counts[edgeIndex(edges, ms)] += n
	}

	first, last := -1, -1
	for i, n := range counts {
		if n > 0 {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return nil
	}
	bins := make([]LatencyBin, 0, last-first+1)
	for i := first; i <= last; i++ {
		// 兜底档的上界是 +Inf，JSON 编码不了（整份报告会导出失败），改用 Open 标记
		if math.IsInf(edges[i], 1) {
			bins = append(bins, LatencyBin{Open: true, Count: counts[i]})
			continue
		}
		bins = append(bins, LatencyBin{LeMs: edges[i], Count: counts[i]})
	}
	return bins
}

// distributionEdges 0.1ms ~ 500s 的 1-2-3-5 刻度上界，最后一档兜住更大的值
func distributionEdges() []float64 {
	edges := make([]float64, 0, 32)
	for decade := -1; decade <= 5; decade++ {
		base := math.Pow(10, float64(decade))
		for _, m := range distEdgesPerDecade {
			edges = append(edges, roundEdge(m*base))
		}
	}
	return append(edges, math.Inf(1))
}

// roundEdge 消掉 0.1*3 这类浮点尾差，刻度要能原样显示
func roundEdge(v float64) float64 {
	return math.Round(v*1000) / 1000
}

// edgeIndex 第一个不小于 ms 的上界下标
func edgeIndex(edges []float64, ms float64) int {
	for i, e := range edges {
		if ms <= e {
			return i
		}
	}
	return len(edges) - 1
}

// ComputeApdex 由直方图快照估算 Apdex（没有精确计数时的兜底）
//
// 直方图不区分成功与失败，而 Apdex 规定失败请求一律计为挫败。这里取保守口径：
// 假定失败请求原本落在最快的那批里（先从满意、再从容忍中扣除）——报错往往
// 本来就很快（如 503），算出的分数只会偏低、不会虚高
// 桶按上界与 T 比较，同样是保守取向
//
// [EN] Computes Apdex from an HDR snapshot, conservatively counting failures as frustrated.
func ComputeApdex(snapshot []uint64, failed uint64, t time.Duration) *ApdexResult {
	if t <= 0 {
		t = DefaultApdexT
	}
	tMicros := uint64(t.Microseconds())
	var satisfied, tolerating, frustrated uint64
	for idx, n := range snapshot {
		if n == 0 {
			continue
		}
		switch ub := histUpperBound(idx); {
		case ub <= tMicros:
			satisfied += n
		case ub <= 4*tMicros:
			tolerating += n
		default:
			frustrated += n
		}
	}
	total := satisfied + tolerating + frustrated
	if total == 0 {
		return nil
	}

	moved := min(failed, total)
	fromSatisfied := min(moved, satisfied)
	satisfied -= fromSatisfied
	fromTolerating := min(moved-fromSatisfied, tolerating)
	tolerating -= fromTolerating
	frustrated += fromSatisfied + fromTolerating

	return &ApdexResult{
		TMs:        float64(t) / float64(time.Millisecond),
		Score:      (float64(satisfied) + float64(tolerating)/2) / float64(total),
		Satisfied:  satisfied,
		Tolerating: tolerating,
		Frustrated: frustrated,
	}
}

// ApdexCounts Apdex 三段的精确计数：逐条请求记录时就按「成功与否 + 耗时」归类
//
// [EN] Exact Apdex counts, classified per request at record time by outcome and latency.
type ApdexCounts struct {
	Satisfied  uint64
	Tolerating uint64
	Frustrated uint64
}

// Total 三段合计
func (c ApdexCounts) Total() uint64 { return c.Satisfied + c.Tolerating + c.Frustrated }

// Add 累加另一组计数（跨窗口、跨节点合并）
func (c *ApdexCounts) Add(o ApdexCounts) {
	c.Satisfied += o.Satisfied
	c.Tolerating += o.Tolerating
	c.Frustrated += o.Frustrated
}

// Record 记一条请求：失败一律不满意，成功按 ≤T / ≤4T / 更慢 归类
func (c *ApdexCounts) Record(success bool, d, t time.Duration) {
	if t <= 0 {
		t = DefaultApdexT
	}
	switch {
	case !success || d > 4*t:
		c.Frustrated++
	case d <= t:
		c.Satisfied++
	default:
		c.Tolerating++
	}
}

// Result 由精确计数得出 Apdex；没有样本返回 nil
func (c ApdexCounts) Result(t time.Duration) *ApdexResult {
	if t <= 0 {
		t = DefaultApdexT
	}
	total := c.Total()
	if total == 0 {
		return nil
	}
	return &ApdexResult{
		TMs:        float64(t) / float64(time.Millisecond),
		Score:      (float64(c.Satisfied) + float64(c.Tolerating)/2) / float64(total),
		Satisfied:  c.Satisfied,
		Tolerating: c.Tolerating,
		Frustrated: c.Frustrated,
	}
}

// ApplyDistribution 把延迟分布与 Apdex 写进报告
//
// exact 是逐条归类得到的精确计数，优先使用；为 nil（旧版 Slave 没有上报计数）时
// 才退回由直方图按保守口径估算
func (r *Report) ApplyDistribution(snapshot []uint64, apdexT time.Duration, exact *ApdexCounts) {
	if r == nil {
		return
	}
	if len(snapshot) > 0 {
		r.LatencyDistribution = BuildLatencyDistribution(snapshot)
	}
	if exact != nil && exact.Total() > 0 {
		r.Apdex = exact.Result(apdexT)
		return
	}
	if len(snapshot) > 0 {
		r.Apdex = ComputeApdex(snapshot, r.FailedRequests, apdexT)
	}
}
