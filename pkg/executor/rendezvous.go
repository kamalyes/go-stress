/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\executor\rendezvous.go
 * @Description: 集合点：同一接口前攒齐一批 worker 再同时放行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// Rendezvous 一个执行器内全部集合点，按接口名索引；全部 worker 共享
//
// nil 表示没有配集合点，Arrive 直接放行，热路径上无需判空
type Rendezvous struct {
	points map[string]*rendezvousPoint
}

// NewRendezvous 按接口配置建集合点；没有接口配集合点时返回 nil
func NewRendezvous(apis []config.APIConfig) *Rendezvous {
	var points map[string]*rendezvousPoint
	for _, api := range apis {
		if api.Rendezvous == nil || api.Rendezvous.Size <= 0 {
			continue
		}
		if points == nil {
			points = make(map[string]*rendezvousPoint)
		}
		points[api.Name] = &rendezvousPoint{sums: statistics.RendezvousSums{API: api.Name, Size: api.Rendezvous.Size},
			timeout: api.Rendezvous.Timeout}
	}
	if points == nil {
		return nil
	}
	return &Rendezvous{points: points}
}

// Arrive 到达 api 的集合点并等待放行；没有集合点时立即返回
//
// 返回 false 表示等待期间 ctx 已取消，本请求不应再发出
func (r *Rendezvous) Arrive(ctx context.Context, api string) bool {
	if r == nil {
		return ctx.Err() == nil
	}
	p := r.points[api]
	if p == nil {
		return ctx.Err() == nil
	}
	return p.arrive(ctx)
}

// Sums 各集合点的累计量快照，按接口名排序
func (r *Rendezvous) Sums() []statistics.RendezvousSums {
	if r == nil {
		return nil
	}
	out := make([]statistics.RendezvousSums, 0, len(r.points))
	for _, p := range r.points {
		p.mu.Lock()
		out = append(out, p.sums)
		p.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].API < out[j].API })
	return out
}

// rendezvousPoint 一个接口的集合点
type rendezvousPoint struct {
	timeout time.Duration

	mu      sync.Mutex
	waiting int           // 当前这批已到的人数
	gate    chan struct{} // 当前这批的放行信号，关闭即放行
	timer   *time.Timer   // 当前这批的超时
	firstAt time.Time     // 当前这批第一个到达的时刻
	sums    statistics.RendezvousSums
}

func (p *rendezvousPoint) arrive(ctx context.Context) bool {
	p.mu.Lock()
	if p.gate == nil {
		g := make(chan struct{})
		p.gate, p.firstAt = g, time.Now()
		p.timer = time.AfterFunc(p.timeout, func() { p.release(g, true) })
	}
	g := p.gate
	p.waiting++
	if p.waiting >= p.sums.Size {
		p.releaseLocked(false)
		p.mu.Unlock()
		return true
	}
	p.mu.Unlock()

	select {
	case <-g:
		return true
	case <-ctx.Done():
		// 离队：这批还没放行时把自己减掉，别让后来的人以为已经凑够了
		p.mu.Lock()
		if p.gate == g {
			p.waiting--
		}
		p.mu.Unlock()
		return false
	}
}

// release 超时放行 g 这一批；它已经因为到齐放行过则什么也不做
func (p *rendezvousPoint) release(g chan struct{}, timedOut bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gate == g {
		p.releaseLocked(timedOut)
	}
}

// releaseLocked 放行当前这批并记账；调用方须持锁
//
// 人全走光（等待中被取消）的一批不记：它没有放行任何请求
func (p *rendezvousPoint) releaseLocked(timedOut bool) {
	p.timer.Stop()
	if p.waiting > 0 {
		gather := uint64(time.Since(p.firstAt))
		s := &p.sums
		s.Batches++
		if timedOut {
			s.TimedOut++
		} else {
			s.Full++
		}
		s.Arrivals += uint64(p.waiting)
		s.GatherNs += gather
		s.GatherMax = max(s.GatherMax, gather)
	}
	close(p.gate)
	p.gate, p.waiting = nil, 0
}
