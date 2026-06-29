/*
* @Author: kamalyes 501893067@qq.com
* @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 11:15:22
 * @FilePath: \go-stress\pkg\statistics\collector_sources.go
 * @Description: 采集器的外部数据源、发压与快照接口
*
* Copyright (c) 2025 by kamalyes, All Rights Reserved.
*/
package statistics

import (
	"context"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
)

// AddTokenRefresh 记录一次令牌续期
func (c *Collector) AddTokenRefresh() {
	if c == nil || c.tokenRefreshes == nil {
		return
	}
	c.tokenRefreshes.Add(1)
}

// TokenRefreshes 已发生的令牌续期次数
func (c *Collector) TokenRefreshes() uint64 {
	if c == nil || c.tokenRefreshes == nil {
		return 0
	}
	return c.tokenRefreshes.Load()
}

// AddScriptTick 记录一次后台保活任务的执行结果
func (c *Collector) AddScriptTick(failed bool) {
	if c == nil || c.scriptTicks == nil {
		return
	}
	c.scriptTicks.Add(1)
	if failed {
		c.scriptTickFailures.Add(1)
	}
}

// ScriptTicks 后台保活任务的执行次数
func (c *Collector) ScriptTicks() uint64 {
	if c == nil || c.scriptTicks == nil {
		return 0
	}
	return c.scriptTicks.Load()
}

// ScriptTickFailures 后台保活任务的失败次数
func (c *Collector) ScriptTickFailures() uint64 {
	if c == nil || c.scriptTickFailures == nil {
		return 0
	}
	return c.scriptTickFailures.Load()
}

// SetExternalReporter 设置外部上报器
func (c *Collector) SetExternalReporter(reporter func(*RequestResult)) {
	if reporter == nil {
		c.externalReporter.Store(nil)
		return
	}
	c.externalReporter.Store(&reporter)
}

// SetDetailHook 设置明细投递钩子（Kafka 等），与外部上报器互不影响
func (c *Collector) SetDetailHook(hook func(*RequestResult)) {
	if hook == nil {
		c.detailHook.Store(nil)
		return
	}
	c.detailHook.Store(&hook)
}

// SetRunMode 设置运行模式
func (c *Collector) SetRunMode(mode RunMode) {
	c.runMode = mode
}

// RunMode 返回采集器记录运行模式
func (c *Collector) RunMode() RunMode {
	if c == nil {
		return ""
	}
	return c.runMode
}

// SetConfig 设置配置信息（用于报告显示）
func (c *Collector) SetConfig(protocol string, concurrency, totalReqs uint64) {
	c.protocol = protocol
	c.concurrency = concurrency
	c.totalReqs = totalReqs
}

// SetApdexThreshold 设置 Apdex 满意阈值 T，非正值取默认 500ms
func (c *Collector) SetApdexThreshold(t time.Duration) {
	c.apdexT.Store(int64(t))
}

// recordApdex 按当前阈值把一条请求归入 Apdex 三段
func (c *Collector) recordApdex(success bool, d time.Duration) {
	t := time.Duration(c.apdexT.Load())
	if t <= 0 {
		t = DefaultApdexT
	}
	switch {
	case !success || d > 4*t:
		c.apdexF.Add(1)
	case d <= t:
		c.apdexS.Add(1)
	default:
		c.apdexTol.Add(1)
	}
}

// pacingSource 发压记账来源与目标速率
type pacingSource struct {
	read      func() PacingSums
	targetQPS float64
	staged    bool
}

// SetPacingSource 注入发压记账来源：定速或分阶段爬坡时由执行器把限流器接进来
//
// 每次接入都是新一轮定速（新的限流器），校正直方图跟着从零记
func (c *Collector) SetPacingSource(read func() PacingSums, targetQPS float64, staged bool) {
	c.intended.Store(nil)
	if read == nil {
		c.pacing.Store(nil)
		return
	}
	c.pacing.Store(&pacingSource{read: read, targetQPS: targetQPS, staged: staged})
}

// SetWorkersSource 接入活跃并发的读取函数；传 nil 解绑（Slave 的收集器跨任务复用）
func (c *Collector) SetWorkersSource(read func() int64) {
	if read == nil {
		c.workers.Store(nil)
		return
	}
	c.workers.Store(&read)
}

// SetNetSource 接入连接层收发字节的读取函数（累计值）；传 nil 解绑
func (c *Collector) SetNetSource(read func() (rx, tx uint64)) {
	if read == nil {
		c.net.Store(nil)
		return
	}
	c.net.Store(&read)
}

