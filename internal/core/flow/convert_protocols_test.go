/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\flow\convert_protocols_test.go
 * @Description: 测试 convert_protocols.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sampleTLS() *config.TLSConfig {
	return &config.TLSConfig{Enabled: true, CertFile: "c.pem", KeyFile: "c.key", CAFile: "ca.pem", InsecureSkipVerify: true}
}

// TestProtocolConfigsRoundTrip 各协议配置 config → proto → config 往返一致，nil 保持 nil
func TestProtocolConfigsRoundTrip(t *testing.T) {
	idempotent := false
	grpcIn := &config.GRPCConfig{UseReflection: true, Service: "pkg.Svc", Method: "Call", ProtoFile: "a.proto",
		Metadata: map[string]string{"auth": "x"}, TLS: sampleTLS(), Codec: "binary",
		Stream: &config.GRPCStreamConfig{Messages: 10, Interval: 50 * time.Millisecond}}
	wsIn := &config.WebSocketConfig{PingInterval: 10 * time.Second, PingTimeout: 3 * time.Second}
	kafkaIn := &config.KafkaConfig{Brokers: []string{"b1:9092", "b2:9092"}, DialHosts: map[string]string{"b1": "10.0.0.1"},
		ClientID: "cli", TLS: sampleTLS(), SASLMechanism: "PLAIN", Username: "u", Password: "p", Topic: "orders",
		Key: "{{.id}}", Codec: "proto", ProtoFile: "m.proto", MessageType: "pkg.Msg", Compression: "zstd", Acks: "all",
		Idempotent: &idempotent, Linger: 5 * time.Millisecond, BatchBytes: 1 << 20, MaxBufferedRecords: 1000,
		Partitioner: "hash", HotKeyRatio: 0.2, HotKeys: []string{"h1"}, AllowedTopics: []string{"orders"}, DryRun: true}
	redisIn := &config.RedisConfig{Addr: "127.0.0.1:6379", Username: "u", Password: "p", DB: 2, ClientName: "stress",
		TLS: sampleTLS(), PoolSize: 20, MinIdleConns: 2, DialTimeout: time.Second, ReadTimeout: 2 * time.Second,
		WriteTimeout: 3 * time.Second, MaxRetries: 4, DryRun: true}
	mqttIn := &config.MQTTConfig{Broker: "tcp://b:1883", ClientIDPrefix: "dev-", Username: "u", Password: "p", Topic: "t/1",
		QoS: 1, Retain: true, PersistentSession: true, KeepAlive: 30 * time.Second, ConnectTimeout: 5 * time.Second,
		TLS: sampleTLS(), AllowedTopics: []string{"t/#"}, DryRun: true}
	socketIn := &config.SocketConfig{Encoding: "hex", Delimiter: "\n", LengthPrefix: 4, ReadBytes: 128, NoResponse: true,
		ShortConnection: true, ConnectTimeout: time.Second, MaxResponseSize: 4096, TLS: sampleTLS()}

	assert.Equal(t, grpcIn, grpcToConfig(grpcFromConfig(grpcIn)))
	assert.Equal(t, wsIn, wsToConfig(wsFromConfig(wsIn)))
	assert.Equal(t, kafkaIn, kafkaToConfig(kafkaFromConfig(kafkaIn)))
	assert.Equal(t, redisIn, redisToConfig(redisFromConfig(redisIn)))
	assert.Equal(t, mqttIn, mqttToConfig(mqttFromConfig(mqttIn)))
	assert.Equal(t, socketIn, socketToConfig(socketFromConfig(socketIn)))

	assert.Nil(t, grpcFromConfig(nil))
	assert.Nil(t, grpcToConfig(nil))
	assert.Nil(t, wsFromConfig(nil))
	assert.Nil(t, wsToConfig(nil))
	assert.Nil(t, kafkaFromConfig(nil))
	assert.Nil(t, kafkaToConfig(nil))
	assert.Nil(t, redisFromConfig(nil))
	assert.Nil(t, redisToConfig(nil))
	assert.Nil(t, mqttFromConfig(nil))
	assert.Nil(t, mqttToConfig(nil))
	assert.Nil(t, socketFromConfig(nil))
	assert.Nil(t, socketToConfig(nil))
}

// TestKafkaIdempotentPresence 未设置幂等保持 nil，显式 false 不丢
func TestKafkaIdempotentPresence(t *testing.T) {
	assert.Nil(t, kafkaToConfig(kafkaFromConfig(&config.KafkaConfig{Topic: "t"})).Idempotent)
	off := false
	pb := kafkaFromConfig(&config.KafkaConfig{Idempotent: &off})
	require.NotNil(t, pb.Idempotent)
	assert.False(t, *pb.Idempotent)
}

// TestHTTPConfigPresence keepalive / follow_redirects 仅在 YAML 显式写出时落到 proto
func TestHTTPConfigPresence(t *testing.T) {
	in := &config.HTTPConfig{HTTP2: true, KeepAlive: false, FollowRedirects: true, MaxConnsPerHost: 10,
		MaxIdleConns: 20, IdleConnTimeout: 90 * time.Second, TLS: sampleTLS()}

	none := httpFromConfig(in, parsePresence{})
	assert.Nil(t, none.Keepalive)
	assert.Nil(t, none.FollowRedirects)
	assert.Equal(t, int32(10), none.GetMaxConnsPerHost())

	both := httpFromConfig(in, parsePresence{httpKeepAlive: true, httpFollowRedirects: true})
	require.NotNil(t, both.Keepalive)
	require.NotNil(t, both.FollowRedirects)
	assert.False(t, *both.Keepalive)
	assert.True(t, *both.FollowRedirects)
	assert.Equal(t, in, httpToConfig(both))

	assert.Nil(t, httpFromConfig(nil, parsePresence{httpKeepAlive: true}))
	assert.Nil(t, httpToConfig(nil))
}

// TestSmallProtocolConfigsNil 子配置的 nil 处理
func TestSmallProtocolConfigsNil(t *testing.T) {
	assert.Nil(t, httpCacheFromConfig(nil))
	assert.Nil(t, httpCacheToConfig(nil))
	assert.Nil(t, networkFromConfig(nil))
	assert.Nil(t, networkToConfig(nil))
	assert.Nil(t, tlsFromConfig(nil))
	assert.Nil(t, tlsToConfig(nil))
	assert.Nil(t, grpcStreamFromConfig(nil))
	assert.Nil(t, grpcStreamToConfig(nil))

	stream := &config.GRPCStreamConfig{Messages: 3}
	pb := grpcStreamFromConfig(stream)
	assert.Nil(t, pb.GetInterval(), "零间隔不写出")
	assert.Equal(t, stream, grpcStreamToConfig(pb))
	assert.Equal(t, sampleTLS(), tlsToConfig(tlsFromConfig(sampleTLS())))
}

// TestProtocolSliceIsolation 往返后切片与 map 是副本，不与入参共享
func TestProtocolSliceIsolation(t *testing.T) {
	in := &config.KafkaConfig{Brokers: []string{"a"}, DialHosts: map[string]string{"a": "1"}}
	out := kafkaToConfig(kafkaFromConfig(in))
	out.Brokers[0] = "changed"
	out.DialHosts["a"] = "changed"
	assert.Equal(t, "a", in.Brokers[0])
	assert.Equal(t, "1", in.DialHosts["a"])

	n := &config.NetworkConfig{SourceIPs: []string{"10.0.0.1"}}
	pb := networkFromConfig(n)
	pb.SourceIps[0] = "changed"
	assert.Equal(t, "10.0.0.1", n.SourceIPs[0])
}
