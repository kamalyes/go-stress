/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 00:00:00
 * @FilePath: \go-stress\protocol\http.go
 * @Description: 协议客户端实现 - HTTP
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	coreegress "github.com/kamalyes/go-stress/internal/core/egress"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/types"
)

// HTTPClient HTTP协议客户端
//
// 直接用标准库 http.Client 发请求，不再经 httpx 的请求对象：
// 后者每次 Send 都要克隆两次请求、克隆一次 Header，还会对查询串做
// ParseQuery + Encode 重写——压测应该原样发出用户写的 URL，
// 而不是在被测服务端不知情的情况下改变参数编码
type HTTPClient struct {
	config *config.Config
	client *http.Client

	// urlCache 最近一次解析的 URL
	//
	// 同一接口的地址在压测期间通常逐请求相同（或变量替换后仍相同），
	// 缓存最近一条避免每请求重新 url.Parse 与分配 URL 结构体
	// 条目不可变，共享使用时并发读无需加锁
	urlCache atomic.Pointer[urlCacheEntry]
}

// urlCacheEntry 一条不可变的 URL 解析缓存
type urlCacheEntry struct {
	raw    string
	parsed *url.URL
}

// NewHTTPClient 创建HTTP客户端
func NewHTTPClient(cfg *config.Config) (*HTTPClient, error) {
	if cfg.HTTP == nil {
		cfg.HTTP = &config.HTTPConfig{
			KeepAlive:       true,
			MaxConnsPerHost: config.DefaultMaxConnsPerHost,
			FollowRedirects: true,
		}
	}

	// 出口 IP 按新建连接轮流取：请求统一经中间件链上的同一个客户端发出，
	// 按客户端分配会让整场只剩一个出口
	var sourceIPs []net.IP
	if cfg.HTTP.Network != nil && len(cfg.HTTP.Network.SourceIPs) > 0 {
		ips, err := localSourceIPs(cfg.HTTP.Network.SourceIPs)
		if err != nil {
			return nil, err
		}
		sourceIPs = ips
	}
	var tlsCfg *tls.Config
	if cfg.HTTP.TLS != nil {
		built, err := buildTLSConfig(cfg.HTTP.TLS)
		if err != nil {
			return nil, err
		}
		tlsCfg = built
	}
	client := buildHTTPClient(cfg.HTTP, sourceIPs, tlsCfg)
	// 出口治理：配置了出口策略时接管 Transport 的代理选择并记录出口回执
	//
	// [EN] Egress policy takes over proxy selection and records receipts.
	if cfg.Egress != nil {
		if err := coreegress.ValidateConfig(cfg.Egress); err != nil {
			return nil, err
		}
		if transport, ok := client.Transport.(*http.Transport); ok {
			if proxyFn := coreegress.ProxyFunc(cfg.Egress, ""); proxyFn != nil {
				transport.Proxy = proxyFn
			} else {
				transport.Proxy = func(req *http.Request) (*url.URL, error) {
					coreegress.Record(model.EgressReceipt{Target: req.URL.String(), Mode: coreegress.ModeDirect, At: time.Now(), Success: true})
					return nil, nil
				}
			}
		}
	}
	return &HTTPClient{
		config: cfg,
		client: client,
	}, nil
}

