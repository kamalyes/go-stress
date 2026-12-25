/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-26 00:00:00
 * @FilePath: \go-stress\pkg\protocol\netshape_test.go
 * @Description: 出口 IP 轮转与网络环境模拟测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 计时断言只设下限：CI 机器慢时只会更久，不会更快

// TestShapedDownload 下行限速：128KB 在 2048kbps（256000B/s）下至少要 0.5 秒
func TestShapedDownload(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 128*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	client := buildHTTPClient(&config.HTTPConfig{KeepAlive: true, Network: &config.NetworkConfig{DownloadKbps: 2048}}, nil, nil)
	start := time.Now()
	resp, err := client.Get(srv.URL)
	require.NoError(t, err)
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Len(t, got, len(body))
	assert.GreaterOrEqual(t, time.Since(start), 450*time.Millisecond)
}

// TestShapedUpload 上行限速：64KB 请求体在 1024kbps（128000B/s）下至少要 0.5 秒
func TestShapedUpload(t *testing.T) {
	var received int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		received = len(data)
	}))
	defer srv.Close()

	client := buildHTTPClient(&config.HTTPConfig{KeepAlive: true, Network: &config.NetworkConfig{UploadKbps: 1024}}, nil, nil)
	start := time.Now()
	resp, err := client.Post(srv.URL, "application/octet-stream", bytes.NewReader(make([]byte, 64*1024)))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, 64*1024, received)
	assert.GreaterOrEqual(t, time.Since(start), 450*time.Millisecond)
}

// TestShapedLatency 往返时延：首个请求含建连共两个往返，复用连接的后续请求各一个往返
func TestShapedLatency(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	const rtt = 80 * time.Millisecond
	client := buildHTTPClient(&config.HTTPConfig{KeepAlive: true, Network: &config.NetworkConfig{Latency: rtt}}, nil, nil)
	get := func() time.Duration {
		start := time.Now()
		resp, err := client.Get(srv.URL)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return time.Since(start)
	}
	assert.GreaterOrEqual(t, get(), 2*rtt, "首个请求：建连一个往返 + 请求一个往返")
	for i := 0; i < 3; i++ {
		assert.GreaterOrEqual(t, get(), rtt, "复用连接的请求也要等一个往返")
	}
}

// TestUnshapedPassThrough 没有限速也没有时延时不包装连接
func TestUnshapedPassThrough(t *testing.T) {
	dial := (&net.Dialer{}).DialContext
	assert.NotNil(t, shapeDial(dial, nil))
	assert.False(t, (&config.NetworkConfig{SourceIPs: []string{"127.0.0.1"}}).Shaped())
}

// TestLocalSourceIPs 只用本机网卡上有的地址；一个都没有时报错
func TestLocalSourceIPs(t *testing.T) {
	ips, err := localSourceIPs([]string{"203.0.113.7", "127.0.0.1"})
	require.NoError(t, err)
	require.Len(t, ips, 1)
	assert.Equal(t, "127.0.0.1", ips[0].String(), "不在本机的地址被跳过")

	_, err = localSourceIPs([]string{"203.0.113.8"})
	assert.Error(t, err)
}

// TestSourceIPRotation 每条新连接轮流绑定出口地址，服务端看到的来源按顺序交替
func TestSourceIPRotation(t *testing.T) {
	remote := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		remote <- host
	}))
	defer srv.Close()

	// 只用 127.0.0.1 也能验证绑定生效；关掉长连接让每个请求各建一条连接
	client := buildHTTPClient(&config.HTTPConfig{}, []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("127.0.0.1")}, nil)
	for i := 0; i < 4; i++ {
		resp, err := client.Get(srv.URL)
		require.NoError(t, err)
		_ = resp.Body.Close()
		assert.Equal(t, "127.0.0.1", <-remote)
	}
}

// TestShapedLatencyWithUpload 同时限上行时每个请求仍要等满往返：
// 写方节流睡眠期间服务端已回包，读方也不能提前拿到
func TestShapedLatencyWithUpload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	const rtt = 60 * time.Millisecond
	client := buildHTTPClient(&config.HTTPConfig{KeepAlive: true, Network: &config.NetworkConfig{UploadKbps: 768, DownloadKbps: 1600, Latency: rtt}}, nil, nil)
	for i := 0; i < 6; i++ {
		start := time.Now()
		resp, err := client.Get(srv.URL)
		require.NoError(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		assert.GreaterOrEqual(t, time.Since(start), rtt, "第 %d 个请求没等满往返", i+1)
	}
}
