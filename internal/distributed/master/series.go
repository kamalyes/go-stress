/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-01 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-01 00:00:00
 * @FilePath: \go-stress\internal\distributed\master\series.go
 * @Description: 分布式任务的秒级时序：按上报到达的秒分桶，供趋势图使用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"math"
	"sort"
	"strconv"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// seriesMaxPoints 时序快照的最大点数，超出时按整数倍合并相邻秒
//
// 15 分钟以内的压测逐秒展示；更长的任务降采样，前端图表不至于塞进几千个点
const seriesMaxPoints = 900

// seriesOpenSeconds 仍可能收到迟到上报的秒数
//
// 各节点的刷新相位不同，同一秒的上报可能比下一秒的晚到一点；
// 最近这几秒保留直方图，更早的秒落定为标量后释放直方图
const seriesOpenSeconds = 2

// secondBucket 一秒内收到的全部上报窗口
type secondBucket struct {
	req      uint64
	err      uint64
	latSumMs float64  // Σ(窗口均值 × 窗口请求数)，用于算当秒均值
	hist     []uint64 // 当秒合并直方图；落定后置空
	sealed   bool     // 已落定：迟到的窗口只能按标量并入
	// vuBySlave 当秒各节点的活跃并发（同一节点一秒内多个窗口取较大值）；落定后汇总进 vu 并释放
	vuBySlave map[string]uint64
	vu        uint64
	rx, tx    uint64            // 当秒连接层收发字节
	txn       uint64            // 当秒完成的业务事务数
	codes     map[int32]uint64  // 当秒各状态码的响应数
	heat      map[int]uint64    // 当秒延迟分布（热力图分档下标 → 请求数）
	errs      map[string]uint64 // 当秒各类错误（归一化消息）的次数
	// 落定后的百分位（毫秒）；没有直方图时取各窗口较大值
	p50, p95, p99 float64
	// apis 当秒各接口的表现；只有整个任务的视图才记，单节点视图不记
	apis map[string]*apiSecond
}

// apiSecond 一秒内单个接口的累加量
type apiSecond struct {
	req, err uint64
	latSumMs float64
	// hist 当秒合并的稀疏直方图（桶下标 → 计数）；落定后算出 P95 并释放
	//
	// 用稀疏表示而不是完整桶数组：一个窗口只占几十到几百个桶，
	// 完整数组每个接口每秒约 70KB，接口一多 master 内存就涨上去
	hist map[uint32]uint64
	p95  float64
}

// percentile95 当秒 P95：有直方图时按合并分布计算，scratch 为复用的完整桶缓冲
func (a *apiSecond) percentile95(scratch []uint64) float64 {
	if len(a.hist) == 0 {
		return a.p95
	}
	clear(scratch)
	for i, n := range a.hist {
		if int(i) < len(scratch) {
			scratch[i] += n
		}
	}
	return float64(statistics.HistogramPercentiles(scratch, 95)[0]) / float64(time.Millisecond)
}

// percentiles 当秒百分位：有直方图时按合并分布计算
func (b *secondBucket) percentiles() (p50, p95, p99 float64) {
	if len(b.hist) > 0 && b.req > 0 {
		ps := statistics.HistogramPercentiles(b.hist, 50, 95, 99)
		ms := float64(time.Millisecond)
		return float64(ps[0]) / ms, float64(ps[1]) / ms, float64(ps[2]) / ms
	}
	return b.p50, b.p95, b.p99
}

// activeWorkers 当秒各节点活跃并发之和
func (b *secondBucket) activeWorkers() uint64 {
	if b.vuBySlave == nil {
		return b.vu
	}
	var sum uint64
	for _, n := range b.vuBySlave {
		sum += n
	}
	return sum
}

// seal 落定：算出百分位并释放直方图
func (b *secondBucket) seal(scratch []uint64) {
	if b.sealed {
		return
	}
	b.vu = b.activeWorkers()
	b.vuBySlave = nil
	b.sealed = true
	for _, a := range b.apis {
		a.p95 = a.percentile95(scratch)
		a.hist = nil
	}
	if b.hist == nil {
		return
	}
	b.p50, b.p95, b.p99 = b.percentiles()
	b.hist = nil
}