// buildHTTPClient 按配置构造底层 http.Client
//
// 此前只在 httpx 的两个预设客户端之间二选一，于是 HTTPConfig 的四个字段里
// 有三个（HTTP2 / FollowRedirects / MaxConnsPerHost）根本没人读，而 KeepAlive
// 也没起到它名字所说的作用：两个预设客户端都复用连接，差别只在空闲连接池大小
// 实测 100 个请求在 keepalive=false 下仍只用了 15 条 TCP 连接——真关掉应是 100 条，
// 于是「测量建连开销」这个用途被静默破坏
//
// sourceIPs 非空时每条新连接轮流从其中一个本机地址发出；cfg.Network 限速或加时延时连接按网络环境节流；
// tlsCfg 非空时用于 HTTPS 握手（证书校验与客户端证书）
func buildHTTPClient(cfg *config.HTTPConfig, sourceIPs []net.IP, tlsCfg *tls.Config) *http.Client {
	maxConns := cfg.MaxConnsPerHost
	if maxConns <= 0 {
		maxConns = config.DefaultMaxConnsPerHost
	}

	// 空闲连接数默认跟随连接上限，详见 HTTPConfig.MaxIdleConns 的说明
	maxIdle := cfg.MaxIdleConns
	if maxIdle <= 0 {
		maxIdle = maxConns
	}

	idleTimeout := cfg.IdleConnTimeout
	if idleTimeout <= 0 {
		idleTimeout = config.DefaultIdleConnTimeout
	}

	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 60 * time.Second,
	}
	transport := &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		DialContext:     countingDial(shapeDial(rotateSourceDial(dialer, sourceIPs), cfg.Network)),
		MaxConnsPerHost: maxConns,
		// 空闲连接池必须与并发上限同量级：标准库默认每 host 只留 2 条空闲连接，
		// 压测时绝大多数连接刚归还就被关掉，退化成频繁重建
		MaxIdleConnsPerHost:   maxIdle,
		MaxIdleConns:          0, // 0 表示不限总数，由每 host 的上限约束
		IdleConnTimeout:       idleTimeout,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableKeepAlives:     !cfg.KeepAlive,
		// 设了 TLSClientConfig 时标准库默认不再协商 HTTP/2，ForceAttemptHTTP2 正是用来把它找回来的
		TLSClientConfig:   tlsCfg,
		ForceAttemptHTTP2: cfg.HTTP2,
	}

	client := &http.Client{Transport: transport}
	if !cfg.FollowRedirects {
		// 返回 ErrUseLastResponse 而非报错：压测关心的是 3xx 本身的耗时与状态码，
		// 把重定向响应原样交回即可
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}

	// 不设 client.Timeout：超时已由每个请求的 ctx 承载（见 Send），
	// 两套 deadline 并存只会让超时错误的来源难以分辨
	return client
}

// Connect HTTP无需显式连接
func (h *HTTPClient) Connect(ctx context.Context) error {
	return nil
}

// Send 发送HTTP请求
func (h *HTTPClient) Send(ctx context.Context, req *types.Request) (*types.Response, error) {
	startTime := time.Now()

	// 超时与取消都挂在 ctx 上，必须在构建请求之前派生
	if h.config.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, h.config.Timeout)
		defer cancel()
	}

	// 分阶段耗时的钩子要在构建请求之前挂进 ctx
	trace, ctx := newPhaseTrace(ctx, startTime)

	// 解析Query参数（只按 '?' 切分，供明细展示）
	queryString := rawQuery(req.URL)

	// 复用请求头容器：每请求新建 http.Header 再为每个键分配 []string{v}
	// 在高并发下是纯 GC 压力，而 header 只在本次 Do 期间使用
	header := acquireHTTPHeader(req.Headers)
	defer releaseHTTPHeader(header)

	httpReq, err := h.buildRequest(ctx, req, header)
	if err != nil {
		resp := requestEcho(req, queryString)
		resp.Duration = time.Since(startTime)
		resp.Error = fmt.Errorf("HTTP请求失败: %w", err)
		return &resp, err
	}

	// 执行请求
	httpResp, err := h.client.Do(httpReq)
	if err != nil {
		resp := requestEcho(req, queryString)
		resp.Duration = time.Since(startTime)
		resp.Error = fmt.Errorf("HTTP请求失败: %w", err)
		return &resp, err
	}
	// 读完必须关闭：不关闭连接无法回到空闲池，长连接等于白设
	defer httpResp.Body.Close()

	// 读取响应体
	body, err := readResponseBody(httpResp.Body, httpResp.ContentLength)
	// Do 只等到响应头，完整耗时还必须包含响应体下载，包括读取失败的等待
	duration := time.Since(startTime)
	if err != nil {
		resp := requestEcho(req, queryString)
		resp.StatusCode = httpResp.StatusCode
		resp.Duration = duration
		resp.Error = fmt.Errorf("读取响应失败: %w", err)
		return &resp, err
	}

	// 构建响应
	headers := make(map[string]string, len(httpResp.Header))
	for k, v := range httpResp.Header {
		if len(v) > 0 {
			headers[k] = v[0]
		}
	}

	response := requestEcho(req, queryString)
	response.StatusCode = httpResp.StatusCode
	response.Headers = headers
	response.Body = body
	response.Duration = duration
	response.Timing = trace.timing(duration)

	return &response, nil
}

