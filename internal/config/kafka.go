/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\config\kafka.go
 * @Description: Kafka 协议配置（生产者灌压）：连接、消息编码、分区键与热点倾斜、安全护栏
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"strings"
	"time"
)

// Kafka 消息编码方式
const (
	KafkaCodecRaw      = "raw"      // 原样发送请求体字节（JSON / 文本 / 已编码内容）
	KafkaCodecJSON     = "json"     // raw 的别名，语义上强调请求体是 JSON 文本
	KafkaCodecProtobuf = "protobuf" // 请求体按 protojson 解析，再序列化为 protobuf 二进制
)

// Kafka 写入确认级别
const (
	KafkaAckAll    = "all"    // 全部 ISR 确认（默认，最安全）
	KafkaAckLeader = "leader" // leader 确认
	KafkaAckNone   = "none"   // 不等确认，最高吞吐但可能丢消息
)

// Kafka 压缩算法
const (
	KafkaCompressionNone   = "none"
	KafkaCompressionGzip   = "gzip"
	KafkaCompressionSnappy = "snappy"
	KafkaCompressionLz4    = "lz4"
	KafkaCompressionZstd   = "zstd"
)

// Kafka 分区器
const (
	KafkaPartitionerHash        = "hash"        // 按 key 哈希（默认，同 key 稳定落同一分区）
	KafkaPartitionerRoundRobin  = "round_robin" // 轮询，忽略 key
	KafkaPartitionerLeastBackup = "least_bytes" // 优先写积压最少的分区
)

// Kafka 认证机制
const (
	KafkaSASLPlain       = "plain"
	KafkaSASLScramSHA256 = "scram-sha-256"
	KafkaSASLScramSHA512 = "scram-sha-512"
)

// KafkaConfig Kafka 协议（生产者灌压）配置
//
// 协议定位：把每条请求渲染后的 body 作为消息值、key 作为分区键发送到 topic，
// 与 HTTP/gRPC 共用并发、阶段限流、CSV 参数化、断言与报告能力。
type KafkaConfig struct {
	Brokers       []string          `json:"brokers" yaml:"brokers"`                                   // broker 列表，如 ["kafka-1:9092"]，支持 ${ENV} 与逗号分隔
	DialHosts     map[string]string `json:"dial_hosts,omitempty" yaml:"dial_hosts,omitempty"`         // advertised 地址 → 实际 dial 地址，用于 port-forward/隧道访问集群内 Kafka
	ClientID      string            `json:"client_id,omitempty" yaml:"client_id,omitempty"`           // 客户端标识
	TLS           *TLSConfig        `json:"tls,omitempty" yaml:"tls,omitempty"`                       // TLS 连接配置
	SASLMechanism string            `json:"sasl_mechanism,omitempty" yaml:"sasl_mechanism,omitempty"` // plain | scram-sha-256 | scram-sha-512
	Username      string            `json:"username,omitempty" yaml:"username,omitempty"`             // SASL 用户名
	Password      string            `json:"password,omitempty" yaml:"password,omitempty"`             // SASL 密码

	// Topic 默认目标 topic（单接口模式可只写这里，apis[].topic 优先）
	Topic string `json:"topic,omitempty" yaml:"topic,omitempty"`
	// Key 默认分区键模板（支持 {{.变量}} / {{函数}}；apis[].key 优先）
	Key string `json:"key,omitempty" yaml:"key,omitempty"`

	// Codec 消息编码：raw（默认）/ json（raw 别名）/ protobuf（JSON 请求体转 protobuf 二进制）
	Codec string `json:"codec,omitempty" yaml:"codec,omitempty"`
	// ProtoFile / MessageType codec=protobuf 时指定消息定义（消息名支持全名或短名）
	ProtoFile   string `json:"proto_file,omitempty" yaml:"proto_file,omitempty"`
	MessageType string `json:"message_type,omitempty" yaml:"message_type,omitempty"`

	// Compression 压缩算法：none（默认）/ gzip / snappy / lz4 / zstd
	Compression string `json:"compression,omitempty" yaml:"compression,omitempty"`
	// Acks 写入确认：all（默认）/ leader / none
	Acks string `json:"acks,omitempty" yaml:"acks,omitempty"`
	// Idempotent 幂等生产者，默认开启；acks 非 all 时必须关闭
	Idempotent *bool `json:"idempotent,omitempty" yaml:"idempotent,omitempty"`
	// Linger 攒批等待时间，0 表示不等待
	Linger time.Duration `json:"linger,omitempty" yaml:"linger,omitempty"`
	// BatchBytes 单批消息字节上限，0 取客户端默认值
	BatchBytes int32 `json:"batch_bytes,omitempty" yaml:"batch_bytes,omitempty"`
	// MaxBufferedRecords 在途未确认消息上限，0 取客户端默认值
	MaxBufferedRecords int `json:"max_buffered_records,omitempty" yaml:"max_buffered_records,omitempty"`
	// Partitioner 分区器：hash（默认）/ round_robin / least_bytes
	Partitioner string `json:"partitioner,omitempty" yaml:"partitioner,omitempty"`

	// HotKeyRatio 热点倾斜比例（0-1）：按该比例把消息打到 HotKeys，制造单分区/单会话热点
	HotKeyRatio float64 `json:"hot_key_ratio,omitempty" yaml:"hot_key_ratio,omitempty"`
	// HotKeys 热点分区键集合（如 10 个热点单聊/大群的会话键），按轮转均匀命中
	HotKeys []string `json:"hot_keys,omitempty" yaml:"hot_keys,omitempty"`

	// AllowedTopics 非空时只允许发往这些 topic，防止误灌生产 topic
	AllowedTopics []string `json:"allowed_topics,omitempty" yaml:"allowed_topics,omitempty"`
	// DryRun 只做编码与参数校验，不真正连接与发送
	DryRun bool `json:"dry_run,omitempty" yaml:"dry_run,omitempty"`
}

