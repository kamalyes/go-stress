/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 10:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 10:50:00
 * @FilePath: \go-stress\internal\config\httpcache.go
 * @Description: HTTP 缓存：每个虚拟用户像浏览器一样缓存响应，新鲜期内复用、过期后发条件请求
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import "fmt"

// HTTPCacheConfig 每个虚拟用户一份私有缓存，口径同浏览器
//
// 对应 JMeter 的 HTTP Cache Manager、LoadRunner 的「模拟浏览器缓存」：
//   - 只缓存 GET 的 200 响应，Cache-Control: no-store 与 Vary: * 不缓存
//   - 新鲜期（max-age 或 Expires）内直接复用，不发请求
//   - 过期或 no-cache 时带 If-None-Match / If-Modified-Since 发条件请求，304 时沿用缓存内容
//
// 配置了才启用；不缓存时每次迭代都全量重拉，回访用户的流量会被高估
//
// [EN] Per virtual user private HTTP cache that reuses fresh responses and revalidates stale ones.
type HTTPCacheConfig struct {
	// AlwaysRevalidate 为 true 时新鲜期内也发条件请求，不直接复用 | [EN] revalidate even while fresh
	AlwaysRevalidate bool `json:"always_revalidate,omitempty" yaml:"always_revalidate,omitempty"`
	// ClearEachIteration 每轮迭代开始时清空缓存，每轮都按首次访问算 | [EN] start every iteration with an empty cache
	ClearEachIteration bool `json:"clear_each_iteration,omitempty" yaml:"clear_each_iteration,omitempty"`
	// MaxEntries 每个虚拟用户最多缓存几条，默认 500，超出时淘汰最久未用的 | [EN] entries per virtual user, defaults to 500
	MaxEntries int `json:"max_entries,omitempty" yaml:"max_entries,omitempty"`
}

// httpCacheDefaultMaxEntries 每个虚拟用户的默认缓存条数
const httpCacheDefaultMaxEntries = 500

// ApplyHTTPCache 校验 HTTP 缓存配置并补齐默认值
func (c *Config) ApplyHTTPCache() error {
	if c.HTTP == nil || c.HTTP.Cache == nil {
		return nil
	}
	hc := c.HTTP.Cache
	if hc.MaxEntries < 0 {
		return fmt.Errorf("http.cache.max_entries 不能为负")
	}
	if hc.MaxEntries == 0 {
		hc.MaxEntries = httpCacheDefaultMaxEntries
	}
	return nil
}
