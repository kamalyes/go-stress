/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 17:30:15
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:52:08
 * @FilePath: \go-stress\protocol\http_test.go
 * @Description: HTTP 客户端构造测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/kamalyes/go-stress/pkg/verify"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuildHTTPClientHonorsConfig HTTPConfig 的每个字段都必须真的作用到传输层
//
// 回归用：此前 NewHTTPClient 只在两个预设客户端之间二选一，
// HTTP2 / FollowRedirects / MaxConnsPerHost 三个字段根本没人读
func TestBuildHTTPClientHonorsConfig(t *testing.T) {
	t.Run("MaxConnsPerHost 同时约束连接上限与空闲池", func(t *testing.T) {
		c := buildHTTPClient(&config.HTTPConfig{KeepAlive: true, MaxConnsPerHost: 256}, nil, nil)
		tr := c.Transport.(*http.Transport)
		assert.Equal(t, 256, tr.MaxConnsPerHost)
		// 空闲池若停留在标准库默认的 2，连接刚归还就被关掉，长连接等于白设
		assert.Equal(t, 256, tr.MaxIdleConnsPerHost)
	})

	t.Run("未配置或非法值回落到默认", func(t *testing.T) {
		for _, v := range []int{0, -1} {
			tr := buildHTTPClient(&config.HTTPConfig{MaxConnsPerHost: v}, nil, nil).Transport.(*http.Transport)
			assert.Equal(t, config.DefaultMaxConnsPerHost, tr.MaxConnsPerHost, "输入 %d", v)
		}
	})

	t.Run("KeepAlive 映射到 DisableKeepAlives", func(t *testing.T) {
		on := buildHTTPClient(&config.HTTPConfig{KeepAlive: true}, nil, nil).Transport.(*http.Transport)
		assert.False(t, on.DisableKeepAlives)
		off := buildHTTPClient(&config.HTTPConfig{KeepAlive: false}, nil, nil).Transport.(*http.Transport)
		assert.True(t, off.DisableKeepAlives)
	})

	t.Run("HTTP2 映射到 ForceAttemptHTTP2 且不设 TLSClientConfig", func(t *testing.T) {
		tr := buildHTTPClient(&config.HTTPConfig{HTTP2: true}, nil, nil).Transport.(*http.Transport)
		assert.True(t, tr.ForceAttemptHTTP2)
		// 一旦设了 TLSClientConfig，标准库会忽略 ForceAttemptHTTP2
		assert.Nil(t, tr.TLSClientConfig, "设置 TLSClientConfig 会使 HTTP/2 协商失效")
	})

	t.Run("FollowRedirects 控制是否跟随", func(t *testing.T) {
		assert.Nil(t, buildHTTPClient(&config.HTTPConfig{FollowRedirects: true}, nil, nil).CheckRedirect)
		assert.NotNil(t, buildHTTPClient(&config.HTTPConfig{FollowRedirects: false}, nil, nil).CheckRedirect)
	})

	t.Run("不设 client.Timeout，超时交由每请求的 ctx 承载", func(t *testing.T) {
		assert.Zero(t, buildHTTPClient(&config.HTTPConfig{}, nil, nil).Timeout,
			"两套 deadline 并存会让超时错误难以分辨来源")
	})
}

