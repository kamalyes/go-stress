/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\protocol\kafka_test.go
 * @Description: Kafka 客户端测试：编码、分区键热点倾斜、dry-run 与白名单
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestKafkaConfig(mutate func(*config.KafkaConfig)) *config.Config {
	kc := &config.KafkaConfig{
		Brokers: []string{"127.0.0.1:9092"},
		Topic:   "stream.facts.direct",
		DryRun:  true,
	}
	if mutate != nil {
		mutate(kc)
	}
	return &config.Config{
		Protocol: config.ProtocolKafka,
		Topic:    kc.Topic,
		Key:      kc.Key,
		Kafka:    kc,
	}
}

// TestKafkaRawCodec raw 编码原样返回请求体
func TestKafkaRawCodec(t *testing.T) {
	enc, err := newKafkaCodec(&config.KafkaConfig{})
	require.NoError(t, err)
	out, err := enc.encode([]byte(`{"a":1}`))
	require.NoError(t, err)
	assert.Equal(t, `{"a":1}`, string(out))
}

// TestKafkaProtobufCodec JSON 请求体按 proto 定义编码为 protobuf 二进制
func TestKafkaProtobufCodec(t *testing.T) {
	dir := t.TempDir()
	protoFile := filepath.Join(dir, "demo.proto")
	protoSrc := `syntax = "proto3";
package demo;
message Event {
  string id = 1;
  int32 count = 2;
  message Nested { string name = 1; }
  Nested nested = 3;
}
`
	require.NoError(t, os.WriteFile(protoFile, []byte(protoSrc), 0o600))

	enc, err := newKafkaCodec(&config.KafkaConfig{
		Codec:       config.KafkaCodecProtobuf,
		ProtoFile:   protoFile,
		MessageType: "demo.Event",
	})
	require.NoError(t, err)
	out, err := enc.encode([]byte(`{"id":"abc","count":7,"nested":{"name":"n"}}`))
	require.NoError(t, err)
	assert.NotEmpty(t, out)
	assert.NotContains(t, string(out), `"id"`, "输出应为 protobuf 二进制而不是 JSON 文本")

	// 非法 JSON 应报错
	_, err = enc.encode([]byte(`{`))
	require.Error(t, err)

	// 短名也能找到消息
	_, err = newKafkaCodec(&config.KafkaConfig{
		Codec:       config.KafkaCodecProtobuf,
		ProtoFile:   protoFile,
		MessageType: "Event",
	})
	require.NoError(t, err)

	// 不存在的消息类型应报错
	_, err = newKafkaCodec(&config.KafkaConfig{
		Codec:       config.KafkaCodecProtobuf,
		ProtoFile:   protoFile,
		MessageType: "demo.Missing",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不存在消息")
}

// TestKafkaHotKeySkew 热点倾斜按比例命中热点键并轮转均匀
func TestKafkaHotKeySkew(t *testing.T) {
	hotKeys := []string{"hot-0", "hot-1", "hot-2", "hot-3", "hot-4", "hot-5", "hot-6", "hot-7", "hot-8", "hot-9"}
	client, err := NewKafkaClient(newTestKafkaConfig(func(kc *config.KafkaConfig) {
		kc.HotKeyRatio = 0.2
		kc.HotKeys = hotKeys
	}))
	require.NoError(t, err)
	kc := client.(*KafkaClient)

	hotCounts := map[string]int{}
	const total = 1000
	for i := 0; i < total; i++ {
		key := kc.resolveKey("normal-key")
		if key != "normal-key" {
			hotCounts[key]++
		}
	}
	hotTotal := 0
	for _, count := range hotCounts {
		hotTotal += count
	}
	assert.Equal(t, 200, hotTotal, "20%% 的流量应命中热点键")
	assert.Len(t, hotCounts, len(hotKeys), "10 个热点键都应被命中")
	for key, count := range hotCounts {
		assert.Equal(t, 20, count, "热点键 %s 应均匀分布", key)
	}

	// 平滑性：前 50 条里应命中 10 条热点，而不是扎堆在前 20 条
	client2, err := NewKafkaClient(newTestKafkaConfig(func(kc *config.KafkaConfig) {
		kc.HotKeyRatio = 0.2
		kc.HotKeys = hotKeys
	}))
	require.NoError(t, err)
	kc2 := client2.(*KafkaClient)
	firstHot := 0
	for i := 0; i < 50; i++ {
		if kc2.resolveKey("normal-key") != "normal-key" {
			firstHot++
		}
	}
	assert.Equal(t, 10, firstHot, "热点流量应均匀穿插而不是集中爆发")
}

// TestKafkaResolveKeyFallback 未配置热点时优先渲染后的 key，其次配置默认 key
func TestKafkaResolveKeyFallback(t *testing.T) {
	client, err := NewKafkaClient(newTestKafkaConfig(func(kc *config.KafkaConfig) {
		kc.Key = "default-key"
	}))
	require.NoError(t, err)
	kc := client.(*KafkaClient)
	assert.Equal(t, "rendered-key", kc.resolveKey("rendered-key"))
	assert.Equal(t, "default-key", kc.resolveKey(""))
}

// TestKafkaDryRunSend dry-run 不连 broker，校验 topic 白名单并返回成功响应
func TestKafkaDryRunSend(t *testing.T) {
	client, err := NewKafkaClient(newTestKafkaConfig(func(kc *config.KafkaConfig) {
		kc.AllowedTopics = []string{"stream.facts.direct", "stream.facts.group"}
	}))
	require.NoError(t, err)
	kc := client.(*KafkaClient)

	resp, err := kc.Send(context.Background(), &types.Request{
		Topic:   "stream.facts.group",
		Key:     "acct|chat",
		Body:    `{"id":"1"}`,
		Headers: map[string]string{"X-Trace": "t1"},
	})
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, "kafka://stream.facts.group", resp.RequestURL)
	assert.Equal(t, "PRODUCE", resp.RequestMethod)
	assert.Equal(t, "stream.facts.group", resp.Headers["X-Kafka-Topic"])
	assert.Equal(t, "t1", resp.Headers["X-Trace"])

	// 白名单外 topic 必须拒绝
	_, err = kc.Send(context.Background(), &types.Request{Topic: "stream.facts.history", Body: "x"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "白名单")

	// 未指定 topic 时退回 kafka.topic
	resp, err = kc.Send(context.Background(), &types.Request{Body: "x"})
	require.NoError(t, err)
	assert.Equal(t, "stream.facts.direct", resp.Headers["X-Kafka-Topic"])
}

// TestKafkaSendMissingTopic 没有 topic 也没有默认值时直接报错
func TestKafkaSendMissingTopic(t *testing.T) {
	client, err := NewKafkaClient(newTestKafkaConfig(func(kc *config.KafkaConfig) {
		kc.Topic = ""
	}))
	require.NoError(t, err)
	_, err = client.Send(context.Background(), &types.Request{Body: "x"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "topic 不能为空")
}

// TestKafkaEnvExpansion broker / SASL 凭据支持 ${ENV} 占位，缺失环境变量时明确报错
func TestKafkaEnvExpansion(t *testing.T) {
	t.Setenv("TEST_KAFKA_BROKER", "10.0.0.1:9092")
	t.Setenv("TEST_KAFKA_USER", "u1")
	t.Setenv("TEST_KAFKA_PASS", "p1")

	brokers, err := expandKafkaBrokers([]string{"${TEST_KAFKA_BROKER}"})
	require.NoError(t, err)
	assert.Equal(t, []string{"10.0.0.1:9092"}, brokers)

	brokers, err = expandKafkaBrokers([]string{"10.0.0.1:9092, 10.0.0.2:9092"})
	require.NoError(t, err)
	assert.Equal(t, []string{"10.0.0.1:9092", "10.0.0.2:9092"}, brokers)

	_, err = expandKafkaBrokers([]string{"${TEST_KAFKA_MISSING_BROKER}"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "kafka.brokers")

	assert.Equal(t, "43.106.106.251:19092", kafkaDialTarget(
		"kafka-0.kafka.component.svc.cluster.local:9092",
		map[string]string{"kafka-0.kafka.component.svc.cluster.local": "43.106.106.251:19092"},
	))
	assert.Equal(t, "10.0.0.1:9092", kafkaDialTarget("10.0.0.1:9092", nil))

	mechanism, err := kafkaSASLMechanism(&config.KafkaConfig{
		SASLMechanism: config.KafkaSASLPlain,
		Username:      "${TEST_KAFKA_USER}",
		Password:      "${TEST_KAFKA_PASS}",
	})
	require.NoError(t, err)
	require.NotNil(t, mechanism)
	_, payload, err := mechanism.Authenticate(context.Background(), "")
	require.NoError(t, err)
	assert.Equal(t, "\x00u1\x00p1", string(payload))

	_, err = kafkaSASLMechanism(&config.KafkaConfig{
		SASLMechanism: config.KafkaSASLPlain,
		Username:      "${TEST_KAFKA_MISSING_USER}",
		Password:      "p1",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "kafka.username")
}

// TestKafkaClientOptions 各配置项能正确构造 franz-go 选项，不连接 broker
func TestKafkaClientOptions(t *testing.T) {
	cfg := newTestKafkaConfig(func(kc *config.KafkaConfig) {
		kc.Compression = config.KafkaCompressionZstd
		kc.Acks = config.KafkaAckAll
		kc.Partitioner = config.KafkaPartitionerRoundRobin
		kc.Linger = time.Millisecond
		kc.BatchBytes = 1024
		kc.MaxBufferedRecords = 100
		kc.ClientID = "test-client"
	})
	client, err := newKgoClient(cfg)
	require.NoError(t, err)
	require.NotNil(t, client)
	client.Close()
}
