/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 21:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 21:50:00
 * @FilePath: \go-stress\pkg\statistics\capacity.go
 * @Description: 容量曲线：用逐步加压时的「并发 → 吞吐」拟合通用可扩展性定律（USL），给出最佳并发与理论峰值
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"math"
	"slices"
)

// 容量拟合参数
const (
	// capacityMinLevels 至少要有这么多个不同的并发档位才拟合：点太少时三个参数怎么拟都能过
	capacityMinLevels = 4
	// capacityMinSpan 最高并发至少是最低并发的这么多倍：只在窄区间里拟合，外推出的峰值不可信
	capacityMinSpan = 3.0
	// capacityMinR2 拟合优度低于这个值不下结论：数据本身不符合扩展性规律（比如被限流卡平）
	capacityMinR2 = 0.8
	// capacityExtrapolate 峰值并发超过实测最高并发的这个倍数，就算外推
	capacityExtrapolate = 1.5
	// capacityGrid 争用、一致性两个参数各自的网格点数（粗搜 + 两轮细化）
	capacityGrid = 80
)

// CapacityPoint 一个并发档位上的平均吞吐与 P95，画容量曲线用
type CapacityPoint struct {
	VU  uint64  `json:"vu"`
	QPS float64 `json:"qps"`
	P95 float64 `json:"p95"` // 毫秒
	Fit float64 `json:"fit"` // 该并发下的拟合吞吐
}

// CapacityResult 容量曲线与 USL 拟合结果
//
// X(N) = λN / (1 + σ(N-1) + κN(N-1))
//   - λ 单个并发的吞吐
//   - σ 争用：锁、串行段、单点资源，让吞吐增长逐渐放缓
//   - κ 一致性开销：节点间协调、缓存失效，让吞吐过了峰值反而下降
type CapacityResult struct {
	Lambda float64 `json:"lambda"`
	Sigma  float64 `json:"sigma"`
	Kappa  float64 `json:"kappa"`
	R2     float64 `json:"r2"` // 拟合优度
	// PeakVU 吞吐最高时的并发；κ 为 0 时吞吐只会趋近上限而不会回落，此时为 0
	PeakVU float64 `json:"peak_vu"`
	// PeakQPS 理论峰值吞吐：κ>0 时为 PeakVU 处的吞吐，κ=0 时为 λ/σ 的渐近上限
	PeakQPS float64 `json:"peak_qps"`
	// MaxVU、MaxQPS 本次实测到的最高并发与最高档位吞吐，判断还有没有余量
	MaxVU  uint64  `json:"max_vu"`
	MaxQPS float64 `json:"max_qps"`
	// Retrograde 实测已越过峰值：再加并发吞吐只会下降
	Retrograde bool `json:"retrograde"`
	// Extrapolated 峰值在实测最高并发的 1.5 倍以外（或没有回落点），峰值是外推出来的，仅供参考
	Extrapolated bool            `json:"extrapolated"`
	Points       []CapacityPoint `json:"points"`
}