// TestHTTPClientKeepAliveRealConnections 关掉长连接后应当每请求一条新连接
func TestHTTPClientKeepAliveRealConnections(t *testing.T) {
	const requests = 12

	run := func(keepAlive bool) int64 {
		var conns atomic.Int64
		srv := httptest.NewUnstartedServer(http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"ok":true}`)
			}))
		srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				conns.Add(1)
			}
		}
		srv.Start()
		defer srv.Close()

		cfg := &config.Config{
			Timeout: 5 * time.Second,
			HTTP:    &config.HTTPConfig{KeepAlive: keepAlive, MaxConnsPerHost: 8, FollowRedirects: true},
		}
		client, err := NewHTTPClient(cfg)
		require.NoError(t, err)

		for i := 0; i < requests; i++ {
			resp, err := client.Send(context.Background(), &types.Request{
				URL: srv.URL + "/p", Method: http.MethodGet,
			})
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, resp.StatusCode)
		}
		return conns.Load()
	}

	reused := run(true)
	fresh := run(false)

	assert.Less(t, reused, int64(requests), "开长连接时连接数应远少于请求数，实际 %d", reused)
	assert.Equal(t, int64(requests), fresh,
		"关长连接后应当每请求一条新连接，实际只用了 %d 条——说明并未真正关闭", fresh)
}

// TestHTTPClientFollowRedirects 关掉跟随后应原样拿到 3xx
func TestHTTPClientFollowRedirects(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/from", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/to", http.StatusFound)
	})
	mux.HandleFunc("/to", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "arrived")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	send := func(follow bool) *types.Response {
		cfg := &config.Config{
			Timeout: 5 * time.Second,
			HTTP:    &config.HTTPConfig{KeepAlive: true, FollowRedirects: follow},
		}
		client, err := NewHTTPClient(cfg)
		require.NoError(t, err)
		resp, err := client.Send(context.Background(), &types.Request{
			URL: srv.URL + "/from", Method: http.MethodGet,
		})
		require.NoError(t, err)
		return resp
	}

	followed := send(true)
	assert.Equal(t, http.StatusOK, followed.StatusCode)
	assert.Equal(t, "arrived", string(followed.Body))

	kept := send(false)
	assert.Equal(t, http.StatusFound, kept.StatusCode,
		"关掉跟随时应原样返回 3xx，压测关心的正是这一跳的状态码与耗时")
}

// TestHTTPClientRespectsContextTimeout 超时必须真的作用到请求上
//
// 回归用：此前派生的超时 ctx 没有传给请求，-timeout 形同虚设，
// 慢接口会一直等到服务端自己返回
func TestHTTPClientRespectsContextTimeout(t *testing.T) {
	// 睡眠时长只需明显大于超时：httptest 的 Close 会等 handler 返回，
	// 睡太久整个测试套件要陪着等
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(600 * time.Millisecond)
		fmt.Fprint(w, "late")
	}))
	defer srv.Close()

	cfg := &config.Config{
		Timeout: 100 * time.Millisecond,
		HTTP:    &config.HTTPConfig{KeepAlive: true, FollowRedirects: true},
	}
	client, err := NewHTTPClient(cfg)
	require.NoError(t, err)

	start := time.Now()
	_, err = client.Send(context.Background(), &types.Request{URL: srv.URL, Method: http.MethodGet})
	elapsed := time.Since(start)

	require.Error(t, err, "超过 Timeout 应当报错而非静候服务端")
	assert.Less(t, elapsed, 400*time.Millisecond, "应在约 100ms 处失败，实际耗时 %s", elapsed)
}

type durationRoundTripper func(*http.Request) (*http.Response, error)

func (f durationRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type delayedResponseBody struct {
	reader *strings.Reader
	delay  time.Duration
	err    error
	closed bool
}

func (b *delayedResponseBody) Read(p []byte) (int, error) {
	if b.delay > 0 {
		time.Sleep(b.delay)
		b.delay = 0
	}
	if b.err != nil {
		return 0, b.err
	}
	return b.reader.Read(p)
}

func (b *delayedResponseBody) Close() error {
	b.closed = true
	return nil
}

func TestHTTPDurationIncludesReadingBody(t *testing.T) {
	const delay = 30 * time.Millisecond
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"complete response", nil},
		{"failed body read", io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &delayedResponseBody{reader: strings.NewReader("payload"), delay: delay, err: tc.err}
			client := &HTTPClient{
				config: &config.Config{Timeout: time.Second},
				client: &http.Client{Transport: durationRoundTripper(
					func(req *http.Request) (*http.Response, error) {
						return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: body, Request: req}, nil
					})},
			}
			resp, err := client.Send(context.Background(), &types.Request{URL: "http://example.test/", Method: http.MethodGet})
			require.NotNil(t, resp)
			assert.GreaterOrEqual(t, resp.Duration, delay, "耗时必须包含响应体读取，包括读取失败的等待")
			assert.True(t, body.closed)
			if tc.err != nil {
				assert.ErrorIs(t, err, tc.err)
				assert.ErrorIs(t, resp.Error, tc.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "payload", string(resp.Body))
			pass, err := verify.NewHTTPVerifier(&config.VerifyConfig{Type: types.VerifyTypeResponseTime, Expect: 10}).Verify(resp)
			assert.False(t, pass, "慢响应体必须触发耗时断言失败")
			assert.Error(t, err)
		})
	}
}

// noProgressReader 永远返回 (0, nil)，用于验证读取循环的无进展保护
type noProgressReader struct{}

func (noProgressReader) Read([]byte) (int, error) { return 0, nil }

// TestReadResponseBody 响应体读取必须覆盖已知长度、未知长度与异常输入
func TestReadResponseBody(t *testing.T) {
	t.Run("已知长度按声明读完", func(t *testing.T) {
		body, err := readResponseBody(strings.NewReader("hello"), 5)
		require.NoError(t, err)
		assert.Equal(t, "hello", string(body))
	})

	t.Run("声明长度但空体（HEAD/204）不算错误", func(t *testing.T) {
		body, err := readResponseBody(http.NoBody, 100)
		require.NoError(t, err)
		assert.Nil(t, body)
	})

	t.Run("声明长度大于实际内容返回部分数据与错误", func(t *testing.T) {
		body, err := readResponseBody(strings.NewReader("hi"), 5)
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
		assert.Equal(t, "hi", string(body))
	})

	t.Run("声明长度为零且空体", func(t *testing.T) {
		body, err := readResponseBody(http.NoBody, 0)
		require.NoError(t, err)
		assert.Nil(t, body)
	})

	t.Run("声明长度为零但实际有内容", func(t *testing.T) {
		body, err := readResponseBody(strings.NewReader("payload"), 0)
		require.NoError(t, err)
		assert.Equal(t, "payload", string(body))
	})

	t.Run("未知长度空体", func(t *testing.T) {
		body, err := readResponseBody(strings.NewReader(""), -1)
		require.NoError(t, err)
		assert.Nil(t, body)
	})

	t.Run("未知长度小响应", func(t *testing.T) {
		body, err := readResponseBody(strings.NewReader("chunked"), -1)
		require.NoError(t, err)
		assert.Equal(t, "chunked", string(body))
	})

	t.Run("未知长度超过栈缓冲", func(t *testing.T) {
		payload := strings.Repeat("x", 1500)
		body, err := readResponseBody(strings.NewReader(payload), -1)
		require.NoError(t, err)
		assert.Equal(t, payload, string(body))
	})

	t.Run("声明长度超过预分配上限走通用读取", func(t *testing.T) {
		body, err := readResponseBody(strings.NewReader("small"), maxPreallocBody+1)
		require.NoError(t, err)
		assert.Equal(t, "small", string(body))
	})

	t.Run("无进展读取在有限次数后返回错误", func(t *testing.T) {
		_, err := readResponseBody(noProgressReader{}, -1)
		require.ErrorIs(t, err, io.ErrNoProgress)
	})
}

// TestHTTPClientConcurrentSend 共享同一个 Client 并发发送不同 URL 与请求头
//
// 覆盖 URL 缓存与请求头池的并发安全（配合 -race），同时确认请求头不会跨请求泄漏
func TestHTTPClientConcurrentSend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Get("X-Leak"); v != "" {
			w.Header().Set("X-Saw-Leak", v)
		}
		w.Header().Set("X-Echo", r.Header.Get("X-Custom"))
		_, _ = io.WriteString(w, r.URL.Path+"|"+r.Header.Get("X-Custom"))
	}))
	defer srv.Close()

	client, err := NewHTTPClient(&config.Config{
		Timeout: 5 * time.Second,
		HTTP:    &config.HTTPConfig{KeepAlive: true, MaxConnsPerHost: 16, FollowRedirects: true},
	})
	require.NoError(t, err)

	const goroutines = 8
	const iterations = 100
	var wg sync.WaitGroup
	errCh := make(chan error, goroutines*iterations)
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				path := "/a"
				custom := fmt.Sprintf("g%d-%d", id, i)
				headers := map[string]string{"X-Custom": custom, "X-Leak": "1"}
				if (id+i)%2 == 1 {
					path = "/b"
				}
				if i%3 == 0 {
					// 周期性构造不带 X-Leak 的请求，验证池化 header 不残留旧键
					headers = map[string]string{"X-Custom": custom}
				}
				resp, err := client.Send(context.Background(), &types.Request{
					Method:  http.MethodGet,
					URL:     srv.URL + path,
					Headers: headers,
				})
				if err != nil {
					errCh <- err
					return
				}
				want := path + "|" + custom
				if string(resp.Body) != want {
					errCh <- fmt.Errorf("body=%q want=%q", resp.Body, want)
					return
				}
				if resp.Headers["X-Echo"] != custom {
					errCh <- fmt.Errorf("echo=%q want=%q", resp.Headers["X-Echo"], custom)
					return
				}
				if i%3 == 0 && resp.Headers["X-Saw-Leak"] != "" {
					errCh <- fmt.Errorf("header leaked across requests: %q", resp.Headers["X-Saw-Leak"])
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		require.NoError(t, err)
	}
}

// TestHTTPClientURLSwitch 同一 Client 在两个地址间切换时缓存不能串用
func TestHTTPClientURLSwitch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	defer srv.Close()

	client, err := NewHTTPClient(&config.Config{
		Timeout: 5 * time.Second,
		HTTP:    &config.HTTPConfig{KeepAlive: true, MaxConnsPerHost: 4, FollowRedirects: true},
	})
	require.NoError(t, err)

	for _, path := range []string{"/first", "/second", "/first", "/third", "/second"} {
		resp, err := client.Send(context.Background(), &types.Request{Method: http.MethodGet, URL: srv.URL + path})
		require.NoError(t, err)
		assert.Equal(t, path, string(resp.Body))
	}
}

// BenchmarkHTTPClientSend 热路径单次 Send 的耗时与分配
//
// 请求带两个请求头（与默认注入 traceparent + X-Request-Id 的场景一致），
// 响应带 Content-Length，便于观察请求构造、响应头拷贝与响应体读取的开销
func BenchmarkHTTPClientSend(b *testing.B) {
	const respBody = `{"code":0,"msg":"ok","data":{"id":"123","name":"demo"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, respBody)
	}))
	defer srv.Close()

	cfg := &config.Config{
		Timeout: 30 * time.Second,
		HTTP:    &config.HTTPConfig{KeepAlive: true, MaxConnsPerHost: 8, FollowRedirects: true},
	}
	client, err := NewHTTPClient(cfg)
	if err != nil {
		b.Fatal(err)
	}
	req := &types.Request{
		URL:     srv.URL + "/ping",
		Method:  http.MethodGet,
		Headers: map[string]string{"traceparent": "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01", "X-Request-Id": "0123456789abcdef0123456789abcdef"},
	}
	ctx := context.Background()
	// 预热连接，避免把建连开销算进基准
	if resp, err := client.Send(ctx, req); err != nil || resp.StatusCode != http.StatusOK {
		b.Fatalf("warmup failed: status=%v err=%v", resp, err)
	}

	b.ReportAllocs()
	for b.Loop() {
		resp, err := client.Send(ctx, req)
		if err != nil {
			b.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK || string(resp.Body) != respBody {
			b.Fatalf("unexpected response: %d %q", resp.StatusCode, resp.Body)
		}
	}
}