// buildRequest 构造本次要发出的 http.Request
//
// 与 http.NewRequestWithContext 相比做了三处取舍：
//   - URL 解析结果按最近一条缓存，稳定态不再每请求 url.Parse + 分配 URL
//   - 复用调用方传入的 http.Header，而不是每次新建空 Header 再覆盖
//   - 方法校验、Body/GetBody、Host 与 Proto 字段的初始化口径与标准库一致
//
// 请求体处理与标准库对 *strings.Reader 的路径保持一致：设置 ContentLength，
// 并提供 GetBody 以便重定向/重试时重建读取器
func (h *HTTPClient) buildRequest(ctx context.Context, req *types.Request, header *http.Header) (*http.Request, error) {
	if ctx == nil {
		return nil, fmt.Errorf("net/http: nil Context")
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	if !validHTTPMethod(method) {
		return nil, fmt.Errorf("net/http: invalid method %q", method)
	}
	u, err := h.parseURL(req.URL)
	if err != nil {
		return nil, err
	}

	httpReq := &http.Request{
		Method:     method,
		URL:        u,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     *header,
		// 刻意不填 Host：留空时写请求会退化取 URL.Host，结果与填 u.Host 完全一致；
		// 而 http.Client.send 见到 Host 非空就会 clone 一份 URL 只为给 CookieJar 用，
		// 压测客户端没有 CookieJar，这笔每请求一次的克隆纯属白费
		// [EN] Leave Host empty on purpose: Request.Write falls back to URL.Host, while a non-empty
		// Host makes http.Client.send clone the URL for its CookieJar (ours is nil) on every request.
	}
	if req.Body != "" {
		body := req.Body
		httpReq.ContentLength = int64(len(body))
		httpReq.Body = io.NopCloser(strings.NewReader(body))
		httpReq.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(body)), nil
		}
	}
	return httpReq.WithContext(ctx), nil
}

