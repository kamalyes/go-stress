/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 13:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 13:00:00
 * @FilePath: \go-stress\types\protocol.go
 * @Description: 协议相关类型定义
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package types

import (
	"context"
	"time"
)

// ProtocolType 协议类型
type ProtocolType string

const (
	ProtocolHTTP      ProtocolType = "http"
	ProtocolGRPC      ProtocolType = "grpc"
	ProtocolWebSocket ProtocolType = "websocket"
	ProtocolKafka     ProtocolType = "kafka"
	ProtocolRedis     ProtocolType = "redis"
)

// String 返回协议类型的字符串表示
func (p ProtocolType) String() string {
	return string(p)
}

// Request 通用请求结构
type Request struct {
	URL      string            `json:"url" yaml:"url"`
	Method   string            `json:"method" yaml:"method"`
	Headers  map[string]string `json:"headers" yaml:"headers"`
	Body     string            `json:"body" yaml:"body"`
	Topic    string            `json:"topic,omitempty" yaml:"topic,omitempty"`     // Kafka 目标 topic
	Key      string            `json:"key,omitempty" yaml:"key,omitempty"`         // Kafka 分区键
	Command  string            `json:"command,omitempty" yaml:"command,omitempty"` // Redis 命令（支持整行命令，如 "SET k v EX 60"）
	Args     []string          `json:"args,omitempty" yaml:"args,omitempty"`       // Redis 追加参数（逐项渲染，保留参数内空格）
	Metadata map[string]any    `json:"metadata" yaml:"metadata"`                   // 协议特定数据
}

// Response 通用响应结构
type Response struct {
	StatusCode     int                  `json:"status_code"`
	Headers        map[string]string    `json:"headers"`
	Body           []byte               `json:"body"`
	RequestURL     string               `json:"request_url"`
	RequestMethod  string               `json:"request_method"`
	RequestHeaders map[string]string    `json:"request_headers"`
	RequestBody    string               `json:"request_body"`
	RequestQuery   string               `json:"request_query"`
	Duration       time.Duration        `json:"duration"`
	Timing         HTTPTiming           `json:"-"`
	Error          error                `json:"error,omitempty"`
	Verifications  []VerificationResult `json:"verifications,omitempty"`
}

// HTTPTiming 一次 HTTP 请求按阶段拆开的耗时，口径同 k6 的 http_req_* 指标
//
//   - Blocked 从要连接到拿到连接；新建连接时包含 DNS、TCP 建连与 TLS 握手
//   - DNS / Connect / TLS 新建连接时的三段，复用连接时为 0
//   - Send 拿到连接到请求写完
//   - Wait 请求写完到收到首字节，即服务端处理加一次网络往返（TTFB）
//   - Receive 首字节到响应体读完
//
// # Traced 为 false 表示没采到完整阶段（非 HTTP 协议，或请求没等到首字节就失败了），不参与统计
//
// [EN] Per-phase timing of one HTTP request, same definitions as k6's http_req_* metrics.
type HTTPTiming struct {
	Blocked time.Duration
	DNS     time.Duration
	Connect time.Duration
	TLS     time.Duration
	Send    time.Duration
	Wait    time.Duration
	Receive time.Duration
	Reused  bool
	Traced  bool
}

// Client 协议客户端接口
type Client interface {
	// Connect 建立连接
	Connect(ctx context.Context) error

	// Send 发送请求
	Send(ctx context.Context, req *Request) (*Response, error)

	// Close 关闭连接
	Close() error

	// Type 返回协议类型
	Type() ProtocolType
}
