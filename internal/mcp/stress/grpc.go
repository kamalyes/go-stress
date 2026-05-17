/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\stress\grpc.go
 * @Description: gRPC 相关工具：连通性测试与反射枚举
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/kamalyes/go-stress/pkg/protocol"
)

func registerGRPCTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_grpc_probe",
		Description: "测试 gRPC 服务连通性：TCP 是否可达、是否开启反射、反射可列出哪些 service/method" +
			"写 gRPC 压测配置前先用它确认 service 与方法名，避免拼错到发压时才发现",
		InputSchema: core.Object(map[string]any{
			"target":   core.Prop("string", "gRPC 地址 host:port，如 127.0.0.1:50051"),
			"service":  core.Prop("string", "只看这个服务的方法（可选，留空返回全部）"),
			"tls":      core.Prop("boolean", "是否启用 TLS，默认 false"),
			"insecure": core.Prop("boolean", "TLS 下跳过证书校验（测试环境用）"),
			"metadata": core.Prop("object", "反射请求要带的 metadata，如 {\"authorization\":\"Bearer x\"}"),
			"timeout":  core.Prop("integer", "超时秒数，默认 5，上限 30"),
		}, "target"),
		Call: core.Bind(s, grpcProbeTool),
	})
}

func grpcProbeTool(_ *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Target   string            `json:"target"`
		Service  string            `json:"service"`
		TLS      bool              `json:"tls"`
		Insecure bool              `json:"insecure"`
		Metadata map[string]string `json:"metadata"`
		Timeout  int               `json:"timeout"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	timeout := time.Duration(clampProbeSeconds(in.Timeout, 5, 30)) * time.Second
	var tlsCfg *config.TLSConfig
	if in.TLS {
		tlsCfg = &config.TLSConfig{Enabled: true, InsecureSkipVerify: in.Insecure}
	}

	result := protocol.ProbeGRPC(ctx, in.Target, tlsCfg, timeout, in.Metadata)

	// 指定服务时只保留该服务，方便直接把方法名填进配置
	if want := strings.TrimSpace(in.Service); want != "" && len(result.Services) > 0 {
		filtered := make([]protocol.GRPCServiceInfo, 0, 1)
		for _, svc := range result.Services {
			if svc.Name == want {
				filtered = append(filtered, svc)
			}
		}
		result.Services = filtered
	}

	// 直接给出一段可粘贴的 grpc 配置，少一步手写
	grpcBlock := map[string]any{
		"use_reflection": result.Reflection,
		"service":        firstService(result.Services),
		"method":         firstMethod(result.Services),
	}
	if len(in.Metadata) > 0 {
		grpcBlock["metadata"] = in.Metadata
	}

	return map[string]any{
		"probe":      result,
		"grpc_block": grpcBlock,
	}, nil
}

func firstService(services []protocol.GRPCServiceInfo) string {
	if len(services) == 0 {
		return ""
	}
	return services[0].Name
}

func firstMethod(services []protocol.GRPCServiceInfo) string {
	if len(services) == 0 || len(services[0].Methods) == 0 {
		return ""
	}
	return services[0].Methods[0].Name
}

// clampProbeSeconds 把超时秒数收敛到 [1, max]，未填时取 fallback
func clampProbeSeconds(value, fallback, max int) int {
	if value <= 0 {
		return fallback
	}
	if value > max {
		return max
	}
	return value
}
