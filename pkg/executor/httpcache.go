/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 10:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 10:50:00
 * @FilePath: \go-stress\pkg\executor\httpcache.go
 * @Description: HTTP 缓存：每个虚拟用户一份私有缓存，新鲜期内复用、过期后发条件请求
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"container/list"
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
)

// cacheBodyLimit 需要响应内容的接口（提取器、断言、内嵌资源）最多缓存多大的响应体
//
// 超过的不缓存：304 时拿不出内容，提取与断言就无从做起；只要校验值的（资源）不存响应体
const cacheBodyLimit = 256 << 10

// HTTPCacheLedger 全部虚拟用户共享的缓存记账，按接口计数
type HTTPCacheLedger struct {
	cfg  *config.HTTPCacheConfig
	apis sync.Map // 接口名 -> *cacheCounters
}

type cacheCounters struct {
	hits, conditional, notModified atomic.Uint64
}

// NewHTTPCacheLedger 配了 http.cache 的 HTTP 压测才建，其余返回 nil
func NewHTTPCacheLedger(cfg *config.Config) *HTTPCacheLedger {
	if cfg == nil || cfg.Protocol != types.ProtocolHTTP || cfg.HTTP == nil || cfg.HTTP.Cache == nil {
		return nil
	}
	return &HTTPCacheLedger{cfg: cfg.HTTP.Cache}
}

func (l *HTTPCacheLedger) counters(api string) *cacheCounters {
	if c, ok := l.apis.Load(api); ok {
		return c.(*cacheCounters)
	}
	c, _ := l.apis.LoadOrStore(api, &cacheCounters{})
	return c.(*cacheCounters)
}

// Sums 各接口的累计量，按接口名排序
func (l *HTTPCacheLedger) Sums() []statistics.CacheSums {
	var out []statistics.CacheSums
	l.apis.Range(func(k, v any) bool {
		c := v.(*cacheCounters)
		out = append(out, statistics.CacheSums{API: k.(string),
			Hits: c.hits.Load(), Conditional: c.conditional.Load(), NotModified: c.notModified.Load()})
		return true
	})
	sort.Slice(out, func(i, j int) bool { return out[i].API < out[j].API })
	return out
}

// cacheEntry 一条缓存：校验值、新鲜期，以及需要时的响应内容
type cacheEntry struct {
	key          string
	vary         []string // 响应 Vary 列出的请求头（Accept-Encoding 除外，传输层统一处理）
	varyValues   []string // 缓存时这些请求头的取值
	etag         string
	lastModified string
	expires      time.Time // 零值表示每次都要重新验证
	status       int
	headers      map[string]string
	body         []byte
	hasBody      bool
}

// vuCache 一个虚拟用户的私有缓存，按最近使用淘汰
//
// 主请求与并发拉取的内嵌资源都会访问，所以要加锁；锁只护住 map 操作，不跨网络请求
type vuCache struct {
	mu      sync.Mutex
	cfg     *config.HTTPCacheConfig
	ledger  *HTTPCacheLedger
	entries map[string]*list.Element
	lru     *list.List
}

func newVUCache(ledger *HTTPCacheLedger) *vuCache {
	if ledger == nil {
		return nil
	}
	return &vuCache{cfg: ledger.cfg, ledger: ledger, entries: make(map[string]*list.Element), lru: list.New()}
}

// startIteration 每轮迭代开始：配了 clear_each_iteration 就清空
func (c *vuCache) startIteration() {
	if c == nil || !c.cfg.ClearEachIteration {
		return
	}
	c.mu.Lock()
	clear(c.entries)
	c.lru.Init()
	c.mu.Unlock()
}

func cacheable(req *Request) bool {
	return req.Method == "" || strings.EqualFold(req.Method, http.MethodGet)
}

