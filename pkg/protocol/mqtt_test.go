/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\protocol\mqtt_test.go
 * @Description: MQTT 协议客户端测试：内嵌 broker 对账发布条数、鉴权、通配符拦截与断线重连
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testBrokerHook 内嵌 broker 的钩子：校验账号并逐条记下收到的发布
type testBrokerHook struct {
	mochi.HookBase
	user, pass string

	mu        sync.Mutex
	published []packets.Packet
	clientIDs map[string]bool
}

func (h *testBrokerHook) ID() string { return "go-stress-test" }

func (h *testBrokerHook) Provides(b byte) bool {
	return bytes.Contains([]byte{mochi.OnConnectAuthenticate, mochi.OnACLCheck, mochi.OnPublished}, []byte{b})
}

func (h *testBrokerHook) OnConnectAuthenticate(cl *mochi.Client, pk packets.Packet) bool {
	ok := string(pk.Connect.Username) == h.user && string(pk.Connect.Password) == h.pass
	if ok {
		h.mu.Lock()
		h.clientIDs[cl.ID] = true
		h.mu.Unlock()
	}
	return ok
}

func (h *testBrokerHook) OnACLCheck(*mochi.Client, string, bool) bool { return true }

func (h *testBrokerHook) OnPublished(_ *mochi.Client, pk packets.Packet) {
	h.mu.Lock()
	h.published = append(h.published, pk)
	h.mu.Unlock()
}

func (h *testBrokerHook) snapshot() []packets.Packet {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]packets.Packet(nil), h.published...)
}

// startTestBroker 在随机端口起一个内嵌 broker，返回地址与钩子
func startTestBroker(t *testing.T) (*mochi.Server, string, *testBrokerHook) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())

	server := mochi.New(&mochi.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	hook := &testBrokerHook{user: "device", pass: "secret", clientIDs: map[string]bool{}}
	require.NoError(t, server.AddHook(hook, nil))
	require.NoError(t, server.AddListener(listeners.NewTCP(listeners.Config{ID: "t", Address: addr})))
	go func() { _ = server.Serve() }()
	t.Cleanup(func() { _ = server.Close() })

	// 等监听真正起来
	require.Eventually(t, func() bool {
		c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err != nil {
			return false
		}
		_ = c.Close()
		return true
	}, 3*time.Second, 20*time.Millisecond)
	return server, "tcp://" + addr, hook
}

func newTestMQTTConfig(broker string, qos int) *config.Config {
	return &config.Config{
		Protocol: ProtocolMQTT,
		Timeout:  3 * time.Second,
		MQTT: &config.MQTTConfig{
			Broker:   broker,
			Username: "device",
			Password: "secret",
			Topic:    "devices/default/telemetry",
			QoS:      qos,
		},
	}
}

// TestMQTTPublishCountsMatchBroker 每种 QoS 发出的条数、topic 与内容都要和 broker 收到的一一对上
func TestMQTTPublishCountsMatchBroker(t *testing.T) {
	_, broker, hook := startTestBroker(t)
	const perQoS = 50
	sent := 0
	var elapsed time.Duration
	for qos := 0; qos <= 2; qos++ {
		client, err := NewMQTTClient(newTestMQTTConfig(broker, qos))
		require.NoError(t, err)
		require.NoError(t, client.Connect(context.Background()))
		for i := 0; i < perQoS; i++ {
			resp, err := client.Send(context.Background(), &Request{Topic: "devices/d1/telemetry", Body: `{"t":1}`})
			require.NoError(t, err)
			assert.Equal(t, 200, resp.StatusCode)
			assert.Equal(t, "PUBLISH", resp.RequestMethod)
			assert.Equal(t, "devices/d1/telemetry", resp.Headers["X-MQTT-Topic"])
			elapsed += resp.Duration
			sent++
		}
		require.NoError(t, client.Close())
	}
	// 单次回环在 Windows 时钟粒度下常计为 0，全部发送的累计耗时必须有值
	assert.Greater(t, elapsed, time.Duration(0))
	// QoS 0 写出即返回，broker 处理略有滞后
	require.Eventually(t, func() bool { return len(hook.snapshot()) == sent }, 3*time.Second, 20*time.Millisecond)
	got := hook.snapshot()
	byQoS := map[byte]int{}
	for _, pk := range got {
		assert.Equal(t, "devices/d1/telemetry", pk.TopicName)
		assert.Equal(t, `{"t":1}`, string(pk.Payload))
		byQoS[pk.FixedHeader.Qos]++
	}
	assert.Equal(t, map[byte]int{0: perQoS, 1: perQoS, 2: perQoS}, byQoS)
}

// TestMQTTDefaultTopic 请求没带 topic 时用 mqtt.topic
func TestMQTTDefaultTopic(t *testing.T) {
	_, broker, hook := startTestBroker(t)
	client, err := NewMQTTClient(newTestMQTTConfig(broker, 1))
	require.NoError(t, err)
	defer client.Close()
	_, err = client.Send(context.Background(), &Request{Body: "x"})
	require.NoError(t, err)
	got := hook.snapshot()
	require.Len(t, got, 1)
	assert.Equal(t, "devices/default/telemetry", got[0].TopicName)
}

