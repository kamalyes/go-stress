/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 10:05:47
 * @FilePath: \go-stress\protocol\grpc_reflection.go
 * @Description: gRPC反射支持
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
// Package protocol gRPC 反射支持
//
//lint:file-ignore SA1019 反射客户端刻意继续用 v1alpha：大量在用服务的反射服务
// 只注册了 v1alpha，换成 v1 会在这些服务上直接探测失败；两版协议语义一致，
// 待生态普遍升级后再切换
package protocol

import (
	"bytes"
	"context"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection/grpc_reflection_v1alpha"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

// GRPCReflector gRPC反射辅助
type GRPCReflector struct {
	client   grpc_reflection_v1alpha.ServerReflectionClient
	services map[string]*serviceDesc
}

// serviceDesc 服务描述
type serviceDesc struct {
	descriptor protoreflect.ServiceDescriptor
	methods    map[string]*methodDesc
}

// methodDesc 方法描述
type methodDesc struct {
	descriptor protoreflect.MethodDescriptor
	inputType  protoreflect.MessageDescriptor
	outputType protoreflect.MessageDescriptor
}

// NewGRPCReflector 创建gRPC反射辅助
func NewGRPCReflector() *GRPCReflector {
	return &GRPCReflector{
		services: make(map[string]*serviceDesc),
	}
}

// Init 初始化反射客户端
func (r *GRPCReflector) Init(conn *grpc.ClientConn) error {
	r.client = grpc_reflection_v1alpha.NewServerReflectionClient(conn)
	return nil
}

// Invoke 通过反射调用gRPC方法
func (r *GRPCReflector) Invoke(
	ctx context.Context,
	conn *grpc.ClientConn,
	service string,
	method string,
	requestJSON []byte,
) ([]byte, error) {
	// 获取方法描述
	methodDesc, err := r.getMethodDescriptor(ctx, service, method)
	if err != nil {
		return nil, fmt.Errorf("获取方法描述失败: %w", err)
	}

	// 创建动态请求消息
	reqMsg := dynamicpb.NewMessage(methodDesc.inputType)

	// 空请求体按空消息处理：无参方法（如 Ping）在表单里通常留空 body，
	// 直接交给 protojson 会报 unexpected end of JSON input
	if len(bytes.TrimSpace(requestJSON)) == 0 {
		requestJSON = []byte("{}")
	}

	// 解析JSON到proto消息
	if err := protojson.Unmarshal(requestJSON, reqMsg); err != nil {
		return nil, fmt.Errorf("解析请求JSON失败: %w", err)
	}

	// 创建动态响应消息
	respMsg := dynamicpb.NewMessage(methodDesc.outputType)

	// 构建完整的方法名
	fullMethod := fmt.Sprintf("/%s/%s", service, method)

	// 调用gRPC方法
	err = conn.Invoke(ctx, fullMethod, reqMsg, respMsg)
	if err != nil {
		return nil, fmt.Errorf("调用gRPC方法失败: %w", err)
	}

	// 将响应转换为JSON
	responseJSON, err := protojson.Marshal(respMsg)
	if err != nil {
		return nil, fmt.Errorf("序列化响应失败: %w", err)
	}

	return responseJSON, nil
}

// MethodDescriptor 解析方法描述符（带流式标记与入参/出参类型）
//
// 压测客户端据此决定走一元还是流式发送，不必在配置里再写一遍方法方向
func (r *GRPCReflector) MethodDescriptor(ctx context.Context, service, method string) (protoreflect.MethodDescriptor, error) {
	desc, err := r.getMethodDescriptor(ctx, service, method)
	if err != nil {
		return nil, err
	}
	return desc.descriptor, nil
}

// getMethodDescriptor 获取方法描述符
func (r *GRPCReflector) getMethodDescriptor(ctx context.Context, service, method string) (*methodDesc, error) {
	// 检查缓存
	if svcDesc, ok := r.services[service]; ok {
		if methodDesc, ok := svcDesc.methods[method]; ok {
			return methodDesc, nil
		}
	}

	// 通过反射获取服务描述
	fileDesc, err := r.getFileDescriptor(ctx, service)
	if err != nil {
		return nil, err
	}

	// 查找服务描述符
	services := fileDesc.Services()
	var svcDescriptor protoreflect.ServiceDescriptor
	for i := 0; i < services.Len(); i++ {
		svc := services.Get(i)
		if string(svc.FullName()) == service {
			svcDescriptor = svc
			break
		}
	}

	if svcDescriptor == nil {
		return nil, fmt.Errorf("服务不存在: %s", service)
	}

	// 查找方法描述符
	methods := svcDescriptor.Methods()
	var methodDescriptor protoreflect.MethodDescriptor
	for i := 0; i < methods.Len(); i++ {
		m := methods.Get(i)
		if string(m.Name()) == method {
			methodDescriptor = m
			break
		}
	}

	if methodDescriptor == nil {
		return nil, fmt.Errorf("方法不存在: %s", method)
	}

	// 创建方法描述
	desc := &methodDesc{
		descriptor: methodDescriptor,
		inputType:  methodDescriptor.Input(),
		outputType: methodDescriptor.Output(),
	}

	// 缓存
	if _, ok := r.services[service]; !ok {
		r.services[service] = &serviceDesc{
			descriptor: svcDescriptor,
			methods:    make(map[string]*methodDesc),
		}
	}
	r.services[service].methods[method] = desc

	return desc, nil
}

// reflectOnce 建一条反射流、发一个请求并取回一个响应
//
// 取文件描述符与列举服务都是同一套收发，连接与收发的错误口径集中在这里
//
// [EN] Opens one reflection stream, sends one request and reads one response. Both descriptor lookup and service
// listing follow this pattern, so the transport error wording lives here.
func (r *GRPCReflector) reflectOnce(ctx context.Context,
	req *grpc_reflection_v1alpha.ServerReflectionRequest) (*grpc_reflection_v1alpha.ServerReflectionResponse, error) {
	stream, err := r.client.ServerReflectionInfo(ctx)
	if err != nil {
		return nil, fmt.Errorf("创建反射流失败: %w", err)
	}
	defer stream.CloseSend()

	if err := stream.Send(req); err != nil {
		return nil, fmt.Errorf("发送反射请求失败: %w", err)
	}

	resp, err := stream.Recv()
	if err != nil {
		return nil, fmt.Errorf("接收反射响应失败: %w", err)
	}
	return resp, nil
}

// getFileDescriptor 通过反射获取文件描述符
func (r *GRPCReflector) getFileDescriptor(ctx context.Context, symbol string) (protoreflect.FileDescriptor, error) {
	// 发送请求
	req := &grpc_reflection_v1alpha.ServerReflectionRequest{
		MessageRequest: &grpc_reflection_v1alpha.ServerReflectionRequest_FileContainingSymbol{
			FileContainingSymbol: symbol,
		},
	}

	resp, err := r.reflectOnce(ctx, req)
	if err != nil {
		return nil, err
	}

	// 解析文件描述符
	fdResp := resp.GetFileDescriptorResponse()
	if fdResp == nil {
		return nil, fmt.Errorf("未获取到文件描述符")
	}

	// 解析proto文件
	fdProtoList := fdResp.GetFileDescriptorProto()
	if len(fdProtoList) == 0 {
		return nil, fmt.Errorf("文件描述符为空")
	}

	// 响应里带的是「目标文件 + 全部依赖」，依赖顺序不保证；只拿第一个会解析不到
	// pb/common.proto 这类导入，这里先把能解析的注册进临时注册表，再按符号取所在文件
	// [EN] The response carries the target file plus all its dependencies in no particular order;
	// taking only the first cannot resolve imports such as pb/common.proto. Register what resolves
	// into a local registry first, then look the symbol's file up by name.
	local := new(protoregistry.Files)
	resolver := chainedResolver{local: local}
	pending := make([]*descriptorpb.FileDescriptorProto, 0, len(fdProtoList))
	for _, raw := range fdProtoList {
		fdProto := &descriptorpb.FileDescriptorProto{}
		if err := proto.Unmarshal(raw, fdProto); err != nil {
			return nil, fmt.Errorf("解析文件描述符失败: %w", err)
		}
		pending = append(pending, fdProto)
	}
	for len(pending) > 0 {
		next := make([]*descriptorpb.FileDescriptorProto, 0, len(pending))
		for _, fdProto := range pending {
			if _, err := local.FindFileByPath(fdProto.GetName()); err == nil {
				continue
			}
			fileDesc, err := protodesc.NewFile(fdProto, resolver)
			if err != nil {
				next = append(next, fdProto)
				continue
			}
			if err := local.RegisterFile(fileDesc); err != nil {
				next = append(next, fdProto)
			}
		}
		if len(next) == len(pending) {
			return nil, fmt.Errorf("创建文件描述符失败: 导入的 %s 无法解析（缺少依赖或依赖成环）", next[0].GetName())
		}
		pending = next
	}

	desc, err := resolver.FindDescriptorByName(protoreflect.FullName(symbol))
	if err != nil {
		return nil, fmt.Errorf("创建文件描述符失败: %w", err)
	}
	return desc.ParentFile(), nil
}

// chainedResolver 先查本次反射拿到的文件，再查全局注册表：标准库的 timestamp、any 等
// 不会出现在响应里，交给 GlobalFiles 解析
// [EN] Resolves against the files fetched in this reflection first, then the global registry:
// well-known types such as timestamp and any never appear in the response and come from GlobalFiles
type chainedResolver struct {
	local *protoregistry.Files
}

// FindFileByPath 按路径查文件，本地优先 | [EN] Looks a file up by path, local first
func (r chainedResolver) FindFileByPath(path string) (protoreflect.FileDescriptor, error) {
	if fileDesc, err := r.local.FindFileByPath(path); err == nil {
		return fileDesc, nil
	}
	return protoregistry.GlobalFiles.FindFileByPath(path)
}

// FindDescriptorByName 按全名查符号，本地优先 | [EN] Looks a symbol up by full name, local first
func (r chainedResolver) FindDescriptorByName(name protoreflect.FullName) (protoreflect.Descriptor, error) {
	if desc, err := r.local.FindDescriptorByName(name); err == nil {
		return desc, nil
	}
	return protoregistry.GlobalFiles.FindDescriptorByName(name)
}

// ListServices 列出所有服务（可选功能）
func (r *GRPCReflector) ListServices(ctx context.Context) ([]string, error) {
	req := &grpc_reflection_v1alpha.ServerReflectionRequest{
		MessageRequest: &grpc_reflection_v1alpha.ServerReflectionRequest_ListServices{
			ListServices: "",
		},
	}

	resp, err := r.reflectOnce(ctx, req)
	if err != nil {
		return nil, err
	}

	listResp := resp.GetListServicesResponse()
	if listResp == nil {
		return nil, fmt.Errorf("未获取到服务列表")
	}

	services := make([]string, 0, len(listResp.Service))
	for _, svc := range listResp.Service {
		services = append(services, svc.Name)
	}

	return services, nil
}

// ServiceMethods 通过反射列出服务的全部方法
//
// 压测配置要求用户手填 service/method，拼错只会在发压时才发现；
// 建任务页先探测一次，直接把可选方法和入参类型列出来
func (r *GRPCReflector) ServiceMethods(ctx context.Context, service string) ([]GRPCMethodInfo, error) {
	fileDesc, err := r.getFileDescriptor(ctx, service)
	if err != nil {
		return nil, err
	}

	var svcDescriptor protoreflect.ServiceDescriptor
	services := fileDesc.Services()
	for i := 0; i < services.Len(); i++ {
		if string(services.Get(i).FullName()) == service {
			svcDescriptor = services.Get(i)
			break
		}
	}
	if svcDescriptor == nil {
		return nil, fmt.Errorf("服务不存在: %s", service)
	}

	methods := svcDescriptor.Methods()
	result := make([]GRPCMethodInfo, 0, methods.Len())
	for i := 0; i < methods.Len(); i++ {
		m := methods.Get(i)
		result = append(result, GRPCMethodInfo{
			Name:            string(m.Name()),
			FullName:        string(m.FullName()),
			Input:           string(m.Input().FullName()),
			Output:          string(m.Output().FullName()),
			ClientStreaming: m.IsStreamingClient(),
			ServerStreaming: m.IsStreamingServer(),
		})
	}
	return result, nil
}
