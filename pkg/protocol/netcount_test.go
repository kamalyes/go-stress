/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\pkg\protocol\netcount_test.go
 * @Description: 连接层收发字节计数测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNetBytesCountsWireTraffic 收发字节按连接上实际读写的数量计，与服务端看到的一致
//
// 服务端用原始 TCP 记下读到的请求字节和写出的响应字节，客户端计数必须分毫不差：
// 这样算出的带宽才能和网卡、交换机上的流量对照
func TestNetBytesCountsWireTraffic(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()

	body := strings.Repeat("x", 4096)
	resp := "HTTP/1.1 200 OK\r\nContent-Length: 4096\r\nConnection: close\r\n\r\n" + body
	got := make(chan int, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 64<<10)
		n, _ := conn.Read(buf) // 请求很小，一次读完
		_, _ = io.WriteString(conn, resp)
		got <- n
	}()

	cfg := &config.Config{Protocol: types.ProtocolHTTP, Timeout: 0, HTTP: &config.HTTPConfig{KeepAlive: false, FollowRedirects: true}}
	client, err := NewHTTPClient(cfg)
	require.NoError(t, err)

	rx0, tx0 := NetBytes()
	r, err := client.Send(context.Background(), &types.Request{Method: http.MethodPost, URL: "http://" + ln.Addr().String() + "/p", Body: `{"a":1}`})
	require.NoError(t, err)
	require.Equal(t, 200, r.StatusCode)
	reqBytes := <-got
	// 请求由 Transport 的写协程发出，计数在内核写返回后才累加：
	// 响应可能先于写协程被调度回来就读完，等发送计数追上再比对
	require.Eventually(t, func() bool {
		_, tx := NetBytes()
		return tx-tx0 >= uint64(reqBytes)
	}, 2*time.Second, time.Millisecond)
	rx1, tx1 := NetBytes()

	assert.EqualValues(t, len(resp), rx1-rx0, "接收字节 = 响应头 + 响应体")
	assert.EqualValues(t, reqBytes, tx1-tx0, "发送字节 = 服务端读到的整个请求")
}
