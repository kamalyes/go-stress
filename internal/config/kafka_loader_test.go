/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\config\kafka_loader_test.go
 * @Description: Kafka 协议配置加载测试：topic 继承、变量字段与断言清理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestKafkaLoaderSingleAPI 单接口模式：kafka.topic / kafka.key 落到公共字段并清理默认状态码断言
func TestKafkaLoaderSingleAPI(t *testing.T) {
	yaml := `
protocol: kafka
concurrency: 10
duration: 30s
kafka:
  brokers: ["127.0.0.1:9092"]
  topic: stream.facts.direct
  key: "{{.account_id}}|{{.chat_ref}}"
  compression: snappy
body: |
  {"hello": "world"}
`
	cfg, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.NoError(t, err)
	assert.Equal(t, ProtocolKafka, cfg.Protocol)
	assert.Equal(t, "stream.facts.direct", cfg.Topic, "kafka.topic 应落到顶层 topic")
	assert.Equal(t, "{{.account_id}}|{{.chat_ref}}", cfg.Key, "kafka.key 应落到顶层 key")
	assert.Nil(t, cfg.Verify, "Kafka 没有 HTTP 状态码，默认 STATUS_CODE 断言应被清掉")
	require.NotNil(t, cfg.Kafka)
	assert.Equal(t, []string{"127.0.0.1:9092"}, cfg.Kafka.Brokers)
}

// TestKafkaLoaderMultiAPI 多接口模式：未写 topic 的 API 继承公共 topic / key，并允许各自覆盖
func TestKafkaLoaderMultiAPI(t *testing.T) {
	yaml := `
protocol: kafka
concurrency: 10
duration: 10s
topic: stream.facts.direct
key: "{{.chat_ref}}"
kafka:
  brokers: ["127.0.0.1:9092"]
apis:
  - name: direct
    body: '{"a":1}'
  - name: group
    topic: stream.facts.group
    key: "group|{{.chat_ref}}"
    body: '{"b":2}'
`
	cfg, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.NoError(t, err)
	require.Len(t, cfg.APIs, 2)
	assert.Equal(t, "stream.facts.direct", cfg.APIs[0].Topic)
	assert.Equal(t, "{{.chat_ref}}", cfg.APIs[0].Key)
	assert.Equal(t, "stream.facts.group", cfg.APIs[1].Topic)
	assert.Equal(t, "group|{{.chat_ref}}", cfg.APIs[1].Key)
}

// TestKafkaLoaderRequiresTopic Kafka 协议缺少 topic 时启动即报错
func TestKafkaLoaderRequiresTopic(t *testing.T) {
	yaml := `
protocol: kafka
concurrency: 1
requests: 1
kafka:
  brokers: ["127.0.0.1:9092"]
`
	_, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "topic")
}

// TestKafkaLoaderRequiresBrokers Kafka 协议缺少 brokers 时启动即报错
func TestKafkaLoaderRequiresBrokers(t *testing.T) {
	yaml := `
protocol: kafka
concurrency: 1
requests: 1
topic: stream.facts.direct
kafka: {}
`
	_, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "kafka.brokers")
}

// TestKafkaLoaderRejectsUnknownField 仍然拒绝未知字段，避免写错键静默失效
func TestKafkaLoaderRejectsUnknownField(t *testing.T) {
	yaml := `
protocol: kafka
concurrency: 1
requests: 1
topic: stream.facts.direct
kafka:
  brokers: ["127.0.0.1:9092"]
  unknown_option: true
`
	_, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown_option")
}
