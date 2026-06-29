/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\infra\kafka\kafka.go
 * @Description: Kafka 消息浏览：列 topic、按分区取最近消息
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package kafka

import (
	"context"
	"crypto/tls"
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-toolbox/pkg/stringx"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

const (
	// consoleTimeout 列 topic / 拉消息的上限
	consoleTimeout = 6 * time.Second
	// consoleLimit 一次最多取回多少条消息
	consoleLimit = 100
	// maxValueRunes 消息体字符上限：大消息截断，避免响应撑爆
	maxValueRunes = 2000
)

// Topic topic 概览
type Topic struct {
	Name       string `json:"name"`
	Partitions int    `json:"partitions"`
}

// Message 一条消息
type Message struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
	Key       string `json:"key,omitempty"`
	Value     string `json:"value"`
	Timestamp string `json:"timestamp,omitempty"`
}

// Topics 列出 topic 与分区数
func Topics(ctx context.Context, conn config.ConnConfig) ([]Topic, error) {
	if strings.ToLower(strings.TrimSpace(conn.Type)) != string(config.ProcessorTypeKafka) {
		return nil, fmt.Errorf("连接不是 Kafka 类型")
	}
	client, err := newClient(conn)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(ctx, consoleTimeout)
	defer cancel()

	req := kmsg.NewPtrMetadataRequest()
	req.AllowAutoTopicCreation = false
	response, err := client.Request(ctx, req)
	if err != nil {
		return nil, err
	}
	metadata, ok := response.(*kmsg.MetadataResponse)
	if !ok {
		return nil, fmt.Errorf("读取 topic 列表失败")
	}
	topics := make([]Topic, 0, len(metadata.Topics))
	for _, item := range metadata.Topics {
		if item.ErrorCode != 0 || item.Topic == nil {
			continue
		}
		topics = append(topics, Topic{Name: *item.Topic, Partitions: len(item.Partitions)})
	}
	return topics, nil
}

// RecentMessages 取某个 topic 每个分区最近的若干条消息
func RecentMessages(ctx context.Context, conn config.ConnConfig, topic string, limit int) ([]Message, error) {
	topic = strings.TrimSpace(topic)
	if topic == "" {
		return nil, fmt.Errorf("缺少 topic")
	}
	if limit <= 0 || limit > consoleLimit {
		limit = 20
	}

	client, err := newClient(conn)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(ctx, consoleTimeout)
	defer cancel()

	// 先拿每个分区的最新位点（ListOffsets），再从末尾往回数 limit 条
	latest, err := latestOffsets(ctx, client, topic)
	if err != nil {
		return nil, err
	}
	partitions := make(map[string]map[int32]kgo.Offset)
	starts := make(map[int32]kgo.Offset)
	for partition, offset := range latest {
		start := offset - int64(limit)
		if start < 0 {
			start = 0
		}
		starts[partition] = kgo.NewOffset().At(start)
	}
	if len(starts) == 0 {
		return []Message{}, nil
	}
	partitions[topic] = starts

	consumer, err := newClient(conn, kgo.ConsumePartitions(partitions))
	if err != nil {
		return nil, err
	}
	defer consumer.Close()

	messages := make([]Message, 0, limit)
	deadline := time.Now().Add(consoleTimeout)
	for len(messages) < limit && time.Now().Before(deadline) {
		fetchCtx, fetchCancel := context.WithTimeout(ctx, time.Until(deadline))
		fetches := consumer.PollFetches(fetchCtx)
		fetchCancel()
		fetches.EachRecord(func(record *kgo.Record) {
			if len(messages) >= limit {
				return
			}
			messages = append(messages, Message{
				Topic:     record.Topic,
				Partition: record.Partition,
				Offset:    record.Offset,
				Key:       string(record.Key),
				Value:     stringx.TruncateAppendEllipsis(string(record.Value), maxValueRunes),
				Timestamp: record.Timestamp.Format(time.RFC3339),
			})
		})
		if len(fetches.Errors()) > 0 {
			break
		}
	}
	return messages, nil
}

// latestOffsets 取 topic 每个分区的最新位点
func latestOffsets(ctx context.Context, client *kgo.Client, topic string) (map[int32]int64, error) {
	metaReq := kmsg.NewPtrMetadataRequest()
	requested := kmsg.NewMetadataRequestTopic()
	requested.Topic = &topic
	metaReq.Topics = append(metaReq.Topics, requested)
	response, err := client.Request(ctx, metaReq)
	if err != nil {
		return nil, err
	}
	metadata, ok := response.(*kmsg.MetadataResponse)
	if !ok || len(metadata.Topics) == 0 {
		return nil, fmt.Errorf("读取 topic 元数据失败")
	}

	offsetsReq := kmsg.NewPtrListOffsetsRequest()
	offsetsReq.ReplicaID = -1
	topicReq := kmsg.NewListOffsetsRequestTopic()
	topicReq.Topic = topic
	for _, partition := range metadata.Topics[0].Partitions {
		partitionReq := kmsg.NewListOffsetsRequestTopicPartition()
		partitionReq.Partition = partition.Partition
		// -1 表示 latest
		partitionReq.Timestamp = -1
		topicReq.Partitions = append(topicReq.Partitions, partitionReq)
	}
	offsetsReq.Topics = append(offsetsReq.Topics, topicReq)

	offsetsResponse, err := client.Request(ctx, offsetsReq)
	if err != nil {
		return nil, err
	}
	listResp, ok := offsetsResponse.(*kmsg.ListOffsetsResponse)
	if !ok {
		return nil, fmt.Errorf("读取分区位点失败")
	}
	latest := make(map[int32]int64, len(listResp.Topics))
	for _, item := range listResp.Topics {
		for _, partition := range item.Partitions {
			latest[partition.Partition] = partition.Offset
		}
	}
	return latest, nil
}

// newClient 按连接配置建 franz-go 客户端
func newClient(conn config.ConnConfig, extra ...kgo.Opt) (*kgo.Client, error) {
	if len(conn.Brokers) == 0 {
		return nil, fmt.Errorf("brokers 不能为空")
	}
	options := []kgo.Opt{kgo.SeedBrokers(conn.Brokers...), kgo.ClientID(clientID(conn))}
	// TLS 与 Redis 共用同一个开关：broker 走 9093 这类加密端口时必须打开
	if conn.TLS {
		options = append(options, kgo.DialTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12}))
	}
	if strings.EqualFold(conn.SASLMechanism, "plain") && conn.Username != "" {
		options = append(options, kgo.SASL(plainAuth(conn.Username, conn.Password)))
	}
	options = append(options, extra...)
	return kgo.NewClient(options...)
}

// clientID 客户端标识
func clientID(conn config.ConnConfig) string {
	if trimmed := strings.TrimSpace(conn.ClientID); trimmed != "" {
		return trimmed
	}
	return "go-stress-console"
}

// plainAuth SASL/PLAIN 认证
func plainAuth(user, password string) sasl.Mechanism {
	return plain.Auth{User: user, Pass: password}.AsMechanism()
}
