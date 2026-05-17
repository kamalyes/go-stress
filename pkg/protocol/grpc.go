/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 17:29:55
 * @FilePath: \go-stress\protocol\grpc.go
 * @Description: gRPC协议客户端实现
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"os"
	"strconv"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/kamalyes/go-stress/internal/config"
)

// GRPCClient gRPC协议客户端
type GRPCClient struct {
	config    *config.Config
	conn      *grpc.ClientConn
	reflector *GRPCReflector // 反射辅助
	codec     grpcCodec      // 动态消息编解码方式

	// connectMu 保护懒连接：处理器里的客户端由中间件链单独构造，Worker 只连自己那份，
	// 所以首次发送时可能还没连过；并发进来只允许连一次
	// [EN] Guards the lazy connection: the middleware chain builds its own client and Workers connect
	// theirs, so the first send may arrive unconnected; concurrent senders must connect only once
	connectMu sync.Mutex

	// md 预先构造好的 metadata
	//
	// metadata.New 会为每条请求重建一张 map；配置里的 metadata 在整个压测期间
	// 恒定不变，构造一次即可，后续只做只读引用
	md metadata.MD
}

// NewGRPCClient 创建gRPC客户端
func NewGRPCClient(cfg *config.Config) (*GRPCClient, error) {
	if cfg.GRPC == nil {
		return nil, fmt.Errorf("gRPC配置不能为空")
	}

	client := &GRPCClient{
		config: cfg,
		codec:  normalizeGRPCCodec(cfg.GRPC.Codec),
	}
	// metadata 只在建连时构造一次：模板（如 {{env "TOKEN"}}）在这里解析成副本，
	// 配置对象本身保持原样，避免把展开后的密钥带进下发的任务配置
	if len(cfg.GRPC.Metadata) > 0 {
		client.md = metadata.New(cfg.VarResolver.ResolveTemplateMap(cfg.GRPC.Metadata))
	}

	// 如果启用反射，创建反射辅助
	if cfg.GRPC.UseReflection {
		client.reflector = NewGRPCReflector()
	}

	return client, nil
}

// GRPCDialOptions 按 TLS 配置生成拨号选项
//
// 压测客户端与连通性探测共用同一套构造逻辑，避免探测说「能连」而压测连不上
func GRPCDialOptions(tlsCfg *config.TLSConfig) ([]grpc.DialOption, error) {
	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	}

	if tlsCfg == nil || !tlsCfg.Enabled {
		return opts, nil
	}

	var tlsConfig *tls.Config

	if tlsCfg.InsecureSkipVerify {
		// 不验证服务器证书（仅用于测试环境）
		tlsConfig = &tls.Config{
			InsecureSkipVerify: true,
		}
	} else {
		// 加载 CA 证书
		if tlsCfg.CAFile != "" {
			certPool := x509.NewCertPool()
			ca, err := os.ReadFile(tlsCfg.CAFile)
			if err != nil {
				return nil, fmt.Errorf("读取 CA 证书失败: %w", err)
			}
			if !certPool.AppendCertsFromPEM(ca) {
				return nil, fmt.Errorf("添加 CA 证书失败")
			}
			tlsConfig = &tls.Config{
				RootCAs: certPool,
			}
		}

		// 加载客户端证书（双向认证）
		if tlsCfg.CertFile != "" && tlsCfg.KeyFile != "" {
			cert, err := tls.LoadX509KeyPair(tlsCfg.CertFile, tlsCfg.KeyFile)
			if err != nil {
				return nil, fmt.Errorf("加载客户端证书失败: %w", err)
			}
			if tlsConfig == nil {
				tlsConfig = &tls.Config{}
			}
			tlsConfig.Certificates = []tls.Certificate{cert}
		}
	}

	if tlsConfig != nil {
		// 替换为 TLS 凭证
		opts = []grpc.DialOption{
			grpc.WithTransportCredentials(credentials.NewTLS(tlsConfig)),
		}
	}

	return opts, nil
}

