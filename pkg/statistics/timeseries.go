/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-20 09:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-20 09:00:00
 * @FilePath: \go-stress\statistics\timeseries.go
 * @Description: 秒级时序聚合器——报告页时间轴曲线的数据源
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"context"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-toolbox/pkg/syncx"
)

// timeSeriesMaxPoints 时序缓冲的点数上限；到达上限后自动两两合并、窗口翻倍，
// 内存恒为 O(timeSeriesMaxPoints)，小时级、天级的压测也不会膨胀
const timeSeriesMaxPoints = 3600

// TimeSeriesPoint 单个采样窗口的指标
type TimeSeriesPoint struct {
	T   int64   `json:"t"`             // 窗口起点（Unix 秒）
	Req uint64  `json:"req"`           // 窗口内完成请求数
	Err uint64  `json:"err"`           // 窗口内失败请求数
	QPS float64 `json:"qps"`           // 窗口内平均 QPS = Req / 窗口秒数
	Avg float64 `json:"avg"`           // 窗口内平均耗时（毫秒）
	P50 float64 `json:"p50"`           // 窗口内 P50（毫秒）
	P95 float64 `json:"p95"`           // 窗口内 P95（毫秒）
	P99 float64 `json:"p99"`           // 窗口内 P99（毫秒）
	VU  uint64  `json:"vu"`            // 窗口结束时的活跃并发（worker 数）；分布式为各节点之和
	Rx  uint64  `json:"rx"`            // 窗口内连接层接收字节（含响应头与 TLS）
	Tx  uint64  `json:"tx"`            // 窗口内连接层发送字节
	Txn uint64  `json:"txn,omitempty"` // 窗口内完成的业务事务数
	// Codes 窗口内各状态码的响应数：502、429 是什么时候冒出来的，一眼看出
	Codes map[int]uint64 `json:"codes,omitempty"`
	// Heat 窗口内的延迟分布：分档下标（见 TimeSeriesData.HeatEdges）→ 请求数，画延迟热力图
	Heat map[int]uint64 `json:"heat,omitempty"`
	// Errs 窗口内各类错误（归一化后的消息）的次数，只留次数最多的几类，画错误时间线
	Errs map[string]uint64 `json:"errs,omitempty"`
	// API 窗口内各接口的表现：多接口压测出现拐点时，看得出是哪个接口先变慢
	API []APIPoint `json:"api,omitempty"`
}

// APIPoint 单个接口在一个窗口内的表现
type APIPoint struct {
	Name string  `json:"name"`
	Req  uint64  `json:"req"`
	Err  uint64  `json:"err"`
	Avg  float64 `json:"avg"` // 平均耗时（毫秒）
	P95  float64 `json:"p95"` // P95（毫秒）
}

// apiSeriesMax 时序里最多跟踪的接口数（按出现先后）
//
// 每个接口要留一份直方图基线（约 70KB），接口再多也只跟踪前这么多个，内存有上界
const apiSeriesMax = 16

// apiSeriesBase 单个接口上一窗口的计数基线
type apiSeriesBase struct {
	req, failed uint64
	nanos       int64
	hist        []uint64
}

// TimeSeriesData 时序数据（副本形式交给报告层序列化）
type TimeSeriesData struct {
	IntervalSec int64             `json:"interval_sec"` // 当前采样窗口的秒数（降采样后翻倍）
	Points      []TimeSeriesPoint `json:"points"`
	// HeatEdges 热力图分档上界（毫秒），Points[].Heat 的键是它的下标；下标等于长度的是兜底档
	HeatEdges []float64 `json:"heat_edges,omitempty"`
}

