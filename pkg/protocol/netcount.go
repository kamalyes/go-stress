/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\pkg\protocol\netcount.go
 * @Description: 连接层收发字节计数：口径同 k6 的 data_received / data_sent
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"net"
	"sync/atomic"
)

// netCounters 进程内全部压测连接的累计收发字节
//
// 在连接上计数而不是按响应体长度累加：响应头、请求头、TLS 记录与分块编码都算在内，
// 和网卡上实际跑的流量一致，带宽打满时才对得上；两个计数各占一条缓存行，收发互不争用
var netCounters struct {
	rx atomic.Uint64
	_  [56]byte
	tx atomic.Uint64
	_  [56]byte
}

// NetBytes 进程启动以来压测连接累计接收与发送的字节数
//
// [EN] Cumulative bytes received and sent on load-test connections since process start.
func NetBytes() (rx, tx uint64) {
	return netCounters.rx.Load(), netCounters.tx.Load()
}

// countingConn 在 Read / Write 上累加字节数的连接
type countingConn struct {
	net.Conn
}

func (c countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		netCounters.rx.Add(uint64(n))
	}
	return n, err
}

func (c countingConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		netCounters.tx.Add(uint64(n))
	}
	return n, err
}

// countingDial 包装拨号函数，让建出的连接计入收发字节
func countingDial(dial func(ctx context.Context, network, addr string) (net.Conn, error)) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return countingConn{Conn: conn}, nil
	}
}
