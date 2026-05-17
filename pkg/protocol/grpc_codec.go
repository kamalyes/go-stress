/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-26 00:00:00
 * @FilePath: \go-stress\protocol\grpc_codec.go
 * @Description: gRPC 动态 protobuf 编解码：JSON 与二进制线格式互转
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// gRPC 请求/响应的编解码方式
const (
	GRPCCodecJSON   = "json"   // protojson：请求体是 JSON，响应也回写成 JSON
	GRPCCodecBinary = "binary" // 二进制：请求体是 base64 的 protobuf 线格式，响应回写成 base64
)

// grpcCodec 动态消息编解码器
//
// 消息类型来自运行时解析（反射或 proto 文件），没有生成代码，
// 因此统一用 dynamicpb 构造消息，再按 codec 决定文本表示
type grpcCodec string

// normalizeGRPCCodec 归一化编解码方式，未知取值按 JSON 处理
//
// 配置校验已在加载阶段拦下非法值，这里兜底是为了让直接构造 Config 的
// 调用方（测试、库使用者）也能拿到可用的默认行为
func normalizeGRPCCodec(raw string) grpcCodec {
	if strings.EqualFold(strings.TrimSpace(raw), GRPCCodecBinary) {
		return GRPCCodecBinary
	}
	return GRPCCodecJSON
}

// encodeMany 把请求体编码成若干条消息
//
// repeat 是消息条数上限：
//   - JSON 数组：数组元素各成一条消息，最多取 repeat 条
//   - 单个对象 / 空体：同一条消息重复 repeat 次（流式压测常见的「连发 N 帧」）
//   - binary：同一段线格式字节重复 repeat 次
func (c grpcCodec) encodeMany(desc protoreflect.MessageDescriptor, body []byte, repeat int) ([]proto.Message, error) {
	if repeat <= 0 {
		repeat = 1
	}
	trimmed := bytes.TrimSpace(body)

	if c == GRPCCodecBinary {
		raw, err := decodeBase64Body(trimmed)
		if err != nil {
			return nil, err
		}
		out := make([]proto.Message, 0, repeat)
		for i := 0; i < repeat; i++ {
			msg := dynamicpb.NewMessage(desc)
			if err := proto.Unmarshal(raw, msg); err != nil {
				return nil, fmt.Errorf("解析 protobuf 请求失败: %w", err)
			}
			out = append(out, msg)
		}
		return out, nil
	}

	// 空体按空消息处理：无参方法在表单里通常留空 body
	if len(trimmed) == 0 {
		trimmed = []byte("{}")
	}

	if trimmed[0] == '[' {
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, fmt.Errorf("解析请求 JSON 数组失败: %w", err)
		}
		if len(items) > repeat {
			items = items[:repeat]
		}
		out := make([]proto.Message, 0, len(items))
		for _, item := range items {
			msg := dynamicpb.NewMessage(desc)
			if err := protojson.Unmarshal(normalizeJSONBody(item), msg); err != nil {
				return nil, fmt.Errorf("解析请求 JSON 失败: %w", err)
			}
			out = append(out, msg)
		}
		return out, nil
	}

	out := make([]proto.Message, 0, repeat)
	for i := 0; i < repeat; i++ {
		msg := dynamicpb.NewMessage(desc)
		if err := protojson.Unmarshal(trimmed, msg); err != nil {
			return nil, fmt.Errorf("解析请求 JSON 失败: %w", err)
		}
		out = append(out, msg)
	}
	return out, nil
}

// encode 编码单条消息，等价于 encodeMany(repeat=1) 取第一条
func (c grpcCodec) encode(desc protoreflect.MessageDescriptor, body []byte) (proto.Message, error) {
	msgs, err := c.encodeMany(desc, body, 1)
	if err != nil {
		return nil, err
	}
	return msgs[0], nil
}

// decode 把响应消息回写成文本
func (c grpcCodec) decode(msg proto.Message) ([]byte, error) {
	if c == GRPCCodecBinary {
		raw, err := proto.Marshal(msg)
		if err != nil {
			return nil, fmt.Errorf("序列化 protobuf 响应失败: %w", err)
		}
		return []byte(base64.StdEncoding.EncodeToString(raw)), nil
	}
	data, err := protojson.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("序列化响应失败: %w", err)
	}
	return data, nil
}

// joinStream 把流式响应拼成 JSON 数组
//
// 流就是「一串消息」，统一返回数组便于 JSONPath 与断言直接命中第 N 条；
// binary 模式下每条消息是 base64 字符串，拼进数组时必须加引号才是合法 JSON
func (c grpcCodec) joinStream(messages [][]byte) []byte {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, msg := range messages {
		if i > 0 {
			buf.WriteByte(',')
		}
		if c == GRPCCodecBinary {
			buf.WriteByte('"')
			buf.Write(msg)
			buf.WriteByte('"')
			continue
		}
		buf.Write(msg)
	}
	buf.WriteByte(']')
	return buf.Bytes()
}

// decodeBase64Body 解析二进制请求体
//
// 配置是文本格式，二进制帧只能以 base64 存放；标准与无填充两种写法都接受，
// 从控制台粘贴时常见的换行一并忽略
func decodeBase64Body(raw []byte) ([]byte, error) {
	compact := strings.Join(strings.Fields(string(raw)), "")
	if compact == "" {
		return nil, fmt.Errorf("binary 编解码要求请求体为 base64 的 protobuf 数据")
	}
	if data, err := base64.StdEncoding.DecodeString(compact); err == nil {
		return data, nil
	}
	if data, err := base64.RawStdEncoding.DecodeString(compact); err == nil {
		return data, nil
	}
	return nil, fmt.Errorf("请求体不是合法的 base64（binary 编解码需要 protobuf 线格式的 base64）")
}

// normalizeJSONBody 数组元素为空时按空对象处理
func normalizeJSONBody(raw json.RawMessage) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return []byte("{}")
	}
	return trimmed
}
