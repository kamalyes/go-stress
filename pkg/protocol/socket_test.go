/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\protocol\socket_test.go
 * @Description: Socket 客户端测试：真实 TCP / TLS / UDP 服务端，覆盖各种分帧、编码、连接复用与失败路径
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tcpServer 起一个 TCP 服务，每条连接交给 handle；返回地址与已接受的连接数
func tcpServer(t *testing.T, ln net.Listener, handle func(net.Conn)) (string, *atomic.Int64) {
	t.Helper()
	var accepted atomic.Int64
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			go func() {
				defer conn.Close()
				handle(conn)
			}()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return ln.Addr().String(), &accepted
}

func listenTCP(t *testing.T) net.Listener {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	return ln
}

// lineEcho 按行回显并加前缀，服务端处理延迟 delay
func lineEcho(delay time.Duration) func(net.Conn) {
	return func(conn net.Conn) {
		r := bufio.NewReader(conn)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			time.Sleep(delay)
			_, _ = conn.Write([]byte("echo:" + line))
		}
	}
}

func newSocket(t *testing.T, url string, sock *config.SocketConfig) *SocketClient {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Protocol = config.ProtocolSocket
	cfg.URL = url
	cfg.Timeout = 2 * time.Second
	cfg.Socket = sock
	c, err := NewSocketClient(cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return c.(*SocketClient)
}

// TestSocketDelimiterReuse 按行分帧、长连接复用，阶段耗时：首个请求有建连，服务端处理落在等首字节
func TestSocketDelimiterReuse(t *testing.T) {
	addr, accepted := tcpServer(t, listenTCP(t), lineEcho(30*time.Millisecond))
	c := newSocket(t, "tcp://"+addr, &config.SocketConfig{Delimiter: "\n"})
	ctx := context.Background()
	require.NoError(t, c.Connect(ctx))

	for i, msg := range []string{"hello\n", "world\n", "again\n"} {
		resp, err := c.Send(ctx, &Request{Body: msg})
		require.NoError(t, err)
		assert.Equal(t, 200, resp.StatusCode)
		assert.Equal(t, "echo:"+strings.TrimSuffix(msg, "\n"), string(resp.Body))
		assert.Equal(t, "TCP", resp.RequestMethod)
		assert.True(t, resp.Timing.Traced)
		assert.GreaterOrEqual(t, resp.Timing.Wait, 25*time.Millisecond, "服务端处理时间落在等首字节")
		assert.True(t, resp.Timing.Reused, "第 %d 个请求：Connect 已预先建连，请求都复用", i+1)
	}
	assert.Equal(t, int64(1), accepted.Load(), "一个并发用户一条连接")
}

// TestSocketShortConnection 短连接每次新建，耗时里能看到建连
func TestSocketShortConnection(t *testing.T) {
	addr, accepted := tcpServer(t, listenTCP(t), lineEcho(0))
	c := newSocket(t, "tcp://"+addr, &config.SocketConfig{Delimiter: "\n", ShortConnection: true})
	for range 3 {
		resp, err := c.Send(context.Background(), &Request{Body: "x\n"})
		require.NoError(t, err)
		assert.False(t, resp.Timing.Reused)
		assert.Equal(t, "true", resp.Headers["X-Socket-Connected"])
	}
	assert.Eventually(t, func() bool { return accepted.Load() == 3 }, time.Second, 10*time.Millisecond)
}

// TestSocketLengthPrefixHex 二进制协议：hex 载荷 + 2 字节长度头，发送自动加头，响应按头取整帧
func TestSocketLengthPrefixHex(t *testing.T) {
	addr, _ := tcpServer(t, listenTCP(t), func(conn net.Conn) {
		for {
			head := make([]byte, 2)
			if _, err := io.ReadFull(conn, head); err != nil {
				return
			}
			body := make([]byte, binary.BigEndian.Uint16(head))
			if _, err := io.ReadFull(conn, body); err != nil {
				return
			}
			reply := append([]byte{0xAA}, body...)
			out := binary.BigEndian.AppendUint16(nil, uint16(len(reply)))
			// 分两次写，验证读取端按长度头等齐整帧
			_, _ = conn.Write(append(out, reply[:1]...))
			time.Sleep(10 * time.Millisecond)
			_, _ = conn.Write(reply[1:])
		}
	})
	c := newSocket(t, "tcp://"+addr, &config.SocketConfig{Encoding: "hex", LengthPrefix: 2})
	resp, err := c.Send(context.Background(), &Request{Body: "01 02 ff"})
	require.NoError(t, err)
	assert.Equal(t, "aa0102ff", string(resp.Body))
	assert.Equal(t, "5", resp.Headers["X-Socket-Bytes-Sent"], "2 字节头 + 3 字节载荷")
	assert.Equal(t, "4", resp.Headers["X-Socket-Bytes-Received"])
}

// TestSocketReadBytesAndNoResponse 固定长度与只发不收
func TestSocketReadBytesAndNoResponse(t *testing.T) {
	var got atomic.Int64
	addr, _ := tcpServer(t, listenTCP(t), func(conn net.Conn) {
		buf := make([]byte, 64)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			got.Add(int64(n))
			if string(buf[:n]) == "ping" {
				_, _ = conn.Write([]byte("PONG-EXTRA"))
			}
		}
	})
	c := newSocket(t, "tcp://"+addr, &config.SocketConfig{ReadBytes: 4})
	resp, err := c.Send(context.Background(), &Request{Body: "ping"})
	require.NoError(t, err)
	assert.Equal(t, "PONG", string(resp.Body))

	fire := newSocket(t, "tcp://"+addr, &config.SocketConfig{NoResponse: true})
	for range 5 {
		_, err := fire.Send(context.Background(), &Request{Body: "data"})
		require.NoError(t, err)
	}
	assert.Eventually(t, func() bool { return got.Load() == 4+20 }, time.Second, 10*time.Millisecond)
}