// timeSeriesRecorder 秒级时序记录器
//
// 采集方式是「定时差分」而非在热路径上逐请求记账：每秒把 Collector 的原子
// 计数器与直方图快照同上一秒做差分，得到该秒的增量分布，据此算出该秒的
// QPS 与延迟百分位热路径零新增代价，采样只发生在唯一的 ticker 协程里
type timeSeriesRecorder struct {
	collector *Collector
	mu        *syncx.RWLock
	points    []TimeSeriesPoint
	interval  int64 // 当前采样窗口的秒数

	// 差分用的三个定长缓冲，构造时一次分配，稳态零分配
	base []uint64 // 上一窗口的全量快照（差分基线）
	cur  []uint64 // 本窗口的全量快照
	diff []uint64 // 本窗口的增量分布（= cur - base）

	// 差分基线：上一窗口的计数器值
	lastTotal  uint64
	lastFailed uint64
	lastNanos  int64
	lastRx     uint64
	lastTxn    uint64
	lastTx     uint64
	lastCodes  map[int]uint64
	lastErrs   map[string]uint64
	errCache   map[string]string // 原始错误消息 → 归一化模式，免得每秒对同一条消息跑正则
	lastAt     time.Time         // 上一窗口的结束时刻：首尾窗口不足一秒时按实际时长算 QPS

	// apiBase 各接口的差分基线；apiOrder 记录跟踪顺序，输出时按它排，曲线颜色不跳
	apiBase  map[string]*apiSeriesBase
	apiOrder []string
	apiCur   []uint64 // 接口直方图快照的复用缓冲，与整体的 cur 分开：cur 每窗口要滚动成基线

	// host 压测机整机资源采样，与时序同一个协程每秒一次，结果累加进 generator
	host      HostSampler
	genMu     sync.Mutex
	generator GeneratorSums

	started  atomic.Bool
	stopOnce sync.Once
	stopped  chan struct{}
	// done 采样协程退出时关闭，供 stop 等待「最后一段补采」真正完成
	done chan struct{}
}

// newTimeSeriesRecorder 创建记录器并取当下状态作差分基线
//
// 基线在构造期取好而非首次 tick 再取：压测早已开始时（如 Slave 复用
// Collector 的场景）延迟接入也不至于把历史全量算进第一个窗口
func newTimeSeriesRecorder(c *Collector) *timeSeriesRecorder {
	r := &timeSeriesRecorder{
		collector: c,
		mu:        syncx.NewRWLock(),
		interval:  1,
		stopped:   make(chan struct{}),
		done:      make(chan struct{}),
	}
	r.base = c.latency.snapshotInto(nil)
	// cur 由 snapshotInto 兜底分配，diff 没有兜底必须在这里分配，
	// 否则首次 tick 差分时直接越界 panic
	r.diff = make([]uint64, histBuckets)
	r.lastTotal = c.totalRequests.Load()
	r.lastFailed = c.failedRequests.Load()
	r.lastNanos = c.totalDurationNanos.Load()
	r.lastRx, r.lastTx = c.NetBytes()
	r.lastTxn = c.txn.total.Load()
	r.lastCodes = c.statusCodes.ToMap()
	r.lastErrs = c.errors.ToMap()
	r.errCache = make(map[string]string)
	r.lastAt = time.Now()
	r.apiBase = make(map[string]*apiSeriesBase)
	c.apiStats.apis.Range(func(name string, agg *apiAgg) bool {
		r.trackAPI(name, agg)
		return len(r.apiOrder) < apiSeriesMax
	})
	r.host.Sample() // 建立 CPU 基线，第一秒就有读数
	return r
}

// run 每秒采样一次，直到 stop 被调用或外部 ctx 结束
func (r *timeSeriesRecorder) run(ctx context.Context) {
	if !r.started.CompareAndSwap(false, true) {
		return
	}
	defer close(r.done)

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case t := <-ticker.C:
			r.tick(t)
		case <-r.stopped:
			r.tailTick(time.Now()) // 补采压测结束后不足一秒的尾巴
			return
		case <-ctx.Done():
			r.tailTick(time.Now()) // 用户中断同样补采，曲线保留中断时刻的形态
			return
		}
	}
}

// tailTick 补采结束前的零头：没有新请求就不补点
//
// 最后一次整秒采样后往往已经没有请求在跑，再补一个全零点会让曲线末尾假装掉到 0
func (r *timeSeriesRecorder) tailTick(now time.Time) {
	if r.collector.totalRequests.Load() == r.lastTotal {
		return
	}
	r.tick(now)
}

