/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\pkg\statistics\transactions.go
 * @Description: 业务事务：一轮依赖链走完算一笔，口径同 LoadRunner 的 Transaction 与 k6 的 iteration_duration
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
)

// txnCounters 事务的原子计数；直方图在第一笔事务时才分配，单接口压测不占这 70KB
type txnCounters struct {
	total   atomic.Uint64
	success atomic.Uint64
	nanos   atomic.Int64
	steps   atomic.Int64
	hist    atomic.Pointer[LatencyHistogram]
}

// lazyHistogram 取直方图，没有就建一份；并发首建时只有先到者的被保留
func lazyHistogram(p *atomic.Pointer[LatencyHistogram]) *LatencyHistogram {
	if h := p.Load(); h != nil {
		return h
	}
	p.CompareAndSwap(nil, NewLatencyHistogram())
	return p.Load()
}

// RecordTransaction 记一笔业务事务：d 为扣掉思考时间后的耗时，ok 表示每一步都成功，steps 为链路步数
func (c *Collector) RecordTransaction(d time.Duration, ok bool, steps int) {
	t := &c.txn
	lazyHistogram(&t.hist).Record(d)
	t.nanos.Add(d.Nanoseconds())
	if ok {
		t.success.Add(1)
	}
	if int64(steps) > t.steps.Load() {
		t.steps.Store(int64(steps))
	}
	// 总数最后加：时序按总数差分，先记好耗时再让它可见
	t.total.Add(1)
}

// TxnSums 事务的累计量，分布式下各节点按窗口差分上报、Master 累加
type TxnSums struct {
	Total, Success uint64
	Nanos          int64
	Steps          int
	Hist           []uint64 // 耗时直方图（与请求延迟同布局）
}

// TxnSums 当前的事务累计量快照；没有事务时 Hist 为空
func (c *Collector) TxnSums() TxnSums {
	t := &c.txn
	s := TxnSums{Total: t.total.Load(), Success: t.success.Load(), Nanos: t.nanos.Load(), Steps: int(t.steps.Load())}
	if h := t.hist.Load(); h != nil {
		s.Hist = h.Snapshot()
	}
	return s
}

// Sub 两个快照的差（窗口增量）；读到回退时按 0 处理
func (s TxnSums) Sub(prev TxnSums) TxnSums {
	if s.Total < prev.Total || s.Success < prev.Success {
		return TxnSums{Steps: s.Steps}
	}
	return TxnSums{Total: s.Total - prev.Total, Success: s.Success - prev.Success, Nanos: s.Nanos - prev.Nanos, Steps: s.Steps,
		Hist: subHistogram(s.Hist, prev.Hist)}
}

// subHistogram 两份直方图快照的差；某桶回退时按 0 处理，cur 为空时返回 nil
func subHistogram(cur, prev []uint64) []uint64 {
	if len(cur) == 0 {
		return nil
	}
	d := make([]uint64, len(cur))
	for i, n := range cur {
		if i >= len(prev) {
			d[i] = n
		} else if n >= prev[i] {
			d[i] = n - prev[i]
		}
	}
	return d
}

// Add 累加另一份（另一个窗口或节点）
func (s *TxnSums) Add(o TxnSums) {
	s.Total += o.Total
	s.Success += o.Success
	s.Nanos += o.Nanos
	s.Steps = max(s.Steps, o.Steps)
	if len(o.Hist) == 0 {
		return
	}
	if s.Hist == nil {
		s.Hist = make([]uint64, len(o.Hist))
	}
	MergeHistogramSnapshots(s.Hist, o.Hist)
}

// TransactionResult 报告里的业务事务汇总
type TransactionResult struct {
	Steps       int     `json:"steps"`        // 每笔事务的步数（依赖链长度）
	Total       uint64  `json:"total"`        // 完成的事务数（中途被取消的不算）
	Success     uint64  `json:"success"`      // 每一步都成功的事务数
	Failed      uint64  `json:"failed"`       // 有步骤失败或被跳过的事务数
	SuccessRate float64 `json:"success_rate"` // 事务成功率（百分比）
	TPS         float64 `json:"tps"`          // 每秒完成的事务数，分母同 QPS 的施压时长
	AvgMs       float64 `json:"avg_ms"`       // 平均耗时（毫秒，不含思考时间）
	P50Ms       float64 `json:"p50_ms"`
	P90Ms       float64 `json:"p90_ms"`
	P95Ms       float64 `json:"p95_ms"`
	P99Ms       float64 `json:"p99_ms"`
}

// Result 换算成报告口径；没有事务时返回 nil。loadSec 为施压时长（总请求 / QPS）
func (s TxnSums) Result(loadSec float64) *TransactionResult {
	if s.Total == 0 {
		return nil
	}
	r := &TransactionResult{
		Steps:       s.Steps,
		Total:       s.Total,
		Success:     s.Success,
		Failed:      s.Total - s.Success,
		SuccessRate: types.SuccessRatePercent(s.Success, s.Total),
		AvgMs:       float64(s.Nanos) / float64(s.Total) / 1e6,
	}
	if loadSec > 0 {
		r.TPS = float64(s.Total) / loadSec
	}
	if len(s.Hist) > 0 {
		ps := HistogramPercentiles(s.Hist, 50, 90, 95, 99)
		r.P50Ms, r.P90Ms, r.P95Ms, r.P99Ms = DurationMillis(ps[0]), DurationMillis(ps[1]), DurationMillis(ps[2]), DurationMillis(ps[3])
	}
	return r
}

// LoadSeconds 施压时长：总请求 / QPS，与 QPS 同一个分母
func LoadSeconds(totalRequests uint64, qps float64) float64 {
	if totalRequests == 0 || qps <= 0 {
		return 0
	}
	return float64(totalRequests) / qps
}
