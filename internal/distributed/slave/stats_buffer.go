/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\distributed\slave\stats_buffer.go
 * @Description: 统计数据缓冲区
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"context"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
)

// maxStatsBacklog 断线期间最多缓存的补报数据条数
//
// Master 故障/主备切换窗口内（默认 15s Lease 过期 + 接管）上报会失败，
// 失败的批次进入 backlog，恢复连接后按 FIFO 补报；超过上限丢最旧批次
// 并告警——压测统计可容忍少量批次缺失，但不能无限吃内存
const maxStatsBacklog = 1024

// StatsBuffer 统计数据缓冲区 - 使用 syncx 重构
type StatsBuffer struct {
	slaveID      string
	taskID       string
	buffer       []*types.RequestResult
	bufferMu     syncx.Locker // 使用 syncx.Lock 替代 sync.Mutex
	maxSize      int
	masterClient pb.MasterServiceClient
	reportStream pb.MasterService_ReportStatsClient
	streamMu     syncx.Locker // 使用 syncx.Lock
	logger       logger.ILogger
	taskManager  *syncx.PeriodicTaskManager // 使用 syncx.PeriodicTask
	// backlog 断线期间待补报的统计批次（FIFO，上限 maxStatsBacklog）
	backlog   []*pb.ReportStatsRequest
	backlogMu syncx.Locker
	// droppedBacklog 因溢出丢弃的批次数，由 backlogMu 保护
	//
	// 只用于限频日志：Master 长时间不可用时每秒都会溢出一次，
	// 逐条打 Warn 会把日志刷成一片，反而盖住真正要看的信息
	droppedBacklog uint64

	// lastFlush 上一次刷新的时刻，用于算出本窗口的真实秒数
	//
	// 定时任务是 1 秒一次，但缓冲区满时会提前刷此前 QPS 直接取
	// 「本批条数」，等同于假定窗口恒为 1 秒：maxSize=1000 时一个 50ms
	// 就被填满的批次会报成 1000 QPS，真实值是它的二十倍
	lastFlush time.Time

	// flushing 是否有一次异步刷新正在进行
	//
	// 缓冲区满时每个 Add 都会触发刷新若不加这道闸，Master 卡住（Send 阻塞）
	// 期间缓冲区始终处于「满」状态，每个请求都拉起一个 goroutine 去 Flush，
	// 几秒钟就能堆出成千上万个空转协程
	flushing atomic.Bool

	// apdexT 当前任务的 Apdex 满意阈值（纳秒），0 表示取默认值；随任务下发时设置
	apdexT atomic.Int64

	// pacingRead / pacingPrev 发压记账来源与上次上报时的快照
	pacingMu   sync.Mutex
	pacingRead func() (statistics.PacingSums, bool)
	// workersRead 活跃并发（Slave 的收集器），每个窗口带上当时的值；与 pacingRead 同受 pacingMu 保护
	workersRead func() uint64
	// netRead 连接层累计收发字节；netPrev 上一个非空窗口时的读数，空窗口不推进，字节留给下一个窗口
	netRead func() (rx, tx uint64)
	// txnRead 业务事务累计量；txnPrev 上一个非空窗口时的快照
	txnRead        func() statistics.TxnSums
	rendezvousRead func() []statistics.RendezvousSums
	rendezvousPrev map[string]statistics.RendezvousSums
	// cacheRead HTTP 缓存记账；cachePrev 上一个有变化的窗口时的快照
	cacheRead            func() []statistics.CacheSums
	cachePrev            map[string]statistics.CacheSums
	txnPrev              statistics.TxnSums
	netPrevRx, netPrevTx uint64
	pacingPrev           statistics.PacingSums

	// host 压测机整机资源采样，每次窗口刷新采一次
	host statistics.HostSampler

	// slow 本任务最慢的若干条请求；每个窗口只把新进榜的发给 Master
	slow     *statistics.SlowTop
	slowOnce sync.Once
}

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

// NewStatsBuffer 创建统计缓冲区
func NewStatsBuffer(slaveID string, maxSize int, log logger.ILogger) *StatsBuffer {
	return &StatsBuffer{
		slaveID:     slaveID,
		buffer:      make([]*types.RequestResult, 0, maxSize),
		bufferMu:    syncx.NewLock(),
		maxSize:     maxSize,
		streamMu:    syncx.NewLock(),
		backlogMu:   syncx.NewLock(),
		lastFlush:   time.Now(),
		logger:      log,
		taskManager: syncx.NewPeriodicTaskManager(),
	}
}