// tick 采样一次：差分出本窗口的增量并落成一个点
func (r *timeSeriesRecorder) tick(now time.Time) {
	c := r.collector
	total := c.totalRequests.Load()
	failed := c.failedRequests.Load()
	nanos := c.totalDurationNanos.Load()

	// 快照当前全量直方图，与基线做差得到本窗口的增量分布
	cur := c.latency.snapshotInto(r.cur)
	for i := range cur {
		if cur[i] >= r.base[i] {
			r.diff[i] = cur[i] - r.base[i]
		} else {
			// 桶计数只会递增，读到回退只可能是撞上了并发写，按 0 处理
			r.diff[i] = 0
		}
	}

	p := TimeSeriesPoint{
		T:   now.Unix() - r.interval,
		Req: total - r.lastTotal,
		Err: failed - r.lastFailed,
	}
	if p.Req > 0 {
		p.QPS = float64(p.Req) / windowSeconds(now.Sub(r.lastAt))
		p.Avg = float64(nanos-r.lastNanos) / float64(p.Req) / 1e6
		ps := percentilesFromSnapshot(r.diff, 50, 95, 99)
		p.P50, p.P95, p.P99 = DurationMillis(ps[0]), DurationMillis(ps[1]), DurationMillis(ps[2])
		p.Heat = HeatFromSnapshot(r.diff)
	}
	p.VU = c.ActiveWorkers()
	p.API = r.apiPoints()
	// 计数是进程级累计值：解绑或换了来源时读到回退，按 0 处理并重设基线
	rx, tx := c.NetBytes()
	if rx >= r.lastRx && tx >= r.lastTx {
		p.Rx, p.Tx = rx-r.lastRx, tx-r.lastTx
	}
	r.lastRx, r.lastTx = rx, tx
	txn := c.txn.total.Load()
	p.Txn = txn - r.lastTxn
	r.lastTxn = txn
	codes := c.statusCodes.ToMap()
	p.Codes = diffCodes(codes, r.lastCodes)
	r.lastCodes = codes
	errs := c.errors.ToMap()
	p.Errs = ErrorPatterns(diffErrors(errs, r.lastErrs), r.errCache)
	r.lastErrs = errs

	r.appendPoint(p)
	if cpuPct, memPct, ok := r.host.Sample(); ok {
		r.genMu.Lock()
		r.generator.Record(cpuPct, memPct)
		r.genMu.Unlock()
	}

	// 滚动基线：本窗口快照成为下一窗口的差分起点，两个缓冲互换复用
	r.base, r.cur = cur, r.base
	r.lastTotal, r.lastFailed, r.lastNanos = total, failed, nanos
	r.lastAt = now
}

// trackAPI 开始跟踪一个接口：以它当下的计数为基线
func (r *timeSeriesRecorder) trackAPI(name string, agg *apiAgg) *apiSeriesBase {
	b := &apiSeriesBase{
		req:    agg.requests.Load(),
		failed: agg.failed.Load(),
		nanos:  agg.totalNanos.Load(),
		hist:   agg.latency.snapshotInto(nil),
	}
	r.apiBase[name] = b
	r.apiOrder = append(r.apiOrder, name)
	return b
}

// apiPoints 差分出各接口本窗口的表现
//
// 上一窗口之后才出现的接口以零为基线，它的全部请求都落在本窗口，不会丢
func (r *timeSeriesRecorder) apiPoints() []APIPoint {
	apis := r.collector.apiStats.apis
	apis.Range(func(name string, agg *apiAgg) bool {
		if _, ok := r.apiBase[name]; !ok && len(r.apiOrder) < apiSeriesMax {
			r.apiBase[name] = &apiSeriesBase{hist: make([]uint64, histBuckets)}
			r.apiOrder = append(r.apiOrder, name)
		}
		return true
	})
	var out []APIPoint
	for _, name := range r.apiOrder {
		agg, ok := apis.Load(name)
		if !ok {
			continue
		}
		b := r.apiBase[name]
		req, failed, nanos := agg.requests.Load(), agg.failed.Load(), agg.totalNanos.Load()
		cur := agg.latency.snapshotInto(r.apiCur)
		r.apiCur = cur
		if req > b.req {
			n := req - b.req
			for i := range cur {
				r.diff[i] = 0
				if cur[i] > b.hist[i] {
					r.diff[i] = cur[i] - b.hist[i]
				}
			}
			ps := percentilesFromSnapshot(r.diff, 95)
			out = append(out, APIPoint{
				Name: name,
				Req:  n,
				Err:  failed - b.failed,
				Avg:  float64(nanos-b.nanos) / float64(n) / 1e6,
				P95:  DurationMillis(ps[0]),
			})
		}
		copy(b.hist, cur)
		b.req, b.failed, b.nanos = req, failed, nanos
	}
	return out
}

