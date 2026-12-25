/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 22:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 22:00:00
 * @FilePath: \go-stress\pkg\statistics\drift.go
 * @Description: 稳定性漂移：恒定负载下延迟缓慢爬升、吞吐缓慢下滑（泄漏、堆积）的趋势检验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"math"
	"slices"
)

// 漂移判定参数
const (
	// driftMinPoints 分析段至少要有的窗口数：点太少时趋势检验没有效力
	driftMinPoints = 30
	// driftWarmupShare 开头这部分窗口视为预热（连接建立、JIT、缓存预热），不参与
	driftWarmupShare = 0.1
	// driftMaxVURatio 分析段内最高并发不超过最低并发的倍数，否则不是恒定负载
	driftMaxVURatio = 1.2
	// driftZ Mann-Kendall 检验的显著阈值（双侧 p < 0.01）
	driftZ = 2.576
	// driftP95Pct P95 全程至少上涨的百分比
	driftP95Pct = 20.0
	// driftQPSPct QPS 全程至少下降的百分比
	driftQPSPct = 10.0
	// driftErrPoints 错误率全程至少上涨的百分点
	driftErrPoints = 2.0
	// driftMaxPoints 参与检验的最多点数：Sen 斜率要两两配对，3600 个点就是 650 万个斜率，
	// 先把相邻窗口平均成这么多组，内存与耗时都有上界，趋势本身不受影响
	driftMaxPoints = 600
)

// 漂移指标
const (
	DriftMetricP95 = "p95"
	DriftMetricQPS = "qps"
	DriftMetricErr = "err_rate"
)

// DriftFinding 一个指标的显著漂移
type DriftFinding struct {
	Metric    string  `json:"metric"`     // 见 DriftMetric*
	From      float64 `json:"from"`       // 趋势线在分析段起点的值（ms / QPS / %）
	To        float64 `json:"to"`         // 趋势线在分析段终点的值
	ChangePct float64 `json:"change_pct"` // 相对变化（错误率为百分点）
	PerHour   float64 `json:"per_hour"`   // 每小时的变化量（Sen 斜率换算）
	Z         float64 `json:"z"`          // Mann-Kendall 统计量，越大趋势越确定
}

// DriftResult 恒定负载段的趋势检验结果
//
// Findings 为空表示分析过、没有显著漂移：长时间压测里这本身就是结论（服务稳定）
type DriftResult struct {
	FromSec  int64          `json:"from_sec"` // 分析段起点，相对第一个窗口（秒）
	ToSec    int64          `json:"to_sec"`   // 分析段终点
	Findings []DriftFinding `json:"findings,omitempty"`
}

// DetectDrift 在恒定负载段上检验延迟、吞吐、错误率是否持续单调漂移；不能分析时返回 nil
func DetectDrift(ts *TimeSeriesData) *DriftResult {
	if ts == nil || len(ts.Points) < driftMinPoints+2 {
		return nil
	}
	pts := ts.Points[:len(ts.Points)-1] // 末尾是补采的零头
	pts = pts[int(float64(len(pts))*driftWarmupShare):]
	seg := make([]TimeSeriesPoint, 0, len(pts))
	var minVU, maxVU uint64 = math.MaxUint64, 0
	for _, p := range pts {
		if p.Req == 0 {
			continue
		}
		seg = append(seg, p)
		if p.VU > 0 {
			minVU, maxVU = min(minVU, p.VU), max(maxVU, p.VU)
		}
	}
	if len(seg) < driftMinPoints {
		return nil
	}
	if maxVU > 0 && float64(maxVU) > float64(minVU)*driftMaxVURatio {
		return nil
	}

	first := ts.Points[0].T
	t := make([]float64, len(seg))
	p95 := make([]float64, len(seg))
	qps := make([]float64, len(seg))
	errRate := make([]float64, len(seg))
	for i, p := range seg {
		t[i] = float64(p.T - first)
		p95[i] = p.P95
		qps[i] = p.QPS
		errRate[i] = float64(p.Err) / float64(p.Req) * 100
	}
	r := &DriftResult{FromSec: int64(t[0]), ToSec: int64(t[len(t)-1])}
	if len(t) > driftMaxPoints {
		t, p95, qps, errRate = groupMean(t), groupMean(p95), groupMean(qps), groupMean(errRate)
	}
	if f, ok := driftOf(DriftMetricP95, t, p95); ok && f.Z > 0 && f.ChangePct >= driftP95Pct {
		r.Findings = append(r.Findings, f)
	}
	if f, ok := driftOf(DriftMetricQPS, t, qps); ok && f.Z < 0 && -f.ChangePct >= driftQPSPct {
		r.Findings = append(r.Findings, f)
	}
	if f, ok := driftOf(DriftMetricErr, t, errRate); ok && f.Z > 0 && f.To-f.From >= driftErrPoints {
		f.ChangePct = f.To - f.From // 错误率本身是百分比，变化按百分点给
		r.Findings = append(r.Findings, f)
	}
	return r
}

// driftOf Mann-Kendall 检验加 Sen 斜率；不显著时 ok 为 false
//
// 选这对非参数方法而不是最小二乘：压测曲线常有尖刺，一两个离群点就能把
// 回归斜率带偏，Sen 斜率取全部两两斜率的中位数，对尖刺不敏感
func driftOf(metric string, t, y []float64) (DriftFinding, bool) {
	n := len(y)
	var s float64
	slopes := make([]float64, 0, n*(n-1)/2)
	for i := 0; i < n-1; i++ {
		for j := i + 1; j < n; j++ {
			switch d := y[j] - y[i]; {
			case d > 0:
				s++
			case d < 0:
				s--
			}
			if dt := t[j] - t[i]; dt > 0 {
				slopes = append(slopes, (y[j]-y[i])/dt)
			}
		}
	}
	nf := float64(n)
	variance := nf * (nf - 1) * (2*nf + 5) / 18
	var z float64
	switch {
	case s > 0:
		z = (s - 1) / math.Sqrt(variance)
	case s < 0:
		z = (s + 1) / math.Sqrt(variance)
	}
	if math.Abs(z) < driftZ || len(slopes) == 0 {
		return DriftFinding{}, false
	}
	slope := median(slopes)
	intercepts := make([]float64, n)
	for i := range y {
		intercepts[i] = y[i] - slope*t[i]
	}
	b := median(intercepts)
	from, to := b+slope*t[0], b+slope*t[n-1]
	f := DriftFinding{Metric: metric, From: from, To: to, PerHour: slope * 3600, Z: z}
	if from != 0 {
		f.ChangePct = (to - from) / math.Abs(from) * 100
	}
	return f, true
}

// groupMean 把序列按相邻顺序均分成 driftMaxPoints 组，每组取平均
func groupMean(vs []float64) []float64 {
	out := make([]float64, driftMaxPoints)
	for g := range out {
		lo, hi := g*len(vs)/driftMaxPoints, (g+1)*len(vs)/driftMaxPoints
		var sum float64
		for _, v := range vs[lo:hi] {
			sum += v
		}
		out[g] = sum / float64(hi-lo)
	}
	return out
}

// median 中位数（会重排入参）
func median(vs []float64) float64 {
	slices.Sort(vs)
	mid := len(vs) / 2
	if len(vs)%2 == 1 {
		return vs[mid]
	}
	return (vs[mid-1] + vs[mid]) / 2
}