// Connect 建立gRPC连接
func (g *GRPCClient) Connect(ctx context.Context) error {
	opts, err := GRPCDialOptions(g.config.GRPC.TLS)
	if err != nil {
		return err
	}

	conn, err := grpc.NewClient(NormalizeGRPCTarget(g.config.URL), opts...)
	if err != nil {
		return fmt.Errorf("gRPC连接失败: %w", err)
	}

	g.conn = conn

	// 如果使用反射，初始化反射客户端
	if g.reflector != nil {
		if err := g.reflector.Init(conn); err != nil {
			g.conn.Close()
			return fmt.Errorf("初始化gRPC反射失败: %w", err)
		}
	}

	return nil
}

// Send 发送gRPC请求
//
// 一元方法与流式方法走不同路径：两者共用同一套动态消息编解码，
// 区别只在于流式需要在一条连接流上收发多条消息
func (g *GRPCClient) Send(ctx context.Context, req *Request) (*Response, error) {
	startTime := time.Now()

	// 懒连接：处理器持有的客户端没有经过 Worker 的 Connect，不连会在反射里解引用空指针
	if g.conn == nil {
		g.connectMu.Lock()
		if g.conn == nil {
			if err := g.Connect(ctx); err != nil {
				g.connectMu.Unlock()
				return &Response{Duration: time.Since(startTime), Error: err}, err
			}
		}
		g.connectMu.Unlock()
	}

	// 设置超时
	if g.config.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, g.config.Timeout)
		defer cancel()
	}

	// 设置metadata（构造期已建好，这里只做引用）
	if len(g.md) > 0 {
		ctx = metadata.NewOutgoingContext(ctx, g.md)
	}

	desc, err := g.resolveMethod(ctx)
	if err != nil {
		return &Response{Duration: time.Since(startTime), Error: err}, err
	}

	body := ""
	if req != nil {
		body = req.Body
	}
	if desc.IsStreamingClient() || desc.IsStreamingServer() {
		return g.sendStream(ctx, desc, []byte(body), startTime)
	}
	return g.sendUnary(ctx, desc, []byte(body), startTime)
}

// resolveMethod 解析方法描述符
//
// 反射可用时走反射；否则用配置里的 proto 文件在本地编译出描述符。
// 两条路径都给出入参/出参类型与流式标记，后续发送不再关心来源
func (g *GRPCClient) resolveMethod(ctx context.Context) (protoreflect.MethodDescriptor, error) {
	service := g.config.GRPC.Service
	method := g.config.GRPC.Method
	if g.reflector != nil {
		return g.reflector.MethodDescriptor(ctx, service, method)
	}
	if g.config.GRPC.ProtoFile != "" {
		return LoadProtoMethod(g.config.GRPC.ProtoFile, service, method)
	}
	return nil, fmt.Errorf("未启用反射且未提供 proto 文件，无法解析 gRPC 方法")
}

// sendUnary 一元调用
func (g *GRPCClient) sendUnary(ctx context.Context, desc protoreflect.MethodDescriptor,
	body []byte, startTime time.Time) (*Response, error) {
	reqMsg, err := g.codec.encode(desc.Input(), body)
	if err != nil {
		return &Response{Duration: time.Since(startTime), Error: err}, err
	}
	respMsg := dynamicpb.NewMessage(desc.Output())

	fullMethod := fmt.Sprintf("/%s/%s", g.config.GRPC.Service, g.config.GRPC.Method)
	if err := g.conn.Invoke(ctx, fullMethod, reqMsg, respMsg); err != nil {
		wrapped := fmt.Errorf("gRPC调用失败: %w", err)
		return &Response{Duration: time.Since(startTime), Error: wrapped}, wrapped
	}

	data, err := g.codec.decode(respMsg)
	if err != nil {
		return &Response{Duration: time.Since(startTime), Error: err}, err
	}
	return &Response{StatusCode: 0, Body: data, Duration: time.Since(startTime)}, nil
}