// taskSeries 一个视图（整个任务或单个节点）的秒级时序
//
// 此前趋势由控制台在每次推帧时对累计计数做差分：第一帧只记基线（页面打开前的请求全部丢失），
// 推帧间隔抖到 1 秒以内就整秒缺点，延迟填的是整场累计值，任务结束后还按最终值继续补平线
// 改为在上报入口按秒累加，时序与有没有人看页面无关：Σreq 恒等于总请求数，
// 每秒的延迟来自当秒直方图，最后一次上报之后不再有点
type taskSeries struct {
	first   int64 // 第一个桶对应的 Unix 秒
	buckets []*secondBucket
	// firstMs / lastMs 全部请求的最早开始与最晚完成（Unix 毫秒）
	//
	// 首尾两秒往往只有一部分时间在施压：任务在 18:41:22.41 结束，最后一秒只压了 0.41 秒，
	// 按整秒算 QPS 会画出一个并不存在的断崖
	firstMs, lastMs int64

	// trackAPIs 是否记各接口的时序：只给整个任务的视图开，单节点视图逐个记太占内存
	trackAPIs bool
	apiNames  map[string]struct{} // 已跟踪的接口，最多 statistics 侧同一上限个
	scratch   []uint64            // 落定时算接口 P95 复用的完整桶缓冲
	errCache  map[string]string   // 原始错误消息 → 归一化模式，同样只给整个任务的视图用
}

// addErrs 把一个窗口的错误增量按归一化模式计入当秒
func (s *taskSeries) addErrs(b *secondBucket, errs map[string]int64) {
	if len(errs) == 0 {
		return
	}
	raw := make(map[string]uint64, len(errs))
	for msg, n := range errs {
		if n > 0 {
			raw[msg] = uint64(n)
		}
	}
	if s.errCache == nil {
		s.errCache = make(map[string]string)
	}
	b.errs = statistics.MergeErrs(b.errs, statistics.ErrorPatterns(raw, s.errCache))
}

// seriesAPIMax 时序里最多跟踪的接口数（按出现先后）
const seriesAPIMax = 16

// addAPIs 把一个窗口的各接口增量计入当秒
func (s *taskSeries) addAPIs(b *secondBucket, apis []*proto.APIStatsData) {
	for _, d := range apis {
		if d == nil || d.Requests <= 0 {
			continue
		}
		if _, ok := s.apiNames[d.Name]; !ok {
			if len(s.apiNames) >= seriesAPIMax {
				continue
			}
			if s.apiNames == nil {
				s.apiNames = make(map[string]struct{})
			}
			s.apiNames[d.Name] = struct{}{}
		}
		if b.apis == nil {
			b.apis = make(map[string]*apiSecond)
		}
		a := b.apis[d.Name]
		if a == nil {
			a = &apiSecond{}
			b.apis[d.Name] = a
		}
		n := uint64(d.Requests)
		a.req += n
		if d.Failed > 0 {
			a.err += uint64(d.Failed)
		}
		a.latSumMs += d.AvgMs * float64(n)
		h := d.LatencyHistogram
		// 迟到落进已落定秒的窗口只能按窗口 P95 取较大值，理由同整体百分位
		if b.sealed || h == nil || len(h.Indices) == 0 {
			a.p95 = math.Max(a.p95, d.P95Ms)
			continue
		}
		if a.hist == nil {
			a.hist = make(map[uint32]uint64, len(h.Indices))
		}
		for i := 0; i < len(h.Indices) && i < len(h.Counts); i++ {
			a.hist[h.Indices[i]] += h.Counts[i]
		}
	}
}

