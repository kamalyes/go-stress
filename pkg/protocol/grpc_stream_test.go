/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-26 00:00:00
 * @FilePath: \go-stress\protocol\grpc_stream_test.go
 * @Description: gRPC 流式调用与动态 protobuf 编解码
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/kamalyes/go-stress/internal/config"
)

// testGRPCProto 测试用 proto：覆盖一元与三种流式方向
const testGRPCProto = `syntax = "proto3";

package test;

message Msg {
  string text = 1;
  int32 seq = 2;
}

service Stream {
  rpc Echo(Msg) returns (Msg);
  rpc Chat(stream Msg) returns (stream Msg);
  rpc Upload(stream Msg) returns (Msg);
  rpc Download(Msg) returns (stream Msg);
}
`

// writeTestGRPCProto 写一份临时 proto 文件
func writeTestGRPCProto(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stream.proto")
	if err := os.WriteFile(path, []byte(testGRPCProto), 0o644); err != nil {
		t.Fatalf("写入 proto 失败: %v", err)
	}
	return path
}

// newDynamicMessage 按描述符构造消息并写入字段
func newDynamicMessage(desc protoreflect.MessageDescriptor, text string, seq int32) *dynamicpb.Message {
	msg := dynamicpb.NewMessage(desc)
	fields := msg.Descriptor().Fields()
	msg.Set(fields.ByName("text"), protoreflect.ValueOfString(text))
	msg.Set(fields.ByName("seq"), protoreflect.ValueOfInt32(seq))
	return msg
}

// startGRPCStreamServer 起一个用动态消息实现的服务端（不生成代码、不开反射）
func startGRPCStreamServer(t *testing.T, protoPath string) string {
	t.Helper()
	chat, err := LoadProtoMethod(protoPath, "test.Stream", "Chat")
	if err != nil {
		t.Fatalf("解析 Chat 失败: %v", err)
	}
	upload, err := LoadProtoMethod(protoPath, "test.Stream", "Upload")
	if err != nil {
		t.Fatalf("解析 Upload 失败: %v", err)
	}
	download, err := LoadProtoMethod(protoPath, "test.Stream", "Download")
	if err != nil {
		t.Fatalf("解析 Download 失败: %v", err)
	}

	server := grpc.NewServer()
	server.RegisterService(&grpc.ServiceDesc{
		ServiceName: "test.Stream",
		HandlerType: (*any)(nil),
		Streams: []grpc.StreamDesc{
			// 双向流：收到什么回什么
			{
				StreamName:    "Chat",
				ClientStreams: true,
				ServerStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					for {
						msg := dynamicpb.NewMessage(chat.Input())
						if err := stream.RecvMsg(msg); err != nil {
							if err == io.EOF {
								return nil
							}
							return err
						}
						if err := stream.SendMsg(msg); err != nil {
							return err
						}
					}
				},
			},
			// 客户端流：收完所有消息后只回最后一条
			{
				StreamName:    "Upload",
				ClientStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					var last *dynamicpb.Message
					for {
						msg := dynamicpb.NewMessage(upload.Input())
						if err := stream.RecvMsg(msg); err != nil {
							if err == io.EOF {
								break
							}
							return err
						}
						last = msg
					}
					if last == nil {
						last = newDynamicMessage(upload.Output(), "", 0)
					}
					return stream.SendMsg(last)
				},
			},
			// 服务端流：固定回 3 帧
			{
				StreamName:    "Download",
				ServerStreams: true,
				Handler: func(_ any, stream grpc.ServerStream) error {
					_ = stream.RecvMsg(dynamicpb.NewMessage(download.Input()))
					for i := int32(1); i <= 3; i++ {
						if err := stream.SendMsg(newDynamicMessage(download.Output(), "frame", i)); err != nil {
							return err
						}
					}
					return nil
				},
			},
		},
	}, struct{}{})

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	go func() { _ = server.Serve(lis) }()
	t.Cleanup(server.Stop)
	return lis.Addr().String()
}

