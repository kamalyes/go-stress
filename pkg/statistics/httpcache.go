/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-26 10:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-26 10:50:00
 * @FilePath: \go-stress\pkg\statistics\httpcache.go
 * @Description: HTTP 缓存记账：直接复用省掉的请求、条件请求与 304
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import "sort"

// CacheSums 一个接口的缓存累计量，跨窗口、跨节点相加
//
// [EN] HTTP cache ledger of one API; every field adds up across windows and slaves.
type CacheSums struct {
	API         string
	Hits        uint64 // 新鲜期内直接复用、没有发出的请求
	Conditional uint64 // 带 If-None-Match / If-Modified-Since 发出的条件请求
	NotModified uint64 // 条件请求得到 304、沿用缓存内容的次数
}

// Add 累加另一份
func (s *CacheSums) Add(o CacheSums) {
	s.Hits += o.Hits
	s.Conditional += o.Conditional
	s.NotModified += o.NotModified
}

// Sub 相对上一份快照的增量；读到回退时整份当作增量
func (s CacheSums) Sub(prev CacheSums) CacheSums {
	if s.Hits < prev.Hits || s.Conditional < prev.Conditional || s.NotModified < prev.NotModified {
		return s
	}
	return CacheSums{API: s.API, Hits: s.Hits - prev.Hits,
		Conditional: s.Conditional - prev.Conditional, NotModified: s.NotModified - prev.NotModified}
}

func (s CacheSums) empty() bool { return s.Hits == 0 && s.Conditional == 0 && s.NotModified == 0 }

// CacheDelta 一组快照相对上一组的增量，只留有变化的接口
func CacheDelta(cur []CacheSums, prev map[string]CacheSums) []CacheSums {
	var out []CacheSums
	for _, s := range cur {
		if d := s.Sub(prev[s.API]); !d.empty() {
			out = append(out, d)
		}
	}
	return out
}

// CacheResult 报告里一个接口的缓存表现
//
// [EN] Report view of one API's HTTP cache.
type CacheResult struct {
	API         string  `json:"api"`
	Requests    uint64  `json:"requests"`     // 实际发出的请求数（含条件请求）
	Hits        uint64  `json:"hits"`         // 直接复用、没有发出的次数
	Conditional uint64  `json:"conditional"`  // 条件请求数
	NotModified uint64  `json:"not_modified"` // 得到 304 的次数
	HitRate     float64 `json:"hit_rate"`     // 直接复用占全部访问的百分比（全部访问＝复用＋实际请求）
	ReuseRate   float64 `json:"reuse_rate"`   // 没有重新下载内容（复用或 304）占全部访问的百分比
}

// CacheReport 换算成报告口径：requests 为各接口实际发出的请求数，按接口名排序；没有任何缓存活动时返回 nil
func CacheReport(sums []CacheSums, requests map[string]uint64) []CacheResult {
	var out []CacheResult
	for _, s := range sums {
		if s.empty() {
			continue
		}
		r := CacheResult{API: s.API, Requests: requests[s.API], Hits: s.Hits,
			Conditional: s.Conditional, NotModified: s.NotModified}
		if visits := float64(s.Hits + r.Requests); visits > 0 {
			r.HitRate = roundPct(float64(s.Hits) / visits * 100)
			r.ReuseRate = roundPct(float64(s.Hits+s.NotModified) / visits * 100)
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].API < out[j].API })
	return out
}

// APIRequestCounts 报告里各接口的实际请求数，供 CacheReport 算命中率
func APIRequestCounts(stats []APIStat) map[string]uint64 {
	out := make(map[string]uint64, len(stats))
	for _, s := range stats {
		out[s.Name] = s.Requests
	}
	return out
}

// SetCacheSource 接入缓存记账来源；传 nil 解绑（Slave 的收集器跨任务复用）
func (c *Collector) SetCacheSource(read func() []CacheSums) {
	if read == nil {
		c.httpCache.Store(nil)
		return
	}
	c.httpCache.Store(&read)
}

// CacheSums 当前的缓存累计量；没有接入来源时为 nil
func (c *Collector) CacheSums() []CacheSums {
	read := c.httpCache.Load()
	if read == nil {
		return nil
	}
	return (*read)()
}