// DetectCapacity 从时序拟合容量曲线；并发档位不够或拟合不好时返回 nil
//
// 同一并发下的多个窗口取平均；最后一个窗口是压测结束时补采的零头，不参与
func DetectCapacity(ts *TimeSeriesData) *CapacityResult {
	if ts == nil || len(ts.Points) < capacityMinLevels+1 {
		return nil
	}
	type acc struct {
		qps, p95 float64
		n        int
	}
	levels := map[uint64]*acc{}
	for _, p := range ts.Points[:len(ts.Points)-1] {
		if p.VU == 0 || p.Req == 0 || p.QPS <= 0 {
			continue
		}
		a := levels[p.VU]
		if a == nil {
			a = &acc{}
			levels[p.VU] = a
		}
		a.qps += p.QPS
		a.p95 += p.P95
		a.n++
	}
	if len(levels) < capacityMinLevels {
		return nil
	}
	points := make([]CapacityPoint, 0, len(levels))
	for vu, a := range levels {
		points = append(points, CapacityPoint{VU: vu, QPS: a.qps / float64(a.n), P95: a.p95 / float64(a.n)})
	}
	slices.SortFunc(points, func(a, b CapacityPoint) int { return int(a.VU) - int(b.VU) })
	if float64(points[len(points)-1].VU) < float64(points[0].VU)*capacityMinSpan {
		return nil
	}

	lambda, sigma, kappa, r2 := fitUSL(points)
	if r2 < capacityMinR2 || lambda <= 0 {
		return nil
	}
	r := &CapacityResult{Lambda: lambda, Sigma: sigma, Kappa: kappa, R2: r2, Points: points}
	for i := range points {
		points[i].Fit = uslAt(lambda, sigma, kappa, float64(points[i].VU))
		if points[i].QPS > r.MaxQPS {
			r.MaxQPS = points[i].QPS
		}
	}
	r.MaxVU = points[len(points)-1].VU
	switch {
	case kappa > 0 && sigma < 1:
		r.PeakVU = math.Sqrt((1 - sigma) / kappa)
		r.PeakQPS = uslAt(lambda, sigma, kappa, r.PeakVU)
		r.Retrograde = float64(r.MaxVU) > r.PeakVU
	case sigma > 0:
		r.PeakQPS = lambda / sigma
	}
	r.Extrapolated = r.PeakVU == 0 || r.PeakVU > float64(r.MaxVU)*capacityExtrapolate
	return r
}

// uslAt USL 在并发 n 处的吞吐
func uslAt(lambda, sigma, kappa, n float64) float64 {
	return lambda * n / (1 + sigma*(n-1) + kappa*n*(n-1))
}

// fitUSL 最小二乘拟合 λ、σ、κ
//
// 固定 σ、κ 时吞吐对 λ 是线性的，λ 有闭式解；于是只需在 σ、κ 二维上搜索：
// 先在对数网格上粗搜，再围绕最优点两轮细化。没有引入非线性优化库，
// 档位只有几十个，整个过程是毫秒级
func fitUSL(points []CapacityPoint) (lambda, sigma, kappa, r2 float64) {
	sse := func(s, k float64) (float64, float64) {
		var xf, ff float64
		for _, p := range points {
			f := float64(p.VU) / (1 + s*(float64(p.VU)-1) + k*float64(p.VU)*(float64(p.VU)-1))
			xf += p.QPS * f
			ff += f * f
		}
		if ff == 0 {
			return math.Inf(1), 0
		}
		l := xf / ff
		var e float64
		for _, p := range points {
			d := p.QPS - uslAt(l, s, k, float64(p.VU))
			e += d * d
		}
		return e, l
	}

	// 参数取值范围：σ ∈ [0, 1]，κ ∈ [0, 0.1]；0 单独作为一个候选，对数网格覆盖多个数量级
	grid := func(lo, hi float64) []float64 {
		vs := []float64{0}
		for i := 0; i < capacityGrid; i++ {
			vs = append(vs, lo*math.Pow(hi/lo, float64(i)/float64(capacityGrid-1)))
		}
		return vs
	}
	best := math.Inf(1)
	for _, s := range grid(1e-5, 1) {
		for _, k := range grid(1e-7, 0.1) {
			if e, l := sse(s, k); e < best {
				best, sigma, kappa, lambda = e, s, k, l
			}
		}
	}
	// 两轮细化：在当前最优点附近 ±一个数量级内线性细分
	for round := 0; round < 2; round++ {
		sLo, sHi := sigma/10, math.Min(sigma*10, 1)
		kLo, kHi := kappa/10, math.Min(kappa*10, 0.1)
		for i := 0; i <= capacityGrid; i++ {
			s := sLo + (sHi-sLo)*float64(i)/capacityGrid
			for j := 0; j <= capacityGrid; j++ {
				k := kLo + (kHi-kLo)*float64(j)/capacityGrid
				if e, l := sse(s, k); e < best {
					best, sigma, kappa, lambda = e, s, k, l
				}
			}
		}
	}

	var mean float64
	for _, p := range points {
		mean += p.QPS
	}
	mean /= float64(len(points))
	var tss float64
	for _, p := range points {
		tss += (p.QPS - mean) * (p.QPS - mean)
	}
	if tss == 0 {
		return lambda, sigma, kappa, 0
	}
	return lambda, sigma, kappa, 1 - best/tss
}
