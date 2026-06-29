/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 09:19:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 13:56:00
 * @FilePath: \go-stress\pkg\statistics\htmlreport\server_test.go
 * @Description: 实时报告端口冲突与启动生命周期回归测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package htmlreport

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/require"
)

func TestRealtimeServerPortConflict(t *testing.T) {
	// 旧进程继续提供 health 报告，新任务必须同步获知绑定失败
	old := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "health")
	}))
	// 与报告服务使用相同的通配监听地址，避免 IPv4/IPv6 各自绑定导致未发生冲突
	require.NoError(t, old.Listener.Close())
	listener, err := net.Listen("tcp", ":0")
	require.NoError(t, err)
	old.Listener = listener
	old.Start()
	defer old.Close()

	port := old.Listener.Addr().(*net.TCPAddr).Port
	server := NewRealtimeServer(statistics.NewCollector(nil, nil), port, logger.NewEmptyLogger())
	defer server.Stop()
	err = server.Start()
	var listenErr *net.OpError
	require.ErrorAs(t, err, &listenErr)
	require.Equal(t, "listen", listenErr.Op)
	require.ErrorContains(t, err, "advanced.realtime_port")

	resp, err := old.Client().Get("http://localhost:" + strconv.Itoa(port))
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, "health", string(body))
}

// TestReportJSModeInjectsDetailsFlag 检查单机/Slave 与 Master 两种 JS 注入口径
//
// 单机与 Slave 实时服务自带 /api/details，注入 localDetails=true；
// Master 控制台注入 false，聚合视图与节点视图据此区分
func TestReportJSModeInjectsDetailsFlag(t *testing.T) {
	local := RealtimeReportJS()
	require.NotContains(t, local, "LOCAL_DETAILS_PLACEHOLDER")
	require.NotContains(t, local, "IS_REALTIME_PLACEHOLDER")
	require.Contains(t, local, "&& true) || false")

	master := RealtimeReportJSWithStream("/api/v1/stream?scope=report")
	require.NotContains(t, master, "LOCAL_DETAILS_PLACEHOLDER")
	require.Contains(t, master, "&& false) || false")

	static := string(staticReportJS("index.json"))
	require.NotContains(t, static, "LOCAL_DETAILS_PLACEHOLDER")
}

// TestRealtimeServerDetailsWithoutSlaveID 单机实时查询明细不依赖 slave_id
func TestRealtimeServerDetailsWithoutSlaveID(t *testing.T) {
	log := logger.NewEmptyLogger()
	store := storage.NewMemoryStorage("test", log)
	defer store.Close()
	collector := statistics.NewCollector(store, log)
	collector.SetConfig("all", 10, 0)
	collector.Collect(&types.RequestResult{
		Success:    true,
		StatusCode: http.StatusOK,
		Duration:   time.Millisecond,
		Timestamp:  time.Now(),
		Method:     http.MethodGet,
		URL:        "http://example.com/ping",
	})

	server := NewRealtimeServer(collector, 0, log)
	require.NoError(t, server.Start())
	t.Cleanup(func() { require.NoError(t, server.Stop()) })

	resp, err := http.Get(fmt.Sprintf("http://localhost:%d/api/details?status=all&offset=0&limit=20", server.GetPort()))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var payload struct {
		Details       []map[string]any `json:"details"`
		TotalRequests int64            `json:"total_requests"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&payload))
	require.Equal(t, int64(1), payload.TotalRequests)
	require.Len(t, payload.Details, 1)
}

func TestReportDetailTabsCSSHidesInactiveContent(t *testing.T) {
	for _, snippet := range []string{
		".detail-tab-content {\n    display: none;\n}",
		".detail-tab-content.active {\n    display: block;\n}",
	} {
		if !strings.Contains(reportCSS, snippet) {
			t.Fatalf("reportCSS 缺少标签页显隐规则: %q", snippet)
		}
	}
}

func TestRealtimeServerStartAndStop(t *testing.T) {
	log := logger.NewEmptyLogger()
	store := storage.NewMemoryStorage("test", log)
	defer store.Close()
	server := NewRealtimeServer(statistics.NewCollector(store, log), 0, log)
	require.NoError(t, server.Start())
	t.Cleanup(func() { require.NoError(t, server.Stop()) })
	require.Positive(t, server.GetPort())

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://localhost:" + strconv.Itoa(server.GetPort()) + "/api/data")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var data map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&data))
	require.Equal(t, float64(0), data["total_requests"])

	require.NoError(t, server.Stop())
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("localhost", strconv.Itoa(server.GetPort())), time.Second)
	if conn != nil {
		conn.Close()
	}
	require.Error(t, err, "Stop 后应释放监听端口")
}