// Add 添加统计记录
func (sb *StatsBuffer) Add(result *types.RequestResult) {
	sb.bufferMu.Lock()
	defer sb.bufferMu.Unlock()

	sb.buffer = append(sb.buffer, result)

	// 缓冲区满时立即刷新（同一时刻只允许一次异步刷新在跑）
	if len(sb.buffer) >= sb.maxSize {
		sb.triggerFlush()
	}
}

// triggerFlush 触发一次异步刷新，已有刷新在跑时直接返回
//
// 请求不会因此丢：缓冲区留待下次定时任务（1s）或本次刷新结束后取走
func (sb *StatsBuffer) triggerFlush() {
	if !sb.flushing.CompareAndSwap(false, true) {
		return
	}
	syncx.Go().Exec(func() {
		defer sb.flushing.Store(false)
		_ = sb.Flush()
	})
}

// flushAlignOffset 刷新时刻相对整秒的偏移
//
// 请求完成后才写入缓冲区，留几毫秒让恰在整秒前完成的请求赶上本窗口
const flushAlignOffset = 5 * time.Millisecond

// Start 启动缓冲区 - 使用 syncx.PeriodicTask
func (sb *StatsBuffer) Start(ctx context.Context) {
	// 刷新对齐到整秒之后一点：每个上报窗口恰好对应一个自然秒 [k, k+1)，
	// Master 的秒级时序才能与被测服务看到的逐秒流量对上；不对齐时窗口跨两个自然秒，
	// 各节点的相位又各不相同，逐秒计数会在相邻秒之间来回挪
	wait := time.Until(time.Now().Truncate(time.Second).Add(time.Second + flushAlignOffset))
	select {
	case <-ctx.Done():
		return
	case <-time.After(wait):
	}

	task := syncx.NewPeriodicTask("stats-flush", 1*time.Second, func(taskCtx context.Context) error {
		return sb.Flush()
	}).
		SetOnError(func(name string, err error) {
			sb.logger.WarnKV("Stats flush error", "error", err)
		}).
		SetOnStart(func(name string) {
			sb.logger.InfoKV("Stats buffer started", "slave_id", sb.slaveID)
		}).
		SetOnStop(func(name string) {
			sb.Flush() // 最后刷新一次
			sb.logger.InfoKV("Stats buffer stopped", "slave_id", sb.slaveID)
		})

	sb.taskManager.AddTask(task)
	sb.taskManager.Start()
}

// Flush 刷新缓冲区
//
// 上报失败（Master 故障/主备切换窗口）时批次进入 backlog，连接恢复后
// 按时序补报——断线期间的统计数据不会静默丢失
func (sb *StatsBuffer) Flush() error {
	sb.bufferMu.Lock()
	if len(sb.buffer) == 0 {
		sb.bufferMu.Unlock()
		// 缓冲区为空也要尝试补报积压（重连后的恢复路径）
		return sb.flushBacklog()
	}

	// 复制并清空缓冲区（taskID 同锁快照，避免与 SetTaskID 竞态）
	toSend := make([]*types.RequestResult, len(sb.buffer))
	copy(toSend, sb.buffer)
	sb.buffer = sb.buffer[:0]
	taskID := sb.taskID
	// 窗口秒数与缓冲区在同一把锁内快照：提前刷新与定时刷新可能并发，
	// 在锁外读 lastFlush 会让两个批次算出重叠的窗口
	now := time.Now()
	windowStart := sb.lastFlush
	windowSec := now.Sub(windowStart).Seconds()
	sb.lastFlush = now
	sb.bufferMu.Unlock()

	// 聚合数据
	stats := sb.aggregate(toSend, taskID, windowSec)
	// 窗口起止随上报一起发出：Master 按窗口中点把它归到时序的某一秒
	stats.WindowStartMs = windowStart.UnixMilli()
	stats.WindowEndMs = now.UnixMilli()

	// 没有 taskID 的数据无法归属任务，不上报也不进积压
	if taskID == "" {
		sb.logger.DebugKV("Stats flushed locally (no task)",
			"slave_id", sb.slaveID,
			"records", len(toSend))
		return nil
	}

	data := sb.buildStatsData(stats)

	if sb.masterClient == nil {
		sb.enqueueBacklog(data)
		return nil
	}

	// 发送到 Master：失败进积压，成功后补报历史积压
	if err := sb.sendToMaster(data); err != nil {
		sb.enqueueBacklog(data)
		sb.logger.WarnKV("Failed to send stats to master, queued for resend",
			"error", err,
			"backlog", sb.backlogSize())
		return err
	}
	if err := sb.flushBacklog(); err != nil {
		return err
	}

	sb.logger.DebugKV("Stats flushed",
		"slave_id", sb.slaveID,
		"records", len(toSend),
		"total_requests", stats.TotalRequests)

	return nil
}

