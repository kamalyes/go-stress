/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\protocol\socket.go
 * @Description: TCP / TLS / UDP 原生 Socket 客户端：每个并发用户一条连接，按分帧规则读响应并拆分阶段耗时
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/types"
)

const (
	defaultSocketConnectTimeout = 5 * time.Second
	defaultSocketMaxResponse    = 1 << 20
)

// SocketClient 原生 Socket 客户端；由执行器按并发用户各建一个，连接不跨用户共享
type SocketClient struct {
	config *config.Config
	sock   *config.SocketConfig

	mu     sync.Mutex
	target string // 当前连接对应的 url
	conn   net.Conn
	reader *bufio.Reader // TCP 读缓冲：分隔符分帧时多读的字节留给下一次请求
}

// NewSocketClient 创建 Socket 客户端
func NewSocketClient(cfg *config.Config) (Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}
	sock := cfg.Socket
	if sock == nil {
		sock = &config.SocketConfig{}
	}
	if err := sock.Validate(); err != nil {
		return nil, err
	}
	return &SocketClient{config: cfg, sock: sock}, nil
}

// Connect 并发用户启动时预先建连；失败不在这里报错，由第一次 Send 记成失败请求
func (c *SocketClient) Connect(ctx context.Context) error {
	if c.sock.ShortConnection || strings.TrimSpace(c.config.URL) == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if url, err := c.expandURL(c.config.URL); err == nil {
		var timing types.HTTPTiming
		_ = c.dialLocked(ctx, url, &timing)
	}
	return nil
}

// Send 发送一次载荷并按分帧规则读取响应
func (c *SocketClient) Send(ctx context.Context, req *Request) (*Response, error) {
	start := time.Now()
	if req == nil {
		req = &Request{}
	}
	rawURL := req.URL
	if strings.TrimSpace(rawURL) == "" {
		rawURL = c.config.URL
	}
	resp := &Response{
		Headers:        map[string]string{},
		RequestURL:     rawURL,
		RequestMethod:  "SEND",
		RequestHeaders: req.Headers,
		RequestBody:    req.Body,
	}
	fail := func(err error) (*Response, error) {
		resp.Error = err
		resp.Duration = time.Since(start)
		return resp, err
	}

	url, err := c.expandURL(rawURL)
	if err != nil {
		return fail(err)
	}
	network, _, _, err := config.ParseSocketURL(url)
	if err != nil {
		return fail(err)
	}
	if err := c.sock.ValidateFor(network); err != nil {
		return fail(err)
	}
	resp.RequestURL = url
	resp.RequestMethod = strings.ToUpper(network)
	payload, err := c.framePayload(req.Body)
	if err != nil {
		return fail(err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	timing := &resp.Timing
	reused := c.conn != nil && c.target == url && !c.sock.ShortConnection
	if !reused {
		c.closeLocked()
		if err := c.dialLocked(ctx, url, timing); err != nil {
			return fail(err)
		}
	}
	timing.Reused = reused
	timing.Blocked = time.Since(start)
	if c.sock.ShortConnection {
		defer c.closeLocked()
	}

	conn := c.conn
	if c.config.Timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(c.config.Timeout))
	} else {
		_ = conn.SetDeadline(time.Time{})
	}
	// ctx 取消时把截止时间拨到过去，让阻塞中的读写立即返回
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()

	sendStart := time.Now()
	if _, err := conn.Write(payload); err != nil {
		c.closeLocked()
		return fail(fmt.Errorf("发送失败: %w", c.ctxErr(ctx, err)))
	}
	timing.Send = time.Since(sendStart)
	resp.Headers["X-Socket-Bytes-Sent"] = strconv.Itoa(len(payload))
	if !reused {
		resp.Headers["X-Socket-Connected"] = "true"
	}

	if c.sock.NoResponse {
		resp.StatusCode = 200
		resp.Body = []byte{}
		resp.Duration = time.Since(start)
		timing.Traced = true
		return resp, nil
	}

	waitStart := time.Now()
	body, firstByte, err := c.readResponse(network)
	if err != nil {
		c.closeLocked()
		return fail(fmt.Errorf("读取响应失败: %w", c.ctxErr(ctx, err)))
	}
	timing.Wait = firstByte.Sub(waitStart)
	timing.Receive = time.Since(firstByte)
	timing.Traced = true
	resp.StatusCode = 200
	resp.Body = []byte(c.sock.Encode(body))
	resp.Headers["X-Socket-Bytes-Received"] = strconv.Itoa(len(body))
	resp.Duration = time.Since(start)
	return resp, nil
}