// apiPoints 合并若干秒的接口表现，按接口名排序；scratch 为 nil 表示不输出接口
//
// scratch 由调用方传入而不用 taskSeries 上那份：快照在读锁下生成，多个读者会同时进来
func apiPoints(buckets []*secondBucket, scratch []uint64) []*proto.TimeSeriesApiPoint {
	if scratch == nil {
		return nil
	}
	merged := make(map[string]*proto.TimeSeriesApiPoint)
	for _, b := range buckets {
		for name, a := range b.apis {
			p := merged[name]
			if p == nil {
				p = &proto.TimeSeriesApiPoint{Name: name}
				merged[name] = p
			}
			p.Req += a.req
			p.Err += a.err
			p.Avg += a.latSumMs // 先累加总耗时，最后除以请求数
			p.P95 = math.Max(p.P95, a.percentile95(scratch))
		}
	}
	out := make([]*proto.TimeSeriesApiPoint, 0, len(merged))
	for _, p := range merged {
		if p.Req > 0 {
			p.Avg /= float64(p.Req)
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// buf 惰性分配接口 P95 的计算缓冲（只在写锁下用）；不记接口的视图返回 nil，不白占内存
func (s *taskSeries) buf() []uint64 {
	if !s.trackAPIs {
		return nil
	}
	if s.scratch == nil {
		s.scratch = make([]uint64, statistics.HistogramBucketCount)
	}
	return s.scratch
}

// add 把一个上报窗口计入它到达的那一秒
func (s *taskSeries) add(sec int64, stats *proto.SlaveStats) {
	if stats == nil || stats.TotalRequests <= 0 {
		return
	}
	if len(s.buckets) == 0 {
		s.first = sec
	}
	if stats.FirstRequestMs > 0 && (s.firstMs == 0 || stats.FirstRequestMs < s.firstMs) {
		s.firstMs = stats.FirstRequestMs
	}
	if stats.LastRequestMs > s.lastMs {
		s.lastMs = stats.LastRequestMs
	}
	// 时钟回拨时落到最早一秒，不丢请求数
	if sec < s.first {
		sec = s.first
	}
	idx := int(sec - s.first)
	for len(s.buckets) <= idx {
		s.buckets = append(s.buckets, &secondBucket{})
	}
	// 早于开放窗口的秒落定，释放直方图
	for i := len(s.buckets) - 1 - seriesOpenSeconds; i >= 0; i-- {
		if s.buckets[i].sealed {
			break
		}
		s.buckets[i].seal(s.buf())
	}

	b := s.buckets[idx]
	n := uint64(stats.TotalRequests)
	b.req += n
	if stats.FailedRequests > 0 {
		b.err += uint64(stats.FailedRequests)
	}
	b.latSumMs += stats.AvgLatency * float64(n)
	b.rx += stats.RxBytes
	b.tx += stats.TxBytes
	b.txn += stats.Txn.GetTotal()
	// 热力图按窗口直方图直接折算后相加：不依赖开放秒的直方图，迟到的窗口也不丢
	if len(stats.LatencyBuckets) > 0 {
		if b.heat == nil {
			b.heat = make(map[int]uint64, 8)
		}
		for k, n := range statistics.HeatFromSnapshot(stats.LatencyBuckets) {
			b.heat[k] += n
		}
	}
	for code, n := range stats.StatusCodes {
		if n <= 0 {
			continue
		}
		if b.codes == nil {
			b.codes = make(map[int32]uint64, len(stats.StatusCodes))
		}
		b.codes[code] += uint64(n)
	}
	if s.trackAPIs {
		s.addAPIs(b, stats.ApiStats)
		s.addErrs(b, stats.ErrorTypes)
	}
	// 迟到落进已落定秒的窗口不再计并发：那一秒的并发已经按当时到齐的节点算过
	if stats.ActiveWorkers > 0 && !b.sealed {
		if b.vuBySlave == nil {
			b.vuBySlave = make(map[string]uint64)
		}
		b.vuBySlave[stats.SlaveId] = max(b.vuBySlave[stats.SlaveId], stats.ActiveWorkers)
	}
	// 迟到的窗口落进已落定的秒：直方图已释放，只能按窗口百分位取较大值并入，
	// 若重新起一份直方图，算出的百分位会只剩这一个窗口
	if len(stats.LatencyBuckets) > 0 && !b.sealed {
		if b.hist == nil {
			b.hist = make([]uint64, len(stats.LatencyBuckets))
		}
		statistics.MergeHistogramSnapshots(b.hist, stats.LatencyBuckets)
	} else {
		b.p50 = math.Max(b.p50, stats.P50Latency)
		b.p95 = math.Max(b.p95, stats.P95Latency)
		b.p99 = math.Max(b.p99, stats.P99Latency)
	}
}

// minActiveSeconds 首尾区间按实际施压时长折算的下限：覆盖时间太短时速率噪声太大，不再放大
const minActiveSeconds = 0.25

// activeSeconds 区间 [from, to)（Unix 秒）里真正在施压的秒数，用作该点 QPS 的分母
func (s *taskSeries) activeSeconds(from, to int64) float64 {
	span := float64(to - from)
	startMs, endMs := from*1000, to*1000
	if s.firstMs > startMs {
		startMs = s.firstMs
	}
	if s.lastMs > 0 && s.lastMs < endMs {
		endMs = s.lastMs
	}
	active := float64(endMs-startMs) / 1000
	if active >= span || active <= 0 {
		return span
	}
	return math.Max(active, minActiveSeconds)
}

// snapshot 生成时序副本；不足两个点时返回 nil（画不成线）
//
// 中间没有上报的秒补零点而不是跳过：跳过会让横轴上的相邻点实际相隔两秒，
// 读图的人会以为那一秒的请求丢了
func (s *taskSeries) snapshot() *proto.TimeSeriesData {
	if s == nil || len(s.buckets) < 2 {
		return nil
	}
	step := (len(s.buckets) + seriesMaxPoints - 1) / seriesMaxPoints
	if step < 1 {
		step = 1
	}
	points := make([]*proto.TimeSeriesPoint, 0, (len(s.buckets)+step-1)/step)
	// 只有一个接口时它的曲线就是整体曲线，不重复输出
	var apiScratch []uint64
	if len(s.apiNames) >= 2 {
		apiScratch = make([]uint64, statistics.HistogramBucketCount)
	}
	for start := 0; start < len(s.buckets); start += step {
		end := start + step
		if end > len(s.buckets) {
			end = len(s.buckets)
		}
		var req, errs, vu, rx, tx, txn uint64
		var latSum, p50, p95, p99 float64
		var codes map[string]uint64
		var heat map[uint32]uint64
		var errTypes map[string]uint64
		for _, b := range s.buckets[start:end] {
			errTypes = statistics.MergeErrs(errTypes, b.errs)
			for k, n := range b.heat {
				if heat == nil {
					heat = make(map[uint32]uint64, len(b.heat))
				}
				heat[uint32(k)] += n
			}
			for code, n := range b.codes {
				if codes == nil {
					codes = make(map[string]uint64, len(b.codes))
				}
				codes[strconv.Itoa(int(code))] += n
			}
			vu = max(vu, b.activeWorkers()) // 降采样取峰值
			req += b.req
			errs += b.err
			rx += b.rx
			tx += b.tx
			txn += b.txn
			latSum += b.latSumMs
			// 降采样时百分位取各秒较大值：合并区间的真实百分位介于各秒之间，宁可保守
			b50, b95, b99 := b.percentiles()
			p50, p95, p99 = math.Max(p50, b50), math.Max(p95, b95), math.Max(p99, b99)
		}
		point := &proto.TimeSeriesPoint{
			T:     s.first + int64(start),
			Req:   req,
			Err:   errs,
			Qps:   float64(req) / s.activeSeconds(s.first+int64(start), s.first+int64(end)),
			P50:   p50,
			P95:   p95,
			P99:   p99,
			Vu:    vu,
			Rx:    rx,
			Tx:    tx,
			Txn:   txn,
			Codes: codes,
			Heat:  heat,
			Errs:  errTypes,
			Api:   apiPoints(s.buckets[start:end], apiScratch),
		}
		if req > 0 {
			point.Avg = latSum / float64(req)
		}
		points = append(points, point)
	}
	return &proto.TimeSeriesData{IntervalSec: int64(step), Points: points, HeatEdges: statistics.HeatEdges()}
}