// NetBytes 连接层累计收发字节；没有接入来源时为 0
func (c *Collector) NetBytes() (rx, tx uint64) {
	read := c.net.Load()
	if read == nil {
		return 0, 0
	}
	return (*read)()
}

// ActiveWorkers 当前活跃并发；没有接入来源时为 0
func (c *Collector) ActiveWorkers() uint64 {
	read := c.workers.Load()
	if read == nil {
		return 0
	}
	return uint64(max((*read)(), 0))
}

// PacingSums 当前的发压记账；未定速时 ok 为 false
func (c *Collector) PacingSums() (PacingSums, bool) {
	src := c.pacing.Load()
	if src == nil {
		return PacingSums{}, false
	}
	return c.pacingSums(src), true
}

// recordIntended 按计划发出时刻记一条请求：耗时 + 晚到时长
//
// 本次领取时被跳过的 Missed 个计划请求同样要等到现在才可能发出，
// 第 k 个比本请求晚计划 k×Step，于是按 Delay - k×Step 推算它们的等待；做法同 HdrHistogram
func recordIntended(h *LatencyHistogram, d time.Duration, l types.Lateness) {
	h.Record(d + l.Delay)
	for k := uint64(1); k <= l.Missed; k++ {
		back := l.Delay - time.Duration(k)*l.Step
		if back <= 0 {
			return
		}
		h.Record(d + back)
	}
}

// pacingSums 限流器的记账附上校正直方图
func (c *Collector) pacingSums(src *pacingSource) PacingSums {
	s := src.read()
	if h := c.intended.Load(); h != nil {
		s.Hist = h.Snapshot()
	}
	return s
}

// pacingReport 报告里的发压达成情况
func (c *Collector) pacingReport(achievedQPS float64, measuredP99 time.Duration) *PacingResult {
	src := c.pacing.Load()
	if src == nil {
		return nil
	}
	return PacingReport(c.pacingSums(src), src.targetQPS, achievedQPS, src.staged, measuredP99)
}

// PhaseSums 当前的 HTTP 分阶段耗时累加量
func (c *Collector) PhaseSums() PhaseSums { return c.phases.snapshot() }

// ApdexCounts 当前的 Apdex 精确计数
func (c *Collector) ApdexCounts() ApdexCounts {
	return ApdexCounts{Satisfied: c.apdexS.Load(), Tolerating: c.apdexTol.Load(), Frustrated: c.apdexF.Load()}
}

// LatencySnapshot 延迟直方图快照（各桶计数的拷贝）
func (c *Collector) LatencySnapshot() []uint64 {
	return c.latency.Snapshot()
}

// ClearExternalReporter 清除外部上报器
func (c *Collector) ClearExternalReporter() {
	c.externalReporter.Store(nil)
}

// Close 关闭收集器，释放资源
func (c *Collector) Close() error {
	// 设置关闭标志
	c.closed.Store(true)
	c.logger.Debug("📌 Collector 已标记为关闭状态")

	if c.storage != nil {
		c.logger.Debug("📌 正在关闭存储...")
		return c.storage.Close()
	}
	return nil
}

// Snapshot 统计快照（用于实时显示）
type Snapshot struct {
	TotalRequests   uint64
	SuccessRequests uint64
	FailedRequests  uint64
	MinLatency      time.Duration
	MaxLatency      time.Duration
	AvgLatency      time.Duration
	TotalSize       float64
}

// Metrics 实时指标
type Metrics struct {
	TotalRequests   uint64
	SuccessRequests uint64
	FailedRequests  uint64
	SkippedRequests uint64
}

// StartTimeSeries 启动秒级时序记录（幂等，压测开始时调用一次）
//
// 采样以定时差分实现，热路径零新增代价；ctx 结束（如用户中断）时自动停止并补采
func (c *Collector) StartTimeSeries(ctx context.Context) {
	c.seriesOnce.Do(func() {
		rec := newTimeSeriesRecorder(c)
		c.series.Store(rec)
		go rec.run(ctx)
	})
}

// StopTimeSeries 停止时序记录并补采最后一段（幂等，报告生成前调用）
func (c *Collector) StopTimeSeries() {
	if rec := c.series.Load(); rec != nil {
		rec.stop()
	}
}

// GeneratorSums 压测机资源采样累计量（未启动时序记录时为零值）
func (c *Collector) GeneratorSums() GeneratorSums {
	if rec := c.series.Load(); rec != nil {
		return rec.generatorSums()
	}
	return GeneratorSums{}
}

// TimeSeries 返回时序数据副本（未启动记录或尚无数据时为 nil）
func (c *Collector) TimeSeries() *TimeSeriesData {
	if rec := c.series.Load(); rec != nil {
		return rec.data()
	}
	return nil
}
