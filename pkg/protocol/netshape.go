/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\pkg\protocol\netshape.go
 * @Description: 出口 IP 轮转与连接级网络环境模拟（带宽、往返时延）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
)

// localIPCache 按配置列表缓存过滤后的本机地址：每个虚拟用户都建客户端，不能每次都枚举网卡
var localIPCache sync.Map // key: 逗号拼接的列表 → []net.IP

// rotateSourceDial 每条新连接轮流绑定一个出口地址；没有地址时原样拨号
//
// 按连接而不是按客户端轮转：请求统一经中间件链上的同一个客户端发出，长连接下
// 连接数约等于并发数，于是效果等同每个虚拟用户各用一个出口
func rotateSourceDial(base *net.Dialer, ips []net.IP) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if len(ips) == 0 {
		return base.DialContext
	}
	var seq atomic.Uint64
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialer := *base
		dialer.LocalAddr = &net.TCPAddr{IP: ips[(seq.Add(1)-1)%uint64(len(ips))]}
		return dialer.DialContext(ctx, network, addr)
	}
}

// localSourceIPs 只保留本机网卡上有的地址：分布式下一份列表覆盖多台机器，各节点用自己的
func localSourceIPs(ips []string) ([]net.IP, error) {
	key := strings.Join(ips, ",")
	if cached, ok := localIPCache.Load(key); ok {
		return cached.([]net.IP), nil
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("读取本机网卡地址失败: %w", err)
	}
	present := make(map[string]bool, len(addrs))
	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok {
			present[ipNet.IP.String()] = true
		}
	}
	local := make([]net.IP, 0, len(ips))
	for _, raw := range ips {
		ip := net.ParseIP(raw)
		if ip != nil && present[ip.String()] {
			local = append(local, ip)
		}
	}
	if len(local) == 0 {
		return nil, fmt.Errorf("http.network.source_ips 里没有一个地址在本机网卡上（%s）", key)
	}
	localIPCache.Store(key, local)
	return local, nil
}

// shapeDial 给拨号函数套上网络环境：建连多等一个往返，连接收发按带宽限速
func shapeDial(dial func(ctx context.Context, network, addr string) (net.Conn, error), n *config.NetworkConfig) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if !n.Shaped() {
		return dial
	}
	down := kbpsToBytesPerSec(n.DownloadKbps)
	up := kbpsToBytesPerSec(n.UploadKbps)
	latency := n.Latency
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		// TCP 三次握手占一个往返
		if err := sleepCtx(ctx, latency); err != nil {
			return nil, err
		}
		conn, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return &shapedConn{Conn: conn, down: down, up: up, latency: latency}, nil
	}
}

// kbpsToBytesPerSec 千比特每秒换算成字节每秒；0 表示不限
func kbpsToBytesPerSec(kbps int) float64 {
	return float64(kbps) * 1000 / 8
}

// shapedConn 按带宽与往返时延节流的连接
//
// 读写各有一个「最早可完成时刻」：每收发 n 字节就把它往后推 n/带宽，没到点就睡，
// 和 JMeter 的 cps 同一做法；往返时延记在写入时刻上，之后第一次读到数据不早于
// 写入时刻加一个往返。HTTP/1 的读循环常常在请求发出前就已阻塞在 Read 上，所以
// 时延必须按写入时刻补齐，不能只在 Read 开头睡一次
type shapedConn struct {
	net.Conn
	down, up float64       // 字节每秒，0 不限
	latency  time.Duration // 附加往返时延

	readNext  time.Time // 只由读方访问
	writeNext time.Time // 只由写方访问

	wroteAt atomic.Int64 // 最近一次写入按上行带宽算完成的时刻（UnixNano），读方取走后清零
}

// shapeChunk 每次读写最多处理的字节：带宽小时按约 50ms 的量切块，进度更平滑
func shapeChunk(rate float64, size int) int {
	if rate <= 0 {
		return size
	}
	chunk := int(rate / 20)
	if chunk < 512 {
		chunk = 512
	}
	if chunk < size {
		return chunk
	}
	return size
}

func (c *shapedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p[:shapeChunk(c.down, len(p))])
	if n > 0 {
		now := time.Now()
		if at := c.wroteAt.Swap(0); at > 0 && c.latency > 0 {
			if due := time.Unix(0, at).Add(c.latency); due.After(now) {
				time.Sleep(due.Sub(now))
				now = due
			}
		}
		c.readNext = pace(c.readNext, now, n, c.down)
	}
	return n, err
}

func (c *shapedConn) Write(p []byte) (int, error) {
	// 先记下这次上行按带宽算完成的时刻再写：本地或很快的服务端可能在写方节流睡眠时就已回包，
	// 写完才记会让读方先读到响应、跳过往返时延，而下一个请求又捡到这个旧时刻
	now := time.Now()
	done := c.writeNext
	if done.Before(now) {
		done = now
	}
	if c.up > 0 {
		done = done.Add(time.Duration(float64(len(p)) / c.up * float64(time.Second)))
	}
	c.wroteAt.Store(done.UnixNano())

	written := 0
	for written < len(p) {
		end := written + shapeChunk(c.up, len(p)-written)
		n, err := c.Conn.Write(p[written:end])
		written += n
		if n > 0 {
			c.writeNext = pace(c.writeNext, time.Now(), n, c.up)
		}
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

// pace 把「最早可完成时刻」推后 n/rate，并睡到该时刻；rate 为 0 时不限速
func pace(next, now time.Time, n int, rate float64) time.Time {
	if rate <= 0 {
		return next
	}
	if next.Before(now) {
		next = now
	}
	next = next.Add(time.Duration(float64(n) / rate * float64(time.Second)))
	if wait := time.Until(next); wait > 0 {
		time.Sleep(wait)
	}
	return next
}

// sleepCtx 可被取消的等待
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
