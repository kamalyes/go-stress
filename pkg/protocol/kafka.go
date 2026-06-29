/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\protocol\kafka.go
 * @Description: Kafka 协议客户端实现（生产者灌压：topic / 分区键 / 热点倾斜 / 编码 / 安全护栏）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

const (
	// defaultKafkaClientID 未配置 client_id 时的默认标识
	defaultKafkaClientID = "go-stress"
	// defaultKafkaPingTimeout 建连探测超时
	defaultKafkaPingTimeout = 10 * time.Second
)

// kafkaShared 同一份配置共享的 franz-go 生产者
//
// 每个 Worker 各持一个 KafkaClient，但生产者是重资源（连接、缓冲、幂等状态）；
// 按配置实例引用计数共享，Worker 全部关闭后统一释放
type kafkaShared struct {
	client *kgo.Client
	refs   int
}

var (
	kafkaSharedMu      sync.Mutex
	kafkaSharedClients = map[*config.Config]*kafkaShared{}
)

// KafkaClient Kafka 协议客户端（生产者）
type KafkaClient struct {
	config *config.Config
	kafka  *config.KafkaConfig
	codec  kafkaCodec
	dryRun bool

	// mu 保护连接状态与共享引用计数
	mu        sync.Mutex
	client    *kgo.Client
	connected bool

	// hotSeq 热点键分配序号（无锁原子递增）
	hotSeq atomic.Uint64
}

// NewKafkaClient 创建 Kafka 客户端
func NewKafkaClient(cfg *config.Config) (Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}
	if cfg.Kafka == nil {
		return nil, fmt.Errorf("kafka 配置不能为空")
	}
	if err := cfg.Kafka.Validate(); err != nil {
		return nil, err
	}
	codec, err := newKafkaCodec(cfg.Kafka)
	if err != nil {
		return nil, err
	}
	return &KafkaClient{
		config: cfg,
		kafka:  cfg.Kafka,
		codec:  codec,
		dryRun: cfg.Kafka.DryRun,
	}, nil
}

// Connect 建立 Kafka 生产者连接（dry_run 模式不真正连接）
func (c *KafkaClient) Connect(ctx context.Context) error {
	if c.dryRun {
		return nil
	}
	_, err := c.ensureClient(ctx)
	return err
}

// Send 发送一条消息
//
// 请求体作为消息值（按 codec 编码），请求头转为 Kafka Record Header，
// key 取渲染后的 req.Key（为空时退回 kafka.key）；配置热点倾斜时按比例改用热点键
func (c *KafkaClient) Send(ctx context.Context, req *Request) (*Response, error) {
	start := time.Now()
	if req == nil {
		req = &Request{}
	}

	topic := c.resolveTopic(req)
	if topic == "" {
		err := fmt.Errorf("kafka topic 不能为空（配置 topic 或 apis[].topic）")
		return &Response{Duration: time.Since(start), Error: err}, err
	}
	if !c.kafka.TopicAllowed(topic) {
		err := fmt.Errorf("topic %q 不在 kafka.allowed_topics 白名单内", topic)
		return &Response{Duration: time.Since(start), Error: err}, err
	}

	value, err := c.codec.encode([]byte(req.Body))
	if err != nil {
		return &Response{Duration: time.Since(start), Error: err}, err
	}

	record := &kgo.Record{
		Topic:   topic,
		Key:     []byte(c.resolveKey(req.Key)),
		Value:   value,
		Headers: kafkaRecordHeaders(req.Headers),
	}

	if c.dryRun {
		return c.successResponse(req, record, start), nil
	}

	client, err := c.ensureClient(ctx)
	if err != nil {
		return &Response{Duration: time.Since(start), Error: err}, err
	}

	results := client.ProduceSync(ctx, record)
	if err := results.FirstErr(); err != nil {
		return &Response{
			Duration:       time.Since(start),
			Error:          err,
			RequestURL:     "kafka://" + topic,
			RequestMethod:  "PRODUCE",
			RequestHeaders: req.Headers,
			RequestBody:    req.Body,
		}, err
	}
	return c.successResponse(req, record, start), nil
}

