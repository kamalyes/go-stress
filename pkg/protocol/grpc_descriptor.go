/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\protocol\grpc_descriptor.go
 * @Description: 从 proto 文件动态解析方法描述符（服务未开反射时使用）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/bufbuild/protocompile"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// protoFileCache 已编译的 proto 文件描述符
//
// 客户端池里每个 Worker 各持一份 GRPCClient，都去解析同一个 proto 文件
// 会让启动阶段重复编译上千次；按绝对路径缓存，一次编译全局复用
var protoFileCache sync.Map // map[string]protoreflect.FileDescriptor

// LoadProtoMethod 从 proto 文件解析方法描述符
//
// service 支持全名（pkg.Service）与短名（Service）；方法名按 proto 里的
// 原名匹配。解析结果带流式标记，调用方据此选择一元或流式发送
func LoadProtoMethod(protoFile, service, method string) (protoreflect.MethodDescriptor, error) {
	fileDesc, err := loadProtoFile(protoFile)
	if err != nil {
		return nil, err
	}

	service = strings.TrimSpace(service)
	method = strings.TrimSpace(method)

	services := fileDesc.Services()
	var svc protoreflect.ServiceDescriptor
	for i := 0; i < services.Len(); i++ {
		candidate := services.Get(i)
		if string(candidate.FullName()) == service || string(candidate.Name()) == service {
			svc = candidate
			break
		}
	}
	if svc == nil {
		return nil, fmt.Errorf("服务不存在: %s", service)
	}

	methods := svc.Methods()
	for i := 0; i < methods.Len(); i++ {
		if string(methods.Get(i).Name()) == method {
			return methods.Get(i), nil
		}
	}
	return nil, fmt.Errorf("方法不存在: %s", method)
}

// loadProtoFile 编译并缓存 proto 文件
//
// 只把文件所在目录加入导入路径：`import "pb/common.proto"` 这类同目录
// 相对导入可直接解析，跨目录引用则需要按仓库根目录组织 proto 文件
func loadProtoFile(protoFile string) (protoreflect.FileDescriptor, error) {
	protoFile = strings.TrimSpace(protoFile)
	if protoFile == "" {
		return nil, fmt.Errorf("proto 文件路径不能为空")
	}
	abs, err := filepath.Abs(protoFile)
	if err != nil {
		return nil, fmt.Errorf("解析 proto 文件路径失败: %w", err)
	}
	if cached, ok := protoFileCache.Load(abs); ok {
		return cached.(protoreflect.FileDescriptor), nil
	}

	compiler := protocompile.Compiler{
		Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{
			ImportPaths: []string{filepath.Dir(abs)},
		}),
	}
	files, err := compiler.Compile(context.Background(), filepath.Base(abs))
	if err != nil {
		return nil, fmt.Errorf("解析 proto 文件失败: %w", err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("proto 文件没有可用的定义: %s", protoFile)
	}

	// Compile 按请求顺序返回，本次只请求了一个文件
	fileDesc := files[0]
	protoFileCache.Store(abs, protoreflect.FileDescriptor(fileDesc))
	return fileDesc, nil
}
