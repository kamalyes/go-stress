/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 20:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 20:10:00
 * @FilePath: \go-stress\recorder\proxy_test.go
 * @Description: 录制代理测试：HTTP 转发/记录、静态资源过滤、HTTPS 中间人、HAR 导出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package recorder

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// freePort 取一个空闲端口
//
// 代理的 New 把 Port=0 当作「用默认端口」，测试里只能用临时端口
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// newTestProxy 启动一个录制代理
//
// 端口先探测后绑定，中间存在极短的释放窗口；Windows 上这次重新绑定偶尔会
// 撞上系统保留区间或尚未完全释放的端口，因此重试几次而不是让用例偶发失败
func newTestProxy(t *testing.T, transport http.RoundTripper) *Proxy {
	t.Helper()

	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		p, err := New(Options{
			Bind:      "127.0.0.1",
			Port:      freePort(t),
			CADir:     t.TempDir(),
			Logger:    logger.NewEmptyLogger(),
			Transport: transport,
		})
		if err != nil {
			lastErr = err
			continue
		}
		if err := p.Start(); err != nil {
			lastErr = err
			continue
		}
		t.Cleanup(func() { _ = p.Stop(t.Context()) })
		return p
	}
	t.Fatalf("启动录制代理失败: %v", lastErr)
	return nil
}

// proxyClient 构造走代理的 HTTP 客户端
func proxyClient(t *testing.T, p *Proxy, tlsConfig *tls.Config) *http.Client {
	t.Helper()
	proxyURL, err := url.Parse("http://" + p.Addr())
	require.NoError(t, err)
	return &http.Client{Transport: &http.Transport{
		Proxy:           http.ProxyURL(proxyURL),
		TLSClientConfig: tlsConfig,
	}}
}

func TestProxyRecordsHTTP(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"token":"tok-proxy-1"}`)
		case "/api/orders":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(target.Close)

	p := newTestProxy(t, nil)
	p.SetEnabled(true)

	client := proxyClient(t, p, nil)
	resp, err := client.Get(target.URL + "/api/login")
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.JSONEq(t, `{"token":"tok-proxy-1"}`, string(body))

	status := p.Status(10)
	assert.Equal(t, 1, status.Entries)
	require.Len(t, status.Recent, 1)
	assert.Equal(t, "GET", status.Recent[0].Method)
	assert.Contains(t, status.Recent[0].URL, "/api/login")

	// 录制结果要能直接喂给 HAR 导入链路
	cfg, err := config.ParseHAR(p.HAR(), logger.NewEmptyLogger())
	require.NoError(t, err)
	require.Len(t, cfg.APIs, 1)
	assert.Equal(t, "GET", cfg.APIs[0].Method)
	assert.Contains(t, cfg.APIs[0].URL, "/api/login")
}

func TestProxySkipsStaticAndDisabled(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".png") {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte{0x89, 0x50, 0x4e, 0x47})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{}`)
	}))
	t.Cleanup(target.Close)

	p := newTestProxy(t, nil)
	client := proxyClient(t, p, nil)

	// 未开启录制：只代理不记录
	resp, err := client.Get(target.URL + "/api/ping")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Zero(t, p.Status(0).Entries)

	p.SetEnabled(true)

	// 静态图片与 OPTIONS 都不该进录制列表
	resp, err = client.Get(target.URL + "/static/logo.png")
	require.NoError(t, err)
	resp.Body.Close()

	req, err := http.NewRequest(http.MethodOptions, target.URL+"/api/ping", nil)
	require.NoError(t, err)
	resp, err = client.Do(req)
	require.NoError(t, err)
	resp.Body.Close()

	assert.Zero(t, p.Status(0).Entries)

	// 普通接口正常记录，清空后归零
	resp, err = client.Get(target.URL + "/api/ping")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, 1, p.Status(0).Entries)

	p.Clear()
	assert.Zero(t, p.Status(0).Entries)
}

