/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\executor\session_protocol_test.go
 * @Description: 会话型协议整条链路对账：MQTT 报告条数与 broker 实收一致、WebSocket 每个并发一条连接
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// topicCounter 按 topic 计 broker 实收条数，同时记下同时在线的客户端
type topicCounter struct {
	mochi.HookBase
	mu      sync.Mutex
	topics  map[string]int
	clients map[string]bool
}

func (h *topicCounter) ID() string { return "count" }

func (h *topicCounter) Provides(b byte) bool {
	return bytes.Contains([]byte{mochi.OnConnectAuthenticate, mochi.OnACLCheck, mochi.OnPublished}, []byte{b})
}

func (h *topicCounter) OnConnectAuthenticate(cl *mochi.Client, _ packets.Packet) bool {
	h.mu.Lock()
	h.clients[cl.ID] = true
	h.mu.Unlock()
	return true
}

func (h *topicCounter) OnACLCheck(*mochi.Client, string, bool) bool { return true }

func (h *topicCounter) OnPublished(_ *mochi.Client, pk packets.Packet) {
	h.mu.Lock()
	h.topics[pk.TopicName]++
	h.mu.Unlock()
}

func (h *topicCounter) total() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, c := range h.topics {
		n += c
	}
	return n
}

// TestRunTaskMQTTCountsMatchBroker 报告里的请求数、每个接口的成功数要与 broker 每个 topic 实收条数一致
func TestRunTaskMQTTCountsMatchBroker(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	server := mochi.New(&mochi.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	hook := &topicCounter{topics: map[string]int{}, clients: map[string]bool{}}
	require.NoError(t, server.AddHook(hook, nil))
	require.NoError(t, server.AddListener(listeners.NewTCP(listeners.Config{ID: "t", Address: addr})))
	go func() { _ = server.Serve() }()
	defer server.Close()
	require.Eventually(t, func() bool {
		c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = c.Close()
		}
		return err == nil
	}, 3*time.Second, 20*time.Millisecond)

	const concurrency, perWorker = 8, 30
	yaml := fmt.Sprintf(`
protocol: mqtt
concurrency: %d
requests: %d
timeout: 5s
mqtt:
  broker: tcp://%s
  qos: 1
apis:
  - name: telemetry
    topic: devices/telemetry
    body: '{"temp":21.5}'
  - name: event
    topic: devices/event
    body: '{"door":"open"}'
`, concurrency, perWorker, addr)

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc: func() *config.Config {
			cfg, err := config.NewLoader().LoadFromBytes([]byte(yaml), "yaml")
			require.NoError(t, err)
			cfg.Advanced.DisableRealtime = true
			return cfg
		},
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)
	r := result.Report

	require.Eventually(t, func() bool { return hook.total() == int(r.SuccessRequests) }, 3*time.Second, 20*time.Millisecond)
	assert.Equal(t, uint64(concurrency*perWorker), r.TotalRequests, "每个并发用户发 %d 条", perWorker)
	assert.Equal(t, r.TotalRequests, r.SuccessRequests)
	assert.Zero(t, r.FailedRequests)

	hook.mu.Lock()
	defer hook.mu.Unlock()
	assert.Len(t, hook.clients, concurrency, "并发数就是在线连接数")
	byName := map[string]uint64{}
	for _, api := range r.APIStats {
		byName[api.Name] = api.Success
	}
	assert.Equal(t, uint64(hook.topics["devices/telemetry"]), byName["telemetry"])
	assert.Equal(t, uint64(hook.topics["devices/event"]), byName["event"])
	assert.Equal(t, concurrency*perWorker, hook.topics["devices/telemetry"]+hook.topics["devices/event"])
}

// TestRunTaskWebSocketPerWorkerConnection WebSocket 每个并发用户走自己的连接
//
// 回归用：此前所有 Worker 的消息都由执行器里同一个客户端发出，它的 Send 全程持锁，
// N 个并发被串行在一条连接上，服务端只看到 1 个活跃会话，另外 N 条连接建好后一直闲着
func TestRunTaskWebSocketPerWorkerConnection(t *testing.T) {
	var mu sync.Mutex
	perConn := map[int]int{}
	connSeq := 0
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		mu.Lock()
		connSeq++
		id := connSeq
		mu.Unlock()
		for {
			mt, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			mu.Lock()
			perConn[id]++
			mu.Unlock()
			if conn.WriteMessage(mt, msg) != nil {
				return
			}
		}
	}))
	defer srv.Close()

	const concurrency, perWorker = 6, 10
	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc: func() *config.Config {
			cfg := config.DefaultConfig()
			cfg.Protocol = config.ProtocolWebSocket
			cfg.URL = "ws" + strings.TrimPrefix(srv.URL, "http")
			cfg.Body = "ping"
			cfg.Concurrency = concurrency
			cfg.Requests = perWorker
			cfg.Timeout = 3 * time.Second
			cfg.WebSocket = &config.WebSocketConfig{}
			cfg.Verify = nil
			cfg.Advanced.DisableRealtime = true
			return cfg
		},
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)
	assert.Equal(t, uint64(concurrency*perWorker), result.Report.SuccessRequests)

	mu.Lock()
	defer mu.Unlock()
	assert.Len(t, perConn, concurrency, "每个并发用户一条有消息往来的连接")
	for id, n := range perConn {
		assert.Equal(t, perWorker, n, "连接 %d 收到的消息数", id)
	}
}
