package protocol

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHTTPPhaseTiming 服务端处理时间落在等待首字节，首个请求建连、第二个复用
func TestHTTPPhaseTiming(t *testing.T) {
	const think = 50 * time.Millisecond
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(think)
		fmt.Fprint(w, strings.Repeat("x", 1024))
	}))
	defer srv.Close()

	cfg := &config.Config{
		Timeout: 5 * time.Second,
		HTTP:    &config.HTTPConfig{KeepAlive: true, MaxConnsPerHost: 1},
	}
	client, err := NewHTTPClient(cfg)
	require.NoError(t, err)
	// 信任 httptest 的自签证书
	client.client.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig

	send := func() *types.Response {
		resp, err := client.Send(context.Background(), &types.Request{URL: srv.URL + "/p", Method: http.MethodGet})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		return resp
	}

	first := send()
	ft := first.Timing
	require.True(t, ft.Traced)
	assert.False(t, ft.Reused, "首个请求必须新建连接")
	// 回环建连可能快到两个时间点落在同一刻（Windows 上常见），只要求不为负
	assert.GreaterOrEqual(t, ft.Connect, time.Duration(0))
	assert.Positive(t, ft.TLS, "HTTPS 新建连接要有 TLS 握手耗时")
	assert.GreaterOrEqual(t, ft.Blocked, ft.Connect+ft.TLS, "等连接包含建连与握手")
	assert.GreaterOrEqual(t, ft.Wait, think, "服务端处理时间要落在等待首字节里")
	sum := ft.Blocked + ft.Send + ft.Wait + ft.Receive
	assert.LessOrEqual(t, sum, first.Duration, "各段之和不能超过总耗时")
	assert.Greater(t, sum, first.Duration*9/10, "各段之和应覆盖总耗时的绝大部分")

	second := send().Timing
	require.True(t, second.Traced)
	assert.True(t, second.Reused, "第二个请求应复用连接")
	assert.Zero(t, second.Connect+second.TLS+second.DNS, "复用连接没有握手")
	assert.GreaterOrEqual(t, second.Wait, think)
}

// TestHTTPPhaseTimingFailed 连不上的请求不算采到阶段
func TestHTTPPhaseTimingFailed(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	client, err := NewHTTPClient(&config.Config{Timeout: time.Second, HTTP: &config.HTTPConfig{KeepAlive: true}})
	require.NoError(t, err)
	resp, err := client.Send(context.Background(), &types.Request{URL: url, Method: http.MethodGet})
	require.Error(t, err)
	assert.False(t, resp.Timing.Traced)
}
