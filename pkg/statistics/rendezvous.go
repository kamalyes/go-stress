/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\pkg\statistics\rendezvous.go
 * @Description: 集合点的放行记账与报告视图
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"sort"
	"time"
)

// RendezvousSums 一个接口集合点的累计量：计数与和跨窗口、跨节点相加，最大值取大
//
// [EN] Rendezvous ledger of one API; counts add up across windows and slaves.
type RendezvousSums struct {
	API       string
	Size      int    // 每批集合人数（配置值）
	Batches   uint64 // 放行的批数
	Full      uint64 // 到齐放行的批数
	TimedOut  uint64 // 等到超时才放行的批数
	Arrivals  uint64 // 经过集合点的虚拟用户数（各批人数之和）
	GatherNs  uint64 // 各批从第一个到达到放行的时长之和
	GatherMax uint64 // 单批最长集合时长
}

// Add 累加另一份
func (s *RendezvousSums) Add(o RendezvousSums) {
	s.Batches += o.Batches
	s.Full += o.Full
	s.TimedOut += o.TimedOut
	s.Arrivals += o.Arrivals
	s.GatherNs += o.GatherNs
	s.GatherMax = max(s.GatherMax, o.GatherMax)
	s.Size = max(s.Size, o.Size)
}

// Sub 相对上一份快照的增量；最大值无法求差，沿用当前值
func (s RendezvousSums) Sub(prev RendezvousSums) RendezvousSums {
	if s.Batches < prev.Batches {
		return s
	}
	return RendezvousSums{
		API: s.API, Size: s.Size,
		Batches:   s.Batches - prev.Batches,
		Full:      s.Full - prev.Full,
		TimedOut:  s.TimedOut - prev.TimedOut,
		Arrivals:  s.Arrivals - prev.Arrivals,
		GatherNs:  s.GatherNs - prev.GatherNs,
		GatherMax: s.GatherMax,
	}
}

// RendezvousDelta 一组快照相对上一组的增量，只留有新批次的接口
func RendezvousDelta(cur []RendezvousSums, prev map[string]RendezvousSums) []RendezvousSums {
	var out []RendezvousSums
	for _, s := range cur {
		d := s.Sub(prev[s.API])
		if d.Batches > 0 {
			out = append(out, d)
		}
	}
	return out
}

// RendezvousResult 报告里一个接口的集合点
//
// [EN] Report view of one API's rendezvous.
type RendezvousResult struct {
	API         string  `json:"api"`
	Size        int     `json:"size"`          // 每批集合人数（配置值；分布式按节点份额分摊）
	Batches     uint64  `json:"batches"`       // 放行批数
	Full        uint64  `json:"full"`          // 到齐放行的批数
	TimedOut    uint64  `json:"timed_out"`     // 超时放行的批数
	FullRate    float64 `json:"full_rate"`     // 到齐率（百分比）
	AvgBatch    float64 `json:"avg_batch"`     // 每批平均人数（分布式为单个节点的一批）
	AvgGatherMs float64 `json:"avg_gather_ms"` // 平均集合时长（第一个到达到放行）
	MaxGatherMs float64 `json:"max_gather_ms"` // 最长集合时长
	Weak        bool    `json:"weak"`          // 到齐率不足：多数批次凑不满，尖峰没有压到配置的人数
}

// rendezvousFullTolerance 到齐率低于它判尖峰不足
const rendezvousFullTolerance = 90.0

// RendezvousReport 换算成报告口径，按接口名排序；没有放行记录时返回 nil
func RendezvousReport(sums []RendezvousSums) []RendezvousResult {
	var out []RendezvousResult
	for _, s := range sums {
		if s.Batches == 0 {
			continue
		}
		r := RendezvousResult{
			API: s.API, Size: s.Size, Batches: s.Batches, Full: s.Full, TimedOut: s.TimedOut,
			FullRate:    RoundPct(float64(s.Full) / float64(s.Batches) * 100),
			AvgBatch:    roundMs(float64(s.Arrivals) / float64(s.Batches)),
			AvgGatherMs: roundMs(float64(s.GatherNs) / float64(s.Batches) / float64(time.Millisecond)),
			MaxGatherMs: roundMs(float64(s.GatherMax) / float64(time.Millisecond)),
		}
		r.Weak = r.FullRate < rendezvousFullTolerance
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].API < out[j].API })
	return out
}

// SetRendezvousSource 接入集合点记账来源；传 nil 解绑（Slave 的收集器跨任务复用）
func (c *Collector) SetRendezvousSource(read func() []RendezvousSums) {
	if read == nil {
		c.rendezvous.Store(nil)
		return
	}
	c.rendezvous.Store(&read)
}

// RendezvousSums 当前的集合点累计量；没有接入来源时为 nil
func (c *Collector) RendezvousSums() []RendezvousSums {
	read := c.rendezvous.Load()
	if read == nil {
		return nil
	}
	return (*read)()
}
