/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\control\trend.go
 * @Description: 控制台的秒级趋势采样，供报告页趋势图使用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"sync"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
)

// trendMaxPoints 单个视图保留的采样点数（约 3 分钟）
//
// 实时页只需要看最近一段趋势；点数是固定的，长时间压测也不会膨胀
const trendMaxPoints = 180

// trendSeries 单个视图（全部节点或某个 Slave）的采样序列
type trendSeries struct {
	points  []*proto.TimeSeriesPoint
	lastAt  time.Time
	lastReq int64
}

// trendStore 按视图维护秒级趋势
//
// 分布式模式下 Slave 各自每秒采样，控制台之前没有任何时序数据，
// 报告页的趋势图因此一直是空轴；这里在取数侧做一次轻量差分采样
type trendStore struct {
	mu     sync.Mutex
	series map[string]*trendSeries
}

func newTrendStore() *trendStore {
	return &trendStore{series: make(map[string]*trendSeries)}
}

// observe 采样一次；同一视图 1 秒内只记一个点
func (t *trendStore) observe(key string, total int64, qps, avg, p50, p95, p99 float64) {
	if t == nil {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	item := t.series[key]
	if item == nil {
		item = &trendSeries{}
		t.series[key] = item
	}

	if !item.lastAt.IsZero() && now.Sub(item.lastAt) < time.Second {
		return
	}
	if item.lastAt.IsZero() {
		item.lastAt = now
		item.lastReq = total
		return
	}

	seconds := now.Sub(item.lastAt).Seconds()
	if seconds <= 0 {
		return
	}

	delta := total - item.lastReq
	if delta < 0 {
		// Master 重启或任务切换时计数器会归零，跳过这一次差分
		delta = 0
	}

	item.points = append(item.points, &proto.TimeSeriesPoint{
		T:   now.Unix(),
		Req: uint64(delta),
		Qps: float64(delta) / seconds,
		Avg: avg,
		P50: p50,
		P95: p95,
		P99: p99,
	})
	if len(item.points) > trendMaxPoints {
		item.points = item.points[len(item.points)-trendMaxPoints:]
	}

	item.lastAt = now
	item.lastReq = total
}

// snapshot 取当前视图的时序副本，点数不足时返回 nil
func (t *trendStore) snapshot(key string) *proto.TimeSeriesData {
	if t == nil {
		return nil
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	item := t.series[key]
	if item == nil || len(item.points) < 2 {
		return nil
	}

	points := make([]*proto.TimeSeriesPoint, len(item.points))
	copy(points, item.points)
	return &proto.TimeSeriesData{IntervalSec: 1, Points: points}
}
