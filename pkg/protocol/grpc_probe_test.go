/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:50:00
 * @FilePath: \go-stress\protocol\grpc_probe_test.go
 * @Description: gRPC 连通性探测测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
	"google.golang.org/protobuf/types/known/emptypb"
)

type echoService interface {
	Echo(ctx context.Context, in *emptypb.Empty) (*emptypb.Empty, error)
}

type echoHandler struct{}

func (echoHandler) Echo(_ context.Context, _ *emptypb.Empty) (*emptypb.Empty, error) {
	return &emptypb.Empty{}, nil
}

// TestProbeGRPCReflection 用真实 gRPC 服务验证反射服务枚举
func TestProbeGRPCReflection(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	server := grpc.NewServer()
	server.RegisterService(&grpc.ServiceDesc{
		ServiceName: "test.Echo",
		HandlerType: (*echoService)(nil),
	}, echoHandler{})
	reflection.Register(server)
	go func() {
		_ = server.Serve(lis)
	}()
	defer server.Stop()

	result := ProbeGRPC(context.Background(), lis.Addr().String(), nil, 3*time.Second, nil)
	if !result.Reachable {
		t.Fatalf("端口应可达: %+v", result)
	}
	if !result.Reflection {
		t.Fatalf("应探测到反射: %+v", result)
	}
	found := false
	for _, svc := range result.Services {
		if svc.Name == "test.Echo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("服务列表缺少 test.Echo: %+v", result.Services)
	}
}

// TestProbeGRPCUnreachable 端口不通时给出明确错误
func TestProbeGRPCUnreachable(t *testing.T) {
	// 先占一个端口再关掉，拿到一个几乎必然无人监听的地址
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	addr := lis.Addr().String()
	_ = lis.Close()

	result := ProbeGRPC(context.Background(), addr, nil, time.Second, nil)
	if result.Reachable {
		t.Fatalf("不应可达: %+v", result)
	}
	if result.Error == "" {
		t.Fatal("应给出失败原因")
	}
}

// TestNormalizeGRPCTarget 地址归一化：去 scheme 与路径
func TestNormalizeGRPCTarget(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:50051":        "127.0.0.1:50051",
		"https://api.demo.com/grpc":     "api.demo.com",
		"grpc://demo.svc:9000/path":     "demo.svc:9000",
		" 127.0.0.1:50051 ":             "127.0.0.1:50051",
		"https://api.demo.com:443/?x=1": "api.demo.com:443",
	}
	for input, want := range cases {
		if got := NormalizeGRPCTarget(input); got != want {
			t.Fatalf("归一化 %q 期望 %q 实际 %q", input, want, got)
		}
	}
}
