/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\protocol\grpc_probe.go
 * @Description: gRPC 连通性探测：TCP 可达性、反射握手、服务与方法枚举
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/kamalyes/go-stress/internal/config"
)

// GRPCMethodInfo 反射得到的方法信息
type GRPCMethodInfo struct {
	Name            string `json:"name"`             // 方法名，如 SayHello
	FullName        string `json:"full_name"`        // 全名，如 helloworld.Greeter.SayHello
	Input           string `json:"input"`            // 入参消息全名
	Output          string `json:"output"`           // 出参消息全名
	ClientStreaming bool   `json:"client_streaming"` // 客户端流
	ServerStreaming bool   `json:"server_streaming"` // 服务端流
}

// GRPCServiceInfo 反射得到的服务信息
type GRPCServiceInfo struct {
	Name    string           `json:"name"`
	Methods []GRPCMethodInfo `json:"methods"`
}

// GRPCProbeResult 探测结果
type GRPCProbeResult struct {
	Target              string            `json:"target"`                // 实际拨号地址
	Reachable           bool              `json:"reachable"`             // TCP 端口是否可连
	TCPLatencyMS        int64             `json:"tcp_latency_ms"`        // TCP 握手耗时
	Reflection          bool              `json:"reflection"`            // 是否探测到反射服务
	ReflectionLatencyMS int64             `json:"reflection_latency_ms"` // 反射列举服务耗时
	Services            []GRPCServiceInfo `json:"services"`              // 服务与方法清单
	Error               string            `json:"error,omitempty"`       // 失败原因
	Hint                string            `json:"hint,omitempty"`        // 下一步建议
}

// NormalizeGRPCTarget 归一化 gRPC 地址
//
// 压测配置里的 url 在 gRPC 协议下是 host:port，但用户常按 HTTP 习惯写成
// http://host:port；这里统一去掉 scheme 与路径，避免拨号时才报奇怪的解析错误
func NormalizeGRPCTarget(target string) string {
	target = strings.TrimSpace(target)
	target = strings.TrimPrefix(target, "http://")
	target = strings.TrimPrefix(target, "https://")
	target = strings.TrimPrefix(target, "grpc://")
	if idx := strings.IndexAny(target, "/?#"); idx >= 0 {
		target = target[:idx]
	}
	return target
}

// ProbeGRPC 探测 gRPC 目标
//
// 依次做三件事：TCP 连接是否可达、反射服务是否可用、服务与方法清单；
// 反射不可用不算失败：很多生产服务为安全考虑关闭反射，此时仍能确认端口连通，
// 后续压测需要用户提供 proto 文件
func ProbeGRPC(ctx context.Context, target string, tlsCfg *config.TLSConfig,
	timeout time.Duration, md map[string]string) *GRPCProbeResult {
	result := &GRPCProbeResult{Target: NormalizeGRPCTarget(target), Services: []GRPCServiceInfo{}}
	if result.Target == "" {
		result.Error = "gRPC 地址不能为空"
		result.Hint = "填写 host:port，例如 127.0.0.1:50051"
		return result
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// 1. TCP 可达性：反射失败时至少能区分「端口不通」和「服务没开反射」
	start := time.Now()
	conn, err := (&net.Dialer{}).DialContext(probeCtx, "tcp", result.Target)
	if err != nil {
		result.Error = fmt.Sprintf("TCP 连接失败: %v", err)
		result.Hint = "确认地址与端口是否正确、服务是否已启动、防火墙是否放行"
		return result
	}
	result.TCPLatencyMS = time.Since(start).Milliseconds()
	_ = conn.Close()
	result.Reachable = true

	// 2. 建立 gRPC 连接并尝试反射
	opts, err := GRPCDialOptions(tlsCfg)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	client, err := grpc.NewClient(result.Target, opts...)
	if err != nil {
		result.Error = fmt.Sprintf("创建 gRPC 连接失败: %v", err)
		return result
	}
	defer client.Close()

	if len(md) > 0 {
		probeCtx = metadata.NewOutgoingContext(probeCtx, metadata.New(md))
	}

	reflector := NewGRPCReflector()
	if err := reflector.Init(client); err != nil {
		result.Error = fmt.Sprintf("初始化反射客户端失败: %v", err)
		return result
	}

	start = time.Now()
	services, err := reflector.ListServices(probeCtx)
	if err != nil {
		result.Error = fmt.Sprintf("反射探测失败: %v", err)
		result.Hint = "服务可能未启用 gRPC 反射（grpc/reflection.Register）；" +
			"端口已连通，可在配置中提供 proto_file 后继续压测"
		return result
	}
	result.Reflection = true
	result.ReflectionLatencyMS = time.Since(start).Milliseconds()

	// 3. 逐个服务枚举方法；单个服务取描述失败不影响整体结果
	for _, name := range services {
		service := GRPCServiceInfo{Name: name, Methods: []GRPCMethodInfo{}}
		methods, err := reflector.ServiceMethods(probeCtx, name)
		if err == nil {
			service.Methods = methods
		}
		result.Services = append(result.Services, service)
	}

	return result
}
