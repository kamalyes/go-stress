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
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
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

	client := buildHTTPClient(cfg.HTTP)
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
func buildHTTPClient(cfg *config.HTTPConfig) *http.Client {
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

	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 60 * time.Second,
		}).DialContext,
		MaxConnsPerHost: maxConns,
		// 空闲连接池必须与并发上限同量级：标准库默认每 host 只留 2 条空闲连接，
		// 压测时绝大多数连接刚归还就被关掉，退化成频繁重建
		MaxIdleConnsPerHost:   maxIdle,
		MaxIdleConns:          0, // 0 表示不限总数，由每 host 的上限约束
		IdleConnTimeout:       idleTimeout,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableKeepAlives:     !cfg.KeepAlive,
		// 不设 TLSClientConfig：一旦设置，ForceAttemptHTTP2 会被标准库忽略，
		// HTTP/2 协商便无从发生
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

	// 解析Query参数（只按 '?' 切分，供明细展示）
	queryString := rawQuery(req.URL)

	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = strings.NewReader(req.Body)
	}

	httpReq, err := http.NewRequestWithContext(ctx, req.Method, req.URL, bodyReader)
	if err != nil {
		resp := requestEcho(req, queryString)
		resp.Duration = time.Since(startTime)
		resp.Error = fmt.Errorf("HTTP请求失败: %w", err)
		return &resp, err
	}

	// 设置Headers
	//
	// 直接赋值而不是逐个 Set：Set 每次都要做一遍 key 规范化
	// （CanonicalMIMEHeaderKey，内含分配），header 多、请求量大时这笔开销可观
	// header 名大小写本来就不敏感，HTTP/2 反而要求小写
	if len(req.Headers) > 0 {
		headers := make(http.Header, len(req.Headers))
		for k, v := range req.Headers {
			headers[k] = []string{v}
		}
		httpReq.Header = headers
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
	body, err := io.ReadAll(httpResp.Body)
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

	return &response, nil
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