// ensureClient 懒获取共享生产者（引用计数 +1）
func (c *KafkaClient) ensureClient(ctx context.Context) (*kgo.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.connected && c.client != nil {
		return c.client, nil
	}

	client, err := acquireKafkaClient(ctx, c.config)
	if err != nil {
		return nil, err
	}
	c.client = client
	c.connected = true
	return client, nil
}

// Close 释放共享生产者（引用计数 -1，归零时关闭）
//
// 不置永久关闭标记：Worker 结束后客户端会归还池中复用，下次 Connect/Send 时重新获取共享生产者
func (c *KafkaClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.connected {
		return nil
	}
	releaseKafkaClient(c.config)
	c.client = nil
	c.connected = false
	return nil
}

// Type 返回协议类型
func (c *KafkaClient) Type() ProtocolType {
	return ProtocolKafka
}

// resolveTopic 解析本次请求的目标 topic：req.Topic > kafka.topic
func (c *KafkaClient) resolveTopic(req *Request) string {
	if topic := strings.TrimSpace(req.Topic); topic != "" {
		return topic
	}
	if c.kafka != nil {
		return strings.TrimSpace(c.kafka.Topic)
	}
	return ""
}

// resolveKey 解析分区键：热点倾斜优先，其次渲染后的请求 key，最后 kafka.key
func (c *KafkaClient) resolveKey(rendered string) string {
	if c.kafka != nil && c.kafka.HotKeyRatio > 0 && len(c.kafka.HotKeys) > 0 {
		seq := c.hotSeq.Add(1) - 1
		ratio := c.kafka.HotKeyRatio
		// Bresenham 式均匀分布：每 1/ratio 条命中一次，命中序号连续递增并在热点键间轮转，
		// 既保证比例精确（1000 条 × 0.2 = 200 条热点），又让热点流量在时间上平滑、不扎堆
		hotIndex := uint64(float64(seq) * ratio)
		nextIndex := uint64(float64(seq+1) * ratio)
		if nextIndex > hotIndex {
			return c.kafka.HotKeys[hotIndex%uint64(len(c.kafka.HotKeys))]
		}
	}
	if rendered != "" {
		return rendered
	}
	if c.kafka != nil {
		return c.kafka.Key
	}
	return ""
}

// successResponse 构造成功响应，把 topic / 分区 / 位点放进响应头便于提取与排查
func (c *KafkaClient) successResponse(req *Request, record *kgo.Record, start time.Time) *Response {
	headers := make(map[string]string, len(req.Headers)+3)
	for k, v := range req.Headers {
		headers[k] = v
	}
	headers["X-Kafka-Topic"] = record.Topic
	if record.Partition >= 0 {
		headers["X-Kafka-Partition"] = strconv.Itoa(int(record.Partition))
	}
	if record.Offset >= 0 {
		headers["X-Kafka-Offset"] = strconv.FormatInt(record.Offset, 10)
	}
	return &Response{
		StatusCode:     200,
		Headers:        headers,
		Body:           []byte{},
		Duration:       time.Since(start),
		RequestURL:     "kafka://" + record.Topic,
		RequestMethod:  "PRODUCE",
		RequestHeaders: req.Headers,
		RequestBody:    req.Body,
	}
}

// kafkaRecordHeaders 把通用请求头转成 Kafka 记录头
func kafkaRecordHeaders(headers map[string]string) []kgo.RecordHeader {
	if len(headers) == 0 {
		return nil
	}
	out := make([]kgo.RecordHeader, 0, len(headers))
	for k, v := range headers {
		out = append(out, kgo.RecordHeader{Key: k, Value: []byte(v)})
	}
	return out
}