// parseURL 解析并缓存最近一次请求地址
func (h *HTTPClient) parseURL(raw string) (*url.URL, error) {
	if cached := h.urlCache.Load(); cached != nil && cached.raw == raw {
		return cached.parsed, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	// 与 net/http 的归一化保持一致：host 末尾的冒号没有实际意义
	u.Host = strings.TrimSuffix(u.Host, ":")
	h.urlCache.Store(&urlCacheEntry{raw: raw, parsed: u})
	return u, nil
}

// validHTTPMethod 校验方法名是否为合法 HTTP token（与 net/http 口径一致）
func validHTTPMethod(method string) bool {
	if method == "" {
		return false
	}
	for i := 0; i < len(method); i++ {
		c := method[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			continue
		}
		switch c {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
			continue
		}
		return false
	}
	return true
}

// httpHeaderPool 请求头容器池：复用 http.Header 映射与其值切片
//
// 压测场景下每个 Worker 的请求头字段基本固定，复用后稳定态不再为 map 与
// []string{v} 分配内存；归还前清空字符串引用，避免池里挂着上一请求的值
var httpHeaderPool = sync.Pool{
	New: func() any {
		h := make(http.Header)
		return &h
	},
}

// acquireHTTPHeader 取一个已按 src 填好的请求头映射
func acquireHTTPHeader(src map[string]string) *http.Header {
	p := httpHeaderPool.Get().(*http.Header)
	h := *p
	// 删除本次不再出现的键
	for k := range h {
		if _, ok := src[k]; !ok {
			delete(h, k)
		}
	}
	for k, v := range src {
		if s := h[k]; cap(s) > 0 {
			s = s[:1]
			s[0] = v
			h[k] = s
		} else {
			h[k] = []string{v}
		}
	}
	return p
}

// releaseHTTPHeader 清空值并归还请求头映射
func releaseHTTPHeader(p *http.Header) {
	h := *p
	for k, s := range h {
		clear(s)
		h[k] = s[:0]
	}
	httpHeaderPool.Put(p)
}

// maxPreallocBody 按 Content-Length 预分配响应体的上限，超出后交给渐进扩容
const maxPreallocBody = 16 << 20

// maxEmptyReads 连续无进展读取的上限，与 io.ReadAll 的保护一致
const maxEmptyReads = 100

// readResponseBody 读取响应体：已知长度时按精确容量一次分配
//
// 原先一律 io.ReadAll：它固定从 512B 起跳，48B 的小响应也要分配 512B；
// 压测每秒十万级请求时这是持续的 GC 开销。Content-Length 明确且不大时按声明
// 长度一次分配即可读完；长度未知（chunked）或过大时走栈缓冲起步的渐进读取
func readResponseBody(r io.Reader, contentLength int64) ([]byte, error) {
	if contentLength > 0 && contentLength <= maxPreallocBody {
		buf := make([]byte, contentLength)
		n, err := io.ReadFull(r, buf)
		// HEAD/204 等响应会声明资源长度但没有响应体，读到的 0 字节不算错误
		if err == io.EOF {
			return nil, nil
		}
		if err != nil {
			return buf[:n], err
		}
		return buf, nil
	}
	if contentLength > maxPreallocBody {
		return io.ReadAll(r)
	}
	return readBodyFromUnknownLength(r)
}

// readBodyFromUnknownLength 长度未知或声明为空时的响应体读取
//
// 先读进栈上 512B 缓冲：空响应体零分配；不超过 512B 的响应只分配结果本身，
// 避免 io.ReadAll 无论多小都先分配 512B；超出后转为堆上增长切片继续读
func readBodyFromUnknownLength(r io.Reader) ([]byte, error) {
	var stack [512]byte
	total := 0
	empty := 0
	for total < len(stack) {
		n, err := r.Read(stack[total:])
		total += n
		if err != nil {
			out := make([]byte, total)
			copy(out, stack[:total])
			if err == io.EOF {
				if total == 0 {
					return nil, nil
				}
				return out, nil
			}
			return out, err
		}
		if n == 0 {
			empty++
			if empty >= maxEmptyReads {
				out := make([]byte, total)
				copy(out, stack[:total])
				return out, io.ErrNoProgress
			}
		} else {
			empty = 0
		}
	}

	// 已读满栈缓冲：转为堆上切片继续读
	out := make([]byte, total, total*2)
	copy(out, stack[:total])
	empty = 0
	for {
		if len(out) >= cap(out) {
			out = append(out, 0)[:len(out)]
		}
		n, err := r.Read(out[len(out):cap(out)])
		out = out[:len(out)+n]
		if err != nil {
			if err == io.EOF {
				return out, nil
			}
			return out, err
		}
		if n == 0 {
			empty++
			if empty >= maxEmptyReads {
				return out, io.ErrNoProgress
			}
		} else {
			empty = 0
		}
	}
}

// requestEcho 构造响应里回显的请求信息
//
// 三条失败路径与成功路径都要把这些字段带回去：压测明细靠它们还原「实际发出去的是什么」，
// 此前每处各写一遍，新增字段时极易漏掉失败路径
//
// [EN] Builds the request fields echoed in a response. All four return paths need them so the detail view can show what
// was actually sent, and the copies made it easy to miss the failure paths when adding a field.
func requestEcho(req *types.Request, query string) types.Response {
	return types.Response{
		RequestURL:     req.URL,
		RequestMethod:  req.Method,
		RequestHeaders: req.Headers,
		RequestBody:    req.Body,
		RequestQuery:   query,
	}
}

// rawQuery 取 URL 里的原始查询串（不含 '?' 与 fragment）
func rawQuery(rawURL string) string {
	idx := strings.IndexByte(rawURL, '?')
	if idx < 0 {
		return ""
	}
	query := rawURL[idx+1:]
	if hash := strings.IndexByte(query, '#'); hash >= 0 {
		query = query[:hash]
	}
	return query
}

// Close 关闭HTTP客户端
func (h *HTTPClient) Close() error {
	// HTTP客户端无需显式关闭
	return nil
}

// Type 返回协议类型
func (h *HTTPClient) Type() types.ProtocolType {
	return types.ProtocolHTTP
}
