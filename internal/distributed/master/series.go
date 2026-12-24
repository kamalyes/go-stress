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
	// 落定后的百分位（毫秒）；没有直方图时取各窗口较大值
	p50, p95, p99 float64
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

// seal 落定：算出百分位并释放直方图
func (b *secondBucket) seal() {
	if b.hist == nil {
		return
	}
	b.p50, b.p95, b.p99 = b.percentiles()
	b.hist = nil
	b.sealed = true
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
}

// add 把一个上报窗口计入它到达的那一秒
func (s *taskSeries) add(sec int64, stats *proto.SlaveStats) {
	if stats == nil || stats.TotalRequests <= 0 {
		return
	}
	if len(s.buckets) == 0 {
		s.first = sec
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
		s.buckets[i].seal()
	}

	b := s.buckets[idx]
	n := uint64(stats.TotalRequests)
	b.req += n
	if stats.FailedRequests > 0 {
		b.err += uint64(stats.FailedRequests)
	}
	b.latSumMs += stats.AvgLatency * float64(n)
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
	for start := 0; start < len(s.buckets); start += step {
		end := start + step
		if end > len(s.buckets) {
			end = len(s.buckets)
		}
		var req, errs uint64
		var latSum, p50, p95, p99 float64
		for _, b := range s.buckets[start:end] {
			req += b.req
			errs += b.err
			latSum += b.latSumMs
			// 降采样时百分位取各秒较大值：合并区间的真实百分位介于各秒之间，宁可保守
			b50, b95, b99 := b.percentiles()
			p50, p95, p99 = math.Max(p50, b50), math.Max(p95, b95), math.Max(p99, b99)
		}
		point := &proto.TimeSeriesPoint{
			T:   s.first + int64(start),
			Req: req,
			Err: errs,
			// 窗口秒数取实际覆盖的秒数：最后一段可能不满 step
			Qps: float64(req) / float64(end-start),
			P50: p50,
			P95: p95,
			P99: p99,
		}
		if req > 0 {
			point.Avg = latSum / float64(req)
		}
		points = append(points, point)
	}
	return &proto.TimeSeriesData{IntervalSec: int64(step), Points: points}
}