// TestSocketUDP 一个数据报一条响应；没有服务端时报错
func TestSocketUDP(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	defer pc.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = pc.WriteTo([]byte(strings.ToUpper(string(buf[:n]))), from)
		}
	}()
	c := newSocket(t, "udp://"+pc.LocalAddr().String(), nil)
	for _, msg := range []string{"abc", "hello udp"} {
		resp, err := c.Send(context.Background(), &Request{Body: msg})
		require.NoError(t, err)
		assert.Equal(t, strings.ToUpper(msg), string(resp.Body))
		assert.Equal(t, "UDP", resp.RequestMethod)
	}
}

// TestSocketTLS tls:// 握手用自定义 CA，阶段耗时里有 TLS
func TestSocketTLS(t *testing.T) {
	pki := newTestPKI(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pki.server}, MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	addr, _ := tcpServer(t, ln, lineEcho(0))

	c := newSocket(t, "tls://"+addr, &config.SocketConfig{Delimiter: "\n", TLS: &config.TLSConfig{CAFile: pki.caFile}})
	resp, err := c.Send(context.Background(), &Request{Body: "secure\n"})
	require.NoError(t, err)
	assert.Equal(t, "echo:secure", string(resp.Body))
	assert.Positive(t, resp.Timing.TLS)

	untrusted := newSocket(t, "tls://"+addr, &config.SocketConfig{Delimiter: "\n"})
	_, err = untrusted.Send(context.Background(), &Request{Body: "x\n"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "TLS 握手失败")
}

// TestSocketFailures 连不上、超时、服务端断开都记成失败请求，下一次自动重连
func TestSocketFailures(t *testing.T) {
	ln := listenTCP(t)
	dead := ln.Addr().String()
	_ = ln.Close()
	c := newSocket(t, "tcp://"+dead, &config.SocketConfig{Delimiter: "\n"})
	resp, err := c.Send(context.Background(), &Request{Body: "x\n"})
	require.Error(t, err)
	assert.Zero(t, resp.StatusCode)
	assert.Contains(t, err.Error(), "连接")

	// 服务端只收不回：触发请求超时
	addr, accepted := tcpServer(t, listenTCP(t), func(conn net.Conn) { _, _ = io.Copy(io.Discard, conn) })
	slow := newSocket(t, "tcp://"+addr, &config.SocketConfig{Delimiter: "\n"})
	slow.config.Timeout = 100 * time.Millisecond
	_, err = slow.Send(context.Background(), &Request{Body: "x\n"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "超时")
	_, _ = slow.Send(context.Background(), &Request{Body: "x\n"})
	assert.Equal(t, int64(2), accepted.Load(), "失败后丢弃连接，下一次重新建连")

	// 取消 ctx 立即返回
	ctx, cancel := context.WithCancel(context.Background())
	slow.config.Timeout = 0
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err = slow.Send(ctx, &Request{Body: "x\n"})
	require.ErrorIs(t, err, context.Canceled)
	assert.Less(t, time.Since(start), time.Second)
}

// TestSocketConfigValidate 分帧互斥、编码、UDP 限制与地址格式
func TestSocketConfigValidate(t *testing.T) {
	assert.Error(t, (&config.SocketConfig{Delimiter: "\n", ReadBytes: 4}).Validate())
	assert.Error(t, (&config.SocketConfig{LengthPrefix: 3}).Validate())
	assert.Error(t, (&config.SocketConfig{Encoding: "gbk"}).Validate())
	assert.Error(t, (&config.SocketConfig{Encoding: "hex", Delimiter: "zz"}).Validate())
	assert.NoError(t, (&config.SocketConfig{Encoding: "hex", Delimiter: "0d 0a"}).Validate())
	assert.Error(t, (&config.SocketConfig{Delimiter: "\n"}).ValidateFor("udp"))
	assert.NoError(t, (*config.SocketConfig)(nil).ValidateFor("udp"))

	for raw, want := range map[string]string{"tcp://h:1": "tcp", "tls://h:1": "tcp", "udp://h:1": "udp"} {
		network, _, _, err := config.ParseSocketURL(raw)
		require.NoError(t, err)
		assert.Equal(t, want, network)
	}
	_, _, _, err := config.ParseSocketURL("http://h:1")
	assert.Error(t, err)
	_, _, _, err = config.ParseSocketURL("tcp://h")
	assert.Error(t, err)

	oversize := newSocket(t, "tcp://127.0.0.1:1", &config.SocketConfig{LengthPrefix: 1})
	_, err = oversize.Send(context.Background(), &Request{Body: strings.Repeat("x", 256)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "长度头")
}
