/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\output\kafka\kafka.go
 * @Description: Kafka 输出适配器（对齐 commonpkgs 的投递语义）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package kafka

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/output"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

func init() {
	output.Register("kafka", func(cfg config.OutputConfig, log logger.ILogger) (output.Sink, error) {
		return New(cfg, log)
	})
}

// Sink Kafka 投递器
//
// 设计对齐 commonpkgs/component/mq/kafka：required-acks=-1 幂等写入、有界在途队列、
// 异步发送不阻塞发压路径、失败与丢弃分别计数数量到顶时丢弃而不是阻塞 ——
// 压测工具最不能做的事，是让结果上报把压力本身拖慢
type Sink struct {
	client *kgo.Client
	topic  string

	detail    string
	sample    float64
	maxBody   int
	semaphore chan struct{}

	closed   atomic.Bool
	produced atomic.Int64
	failed   atomic.Int64
	dropped  atomic.Int64

	logger logger.ILogger
}

// New 创建 Kafka 适配器
func New(cfg config.OutputConfig, log logger.ILogger) (*Sink, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	opts := []kgo.Opt{
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerBatchCompression(kgo.SnappyCompression()),
		kgo.RecordDeliveryTimeout(10 * time.Second),
		kgo.MaxBufferedBytes(64 << 20),
		kgo.AllowAutoTopicCreation(),
	}
	if cfg.ClientID != "" {
		opts = append(opts, kgo.ClientID(cfg.ClientID))
	}
	if cfg.TLS {
		opts = append(opts, kgo.DialTLSConfig(&tls.Config{
			InsecureSkipVerify: cfg.InsecureSkipVerify, //nolint:gosec // 由用户显式开启
		}))
	}
	if strings.EqualFold(cfg.SASLMechanism, "plain") {
		opts = append(opts, kgo.SASL(plain.Auth{
			User: cfg.Username,
			Pass: cfg.Password,
		}.AsMechanism()))
	}

	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("创建 Kafka 客户端失败: %w", err)
	}

	queue := cfg.QueueSize
	if queue <= 0 {
		queue = 16384
	}
	detail := strings.ToLower(cfg.Detail)
	if detail == "" {
		detail = "failed"
	}
	maxBody := cfg.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = 4096
	}

	return &Sink{
		client:    client,
		topic:     cfg.Topic,
		detail:    detail,
		sample:    cfg.SampleRate,
		maxBody:   maxBody,
		semaphore: make(chan struct{}, queue),
		logger:    log,
	}, nil
}

// Name 适配器名
func (s *Sink) Name() string { return "kafka" }

// ShouldDetail 判断是否投递该请求明细
func (s *Sink) ShouldDetail(r *statistics.RequestResult) bool {
	if s == nil || s.closed.Load() || r == nil {
		return false
	}
	return s.shouldDetailRecord(output.DetailRecord{Success: r.Success, Skipped: r.Skipped})
}

// shouldDetailRecord 按明细策略判断；Fanout 会广播给所有适配器，各适配器需自行过滤
func (s *Sink) shouldDetailRecord(d output.DetailRecord) bool {
	switch s.detail {
	case "all":
		return true
	case "sample":
		return rand.Float64() < s.sample //nolint:gosec // 抽样不需要密码学随机
	case "none":
		return false
	default: // failed
		return !d.Success || d.Skipped
	}
}

// Emit 异步投递；队列满直接丢弃并计数
func (s *Sink) Emit(_ context.Context, rec output.Record) error {
	if s == nil || s.closed.Load() {
		return nil
	}

	// 明细正文按适配器配置截断：不同后端对单条大小的容忍度不同
	if d, ok := rec.Data.(output.DetailRecord); ok {
		if !s.shouldDetailRecord(d) {
			return nil
		}
		d.RequestBody = output.Truncate(d.RequestBody, s.maxBody)
		d.ResponseBody = output.Truncate(d.ResponseBody, s.maxBody)
		rec.Data = d
	}

	payload, err := json.Marshal(output.Envelope(rec))
	if err != nil {
		s.failed.Add(1)
		return fmt.Errorf("序列化失败: %w", err)
	}

	select {
	case s.semaphore <- struct{}{}:
	default:
		s.dropped.Add(1)
		return nil
	}

	record := &kgo.Record{
		Topic:     s.topic,
		Key:       []byte(rec.RunID),
		Value:     payload,
		Timestamp: time.Now(),
	}
	s.client.Produce(context.Background(), record, func(_ *kgo.Record, err error) {
		<-s.semaphore
		if err != nil {
			s.failed.Add(1)
			s.logger.WarnKV("压测结果投递失败", "topic", s.topic, "error", err)
			return
		}
		s.produced.Add(1)
	})
	return nil
}

// Stats 返回投递计数
func (s *Sink) Stats() output.Stats {
	if s == nil {
		return output.Stats{}
	}
	return output.Stats{
		Produced: s.produced.Load(),
		Failed:   s.failed.Load(),
		Dropped:  s.dropped.Load(),
	}
}

// Close 停止接收新消息、排空在途消息并关闭客户端
func (s *Sink) Close(ctx context.Context) error {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return nil
	}
	if err := s.client.Flush(ctx); err != nil {
		s.client.Close()
		return fmt.Errorf("排空 Kafka 消息失败: %w", err)
	}
	s.client.Close()
	return nil
}
