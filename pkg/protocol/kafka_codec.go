/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\protocol\kafka_codec.go
 * @Description: Kafka 消息编码：raw 原样字节与 protobuf 动态编码（JSON 请求体转 protobuf 二进制）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/config"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// kafkaCodec Kafka 消息编码器
type kafkaCodec struct {
	codec   string                         // 生效的编码方式：raw / protobuf
	message protoreflect.MessageDescriptor // codec=protobuf 时的目标消息描述符
}

// newKafkaCodec 按配置构造编码器，codec=protobuf 时提前解析消息描述符（启动即失败，不等压测）
func newKafkaCodec(cfg *config.KafkaConfig) (kafkaCodec, error) {
	codec := cfg.EffectiveCodec()
	enc := kafkaCodec{codec: codec}
	if codec == config.KafkaCodecProtobuf {
		desc, err := loadProtoMessage(cfg.ProtoFile, cfg.MessageType)
		if err != nil {
			return kafkaCodec{}, err
		}
		enc.message = desc
	}
	return enc, nil
}

// encode 把渲染后的请求体编码为 Kafka 消息值
func (c kafkaCodec) encode(body []byte) ([]byte, error) {
	if c.codec != config.KafkaCodecProtobuf {
		return body, nil
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		trimmed = []byte("{}")
	}
	msg := dynamicpb.NewMessage(c.message)
	if err := protojson.Unmarshal(trimmed, msg); err != nil {
		return nil, fmt.Errorf("解析 Kafka protobuf 请求体失败: %w", err)
	}
	raw, err := proto.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("序列化 Kafka protobuf 消息失败: %w", err)
	}
	return raw, nil
}

// loadProtoMessage 在 proto 文件中按全名或短名查找消息描述符（支持嵌套消息）
func loadProtoMessage(protoFile, messageType string) (protoreflect.MessageDescriptor, error) {
	fileDesc, err := loadProtoFile(protoFile)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(messageType)
	if name == "" {
		return nil, fmt.Errorf("kafka.message_type 不能为空")
	}
	if desc := findMessageDescriptor(fileDesc.Messages(), name); desc != nil {
		return desc, nil
	}
	return nil, fmt.Errorf("proto 文件中不存在消息: %s", messageType)
}

// findMessageDescriptor 递归查找消息描述符
func findMessageDescriptor(messages protoreflect.MessageDescriptors, name string) protoreflect.MessageDescriptor {
	for i := 0; i < messages.Len(); i++ {
		msg := messages.Get(i)
		if string(msg.FullName()) == name || string(msg.Name()) == name {
			return msg
		}
		if nested := findMessageDescriptor(msg.Messages(), name); nested != nil {
			return nested
		}
	}
	return nil
}