// TestMQTTAuthFailureIsCountedPerRequest 建连失败不让 Worker 退出，而是每次发布都记成一条失败
func TestMQTTAuthFailureIsCountedPerRequest(t *testing.T) {
	_, broker, hook := startTestBroker(t)
	cfg := newTestMQTTConfig(broker, 1)
	cfg.MQTT.Password = "wrong"
	client, err := NewMQTTClient(cfg)
	require.NoError(t, err)
	require.NoError(t, client.Connect(context.Background()), "建连失败不能让 Worker 退出")
	for i := 0; i < 3; i++ {
		resp, err := client.Send(context.Background(), &Request{Body: "x"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "连接 MQTT broker 失败")
		assert.Equal(t, 0, resp.StatusCode)
		assert.Equal(t, err, resp.Error)
	}
	assert.Empty(t, hook.snapshot())
}

// TestMQTTRejectsWildcardAndWhitelist 通配符与白名单外的 topic 在发出前拦下
func TestMQTTRejectsWildcardAndWhitelist(t *testing.T) {
	_, broker, hook := startTestBroker(t)
	cfg := newTestMQTTConfig(broker, 0)
	cfg.MQTT.AllowedTopics = []string{"devices/d1/telemetry"}
	client, err := NewMQTTClient(cfg)
	require.NoError(t, err)
	defer client.Close()

	_, err = client.Send(context.Background(), &Request{Topic: "devices/+/telemetry"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "通配符")

	_, err = client.Send(context.Background(), &Request{Topic: "devices/d2/telemetry"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "白名单")

	_, err = client.Send(context.Background(), &Request{Topic: "devices/d1/telemetry"})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(hook.snapshot()) == 1 }, 2*time.Second, 20*time.Millisecond)
}

// TestMQTTReconnectAfterBrokerKick broker 踢掉连接后，下一次发布自动重连并标记出来
func TestMQTTReconnectAfterBrokerKick(t *testing.T) {
	server, broker, hook := startTestBroker(t)
	client, err := NewMQTTClient(newTestMQTTConfig(broker, 1))
	require.NoError(t, err)
	defer client.Close()
	require.NoError(t, client.Connect(context.Background()))
	resp, err := client.Send(context.Background(), &Request{Body: "1"})
	require.NoError(t, err)
	assert.Empty(t, resp.Headers["X-MQTT-Reconnected"])

	id := resp.Headers["X-MQTT-Client-ID"]
	cl, ok := server.Clients.Get(id)
	require.True(t, ok)
	cl.Stop(io.EOF)
	mc := client.(*MQTTClient)
	require.Eventually(t, func() bool {
		mc.mu.Lock()
		defer mc.mu.Unlock()
		return mc.client != nil && !mc.client.IsConnectionOpen()
	}, 3*time.Second, 20*time.Millisecond)

	resp, err = client.Send(context.Background(), &Request{Body: "2"})
	require.NoError(t, err)
	assert.Equal(t, "true", resp.Headers["X-MQTT-Reconnected"])
	require.Eventually(t, func() bool { return len(hook.snapshot()) == 2 }, 2*time.Second, 20*time.Millisecond)
}

// TestMQTTClientIDsUnique 每个客户端一个独立 ID，broker 上同时在线互不顶替
func TestMQTTClientIDsUnique(t *testing.T) {
	_, broker, hook := startTestBroker(t)
	const n = 20
	clients := make([]Client, 0, n)
	for i := 0; i < n; i++ {
		c, err := NewMQTTClient(newTestMQTTConfig(broker, 0))
		require.NoError(t, err)
		require.NoError(t, c.Connect(context.Background()))
		clients = append(clients, c)
	}
	defer func() {
		for _, c := range clients {
			_ = c.Close()
		}
	}()
	hook.mu.Lock()
	defer hook.mu.Unlock()
	assert.Len(t, hook.clientIDs, n)
}

// TestMQTTDryRun dry_run 不连接也不发布
func TestMQTTDryRun(t *testing.T) {
	cfg := newTestMQTTConfig("tcp://127.0.0.1:1", 1)
	cfg.MQTT.DryRun = true
	client, err := NewMQTTClient(cfg)
	require.NoError(t, err)
	require.NoError(t, client.Connect(context.Background()))
	resp, err := client.Send(context.Background(), &Request{Body: "x"})
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
}

func TestMQTTConfigValidate(t *testing.T) {
	cases := []struct {
		name string
		cfg  config.MQTTConfig
		want string
	}{
		{"空 broker", config.MQTTConfig{}, "mqtt.broker 不能为空"},
		{"缺协议头", config.MQTTConfig{Broker: "127.0.0.1:1883"}, "形如"},
		{"错协议头", config.MQTTConfig{Broker: "http://127.0.0.1:1883"}, "协议头"},
		{"QoS 越界", config.MQTTConfig{Broker: "tcp://h:1883", QoS: 3}, "qos"},
		{"默认 topic 带通配符", config.MQTTConfig{Broker: "tcp://h:1883", Topic: "a/#"}, "通配符"},
		{"环境变量地址放行", config.MQTTConfig{Broker: "${MQTT_BROKER}"}, ""},
		{"模板 topic 放行", config.MQTTConfig{Broker: "wss://h/mqtt", Topic: "d/{{.id}}"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.want == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}