// EffectiveCodec 归一化消息编码方式，留空按 raw 处理
func (c *KafkaConfig) EffectiveCodec() string {
	if c == nil {
		return KafkaCodecRaw
	}
	switch strings.ToLower(strings.TrimSpace(c.Codec)) {
	case KafkaCodecProtobuf:
		return KafkaCodecProtobuf
	default:
		return KafkaCodecRaw
	}
}

// EffectiveAcks 归一化确认级别，留空按 all 处理
func (c *KafkaConfig) EffectiveAcks() string {
	if c == nil {
		return KafkaAckAll
	}
	switch strings.ToLower(strings.TrimSpace(c.Acks)) {
	case KafkaAckLeader:
		return KafkaAckLeader
	case KafkaAckNone:
		return KafkaAckNone
	default:
		return KafkaAckAll
	}
}

// EffectiveCompression 归一化压缩算法，留空按 none 处理
func (c *KafkaConfig) EffectiveCompression() string {
	if c == nil {
		return KafkaCompressionNone
	}
	switch strings.ToLower(strings.TrimSpace(c.Compression)) {
	case KafkaCompressionGzip:
		return KafkaCompressionGzip
	case KafkaCompressionSnappy:
		return KafkaCompressionSnappy
	case KafkaCompressionLz4:
		return KafkaCompressionLz4
	case KafkaCompressionZstd:
		return KafkaCompressionZstd
	default:
		return KafkaCompressionNone
	}
}

// EffectivePartitioner 归一化分区器，留空按 hash 处理
func (c *KafkaConfig) EffectivePartitioner() string {
	if c == nil {
		return KafkaPartitionerHash
	}
	switch strings.ToLower(strings.TrimSpace(c.Partitioner)) {
	case KafkaPartitionerRoundRobin:
		return KafkaPartitionerRoundRobin
	case KafkaPartitionerLeastBackup:
		return KafkaPartitionerLeastBackup
	default:
		return KafkaPartitionerHash
	}
}

// IdempotentEnabled 是否启用幂等生产者，未配置时默认开启
func (c *KafkaConfig) IdempotentEnabled() bool {
	return c == nil || c.Idempotent == nil || *c.Idempotent
}

// TopicAllowed 判断 topic 是否在白名单内；未配置白名单时全部放行
func (c *KafkaConfig) TopicAllowed(topic string) bool {
	if c == nil || len(c.AllowedTopics) == 0 {
		return true
	}
	for _, item := range c.AllowedTopics {
		if strings.TrimSpace(item) == topic {
			return true
		}
	}
	return false
}

