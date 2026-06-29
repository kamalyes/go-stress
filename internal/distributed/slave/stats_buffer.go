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
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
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
	// utf8Warned 已告警过的非法 UTF-8 字段路径：同一字段只记一次日志
	utf8Warned   sync.Map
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