// acquireKafkaClient 获取（或创建）配置对应的共享生产者，引用计数 +1
func acquireKafkaClient(ctx context.Context, cfg *config.Config) (*kgo.Client, error) {
	kafkaSharedMu.Lock()
	defer kafkaSharedMu.Unlock()
	if shared, ok := kafkaSharedClients[cfg]; ok {
		shared.refs++
		return shared.client, nil
	}
	client, err := newKgoClient(cfg)
	if err != nil {
		return nil, err
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultKafkaPingTimeout
	}
	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := client.Ping(pingCtx); err != nil {
		client.Close()
		return nil, fmt.Errorf("连接 Kafka 失败: %w", err)
	}
	kafkaSharedClients[cfg] = &kafkaShared{client: client, refs: 1}
	return client, nil
}

// releaseKafkaClient 释放共享生产者，引用计数归零时关闭
func releaseKafkaClient(cfg *config.Config) {
	kafkaSharedMu.Lock()
	defer kafkaSharedMu.Unlock()
	shared, ok := kafkaSharedClients[cfg]
	if !ok {
		return
	}
	shared.refs--
	if shared.refs <= 0 {
		shared.client.Close()
		delete(kafkaSharedClients, cfg)
	}
}

// expandKafkaBrokers 展开 broker 列表中的 ${ENV} 占位，并支持逗号分隔多个地址
func expandKafkaBrokers(brokers []string) ([]string, error) {
	out := make([]string, 0, len(brokers))
	for _, broker := range brokers {
		resolved, err := config.ExpandEnv(broker)
		if err != nil {
			return nil, fmt.Errorf("kafka.brokers 解析失败: %w", err)
		}
		for _, part := range strings.Split(resolved, ",") {
			if addr := strings.TrimSpace(part); addr != "" {
				out = append(out, addr)
			}
		}
	}
	return out, nil
}

// kafkaDialTarget 把 broker 返回的 advertised 地址重写为可连地址；支持按 host:port 或 host 匹配
func kafkaDialTarget(host string, dialHosts map[string]string) string {
	if len(dialHosts) == 0 {
		return host
	}
	if mapped, ok := dialHosts[host]; ok && mapped != "" {
		return mapped
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		if mapped, ok := dialHosts[h]; ok && mapped != "" {
			return mapped
		}
	}
	return host
}

// newKgoClient 按配置构造 franz-go 生产者客户端
func newKgoClient(cfg *config.Config) (*kgo.Client, error) {
	kc := cfg.Kafka
	clientID := strings.TrimSpace(kc.ClientID)
	if clientID == "" {
		clientID = defaultKafkaClientID
	}
	brokers, err := expandKafkaBrokers(kc.Brokers)
	if err != nil {
		return nil, err
	}
	opts := []kgo.Opt{
		kgo.SeedBrokers(brokers...),
		kgo.ClientID(clientID),
		kgo.ProducerBatchCompression(kafkaCompressionCodec(kc.EffectiveCompression())),
		kgo.RequiredAcks(kafkaAcks(kc.EffectiveAcks())),
		kgo.RecordPartitioner(kafkaPartitioner(kc.EffectivePartitioner())),
	}
	var tlsCfg *tls.Config
	if kc.TLS != nil && kc.TLS.Enabled {
		tlsCfg, err = buildTLSConfig(kc.TLS)
		if err != nil {
			return nil, err
		}
	}
	if len(kc.DialHosts) > 0 {
		dialHosts := make(map[string]string, len(kc.DialHosts))
		for from, to := range kc.DialHosts {
			resolved, err := config.ExpandEnv(to)
			if err != nil {
				return nil, fmt.Errorf("kafka.dial_hosts[%s] 解析失败: %w", from, err)
			}
			dialHosts[from] = resolved
		}
		netDialer := &net.Dialer{Timeout: defaultKafkaPingTimeout}
		opts = append(opts, kgo.Dialer(func(ctx context.Context, network, host string) (net.Conn, error) {
			target := kafkaDialTarget(host, dialHosts)
			if tlsCfg != nil {
				return (&tls.Dialer{NetDialer: netDialer, Config: tlsCfg}).DialContext(ctx, network, target)
			}
			return netDialer.DialContext(ctx, network, target)
		}))
	} else if tlsCfg != nil {
		opts = append(opts, kgo.DialTLSConfig(tlsCfg))
	}
	mechanism, err := kafkaSASLMechanism(kc)
	if err != nil {
		return nil, err
	}
	if mechanism != nil {
		opts = append(opts, kgo.SASL(mechanism))
	}
	if !kc.IdempotentEnabled() {
		opts = append(opts, kgo.DisableIdempotentWrite())
	}
	if kc.Linger > 0 {
		opts = append(opts, kgo.ProducerLinger(kc.Linger))
	}
	if kc.BatchBytes > 0 {
		opts = append(opts, kgo.ProducerBatchMaxBytes(kc.BatchBytes))
	}
	if kc.MaxBufferedRecords > 0 {
		opts = append(opts, kgo.MaxBufferedRecords(kc.MaxBufferedRecords))
	}
	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("创建 Kafka 生产者失败: %w", err)
	}
	return client, nil
}

