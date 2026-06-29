/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\config\kafka_test.go
 * @Description: Kafka 协议配置校验与默认值测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func boolPtr(v bool) *bool { return &v }

// TestKafkaConfigValidate 覆盖各字段的合法与非法组合
func TestKafkaConfigValidate(t *testing.T) {
	base := func() *KafkaConfig {
		return &KafkaConfig{Brokers: []string{"127.0.0.1:9092"}}
	}

	require.NoError(t, base().Validate(), "最小合法配置应通过")

	cases := []struct {
		name    string
		mutate  func(*KafkaConfig)
		wantErr string
	}{
		{"brokers 为空", func(c *KafkaConfig) { c.Brokers = nil }, "kafka.brokers 不能为空"},
		{"broker 为空白", func(c *KafkaConfig) { c.Brokers = []string{" "} }, "kafka.brokers[0] 不能为空"},
		{"codec 非法", func(c *KafkaConfig) { c.Codec = "avro" }, "kafka.codec 仅支持"},
		{"protobuf 缺 proto_file", func(c *KafkaConfig) { c.Codec = KafkaCodecProtobuf; c.MessageType = "Demo" }, "kafka.proto_file"},
		{"protobuf 缺 message_type", func(c *KafkaConfig) { c.Codec = KafkaCodecProtobuf; c.ProtoFile = "demo.proto" }, "kafka.message_type"},
		{"compression 非法", func(c *KafkaConfig) { c.Compression = "brotli" }, "kafka.compression 仅支持"},
		{"acks 非法", func(c *KafkaConfig) { c.Acks = "quorum" }, "kafka.acks 仅支持"},
		{"幂等与 acks 冲突", func(c *KafkaConfig) { c.Acks = KafkaAckLeader }, "kafka.idempotent=true 需要 acks=all"},
		{"partitioner 非法", func(c *KafkaConfig) { c.Partitioner = "random" }, "kafka.partitioner 仅支持"},
		{"sasl 机制非法", func(c *KafkaConfig) { c.SASLMechanism = "gssapi"; c.Username = "u" }, "kafka.sasl_mechanism 仅支持"},
		{"sasl 缺用户名", func(c *KafkaConfig) { c.SASLMechanism = KafkaSASLPlain }, "kafka.username"},
		{"热点比例越界", func(c *KafkaConfig) { c.HotKeyRatio = 1.5; c.HotKeys = []string{"k"} }, "kafka.hot_key_ratio"},
		{"热点比例无热点键", func(c *KafkaConfig) { c.HotKeyRatio = 0.2 }, "kafka.hot_keys"},
		{"热点键无比例", func(c *KafkaConfig) { c.HotKeys = []string{"k"} }, "hot_key_ratio 为 0"},
		{"热点键为空串", func(c *KafkaConfig) { c.HotKeyRatio = 0.2; c.HotKeys = []string{" "} }, "kafka.hot_keys[0] 不能为空"},
		{"linger 为负", func(c *KafkaConfig) { c.Linger = -time.Second }, "kafka.linger"},
		{"batch_bytes 为负", func(c *KafkaConfig) { c.BatchBytes = -1 }, "kafka.batch_bytes"},
		{"max_buffered_records 为负", func(c *KafkaConfig) { c.MaxBufferedRecords = -1 }, "kafka.max_buffered_records"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base()
			tc.mutate(cfg)
			err := cfg.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}

	t.Run("关闭幂等后允许 leader", func(t *testing.T) {
		cfg := base()
		cfg.Acks = KafkaAckLeader
		cfg.Idempotent = boolPtr(false)
		require.NoError(t, cfg.Validate())
	})
	t.Run("完整合法配置", func(t *testing.T) {
		cfg := &KafkaConfig{
			Brokers:            []string{"kafka-1:9092"},
			ClientID:           "stress",
			SASLMechanism:      KafkaSASLScramSHA512,
			Username:           "user",
			Password:           "pass",
			Codec:              KafkaCodecProtobuf,
			ProtoFile:          "demo.proto",
			MessageType:        "demo.Event",
			Compression:        KafkaCompressionZstd,
			Acks:               KafkaAckAll,
			Linger:             5 * time.Millisecond,
			BatchBytes:         1 << 20,
			MaxBufferedRecords: 10000,
			Partitioner:        KafkaPartitionerHash,
			HotKeyRatio:        0.2,
			HotKeys:            []string{"hot-1", "hot-2"},
			AllowedTopics:      []string{"stream.facts.direct"},
		}
		require.NoError(t, cfg.Validate())
	})
}

// TestKafkaConfigDefaults 未配置时各归一化取值
func TestKafkaConfigDefaults(t *testing.T) {
	var nilCfg *KafkaConfig
	assert.Equal(t, KafkaCodecRaw, nilCfg.EffectiveCodec())
	assert.Equal(t, KafkaAckAll, nilCfg.EffectiveAcks())
	assert.Equal(t, KafkaCompressionNone, nilCfg.EffectiveCompression())
	assert.Equal(t, KafkaPartitionerHash, nilCfg.EffectivePartitioner())
	assert.True(t, nilCfg.IdempotentEnabled())
	assert.True(t, nilCfg.TopicAllowed("anything"))

	cfg := &KafkaConfig{
		Codec:       KafkaCodecJSON,
		Acks:        KafkaAckNone,
		Compression: KafkaCompressionSnappy,
		Partitioner: KafkaPartitionerRoundRobin,
		Idempotent:  boolPtr(false),
	}
	assert.Equal(t, KafkaCodecRaw, cfg.EffectiveCodec(), "json 是 raw 的别名")
	assert.Equal(t, KafkaAckNone, cfg.EffectiveAcks())
	assert.Equal(t, KafkaCompressionSnappy, cfg.EffectiveCompression())
	assert.Equal(t, KafkaPartitionerRoundRobin, cfg.EffectivePartitioner())
	assert.False(t, cfg.IdempotentEnabled())
}

// TestKafkaConfigTopicAllowed 白名单为空放行全部，非空时只放行列出的 topic
func TestKafkaConfigTopicAllowed(t *testing.T) {
	cfg := &KafkaConfig{AllowedTopics: []string{"stream.facts.direct", "stream.facts.group"}}
	assert.True(t, cfg.TopicAllowed("stream.facts.direct"))
	assert.True(t, cfg.TopicAllowed("stream.facts.group"))
	assert.False(t, cfg.TopicAllowed("stream.facts.history"))
}