// newTestGRPCClient 构造一个直连测试服务端的客户端
func newTestGRPCClient(t *testing.T, target, protoPath, method string, mutate func(*config.GRPCConfig)) *GRPCClient {
	t.Helper()
	grpcCfg := &config.GRPCConfig{Service: "test.Stream", Method: method, ProtoFile: protoPath}
	if mutate != nil {
		mutate(grpcCfg)
	}
	client, err := NewGRPCClient(&config.Config{URL: target, Timeout: 5 * time.Second, GRPC: grpcCfg})
	if err != nil {
		t.Fatalf("创建客户端失败: %v", err)
	}
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("拨号失败: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	client.conn = conn
	return client
}

// TestLoadProtoMethod proto 文件动态解析：支持全名/短名，并带流式标记
func TestLoadProtoMethod(t *testing.T) {
	protoPath := writeTestGRPCProto(t)

	cases := []struct {
		service      string
		method       string
		clientStream bool
		serverStream bool
	}{
		{"test.Stream", "Echo", false, false},
		{"Stream", "Chat", true, true},
		{"test.Stream", "Upload", true, false},
		{"test.Stream", "Download", false, true},
	}
	for _, tc := range cases {
		desc, err := LoadProtoMethod(protoPath, tc.service, tc.method)
		if err != nil {
			t.Fatalf("解析 %s/%s 失败: %v", tc.service, tc.method, err)
		}
		if desc.IsStreamingClient() != tc.clientStream || desc.IsStreamingServer() != tc.serverStream {
			t.Fatalf("%s 流式标记不符: client=%v server=%v",
				tc.method, desc.IsStreamingClient(), desc.IsStreamingServer())
		}
	}

	if _, err := LoadProtoMethod(protoPath, "test.Stream", "Missing"); err == nil {
		t.Fatal("不存在的方法应报错")
	}
}

// TestGRPCCodecJSON JSON 编解码：单对象重复、数组拆条与响应回写
func TestGRPCCodecJSON(t *testing.T) {
	protoPath := writeTestGRPCProto(t)
	desc, err := LoadProtoMethod(protoPath, "test.Stream", "Echo")
	if err != nil {
		t.Fatalf("解析方法失败: %v", err)
	}
	codec := normalizeGRPCCodec("")

	msgs, err := codec.encodeMany(desc.Input(), []byte(`{"text":"hi"}`), 3)
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("单对象应按 repeat 重复: %d", len(msgs))
	}

	msgs, err = codec.encodeMany(desc.Input(), []byte(`[{"text":"a"},{"text":"b"}]`), 5)
	if err != nil {
		t.Fatalf("数组编码失败: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("数组应逐元素成条: %d", len(msgs))
	}

	body, err := codec.decode(msgs[0])
	if err != nil {
		t.Fatalf("回写失败: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil || out["text"] != "a" {
		t.Fatalf("响应内容不符: %s", body)
	}

	joined := codec.joinStream([][]byte{body, body})
	var list []map[string]any
	if err := json.Unmarshal(joined, &list); err != nil || len(list) != 2 {
		t.Fatalf("流式响应拼装不符: %s", joined)
	}
}

// TestGRPCCodecBinary 二进制编解码：base64 线格式与响应回写
func TestGRPCCodecBinary(t *testing.T) {
	protoPath := writeTestGRPCProto(t)
	desc, err := LoadProtoMethod(protoPath, "test.Stream", "Echo")
	if err != nil {
		t.Fatalf("解析方法失败: %v", err)
	}
	codec := normalizeGRPCCodec(GRPCCodecBinary)

	want := newDynamicMessage(desc.Input(), "bin", 7)
	raw, err := proto.Marshal(want)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}

	msg, err := codec.encode(desc.Input(), []byte(base64.StdEncoding.EncodeToString(raw)))
	if err != nil {
		t.Fatalf("二进制编码失败: %v", err)
	}
	if !proto.Equal(msg, want) {
		t.Fatalf("解码后消息不一致: %v", msg)
	}

	body, err := codec.decode(msg)
	if err != nil {
		t.Fatalf("二进制回写失败: %v", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(string(body))
	if err != nil {
		t.Fatalf("回写结果不是 base64: %s", body)
	}
	if !proto.Equal(protoFromRaw(t, want, decoded), want) {
		t.Fatal("二进制回写内容与原始消息不一致")
	}

	if _, err := codec.encode(desc.Input(), []byte("not-base64!!")); err == nil {
		t.Fatal("非法 base64 应报错")
	}
}

// protoFromRaw 把线格式字节还原成动态消息，用于比对
func protoFromRaw(t *testing.T, template proto.Message, raw []byte) proto.Message {
	t.Helper()
	msg := dynamicpb.NewMessage(template.ProtoReflect().Descriptor())
	if err := proto.Unmarshal(raw, msg); err != nil {
		t.Fatalf("还原消息失败: %v", err)
	}
	return msg
}

// TestGRPCStreamBidi 双向流：发 3 帧收 3 帧
func TestGRPCStreamBidi(t *testing.T) {
	protoPath := writeTestGRPCProto(t)
	target := startGRPCStreamServer(t, protoPath)
	client := newTestGRPCClient(t, target, protoPath, "Chat", func(cfg *config.GRPCConfig) {
		cfg.Stream = &config.GRPCStreamConfig{Messages: 3}
	})

	resp, err := client.Send(context.Background(), &Request{Body: `{"text":"hi"}`})
	if err != nil {
		t.Fatalf("双向流调用失败: %v", err)
	}
	var out []map[string]any
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		t.Fatalf("响应不是 JSON 数组: %s", resp.Body)
	}
	if len(out) != 3 || out[0]["text"] != "hi" {
		t.Fatalf("双向流响应不符: %s", resp.Body)
	}
	if resp.Headers["x-grpc-messages"] != "3" {
		t.Fatalf("消息计数不符: %v", resp.Headers)
	}
}

// TestGRPCStreamServer 服务端流：服务端推 3 帧，按 messages 上限保留
func TestGRPCStreamServer(t *testing.T) {
	protoPath := writeTestGRPCProto(t)
	target := startGRPCStreamServer(t, protoPath)
	client := newTestGRPCClient(t, target, protoPath, "Download", func(cfg *config.GRPCConfig) {
		cfg.Stream = &config.GRPCStreamConfig{Messages: 2}
	})

	resp, err := client.Send(context.Background(), &Request{Body: `{"text":"start"}`})
	if err != nil {
		t.Fatalf("服务端流调用失败: %v", err)
	}
	var out []map[string]any
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		t.Fatalf("响应不是 JSON 数组: %s", resp.Body)
	}
	if len(out) != 2 {
		t.Fatalf("应按上限保留 2 帧: %s", resp.Body)
	}
	if out[0]["text"] != "frame" || out[1]["seq"] != float64(2) {
		t.Fatalf("服务端流帧内容不符: %s", resp.Body)
	}
}

// TestGRPCStreamClient 客户端流：多帧上传，服务端只回一条
func TestGRPCStreamClient(t *testing.T) {
	protoPath := writeTestGRPCProto(t)
	target := startGRPCStreamServer(t, protoPath)
	client := newTestGRPCClient(t, target, protoPath, "Upload", func(cfg *config.GRPCConfig) {
		cfg.Stream = &config.GRPCStreamConfig{Messages: 2}
	})

	resp, err := client.Send(context.Background(), &Request{Body: `[{"text":"a"},{"text":"b"}]`})
	if err != nil {
		t.Fatalf("客户端流调用失败: %v", err)
	}
	var out []map[string]any
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		t.Fatalf("响应不是 JSON 数组: %s", resp.Body)
	}
	if len(out) != 1 || out[0]["text"] != "b" {
		t.Fatalf("客户端流应只回最后一条: %s", resp.Body)
	}
}