// minWindowSeconds 窗口时长下限：结束前几毫秒的零头不能把 QPS 放大成天文数字
const minWindowSeconds = 0.25

// windowSeconds 窗口的实际秒数
//
// 压测结束时补采的最后一段往往不足一秒，按整秒算会让曲线末尾假装「掉崖」
func windowSeconds(d time.Duration) float64 {
	return math.Max(d.Seconds(), minWindowSeconds)
}

// appendPoint 追加一个采样点，点数达到上限时降采样
func (r *timeSeriesRecorder) appendPoint(p TimeSeriesPoint) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.points = append(r.points, p)
	if len(r.points) >= timeSeriesMaxPoints {
		r.downsampleLocked()
	}
}

// downsampleLocked 点数达到上限时两两合并、窗口翻倍
//
// 百分位取两窗口的较大值：合并窗口的真实百分位介于两者之间，
// 这与直方图取桶上界同理——宁可保守也不低报
func (r *timeSeriesRecorder) downsampleLocked() {
	n := len(r.points)
	half := n / 2
	for i := 0; i < half; i++ {
		r.points[i] = mergeTimePoints(r.points[2*i], r.points[2*i+1], r.interval*2)
	}
	// 奇数个点时保留最后一个未配对的点，它将在下一轮与新点配对
	if n%2 == 1 {
		r.points[half] = r.points[n-1]
		half++
	}
	r.points = r.points[:half]
	r.interval *= 2
}

// mergeTimePoints 合并两个相邻采样点（interval 为合并后的窗口秒数）
func mergeTimePoints(a, b TimeSeriesPoint, interval int64) TimeSeriesPoint {
	m := TimeSeriesPoint{
		T:   a.T,
		Req: a.Req + b.Req,
		Err: a.Err + b.Err,
	}
	m.QPS = float64(m.Req) / float64(interval)
	if m.Req > 0 {
		// 平均耗时按请求数加权；百分位取较大值（理由见 downsampleLocked）
		m.Avg = (a.Avg*float64(a.Req) + b.Avg*float64(b.Req)) / float64(m.Req)
	}
	m.P50 = math.Max(a.P50, b.P50)
	m.P95 = math.Max(a.P95, b.P95)
	m.P99 = math.Max(a.P99, b.P99)
	m.VU = max(a.VU, b.VU) // 合并窗口取峰值：关心的是最多同时跑了多少并发
	m.Rx, m.Tx = a.Rx+b.Rx, a.Tx+b.Tx
	m.Txn = a.Txn + b.Txn
	m.Codes = MergeCodes(a.Codes, b.Codes)
	m.Heat = MergeHeat(a.Heat, b.Heat)
	m.Errs = MergeErrs(a.Errs, b.Errs)
	m.API = mergeAPIPoints(a.API, b.API)
	return m
}

// diffCodes 本窗口各状态码的增量；没有响应时返回 nil
func diffCodes(cur, last map[int]uint64) map[int]uint64 {
	var out map[int]uint64
	for code, n := range cur {
		if d := n - last[code]; n > last[code] {
			if out == nil {
				out = make(map[int]uint64, len(cur))
			}
			out[code] = d
		}
	}
	return out
}

// MergeCodes 两个窗口的状态码计数相加，返回新表，不改动入参
func MergeCodes(a, b map[int]uint64) map[int]uint64 {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	out := make(map[int]uint64, len(a)+len(b))
	for code, n := range a {
		out[code] += n
	}
	for code, n := range b {
		out[code] += n
	}
	return out
}

// mergeAPIPoints 按接口名合并两个窗口：请求数相加，均值加权，P95 取较大值
func mergeAPIPoints(a, b []APIPoint) []APIPoint {
	if len(b) == 0 {
		return a
	}
	out := append([]APIPoint(nil), a...)
	for _, q := range b {
		i := slices.IndexFunc(out, func(p APIPoint) bool { return p.Name == q.Name })
		if i < 0 {
			out = append(out, q)
			continue
		}
		p := &out[i]
		req := p.Req + q.Req
		p.Avg = (p.Avg*float64(p.Req) + q.Avg*float64(q.Req)) / float64(req)
		p.Req, p.Err = req, p.Err+q.Err
		p.P95 = math.Max(p.P95, q.P95)
	}
	return out
}