// Validate 校验 Kafka 协议配置
func (c *KafkaConfig) Validate() error {
	if c == nil {
		return fmt.Errorf("kafka 配置不能为空")
	}
	if len(c.Brokers) == 0 {
		return fmt.Errorf("kafka.brokers 不能为空")
	}
	for i, broker := range c.Brokers {
		if strings.TrimSpace(broker) == "" {
			return fmt.Errorf("kafka.brokers[%d] 不能为空", i)
		}
	}

	switch strings.ToLower(strings.TrimSpace(c.Codec)) {
	case "", KafkaCodecRaw, KafkaCodecJSON:
	case KafkaCodecProtobuf:
		if strings.TrimSpace(c.ProtoFile) == "" {
			return fmt.Errorf("kafka.codec=protobuf 时必须指定 kafka.proto_file")
		}
		if strings.TrimSpace(c.MessageType) == "" {
			return fmt.Errorf("kafka.codec=protobuf 时必须指定 kafka.message_type")
		}
	default:
		return fmt.Errorf("kafka.codec 仅支持 raw / json / protobuf: %s", c.Codec)
	}

	switch strings.ToLower(strings.TrimSpace(c.Compression)) {
	case "", KafkaCompressionNone, KafkaCompressionGzip, KafkaCompressionSnappy,
		KafkaCompressionLz4, KafkaCompressionZstd:
	default:
		return fmt.Errorf("kafka.compression 仅支持 none / gzip / snappy / lz4 / zstd: %s", c.Compression)
	}

	switch strings.ToLower(strings.TrimSpace(c.Acks)) {
	case "", KafkaAckAll, KafkaAckLeader, KafkaAckNone:
	default:
		return fmt.Errorf("kafka.acks 仅支持 all / leader / none: %s", c.Acks)
	}
	if c.IdempotentEnabled() && c.EffectiveAcks() != KafkaAckAll {
		return fmt.Errorf("kafka.idempotent=true 需要 acks=all（当前 acks=%s），或显式关闭 idempotent", c.EffectiveAcks())
	}

	switch strings.ToLower(strings.TrimSpace(c.Partitioner)) {
	case "", KafkaPartitionerHash, KafkaPartitionerRoundRobin, KafkaPartitionerLeastBackup:
	default:
		return fmt.Errorf("kafka.partitioner 仅支持 hash / round_robin / least_bytes: %s", c.Partitioner)
	}

	switch strings.ToLower(strings.TrimSpace(c.SASLMechanism)) {
	case "", KafkaSASLPlain, KafkaSASLScramSHA256, KafkaSASLScramSHA512:
	default:
		return fmt.Errorf("kafka.sasl_mechanism 仅支持 plain / scram-sha-256 / scram-sha-512: %s", c.SASLMechanism)
	}
	if strings.TrimSpace(c.SASLMechanism) != "" && strings.TrimSpace(c.Username) == "" {
		return fmt.Errorf("kafka.sasl_mechanism=%s 时必须指定 kafka.username", c.SASLMechanism)
	}

	if c.HotKeyRatio < 0 || c.HotKeyRatio > 1 {
		return fmt.Errorf("kafka.hot_key_ratio 必须在 0-1 之间: %v", c.HotKeyRatio)
	}
	if c.HotKeyRatio > 0 && len(c.HotKeys) == 0 {
		return fmt.Errorf("kafka.hot_key_ratio=%v 时必须配置 kafka.hot_keys", c.HotKeyRatio)
	}
	if c.HotKeyRatio == 0 && len(c.HotKeys) > 0 {
		return fmt.Errorf("kafka.hot_keys 已配置但 hot_key_ratio 为 0，请设置倾斜比例（0-1）")
	}
	for i, key := range c.HotKeys {
		if strings.TrimSpace(key) == "" {
			return fmt.Errorf("kafka.hot_keys[%d] 不能为空", i)
		}
	}
	if c.Linger < 0 {
		return fmt.Errorf("kafka.linger 不能为负数: %v", c.Linger)
	}
	if c.BatchBytes < 0 {
		return fmt.Errorf("kafka.batch_bytes 不能为负数: %d", c.BatchBytes)
	}
	if c.MaxBufferedRecords < 0 {
		return fmt.Errorf("kafka.max_buffered_records 不能为负数: %d", c.MaxBufferedRecords)
	}
	return nil
}
