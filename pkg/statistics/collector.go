/*
* @Author: kamalyes 501893067@qq.com
* @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 11:15:22
* @FilePath: \go-stress\statistics\collector.go
* @Description: 统计数据收集器
*
* Copyright (c) 2025 by kamalyes, All Rights Reserved.
*/
package statistics

import (
	"context"
	cryptorand "crypto/rand"
	"math"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
)

// Collector 统计收集器
type Collector struct {
	// 使用 syncx 原子类型
	totalRequests   *syncx.Uint64
	successRequests *syncx.Uint64
	failedRequests  *syncx.Uint64
	skippedRequests *syncx.Uint64 // 跳过请求计数器
	// tokenRefreshes 令牌续期次数
	//
	// 续期不是请求，但它解释了「为什么续期接口的请求数比计划多」：
	// 不单独记一笔，长跑报告里的额外续期请求就只能靠猜
	tokenRefreshes *syncx.Uint64

	// scriptTicks / scriptTickFailures 后台保活任务的执行次数与失败次数
	//
	// 与请求数分开统计：它解释的是「会话是怎么续上的」，
	// 而不是又发了一条业务请求；失败次数为 0 时报告里不出现这一项
	scriptTicks        *syncx.Uint64
	scriptTickFailures *syncx.Uint64

	// 时长与流量统计
	//
	// 全部改为原子类型，使 Collect 整条路径无锁：此前这些字段由一把写锁保护，
	// 而每个请求都要抢它一次，那是全工具唯一的串行点
	totalDurationNanos atomic.Int64  // 耗时总和（纳秒）
	minDurationNanos   atomic.Int64  // 最小耗时（纳秒），初值为 int64 上限
	maxDurationNanos   atomic.Int64  // 最大耗时（纳秒）
	totalSizeBytes     atomic.Uint64 // 响应字节总和

	// latency 延迟分布，取代原先逐条追加的 []float64（见 LatencyHistogram 的说明）
	latency *LatencyHistogram

	// apdexT Apdex 满意阈值（纳秒），0 表示取 DefaultApdexT
	apdexT atomic.Int64
	// apdexS/T/F Apdex 三段的精确计数（不含跳过的请求），口径见 ApdexCounts.Record
	apdexS, apdexTol, apdexF atomic.Uint64
	// phases HTTP 分阶段耗时累加量
	phases phaseCounters
	// pacing 定速压测的发压记账来源（限流器）；未定速时为 nil
	pacing atomic.Pointer[pacingSource]
	// intended 按计划发出时刻计的延迟直方图：只在接了发压来源时记，第一条记录时才分配
	intended atomic.Pointer[LatencyHistogram]
	// rendezvous 集合点记账来源：配了集合点时由执行器接进来
	rendezvous atomic.Pointer[func() []RendezvousSums]
	// httpCache HTTP 缓存记账来源：配了 http.cache 时由执行器接进来
	httpCache atomic.Pointer[func() []CacheSums]
	// workers 活跃并发的读取函数（执行器的调度器提供），趋势图每秒采样一次
	workers atomic.Pointer[func() int64]
	// net 连接层累计收发字节的读取函数（进程级计数），趋势图每秒差分一次
	net atomic.Pointer[func() (rx, tx uint64)]
	// txn 业务事务（一轮依赖链）的计数，详见 transactions.go
	txn txnCounters

	// recent 最近若干次耗时，供实时图表画走势
	recent *recentDurations

	// failureSamples 最近的失败请求样本，供报告直接展示「失败长什么样」
	failureSamples *failureSamples
	// slow 整场最慢的若干条请求；热路径只做一次原子比较
	slow *SlowTop

	// 并发计数器：按 key 分槽的原子计数，热路径零分配
	errors      *counterMap[string]
	statusCodes *counterMap[int]

	// 按 API 名聚合的统计（详见 api_stats.go）
	apiStats *apiAggregator

	// 统一的存储接口（支持 SQLite 和 Memory 两种实现）
	storage StorageInterface

	// requestID 请求 ID 生成器（无锁、单次分配）
	requestID *requestIDGenerator

	// 外部上报器（用于分布式模式）
	//
	// 用原子指针而不是「字段 + 读锁」：钩子在启动时装配、运行期只读，
	// 而每请求都要读一次，RWMutex 的共享计数同样是一条缓存行争用
	externalReporter atomic.Pointer[func(*RequestResult)]
	// 明细投递钩子（用于 Kafka 等输出），与 externalReporter 分开，避免互相覆盖
	detailHook atomic.Pointer[func(*RequestResult)]

	// 运行模式
	runMode RunMode

	// 配置信息（用于报告显示）
	protocol    string
	concurrency uint64
	totalReqs   uint64

	// 关闭标志
	closed *syncx.Bool

	// 秒级时序记录器（StartTimeSeries 后非空），详见 timeseries.go
	series     atomic.Pointer[timeSeriesRecorder]
	seriesOnce sync.Once

	// 日志器
	logger logger.ILogger
}

