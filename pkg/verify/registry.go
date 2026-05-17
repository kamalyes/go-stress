/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-25 23:21:31
 * @FilePath: \go-stress\verify\registry.go
 * @Description: 验证器注册中心
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package verify

import (
	"fmt"
	"sort"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
)

// Verifier 验证器接口
type Verifier interface {
	// Verify 验证响应
	Verify(resp *Response) (bool, error)
}

// VerifierFactory 验证器工厂函数
type VerifierFactory func(cfg *config.VerifyConfig) Verifier

// Registry 验证器注册中心
type Registry struct {
	mu        *syncx.RWLock
	factories map[VerifyType]VerifierFactory
}

var globalRegistry = &Registry{
	mu:        syncx.NewRWLock(),
	factories: make(map[VerifyType]VerifierFactory),
}

// Register 注册验证器工厂
func Register(vType VerifyType, factory VerifierFactory) {
	globalRegistry.mu.Lock()
	defer globalRegistry.mu.Unlock()
	globalRegistry.factories[vType] = factory
}

// Get 获取验证器（通过工厂创建）
func Get(vType VerifyType, cfg *config.VerifyConfig) (Verifier, error) {
	globalRegistry.mu.RLock()
	defer globalRegistry.mu.RUnlock()

	factory, ok := globalRegistry.factories[vType]
	if !ok {
		return nil, fmt.Errorf("验证器不存在: %s", vType)
	}
	return factory(cfg), nil
}

// RegisteredTypes 返回已注册的验证类型（排序），供文档与 MCP 工具枚举
func RegisteredTypes() []VerifyType {
	globalRegistry.mu.RLock()
	defer globalRegistry.mu.RUnlock()

	types := make([]VerifyType, 0, len(globalRegistry.factories))
	for vType := range globalRegistry.factories {
		types = append(types, vType)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	return types
}

// init 自动注册所有支持的验证器类型
func init() {
	// 注册所有验证类型的工厂函数
	verifyTypes := []VerifyType{
		VerifyTypeStatusCode,
		VerifyTypeJSONPath,
		VerifyTypeContains,
		VerifyTypeRegex,
		VerifyTypeJSONSchema,
		VerifyTypeJSONValid,
		VerifyTypeJSONEqual,
		VerifyTypeJSONSubset,
		VerifyTypeHeader,
		VerifyTypeResponseTime,
		VerifyTypeResponseSize,
		VerifyTypeEmail,
		VerifyTypeIP,
		VerifyTypeURL,
		VerifyTypeUUID,
		VerifyTypeBase64,
		VerifyTypeLength,
		VerifyTypePrefix,
		VerifyTypeSuffix,
		VerifyTypeEmpty,
		VerifyTypeNotEmpty,
	}

	// 所有类型都使用 HTTPVerifier
	factory := func(cfg *config.VerifyConfig) Verifier {
		return NewHTTPVerifier(cfg)
	}

	for _, vType := range verifyTypes {
		Register(vType, factory)
	}
}