// kafkaCompressionCodec 压缩算法名转 franz-go 压缩器
func kafkaCompressionCodec(name string) kgo.CompressionCodec {
	switch name {
	case config.KafkaCompressionGzip:
		return kgo.GzipCompression()
	case config.KafkaCompressionSnappy:
		return kgo.SnappyCompression()
	case config.KafkaCompressionLz4:
		return kgo.Lz4Compression()
	case config.KafkaCompressionZstd:
		return kgo.ZstdCompression()
	default:
		return kgo.NoCompression()
	}
}

// kafkaAcks 确认级别转 franz-go 枚举
func kafkaAcks(name string) kgo.Acks {
	switch name {
	case config.KafkaAckNone:
		return kgo.NoAck()
	case config.KafkaAckLeader:
		return kgo.LeaderAck()
	default:
		return kgo.AllISRAcks()
	}
}

// kafkaPartitioner 分区器名转 franz-go 实现
func kafkaPartitioner(name string) kgo.Partitioner {
	switch name {
	case config.KafkaPartitionerRoundRobin:
		return kgo.RoundRobinPartitioner()
	case config.KafkaPartitionerLeastBackup:
		return kgo.LeastBackupPartitioner()
	default:
		return kgo.StickyKeyPartitioner(nil)
	}
}

// kafkaSASLMechanism 按配置构造 SASL 认证机制，用户名密码同样支持 ${ENV} 占位
func kafkaSASLMechanism(kc *config.KafkaConfig) (sasl.Mechanism, error) {
	mechanism := strings.ToLower(strings.TrimSpace(kc.SASLMechanism))
	if mechanism == "" {
		return nil, nil
	}
	username, err := config.ExpandEnv(kc.Username)
	if err != nil {
		return nil, fmt.Errorf("kafka.username 解析失败: %w", err)
	}
	password, err := config.ExpandEnv(kc.Password)
	if err != nil {
		return nil, fmt.Errorf("kafka.password 解析失败: %w", err)
	}
	switch mechanism {
	case config.KafkaSASLPlain:
		return plain.Auth{User: username, Pass: password}.AsMechanism(), nil
	case config.KafkaSASLScramSHA256:
		return scram.Auth{User: username, Pass: password}.AsSha256Mechanism(), nil
	case config.KafkaSASLScramSHA512:
		return scram.Auth{User: username, Pass: password}.AsSha512Mechanism(), nil
	default:
		return nil, fmt.Errorf("不支持的 Kafka SASL 机制: %s", kc.SASLMechanism)
	}
}

// buildTLSConfig 按 TLS 配置构造 tls.Config（Kafka 与 Redis 共用同一套字段语义）
func buildTLSConfig(cfg *config.TLSConfig) (*tls.Config, error) {
	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: cfg.InsecureSkipVerify, //nolint:gosec // 测试环境允许跳过校验
	}
	if cfg.CAFile != "" {
		ca, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("读取 CA 证书失败: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(ca) {
			return nil, fmt.Errorf("添加 CA 证书失败")
		}
		tlsCfg.RootCAs = pool
	}
	if cfg.CertFile != "" && cfg.KeyFile != "" {
		cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("加载客户端证书失败: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}
	return tlsCfg, nil
}