// backlogSize 当前积压条数
func (sb *StatsBuffer) backlogSize() int {
	sb.backlogMu.Lock()
	defer sb.backlogMu.Unlock()
	return len(sb.backlog)
}

// enqueueBacklog 将发送失败的批次放入补报队列（超限丢最旧）
func (sb *StatsBuffer) enqueueBacklog(data *pb.ReportStatsRequest) {
	sb.backlogMu.Lock()
	defer sb.backlogMu.Unlock()
	if len(sb.backlog) >= maxStatsBacklog {
		dropped := sb.backlog[0]
		// 前移而不是重切片：backlog[1:] 会让底层数组的前缀一直被引用，
		// 被丢弃的批次要等到下一次扩容才可能回收
		copy(sb.backlog, sb.backlog[1:])
		sb.backlog[len(sb.backlog)-1] = nil
		sb.backlog = sb.backlog[:len(sb.backlog)-1]

		sb.droppedBacklog++
		// 每 60 次提示一条：溢出是持续状态，逐条告警没有增量信息
		if sb.droppedBacklog%60 == 1 {
			sb.logger.WarnKV("Stats backlog overflow, dropped oldest batch",
				"dropped_timestamp", dropped.Timestamp,
				"dropped_total", sb.droppedBacklog,
				"backlog_limit", maxStatsBacklog)
		}
	}
	sb.backlog = append(sb.backlog, data)
}

// flushBacklog 补报积压批次（FIFO，失败则剩余批次回到队列）
func (sb *StatsBuffer) flushBacklog() error {
	if sb.masterClient == nil {
		return nil
	}

	sb.backlogMu.Lock()
	if len(sb.backlog) == 0 {
		sb.backlogMu.Unlock()
		return nil
	}
	pending := sb.backlog
	sb.backlog = nil
	sb.backlogMu.Unlock()

	for i, data := range pending {
		if err := sb.sendToMaster(data); err != nil {
			sb.backlogMu.Lock()
			sb.backlog = append(pending[i:], sb.backlog...)
			sb.backlogMu.Unlock()
			return err
		}
	}

	if len(pending) > 0 {
		sb.logger.InfoKV("Stats backlog resent to master", "batches", len(pending))
	}
	return nil
}

// buildStatsData 将聚合结果转为 proto 消息
// 所有延迟统计字段必须完整透传，避免报告中出现 min/max/p50/p90 恒为 0
// [EN] buildStatsData converts the aggregated result to proto. Every latency field must be
// forwarded completely, otherwise min/max/p50/p90 stay zero in the final report.
func (sb *StatsBuffer) buildStatsData(stats *pb.SlaveStats) *pb.ReportStatsRequest {
	// 转换状态码格式：线格式是十进制字符串键
	statusCodes := common.StatusCodesToWire(stats.StatusCodes)

	return &pb.ReportStatsRequest{
		SlaveId: sb.slaveID,
		TaskId:  stats.TaskId,
		// 线格式约定是毫秒；此前发的是秒，与 proto 文档不符（Master 侧当时没人读这个字段）
		// 取窗口结束（刷新）时刻，Master 据此把窗口归到时序的某一秒，断线补报也不会错位
		Timestamp:       windowEndOrNow(stats.WindowEndMs),
		WindowStartMs:   stats.WindowStartMs,
		ApdexSatisfied:  stats.ApdexSatisfied,
		ApdexTolerating: stats.ApdexTolerating,
		ApdexFrustrated: stats.ApdexFrustrated,
		PhaseSums:       stats.PhaseSums,
		Pacing:          stats.Pacing,
		Generator:       stats.Generator,
		ActiveWorkers:   stats.ActiveWorkers,
		RxBytes:         stats.RxBytes,
		TxBytes:         stats.TxBytes,
		Txn:             stats.Txn,
		SlowSamples:     stats.SlowSamples,
		Rendezvous:      stats.Rendezvous,
		Cache:           stats.Cache,
		TotalRequests:   stats.TotalRequests,
		SuccessRequests: stats.SuccessRequests,
		FailedRequests:  stats.FailedRequests,
		AvgLatency:      stats.AvgLatency,
		MinLatency:      stats.MinLatency,
		MaxLatency:      stats.MaxLatency,
		P50Latency:      stats.P50Latency,
		P90Latency:      stats.P90Latency,
		P95Latency:      stats.P95Latency,
		P99Latency:      stats.P99Latency,
		Qps:             stats.Qps,
		StatusCodes:     statusCodes,
		ErrorTypes:      stats.ErrorTypes,
		ApiStats:        stats.ApiStats,
		LatencyBuckets:  stats.LatencyBuckets,
		FirstRequestMs:  stats.FirstRequestMs,
		LastRequestMs:   stats.LastRequestMs,
	}
}