func TestProxyMITMHTTPS(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"profile":"ok"}`)
	}))
	t.Cleanup(target.Close)

	// 出站一侧信任测试服务器的自签证书；生产环境走系统根证书
	outbound := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	p := newTestProxy(t, outbound)
	p.SetEnabled(true)

	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(p.CertPEM()), "录制 CA 应能加入信任池")
	client := proxyClient(t, p, &tls.Config{RootCAs: pool})

	resp, err := client.Get(target.URL + "/api/profile")
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.JSONEq(t, `{"profile":"ok"}`, string(body))

	status := p.Status(10)
	assert.Equal(t, 1, status.Entries)
	require.Len(t, status.Recent, 1)
	assert.True(t, strings.HasPrefix(status.Recent[0].URL, "https://"), "HTTPS 请求应记录完整地址")
	assert.Contains(t, status.Recent[0].URL, "/api/profile")
}

func TestProxyServesCertOverHTTP(t *testing.T) {
	p := newTestProxy(t, nil)
	client := proxyClient(t, p, nil)

	// 挂上代理访问 root.ca（大小写/末尾点号/带端口都要能命中）
	for _, host := range []string{
		"http://root.ca",
		"http://ROOT.ca/download",
		"http://root.ca.:80",
	} {
		resp, err := client.Get(host)
		require.NoError(t, err)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "application/x-x509-ca-cert", resp.Header.Get("Content-Type"))
		assert.Contains(t, resp.Header.Get("Content-Disposition"), `filename="go-stress-record-ca.pem"`)
		assert.Contains(t, string(body), "BEGIN CERTIFICATE")
	}

	// 取证书的请求不进录制列表
	p.SetEnabled(true)
	resp, err := client.Get("http://root.ca")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Zero(t, p.Status(0).Entries)
}

func TestProxyServesCertOverHTTPS(t *testing.T) {
	p := newTestProxy(t, &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}})

	// HTTPS 场景：浏览器还没信任 CA，代理用 CA 给 root.ca 签发站点证书，
	// 解密出的请求命中拦截后直接下发根证书
	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(p.CertPEM()), "录制 CA 应能加入信任池")
	client := proxyClient(t, p, &tls.Config{RootCAs: pool})

	resp, err := client.Get("https://root.ca")
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Contains(t, resp.Header.Get("Content-Type"), "x-x509-ca-cert")
	assert.Contains(t, string(body), "BEGIN CERTIFICATE")

	// 不该把取证书的请求录进去
	p.SetEnabled(true)
	resp, err = client.Get("https://www.root.ca")
	require.NoError(t, err)
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	assert.Zero(t, p.Status(0).Entries)
}

func TestRecordableRequest(t *testing.T) {
	cases := []struct {
		method string
		target string
		want   bool
	}{
		{http.MethodGet, "https://api.example.com/api/users", true},
		{http.MethodPost, "https://api.example.com/api/users", true},
		{http.MethodOptions, "https://api.example.com/api/users", false},
		{http.MethodGet, "https://cdn.example.com/app.js", false},
		{http.MethodGet, "https://cdn.example.com/logo.png", false},
		{http.MethodGet, "http://127.0.0.1:8899/api/v1/record/status", false},
	}

	for _, tc := range cases {
		req, err := http.NewRequest(tc.method, tc.target, nil)
		require.NoError(t, err)
		assert.Equal(t, tc.want, recordableRequest(req, tc.target), "%s %s", tc.method, tc.target)
	}
}

func TestRecordableResponse(t *testing.T) {
	assert.True(t, recordableResponse("application/json; charset=utf-8"))
	assert.True(t, recordableResponse("text/plain"))
	assert.False(t, recordableResponse("image/png"))
	assert.False(t, recordableResponse("text/css"))
	assert.False(t, recordableResponse("text/html"))
}

func TestEntryAtAndDelete(t *testing.T) {
	p := newTestProxy(t, nil)
	p.SetEnabled(true)

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	t.Cleanup(target.Close)

	client := proxyClient(t, p, nil)
	for i := 0; i < 3; i++ {
		resp, err := client.Get(fmt.Sprintf("%s/api/%d", target.URL, i))
		require.NoError(t, err)
		resp.Body.Close()
	}

	status := p.Status(10)
	require.Len(t, status.Recent, 3)
	// recent 按录入顺序排列，seq 全局递增且从 1 开始
	assert.Equal(t, 1, status.Recent[0].Seq)
	assert.Equal(t, 3, status.Recent[2].Seq)

	// 详情带完整报文
	entry, ok := p.EntryAt(2)
	require.True(t, ok)
	assert.Equal(t, "GET", entry.Method)
	assert.Contains(t, entry.URL, "/api/1")
	assert.Contains(t, entry.ResponseBody, `{"ok":true}`)
	assert.NotEmpty(t, entry.RequestHeaders)

	_, ok = p.EntryAt(99)
	assert.False(t, ok)

	// 删除后列表收缩、详情与再次删除都失效，剩余条目 seq 不变
	assert.True(t, p.Delete(2))
	assert.Equal(t, 2, p.Status(10).Entries)
	_, ok = p.EntryAt(2)
	assert.False(t, ok)
	assert.False(t, p.Delete(2))

	status = p.Status(10)
	require.Len(t, status.Recent, 2)
	assert.Equal(t, 1, status.Recent[0].Seq)
	assert.Equal(t, 3, status.Recent[1].Seq)

	// 清空后 seq 重新从 1 开始
	p.Clear()
	resp, err := client.Get(target.URL + "/api/after-clear")
	require.NoError(t, err)
	resp.Body.Close()
	status = p.Status(10)
	require.Len(t, status.Recent, 1)
	assert.Equal(t, 1, status.Recent[0].Seq)
}