// NewCollector 使用存储和日志器创建收集器
func NewCollector(strg StorageInterface, log logger.ILogger) *Collector {
	c := &Collector{
		totalRequests:      syncx.NewUint64(0),
		successRequests:    syncx.NewUint64(0),
		failedRequests:     syncx.NewUint64(0),
		skippedRequests:    syncx.NewUint64(0),
		tokenRefreshes:     syncx.NewUint64(0),
		scriptTicks:        syncx.NewUint64(0),
		scriptTickFailures: syncx.NewUint64(0),
		latency:            NewLatencyHistogram(),
		recent:             newRecentDurations(),
		failureSamples:     newFailureSamples(failureSampleCapacity),
		slow:               NewSlowTop(false),
		errors:             newCounterMap[string](),
		statusCodes:        newCounterMap[int](),
		apiStats:           newAPIAggregator(),
		storage:            strg,
		requestID:          newRequestIDGenerator(),
		closed:             syncx.NewBool(false),
		logger:             log,
	}
	// 最小值从 int64 上限开始，任何真实耗时都能把它压下来；
	// 原先用 time.Hour 作初值，一旦所有请求都慢于 1 小时就会报出错误的最小值
	c.minDurationNanos.Store(math.MaxInt64)
	return c
}

// Collect 收集单次请求结果
func (c *Collector) Collect(result *RequestResult) {
	if result == nil {
		c.logger.Warn("⚠️  收到空的请求结果，跳过收集")
		return
	}

	// 调用外部上报器（如果设置了）
	if reporter := c.externalReporter.Load(); reporter != nil {
		(*reporter)(result)
	}
	// 明细投递钩子：只做入队与采样判断，不能阻塞发压
	if hook := c.detailHook.Load(); hook != nil {
		(*hook)(result)
	}

	// 原子操作，无需加锁
	c.totalRequests.Add(1)

	if result.Skipped {
		// 跳过的请求单独计数，不计入成功或失败
		c.skippedRequests.Add(1)
	} else if result.Success {
		// 只有非跳过的请求才计入成功
		c.successRequests.Add(1)
	} else {
		// 只有非跳过的请求才计入失败
		c.failedRequests.Add(1)

		// 记录错误 - 原子自增，详见 counterMap 的说明
		if result.Error != nil {
			c.errors.Inc(result.Error.Error())
		}
	}

	// 统计状态码 - 原子自增，详见 counterMap 的说明
	if result.StatusCode > 0 {
		c.statusCodes.Inc(result.StatusCode)
	}

	// 统计耗时与流量 - 全程原子操作，无锁
	nanos := result.Duration.Nanoseconds()
	c.totalDurationNanos.Add(nanos)
	c.latency.Record(result.Duration)
	// 协调遗漏校正：与实测直方图记同一批请求，加上晚于计划时刻的那段，再补回被跳过的计划请求
	if c.pacing.Load() != nil {
		recordIntended(lazyHistogram(&c.intended), result.Duration, result.Lateness)
	}
	c.recent.record(result.Duration)
	if !result.Skipped {
		c.recordApdex(result.Success, result.Duration)
	}
	c.phases.record(result.Timing)
	storeMin(&c.minDurationNanos, nanos)
	storeMax(&c.maxDurationNanos, nanos)
	// Size 实际来自 len(resp.Body)，恒为整数字节数，故按 uint64 累加不损失精度
	if result.Size > 0 {
		c.totalSizeBytes.Add(uint64(result.Size))
	}

	// 按 API 聚合：多接口场景下报告页需要每个接口各自的延迟与成功率
	if result.APIName != "" {
		c.apiStats.record(result.APIName, result)
	}

	// 生成唯一ID和错误消息
	result.ID = c.requestID.next()
	if result.Error != nil {
		result.ErrorMsg = result.Error.Error()
	}

	// 打上节点归属
	//
	// 此前没有任何地方给 result.NodeID 赋值：存储实例自己知道 nodeID，
	// 但每条记录的这个字段恒为空串于是分布式模式下 Master 按 slave_id
	// 查明细时，Query 的 detail.NodeID != nodeID 对每一行都成立，
	// 明细面板永远是空的 —— 而 metrics 却显示有几万条，看着像是查询挂了
	//
	// 已有取值不覆盖：分布式回放或跨节点汇总时记录可能已带着来源节点
	if result.NodeID == "" {
		result.NodeID = c.storage.GetNodeID()
	}

	// 留一份失败样本：报告要能回答「具体是哪条请求、返回了什么」
	//
	// 放在 ID 与节点归属都补齐之后：样本要能和存储里的明细对上号
	if !result.Success && !result.Skipped {
		c.failureSamples.record(result)
	}
	c.slow.Offer(result)

	// 直接写入存储
	c.storage.Write(result)
}