// windowEndOrNow 窗口结束时刻；未记录时取当前时刻
func windowEndOrNow(endMs int64) int64 {
	if endMs > 0 {
		return endMs
	}
	return time.Now().UnixMilli()
}

// sendToMaster 发送统计数据到 Master
func (sb *StatsBuffer) sendToMaster(data *pb.ReportStatsRequest) error {
	sb.streamMu.Lock()
	defer sb.streamMu.Unlock()

	// 检查 masterClient 是否已设置
	if sb.masterClient == nil {
		return fmt.Errorf("master client not set")
	}

	// 如果流不存在，创建新的流
	if sb.reportStream == nil {
		ctx := context.Background()
		stream, err := sb.masterClient.ReportStats(ctx)
		if err != nil {
			return err
		}
		sb.reportStream = stream
	}

	// 发送数据
	if err := sb.reportStream.Send(data); err != nil {
		// 发送失败通常意味着流已经失效（Master 重启/主备切换），
		// 丢弃旧流让下次尝试重新建流到（可能已切换的）新 Master
		if sb.reportStream != nil {
			// 关闭旧流，忽略二次错误（连接本就断了）
			_, _ = sb.reportStream.CloseAndRecv()
			sb.reportStream = nil
		}
		return err
	}
	return nil
}

// SetMasterClient 设置 Master 客户端
func (sb *StatsBuffer) SetMasterClient(client pb.MasterServiceClient) {
	sb.streamMu.Lock()
	defer sb.streamMu.Unlock()
	sb.masterClient = client
}

// SetTaskID 设置任务 ID
func (sb *StatsBuffer) SetTaskID(taskID string) {
	sb.bufferMu.Lock()
	defer sb.bufferMu.Unlock()
	if sb.taskID != taskID {
		sb.slowTop().Reset() // 换任务：上个任务的慢请求不能混进新任务的榜单
	}
	sb.taskID = taskID
}

// ClearTaskID 仅当当前仍是 taskID 时清空：停止旧任务时不能误清已开始的新任务
func (sb *StatsBuffer) ClearTaskID(taskID string) {
	sb.bufferMu.Lock()
	defer sb.bufferMu.Unlock()
	if sb.taskID == taskID {
		sb.taskID = ""
	}
}

// CloseStream 关闭上报流
func (sb *StatsBuffer) CloseStream() error {
	sb.streamMu.Lock()
	defer sb.streamMu.Unlock()

	if sb.reportStream != nil {
		if _, err := sb.reportStream.CloseAndRecv(); err != nil {
			return err
		}
		sb.reportStream = nil
	}
	return nil
}

