/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:22:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 02:22:00
 * @FilePath: \go-stress\bootstrap\probe_test.go
 * @Description: 选主探针端口测试：存活恒 200、就绪随 Leader 身份切换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// freePort 取一个空闲端口，避免与其他用例抢固定端口
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp.StatusCode, string(body)
}

func TestProbeServerDisabledWithoutEnv(t *testing.T) {
	t.Setenv(ProbePortEnv, "")

	var leader atomic.Bool
	probe, err := startProbeServer(&leader, logger.NewEmptyLogger())
	require.NoError(t, err)
	// 未配置端口时不启动服务，Close 对 nil 安全
	assert.Zero(t, probe.Port())
	probe.Close(context.Background())
}

func TestProbeServerLivezAlwaysOK(t *testing.T) {
	port := freePort(t)
	t.Setenv(ProbePortEnv, fmt.Sprintf("%d", port))

	var leader atomic.Bool
	probe, err := startProbeServer(&leader, logger.NewEmptyLogger())
	require.NoError(t, err)
	t.Cleanup(func() { probe.Close(context.Background()) })
	require.Equal(t, port, probe.Port())

	// 备副本阶段：livez 通过（不会被 livenessProbe 杀掉），readyz 未就绪
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	base := "http://" + addr
	waitListening(t, addr)

	status, body := get(t, base+"/livez")
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "ok")

	status, body = get(t, base+"/readyz")
	assert.Equal(t, http.StatusServiceUnavailable, status)
	assert.Contains(t, body, "standby")

	// 当选后 readyz 转 200，livez 不受影响
	leader.Store(true)
	status, body = get(t, base+"/readyz")
	assert.Equal(t, http.StatusOK, status)
	assert.Contains(t, body, "leader")

	// 失去主身份后重新回到 503
	leader.Store(false)
	status, _ = get(t, base+"/readyz")
	assert.Equal(t, http.StatusServiceUnavailable, status)
}

// waitListening 等待端口可连接，避免 Serve 尚未就绪导致的偶发失败
func waitListening(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			conn.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("探针端口未就绪: %s", addr)
}

func TestProbePortFromEnvRejectsInvalid(t *testing.T) {
	cases := map[string]int{
		"":       0,
		"abc":    0,
		"-1":     0,
		"0":      0,
		"70000":  0,
		" 8081 ": 8081,
		"18080":  18080,
	}
	for raw, want := range cases {
		t.Setenv(ProbePortEnv, raw)
		assert.Equal(t, want, probePortFromEnv(), "输入 %q", raw)
	}
}