// counterMap 并发安全的计数器表：每个键一个独立的原子计数器
//
// 不能写成 LoadOrStore + Store：那是读-改-写三步，两个 goroutine 同时读到同一个旧值
// 时，后写的会覆盖先写的，计数被吞压测恰恰是高并发场景，越是并发高、错误集中，
// 吞掉的越多，最终表现为"失败请求 1000 条，但错误表里次数之和只有几百"的自相矛盾报告
//
// 此前用 syncx.Map[K, uint64] 做 CompareAndSwap：入参是 any，每请求把旧值与新值
// 装箱进接口再取出比较会触发堆分配（profile 中该路径占全部分配的 1.5%）
// 改为 sync.Map 存 *atomic.Uint64：首次建键后热路径只剩一次 Load 加一次原子自增，
// 既保持原子性也零分配
type counterMap[K comparable] struct {
	m sync.Map // K -> *atomic.Uint64
}

// newCounterMap 创建计数器表
func newCounterMap[K comparable]() *counterMap[K] {
	return &counterMap[K]{}
}

// Inc 将 key 的计数加一
func (c *counterMap[K]) Inc(key K) {
	if v, ok := c.m.Load(key); ok {
		v.(*atomic.Uint64).Add(1)
		return
	}
	v, _ := c.m.LoadOrStore(key, new(atomic.Uint64))
	v.(*atomic.Uint64).Add(1)
}

// ToMap 返回计数快照，长度为 0 的槽位不输出
func (c *counterMap[K]) ToMap() map[K]uint64 {
	out := make(map[K]uint64)
	c.m.Range(func(k, v any) bool {
		if n := v.(*atomic.Uint64).Load(); n > 0 {
			out[k.(K)] = n
		}
		return true
	})
	return out
}

// requestIDGenerator 进程内单调递增的请求 ID 生成器（无锁、单次字符串分配）
//
// 原先调用 idgen.SnowflakeGenerator.GenerateRequestID：内部一把互斥锁串行化所有
// Worker，且 strings.Builder 需要两次分配。压测热路径上每秒几万次调用，锁竞争与
// 分配都直接记在工具自身开销里。这里改为：启动时固定一个由毫秒时间戳与随机低位
// 组成的前缀，之后只做一次原子自增，再用栈上缓冲格式化，整条路径只产生一次
// string 分配，且 ID 保持单调递增、可排序，跨进程不冲突
type requestIDGenerator struct {
	base int64         // 启动时固定，运行期只读
	seq  atomic.Uint64 // 全局递增序号
}

// requestIDEpochMs 时间戳纪元（2022-01-01 00:00:00 UTC，毫秒），与 Snowflake 口径一致
const requestIDEpochMs = 1640995200000

// requestIDRandomBits 随机低位占用的位数
const requestIDRandomBits = 22

// newRequestIDGenerator 创建请求 ID 生成器
func newRequestIDGenerator() *requestIDGenerator {
	var b [4]byte
	var rnd int64
	if _, err := cryptorand.Read(b[:]); err == nil {
		rnd = (int64(b[0])<<24 | int64(b[1])<<16 | int64(b[2])<<8 | int64(b[3])) & (1<<requestIDRandomBits - 1)
	} else {
		// 随机源不可用时退回时间低位：仍能保证同进程单调，跨进程碰撞只影响 ID 唯一性线索
		rnd = time.Now().UnixNano() & (1<<requestIDRandomBits - 1)
	}
	ts := time.Now().UnixMilli() - requestIDEpochMs
	return &requestIDGenerator{base: ts<<requestIDRandomBits | rnd}
}

// next 生成下一个请求 ID，格式与原先一致：<单调数值>-<递增序号>
func (g *requestIDGenerator) next() string {
	n := g.seq.Add(1)
	var buf [48]byte
	b := strconv.AppendInt(buf[:0], g.base+int64(n), 10)
	b = append(b, '-')
	b = strconv.AppendUint(b, n, 10)
	return string(b)
}

// GetMetrics 获取实时指标
func (c *Collector) GetMetrics() *Metrics {
	return &Metrics{
		TotalRequests:   c.totalRequests.Load(),
		SuccessRequests: c.successRequests.Load(),
		FailedRequests:  c.failedRequests.Load(),
	}
}

// GetSnapshot 获取统计快照
func (c *Collector) GetSnapshot() *Snapshot {
	totalReqs := c.totalRequests.Load()

	snapshot := &Snapshot{
		TotalRequests:   totalReqs,
		SuccessRequests: c.successRequests.Load(),
		FailedRequests:  c.failedRequests.Load(),
		MinLatency:      c.MinLatency(),
		MaxLatency:      c.MaxLatency(),
		TotalSize:       float64(c.totalSizeBytes.Load()),
	}

	if totalReqs > 0 {
		snapshot.AvgLatency = time.Duration(c.totalDurationNanos.Load() / int64(totalReqs))
	}

	return snapshot
}