// lookup 找本请求可用的缓存：needBody 时没存响应体的不算；fresh 表示新鲜期内可以直接复用
func (c *vuCache) lookup(req *Request, needBody bool, now time.Time) (e *cacheEntry, fresh bool) {
	if c == nil || !cacheable(req) {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[req.URL]
	if !ok {
		return nil, false
	}
	e = el.Value.(*cacheEntry)
	if needBody && !e.hasBody {
		return nil, false
	}
	for i, h := range e.vary {
		if headerValue(req.Headers, h) != e.varyValues[i] {
			return nil, false
		}
	}
	c.lru.MoveToFront(el)
	return e, !c.cfg.AlwaysRevalidate && now.Before(e.expires)
}

// addConditional 给请求带上校验值；没有任何校验值时返回 false（只能全量重拉）
func addConditional(req *Request, e *cacheEntry) bool {
	if e.etag == "" && e.lastModified == "" {
		return false
	}
	if req.Headers == nil {
		req.Headers = make(map[string]string, 2)
	}
	if e.etag != "" {
		req.Headers["If-None-Match"] = e.etag
	}
	if e.lastModified != "" {
		req.Headers["If-Modified-Since"] = e.lastModified
	}
	return true
}

// store 按响应头决定是否缓存一条 200 响应；keepBody 时连响应内容一起存
func (c *vuCache) store(req *Request, resp *Response, keepBody bool, now time.Time) {
	if c == nil || !cacheable(req) || resp.StatusCode != http.StatusOK {
		return
	}
	e, ok := newCacheEntry(req, resp, keepBody, now)
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, exists := c.entries[req.URL]; exists {
		c.lru.Remove(old)
		delete(c.entries, req.URL)
	}
	if !ok {
		return
	}
	c.entries[req.URL] = c.lru.PushFront(e)
	for c.lru.Len() > c.cfg.MaxEntries {
		last := c.lru.Back()
		c.lru.Remove(last)
		delete(c.entries, last.Value.(*cacheEntry).key)
	}
}

// newCacheEntry 由响应构造缓存条目；不该缓存或缓存了也用不上时返回 false
func newCacheEntry(req *Request, resp *Response, keepBody bool, now time.Time) (*cacheEntry, bool) {
	cc := parseCacheControl(resp.Headers["Cache-Control"])
	if _, noStore := cc["no-store"]; noStore {
		return nil, false
	}
	e := &cacheEntry{key: req.URL, status: resp.StatusCode,
		etag: resp.Headers["Etag"], lastModified: resp.Headers["Last-Modified"]}
	for _, h := range strings.Split(resp.Headers["Vary"], ",") {
		h = http.CanonicalHeaderKey(strings.TrimSpace(h))
		switch h {
		case "":
		case "*":
			return nil, false
		case "Accept-Encoding":
		default:
			e.vary = append(e.vary, h)
			e.varyValues = append(e.varyValues, headerValue(req.Headers, h))
		}
	}
	e.expires = freshUntil(cc, resp.Headers, now)
	if e.etag == "" && e.lastModified == "" && !e.expires.After(now) {
		return nil, false // 既不新鲜也没法验证，缓存了每次也得全量重拉
	}
	if keepBody {
		if len(resp.Body) > cacheBodyLimit {
			return nil, false
		}
		e.body = append([]byte(nil), resp.Body...)
		e.headers = resp.Headers
		e.hasBody = true
	}
	return e, true
}

// revalidate 304 后刷新新鲜期与校验值，返回沿用缓存内容的响应（供提取、断言使用）
func (c *vuCache) revalidate(e *cacheEntry, resp *Response, now time.Time) *Response {
	cc := parseCacheControl(resp.Headers["Cache-Control"])
	c.mu.Lock()
	e.expires = freshUntil(cc, resp.Headers, now)
	if v := resp.Headers["Etag"]; v != "" {
		e.etag = v
	}
	if v := resp.Headers["Last-Modified"]; v != "" {
		e.lastModified = v
	}
	c.mu.Unlock()

	merged := *resp
	merged.StatusCode = e.status
	merged.Body = e.body
	headers := make(map[string]string, len(e.headers)+len(resp.Headers))
	for k, v := range e.headers {
		headers[k] = v
	}
	for k, v := range resp.Headers {
		headers[k] = v
	}
	merged.Headers = headers
	return &merged
}

// cachedResponse 新鲜期内直接复用时交给提取器与内嵌资源的响应
func cachedResponse(req *Request, e *cacheEntry) *Response {
	return &Response{StatusCode: e.status, Headers: e.headers, Body: e.body,
		RequestURL: req.URL, RequestMethod: req.Method, RequestHeaders: req.Headers}
}

// parseCacheControl 拆出 Cache-Control 的指令，键小写
func parseCacheControl(v string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, val, _ := strings.Cut(part, "=")
		out[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(val), `"`)
	}
	return out
}

// freshUntil 新鲜期截止时刻：no-cache 为零值；max-age 优先于 Expires；都没有时为零值
//
// 不做启发式新鲜期（按 Last-Modified 推算）：宁可多发条件请求，也不替服务端假设可以缓存多久
func freshUntil(cc map[string]string, headers map[string]string, now time.Time) time.Time {
	if _, noCache := cc["no-cache"]; noCache {
		return time.Time{}
	}
	if v, ok := cc["max-age"]; ok {
		secs, err := strconv.ParseInt(v, 10, 64)
		if err != nil || secs <= 0 {
			return time.Time{}
		}
		if age, err := strconv.ParseInt(headers["Age"], 10, 64); err == nil && age > 0 {
			secs -= age
		}
		return now.Add(time.Duration(secs) * time.Second)
	}
	exp, err := http.ParseTime(headers["Expires"])
	if err != nil {
		return time.Time{}
	}
	// 用服务端的 Date 折算：两台机器时钟不齐时，Expires - Date 才是服务端给的有效时长
	if date, err := http.ParseTime(headers["Date"]); err == nil {
		return now.Add(exp.Sub(date))
	}
	return exp
}

// headerValue 不区分大小写取请求头
func headerValue(h map[string]string, name string) string {
	if v, ok := h[name]; ok {
		return v
	}
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// recordResponse 一次请求拿到响应后记账：conditional 表示发出的是条件请求
func (c *vuCache) recordResponse(api string, conditional bool) {
	if conditional {
		c.ledger.counters(api).conditional.Add(1)
	}
}

// needsBody 这个接口的响应内容会被用到：304 与直接复用时要拿缓存内容顶上
func (w *Worker) needsBody(api *APIConfig, hooks *scriptHooks) bool {
	return len(api.Extractors) > 0 || len(api.Verify) > 0 || api.EmbeddedResources != nil ||
		(hooks != nil && hooks.Response != nil) || w.processors.HasPhase(config.ProcessorPhasePost)
}

// serveFromCache 新鲜期内直接复用：不发请求、不记请求、不跑断言，与浏览器从缓存打开页面一致
//
// 提取器照常从缓存内容取值：变量表每轮清空，不取的话后面引用它的步骤全会拿到空值；
// 页面的内嵌资源也照常逐个判断，各自新鲜就复用、过期就验证
func (w *Worker) serveFromCache(ctx context.Context, raw, rendered *APIConfig, e *cacheEntry, groupID uint64) {
	w.cache.ledger.counters(rendered.Name).hits.Add(1)
	req := &w.requestBuf
	resp := cachedResponse(req, e)
	if len(rendered.Extractors) > 0 {
		w.extractAndStoreVarsLocal(rendered, req, resp)
	}
	if res := raw.EmbeddedResources; res != nil && ctx.Err() == nil {
		w.fetchResources(ctx, rendered.Name, res, req, resp, groupID)
	}
}