// sendStream 流式调用（客户端流 / 服务端流 / 双向流）
//
// 接收协程先起来再发送：双向流里服务端常常一边收一边回，
// 串行「发完再收」会在缓冲区互满时卡死。
// 响应统一回写成 JSON 数组，元素顺序即到达顺序
func (g *GRPCClient) sendStream(ctx context.Context, desc protoreflect.MethodDescriptor,
	body []byte, startTime time.Time) (*Response, error) {
	sendCount, keepCount := 1, 1
	var interval time.Duration
	if cfg := g.config.GRPC.Stream; cfg != nil {
		if cfg.Messages > 0 {
			sendCount = cfg.Messages
			keepCount = cfg.Messages
		}
		interval = cfg.Interval
	}
	// 服务端流只需客户端发一条请求，响应条数由服务端决定
	if !desc.IsStreamingClient() {
		sendCount = 1
	}

	reqMsgs, err := g.codec.encodeMany(desc.Input(), body, sendCount)
	if err != nil {
		return &Response{Duration: time.Since(startTime), Error: err}, err
	}

	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	fullMethod := fmt.Sprintf("/%s/%s", g.config.GRPC.Service, g.config.GRPC.Method)
	stream, err := g.conn.NewStream(streamCtx, &grpc.StreamDesc{
		StreamName:    string(desc.Name()),
		ClientStreams: desc.IsStreamingClient(),
		ServerStreams: desc.IsStreamingServer(),
	}, fullMethod)
	if err != nil {
		wrapped := fmt.Errorf("创建gRPC流失败: %w", err)
		return &Response{Duration: time.Since(startTime), Error: wrapped}, wrapped
	}

	type recvOutcome struct {
		messages [][]byte
		err      error
	}
	outcomeCh := make(chan recvOutcome, 1)
	go func() {
		collected := make([][]byte, 0, keepCount)
		for {
			msg := dynamicpb.NewMessage(desc.Output())
			recvErr := stream.RecvMsg(msg)
			if recvErr != nil {
				if recvErr == io.EOF {
					outcomeCh <- recvOutcome{messages: collected}
					return
				}
				outcomeCh <- recvOutcome{messages: collected, err: recvErr}
				return
			}
			// 超出保留上限的消息继续读掉：不读会被流控挡住，服务端迟迟发不完
			if len(collected) >= keepCount {
				continue
			}
			data, decodeErr := g.codec.decode(msg)
			if decodeErr != nil {
				outcomeCh <- recvOutcome{messages: collected, err: decodeErr}
				return
			}
			collected = append(collected, data)
		}
	}()

	for i, msg := range reqMsgs {
		if i > 0 && interval > 0 {
			select {
			case <-ctx.Done():
				return &Response{Duration: time.Since(startTime), Error: ctx.Err()}, ctx.Err()
			case <-time.After(interval):
			}
		}
		if err := stream.SendMsg(msg); err != nil {
			wrapped := fmt.Errorf("发送gRPC流消息失败: %w", err)
			return &Response{Duration: time.Since(startTime), Error: wrapped}, wrapped
		}
	}
	if err := stream.CloseSend(); err != nil {
		wrapped := fmt.Errorf("关闭gRPC发送方向失败: %w", err)
		return &Response{Duration: time.Since(startTime), Error: wrapped}, wrapped
	}

	outcome := <-outcomeCh
	headers := map[string]string{"x-grpc-messages": strconv.Itoa(len(outcome.messages))}
	if outcome.err != nil {
		wrapped := fmt.Errorf("gRPC流调用失败: %w", outcome.err)
		return &Response{Duration: time.Since(startTime), Error: wrapped, Headers: headers}, wrapped
	}

	return &Response{
		StatusCode: 0,
		Body:       g.codec.joinStream(outcome.messages),
		Duration:   time.Since(startTime),
		Headers:    headers,
	}, nil
}

// Close 关闭gRPC连接
func (g *GRPCClient) Close() error {
	if g.conn != nil {
		return g.conn.Close()
	}
	return nil
}

// Type 返回协议类型
func (g *GRPCClient) Type() ProtocolType {
	return ProtocolGRPC
}
