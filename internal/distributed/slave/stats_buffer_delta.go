/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\internal\distributed\slave\stats_buffer_delta.go
 * @Description: 统计缓冲的外部数据源与各项增量
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// sampleHost 本窗口的压测机资源采样：每个窗口采一次，就是这个窗口的增量
func (sb *StatsBuffer) sampleHost() statistics.GeneratorSums {
	var g statistics.GeneratorSums
	if cpuPct, memPct, ok := sb.host.Sample(); ok {
		g.Record(cpuPct, memPct)
	}
	return g
}

// SetPacingSource 接入发压记账来源（Slave 的收集器）；每次刷新上报相对上次的增量
func (sb *StatsBuffer) SetPacingSource(read func() (statistics.PacingSums, bool)) {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	sb.pacingRead = read
	sb.pacingPrev = statistics.PacingSums{}
	// 新任务开始：重建 CPU 基线，第一个窗口不把任务间的空闲时段算进来
	sb.host.Sample()
}

// SetWorkersSource 接入活跃并发来源（Slave 的收集器）
func (sb *StatsBuffer) SetWorkersSource(read func() uint64) {
	sb.pacingMu.Lock()
	sb.workersRead = read
	sb.pacingMu.Unlock()
}

// SetNetSource 接入连接层收发字节（累计值），以当下读数为基线：任务之间的流量不算进新任务
func (sb *StatsBuffer) SetNetSource(read func() (rx, tx uint64)) {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	sb.netRead = read
	if read != nil {
		sb.netPrevRx, sb.netPrevTx = read()
	}
}

// SetTxnSource 接入业务事务累计量（Slave 的收集器跨任务复用），以当下快照为基线
func (sb *StatsBuffer) SetTxnSource(read func() statistics.TxnSums) {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	sb.txnRead = read
	sb.txnPrev = statistics.TxnSums{}
	if read != nil {
		sb.txnPrev = read()
	}
}

// SetRendezvousSource 接入集合点记账来源（Slave 的收集器）；执行器每个任务新建集合点，从零起算
func (sb *StatsBuffer) SetRendezvousSource(read func() []statistics.RendezvousSums) {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	sb.rendezvousRead = read
	sb.rendezvousPrev = nil
}

// SetCacheSource 接入 HTTP 缓存记账来源（Slave 的收集器）；执行器每个任务新建记账，从零起算
func (sb *StatsBuffer) SetCacheSource(read func() []statistics.CacheSums) {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	sb.cacheRead = read
	sb.cachePrev = nil
}

// cacheDelta 本窗口的 HTTP 缓存记账
func (sb *StatsBuffer) cacheDelta() []statistics.CacheSums {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	if sb.cacheRead == nil {
		return nil
	}
	cur := sb.cacheRead()
	delta := statistics.CacheDelta(cur, sb.cachePrev)
	if len(delta) > 0 {
		sb.cachePrev = make(map[string]statistics.CacheSums, len(cur))
		for _, s := range cur {
			sb.cachePrev[s.API] = s
		}
	}
	return delta
}

// rendezvousDelta 本窗口放行的集合点批次
func (sb *StatsBuffer) rendezvousDelta() []statistics.RendezvousSums {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	if sb.rendezvousRead == nil {
		return nil
	}
	cur := sb.rendezvousRead()
	delta := statistics.RendezvousDelta(cur, sb.rendezvousPrev)
	if len(delta) > 0 {
		sb.rendezvousPrev = make(map[string]statistics.RendezvousSums, len(cur))
		for _, s := range cur {
			sb.rendezvousPrev[s.API] = s
		}
	}
	return delta
}

// txnDelta 本窗口完成的业务事务
func (sb *StatsBuffer) txnDelta() statistics.TxnSums {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	if sb.txnRead == nil {
		return statistics.TxnSums{}
	}
	cur := sb.txnRead()
	if cur.Total == sb.txnPrev.Total {
		return statistics.TxnSums{}
	}
	delta := cur.Sub(sb.txnPrev)
	sb.txnPrev = cur
	return delta
}

// netDelta 本窗口的收发字节增量
func (sb *StatsBuffer) netDelta() (rx, tx uint64) {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	if sb.netRead == nil {
		return 0, 0
	}
	curRx, curTx := sb.netRead()
	if curRx >= sb.netPrevRx && curTx >= sb.netPrevTx {
		rx, tx = curRx-sb.netPrevRx, curTx-sb.netPrevTx
	}
	sb.netPrevRx, sb.netPrevTx = curRx, curTx
	return rx, tx
}

// slowTop 最慢请求榜单，首次使用时创建（StatsBuffer 有多处构造，不逐一补字段）
func (sb *StatsBuffer) slowTop() *statistics.SlowTop {
	sb.slowOnce.Do(func() { sb.slow = statistics.NewSlowTop(true) })
	return sb.slow
}

// ResetPacing 新任务开始：限流器是新建的，记账从零算起
func (sb *StatsBuffer) ResetPacing() {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	sb.pacingPrev = statistics.PacingSums{}
}

// pacingDelta 本次刷新的发压记账增量
func (sb *StatsBuffer) pacingDelta() statistics.PacingSums {
	sb.pacingMu.Lock()
	defer sb.pacingMu.Unlock()
	if sb.pacingRead == nil {
		return statistics.PacingSums{}
	}
	cur, ok := sb.pacingRead()
	if !ok || cur.Issued < sb.pacingPrev.Issued {
		return statistics.PacingSums{}
	}
	delta := cur.Sub(sb.pacingPrev)
	sb.pacingPrev = cur
	return delta
}

// SetApdexThreshold 设置当前任务的 Apdex 阈值：窗口聚合时逐条归类，Master 只做累加
func (sb *StatsBuffer) SetApdexThreshold(t time.Duration) {
	sb.apdexT.Store(int64(t))
}