// expandURL 展开地址里的环境变量
func (c *SocketClient) expandURL(raw string) (string, error) {
	url, err := config.ExpandEnv(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("socket 地址解析失败: %w", err)
	}
	return url, nil
}

// framePayload 请求体按编码解码，配置了长度头时在前面补上
func (c *SocketClient) framePayload(body string) ([]byte, error) {
	data, err := c.sock.Decode(body)
	if err != nil {
		return nil, fmt.Errorf("请求体按 %s 解码失败: %w", c.sock.EncodingOrDefault(), err)
	}
	n := c.sock.LengthPrefix
	if n == 0 {
		return data, nil
	}
	if uint64(len(data)) >= 1<<(8*uint(n)) {
		return nil, fmt.Errorf("请求体 %d 字节超过 %d 字节长度头能表示的上限", len(data), n)
	}
	out := make([]byte, n+len(data))
	putLength(out[:n], len(data))
	copy(out[n:], data)
	return out, nil
}

// dialLocked 建连并记录 DNS、建连与 TLS 握手三段耗时
func (c *SocketClient) dialLocked(ctx context.Context, url string, timing *types.HTTPTiming) error {
	network, addr, secure, err := config.ParseSocketURL(url)
	if err != nil {
		return err
	}
	timeout := c.sock.ConnectTimeout
	if timeout <= 0 {
		timeout = defaultSocketConnectTimeout
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	host, port, _ := net.SplitHostPort(addr)
	target := addr
	if net.ParseIP(host) == nil {
		dnsStart := time.Now()
		ips, err := net.DefaultResolver.LookupHost(dialCtx, host)
		if err != nil || len(ips) == 0 {
			return fmt.Errorf("解析 %s 失败: %w", host, err)
		}
		timing.DNS = time.Since(dnsStart)
		target = net.JoinHostPort(ips[0], port)
	}

	connStart := time.Now()
	var d net.Dialer
	conn, err := d.DialContext(dialCtx, network, target)
	if err != nil {
		return fmt.Errorf("连接 %s 失败: %w", addr, err)
	}
	timing.Connect = time.Since(connStart)

	if secure {
		tlsCfg, err := c.tlsConfig(host)
		if err != nil {
			_ = conn.Close()
			return err
		}
		tlsStart := time.Now()
		tc := tls.Client(conn, tlsCfg)
		if err := tc.HandshakeContext(dialCtx); err != nil {
			_ = conn.Close()
			return fmt.Errorf("TLS 握手失败: %w", err)
		}
		timing.TLS = time.Since(tlsStart)
		conn = tc
	}
	c.conn = conn
	c.target = url
	if network == "tcp" {
		c.reader = bufio.NewReader(conn)
	}
	return nil
}

func (c *SocketClient) tlsConfig(host string) (*tls.Config, error) {
	settings := c.sock.TLS
	if settings == nil {
		settings = &config.TLSConfig{}
	}
	cfg, err := buildTLSConfig(settings)
	if err != nil {
		return nil, err
	}
	if cfg.ServerName == "" {
		cfg.ServerName = host
	}
	return cfg, nil
}

// ctxErr 截止时间被 ctx 取消拨到过去时，报 ctx 的原因而不是笼统的 i/o timeout
func (c *SocketClient) ctxErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() && c.config.Timeout > 0 {
		return fmt.Errorf("超时（%s）: %w", c.config.Timeout, err)
	}
	return err
}

func (c *SocketClient) closeLocked() {
	if c.conn != nil {
		_ = c.conn.Close()
	}
	c.conn, c.reader, c.target = nil, nil, ""
}

// Close 关闭连接
func (c *SocketClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked()
	return nil
}

// Type 协议类型
func (c *SocketClient) Type() ProtocolType {
	return ProtocolSocket
}