// MinLatency 返回最小耗时，无样本时为 0
func (c *Collector) MinLatency() time.Duration {
	v := c.minDurationNanos.Load()
	if v == math.MaxInt64 {
		return 0
	}
	return time.Duration(v)
}

// MaxLatency 返回最大耗时
func (c *Collector) MaxLatency() time.Duration {
	return time.Duration(c.maxDurationNanos.Load())
}

// storeMin 以 CAS 重试把 v 写入 dst（仅当更小）
//
// 不能写成「读-比较-写」三步：两个 goroutine 同时读到同一旧值时，
// 后写的会覆盖先写的，最小值被吞
func storeMin(dst *atomic.Int64, v int64) {
	for {
		old := dst.Load()
		if v >= old || dst.CompareAndSwap(old, v) {
			return
		}
	}
}

// storeMax 以 CAS 重试把 v 写入 dst（仅当更大）
func storeMax(dst *atomic.Int64, v int64) {
	for {
		old := dst.Load()
		if v <= old || dst.CompareAndSwap(old, v) {
			return
		}
	}
}

// GetStatusCodes 获取状态码统计
func (c *Collector) GetStatusCodes() map[int]uint64 {
	return c.statusCodes.ToMap()
}

// GetRequestDetails 获取请求明细（支持分页和筛选）
func (c *Collector) GetRequestDetails(offset, limit int, statusFilter StatusFilter, nodeID, taskID string) []*RequestResult {
	return c.queryDetails(offset, limit, statusFilter, nodeID, taskID)
}

// GetRequestDetailsWithFilter 获取请求明细（分布式模式下按 nodeID/taskID 过滤）
//
// 与 GetRequestDetails 参数、行为完全一致，只是历史上按「带过滤」语义另起了一个名字
// 此前两处各写一份实现，改其中一处就会漏掉另一处，现在统一收敛到 queryDetails
//
// [EN] Same parameters and behavior as GetRequestDetails; both names now share one implementation.
func (c *Collector) GetRequestDetailsWithFilter(offset, limit int, statusFilter StatusFilter, nodeID, taskID string) []*RequestResult {
	return c.queryDetails(offset, limit, statusFilter, nodeID, taskID)
}

// queryDetails 明细查询的唯一实现
func (c *Collector) queryDetails(offset, limit int, statusFilter StatusFilter, nodeID, taskID string) []*RequestResult {
	// 即使 Collector 已关闭，依然允许读取已存储的数据
	if c.storage == nil {
		c.logger.Warn("⚠️  存储未初始化")
		return []*RequestResult{}
	}

	details, err := c.storage.Query(offset, limit, statusFilter, nodeID, taskID)
	if err == nil {
		return details
	}

	// 记录错误（除非已关闭）
	if !c.closed.Load() {
		c.logger.Warnf("⚠️  从存储读取失败: %v", err)
	}

	// 降级：返回空切片
	return []*RequestResult{}
}

// GetRequestDetailsCount 获取请求明细总数
func (c *Collector) GetRequestDetailsCount(statusFilter StatusFilter, nodeID, taskID string) int {
	return c.countDetails(statusFilter, nodeID, taskID)
}

// GetRequestDetailsCountWithFilter 获取请求明细总数（分布式模式下按 nodeID/taskID 过滤）
//
// 与 GetRequestDetailsCount 共用 countDetails，理由同 GetRequestDetailsWithFilter
func (c *Collector) GetRequestDetailsCountWithFilter(statusFilter StatusFilter, nodeID, taskID string) int {
	return c.countDetails(statusFilter, nodeID, taskID)
}

// countDetails 明细计数的唯一实现
func (c *Collector) countDetails(statusFilter StatusFilter, nodeID, taskID string) int {
	// 即使 Collector 已关闭，依然允许读取已存储的数据计数
	if c.storage == nil {
		c.logger.Warn("⚠️  存储未初始化")
		return 0
	}

	count, err := c.storage.Count(statusFilter, nodeID, taskID)
	if err == nil {
		return count
	}

	// 记录错误（除非已关闭）
	if !c.closed.Load() {
		c.logger.Warnf("⚠️  统计总数失败: %v", err)
	}

	// 降级：返回0
	return 0
}

// SlowSamples 整场最慢的若干条请求，耗时降序
func (c *Collector) SlowSamples() []SlowSample {
	return c.slow.Snapshot()
}

// FailureSamples 最近的失败请求样本（按时间先后，最早在前）
func (c *Collector) FailureSamples() []*RequestResult {
	if c == nil {
		return nil
	}
	return c.failureSamples.snapshot()
}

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