// stop 停止采样（幂等），并等到补采最后一段完成
//
// 采样协程在退出前会把不足一秒的尾巴补成一个点，而调用方紧接着就要构建报告
// 不等待的话，最后这一段永远进不了图表 —— 压测末尾的形态恰恰是最常看的那段
func (r *timeSeriesRecorder) stop() {
	r.stopOnce.Do(func() { close(r.stopped) })
	if r.started.Load() {
		<-r.done
	}
}

// data 返回时序数据副本（无数据时为 nil）
func (r *timeSeriesRecorder) data() *TimeSeriesData {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if len(r.points) == 0 {
		return nil
	}
	points := make([]TimeSeriesPoint, len(r.points))
	copy(points, r.points)
	// 只有一个接口时它的曲线就是整体曲线，不重复输出
	if !multiAPI(points) {
		for i := range points {
			points[i].API = nil
		}
	}
	return &TimeSeriesData{IntervalSec: r.interval, Points: points, HeatEdges: HeatEdges()}
}

// multiAPI 时序里是否出现过两个以上的接口
func multiAPI(points []TimeSeriesPoint) bool {
	first := ""
	for _, p := range points {
		for _, a := range p.API {
			if first == "" {
				first = a.Name
			} else if a.Name != first {
				return true
			}
		}
	}
	return false
}

// generatorSums 压测机资源采样的累计量
func (r *timeSeriesRecorder) generatorSums() GeneratorSums {
	r.genMu.Lock()
	defer r.genMu.Unlock()
	return r.generator
}

// DurationMillis 把耗时转成毫秒浮点数（报告 JSON 的统一口径）
//
// 单机报告、时序曲线、Prometheus 阈值、分布式产物与 Kafka 投递都按这个口径换算，
// 统一用纳秒除 1e6，避免某些链路用 Microseconds()/1000 时把亚毫秒请求抹成 0
//
// [EN] Converts a duration to floating-point milliseconds, the shared unit for report JSON, time series, thresholds,
// distributed artifacts and Kafka delivery. Dividing nanoseconds by 1e6 keeps sub-millisecond requests visible.
func DurationMillis(d time.Duration) float64 {
	return float64(d.Nanoseconds()) / 1e6
}

// CodeOnset 一个错误状态码在时序里的出现情况
type CodeOnset struct {
	Code       int     `json:"code"`
	AtSec      int64   `json:"at_sec"`       // 首次出现的时刻，相对第一个采样点（秒）
	Total      uint64  `json:"total"`        // 时序里累计出现次数
	PeakPerSec float64 `json:"peak_per_sec"` // 单个窗口的峰值（次/秒）
}

// CodeOnsets 列出 4xx/5xx 状态码各自从第几秒开始出现，按出现先后排序
//
// 只看总数分不清「一开始就有」还是「压到某个时刻才冒出来」，后者往往就是瓶颈出现的时刻
func CodeOnsets(ts *TimeSeriesData) []CodeOnset {
	if ts == nil || len(ts.Points) == 0 {
		return nil
	}
	interval := max(ts.IntervalSec, 1)
	first := ts.Points[0].T
	byCode := map[int]*CodeOnset{}
	var out []*CodeOnset
	for _, p := range ts.Points {
		sec := float64(interval)
		if p.Req > 0 && p.QPS > 0 {
			sec = float64(p.Req) / p.QPS
		}
		for code, n := range p.Codes {
			if code < 400 || n == 0 {
				continue
			}
			o, ok := byCode[code]
			if !ok {
				o = &CodeOnset{Code: code, AtSec: p.T - first}
				byCode[code] = o
				out = append(out, o)
			}
			o.Total += n
			o.PeakPerSec = math.Max(o.PeakPerSec, float64(n)/sec)
		}
	}
	if len(out) == 0 {
		return nil
	}
	slices.SortFunc(out, func(a, b *CodeOnset) int {
		if a.AtSec != b.AtSec {
			return int(a.AtSec - b.AtSec)
		}
		return a.Code - b.Code
	})
	res := make([]CodeOnset, len(out))
	for i, o := range out {
		res[i] = *o
	}
	return res
}