// aggregate 聚合统计数据；windowSec 为本批所覆盖的秒数
func (sb *StatsBuffer) aggregate(results []*types.RequestResult, taskID string, windowSec float64) *pb.SlaveStats {
	stats := &pb.SlaveStats{
		SlaveId:     sb.slaveID,
		TaskId:      taskID,
		StatusCodes: make(map[int32]int64),
		ErrorTypes:  make(map[string]int64),
	}

	if len(results) == 0 {
		return stats
	}

	// 窗口内延迟直方图：上报给 Master 后按桶累加，跨窗口/跨节点合并百分位才准确
	// [EN] Per-window latency histogram: Master accumulates buckets across windows and slaves
	// so merged percentiles stay statistically accurate instead of taking max values
	latencyHist := statistics.NewLatencyHistogram()
	// 累计纳秒、最小/最大耗时在一次遍历里算完，不再另存一份延迟切片再排序
	// [EN] Accumulate nanos/min/max in the same pass instead of keeping a latency slice to sort
	var totalNanos int64
	minNanos := int64(math.MaxInt64)
	maxNanos := int64(0)
	// 窗口内最早请求的开始与最晚请求的完成（Unix 毫秒）：Master 据此求施压时长
	// Timestamp 是完成时刻，开始时刻 = 完成 - 耗时
	// [EN] Earliest request start and latest completion in the window, for the Master's load duration
	var firstMs, lastMs int64
	// Apdex 逐条归类：失败（含跳过，与本窗口的失败计数同口径）一律不满意
	var apdex statistics.ApdexCounts
	apdexT := time.Duration(sb.apdexT.Load())
	var phases statistics.PhaseSums

	slow := sb.slowTop()
	for _, r := range results {
		slow.Offer(r)
		apdex.Record(r.Success, r.Duration, apdexT)
		phases.Record(r.Timing)
		stats.TotalRequests++
		if r.Success {
			stats.SuccessRequests++
		} else {
			stats.FailedRequests++
			// 收集错误类型
			if r.Error != nil {
				stats.ErrorTypes[r.Error.Error()]++
			}
		}
		nanos := r.Duration.Nanoseconds()
		totalNanos += nanos
		if nanos < minNanos {
			minNanos = nanos
		}
		if nanos > maxNanos {
			maxNanos = nanos
		}
		latencyHist.Record(r.Duration)
		if !r.Timestamp.IsZero() {
			end := r.Timestamp.UnixMilli()
			start := r.Timestamp.Add(-r.Duration).UnixMilli()
			if firstMs == 0 || start < firstMs {
				firstMs = start
			}
			if end > lastMs {
				lastMs = end
			}
		}
		// 状态码 0 表示连接失败、连响应都没拿到，不是一种状态码
		// 单机报告的 Collector 同样只统计 >0 的码，这里不设条件的话，
		// 分布式报告会凭空多出一行 "0"，与 Slave 自己的页面互相矛盾
		if r.StatusCode > 0 {
			stats.StatusCodes[int32(r.StatusCode)]++
		}
	}

	// 计算延迟统计：min/max/avg 用纳秒精确值，百分位从本窗口直方图取
	//
	// 与 Master 合并桶后的口径一致（同布局、同取上界算法），不再先排序一份
	// 原始延迟再另外算一遍百分位
	// [EN] Min/max/avg come from exact nanos; percentiles come from this window's histogram,
	// matching how the Master recomputes them from merged buckets
	stats.FirstRequestMs = firstMs
	stats.LastRequestMs = lastMs
	stats.ApdexSatisfied = apdex.Satisfied
	stats.ApdexTolerating = apdex.Tolerating
	stats.ApdexFrustrated = apdex.Frustrated
	stats.PhaseSums = common.PhaseSumsToProto(phases)
	stats.Pacing = common.PacingSumsToProto(sb.pacingDelta())
	stats.Generator = common.GeneratorSumsToProto(sb.sampleHost())
	sb.pacingMu.Lock()
	readWorkers := sb.workersRead
	sb.pacingMu.Unlock()
	if readWorkers != nil {
		stats.ActiveWorkers = readWorkers()
	}
	stats.RxBytes, stats.TxBytes = sb.netDelta()
	stats.Txn = common.TxnSumsToProto(sb.txnDelta())
	stats.Rendezvous = common.RendezvousSumsToProto(sb.rendezvousDelta())
	stats.Cache = common.CacheSumsToProto(sb.cacheDelta())
	stats.SlowSamples = common.SlowSamplesToProto(slow.Drain())
	if stats.TotalRequests > 0 {
		stats.MinLatency = float64(minNanos) / 1e6
		stats.MaxLatency = float64(maxNanos) / 1e6
		stats.AvgLatency = float64(totalNanos) / float64(stats.TotalRequests) / 1e6
		stats.LatencyBuckets = latencyHist.Snapshot()
		ps := statistics.HistogramPercentiles(stats.LatencyBuckets, 50, 90, 95, 99)
		stats.P50Latency = float64(ps[0]) / float64(time.Millisecond)
		stats.P90Latency = float64(ps[1]) / float64(time.Millisecond)
		stats.P95Latency = float64(ps[2]) / float64(time.Millisecond)
		stats.P99Latency = float64(ps[3]) / float64(time.Millisecond)
	}

	// 计算成功率和 QPS
	stats.SuccessRate = types.SuccessRatePercent(stats.SuccessRequests, stats.TotalRequests)
	// 按真实窗口秒数折算，而不是拿条数当 QPS（理由见 lastFlush 字段注释）
	// 窗口非正只可能是时钟回拨，此时宁可留空也不报一个荒谬的数
	if windowSec > 0 {
		stats.Qps = float64(stats.TotalRequests) / windowSec
	}
	stats.TotalQps = stats.Qps

	// 按 API 名聚合：Master 侧的 API 汇总与下钻全靠这一层
	stats.ApiStats = common.APIStatsToProto(common.AggregateAPIStats(results, windowSec))

	return stats
}