// TestGRPCStreamBinary 二进制编解码贯穿流式调用
func TestGRPCStreamBinary(t *testing.T) {
	protoPath := writeTestGRPCProto(t)
	target := startGRPCStreamServer(t, protoPath)
	client := newTestGRPCClient(t, target, protoPath, "Download", func(cfg *config.GRPCConfig) {
		cfg.Codec = GRPCCodecBinary
		cfg.Stream = &config.GRPCStreamConfig{Messages: 1}
	})

	desc, err := LoadProtoMethod(protoPath, "test.Stream", "Download")
	if err != nil {
		t.Fatalf("解析方法失败: %v", err)
	}
	raw, err := proto.Marshal(newDynamicMessage(desc.Input(), "start", 0))
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}

	resp, err := client.Send(context.Background(), &Request{
		Body: base64.StdEncoding.EncodeToString(raw),
	})
	if err != nil {
		t.Fatalf("二进制流调用失败: %v", err)
	}
	var frames []string
	if err := json.Unmarshal(resp.Body, &frames); err != nil || len(frames) != 1 {
		t.Fatalf("响应应为 base64 数组: %s", resp.Body)
	}
	frame, err := base64.StdEncoding.DecodeString(frames[0])
	if err != nil {
		t.Fatalf("帧不是 base64: %v", err)
	}
	msg := dynamicpb.NewMessage(desc.Output())
	if err := proto.Unmarshal(frame, msg); err != nil {
		t.Fatalf("帧解析失败: %v", err)
	}
	if got := msg.Get(msg.Descriptor().Fields().ByName("text")).String(); got != "frame" {
		t.Fatalf("帧内容不符: %v", msg)
	}
}
