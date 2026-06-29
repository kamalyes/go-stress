/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 13:00:00
 * @FilePath: \go-stress\executor\middleware.go
 * @Description: 中间件实现
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"fmt"
	"time"

	"github.com/kamalyes/go-toolbox/pkg/breaker"
)

// MiddlewareChain 中间件链
type MiddlewareChain struct {
	middlewares []Middleware
}

// NewMiddlewareChain 创建中间件链
func NewMiddlewareChain() *MiddlewareChain {
	return &MiddlewareChain{
		middlewares: make([]Middleware, 0),
	}
}

// Use 添加中间件
func (mc *MiddlewareChain) Use(m Middleware) *MiddlewareChain {
	mc.middlewares = append(mc.middlewares, m)
	return mc
}

// Build 构建最终的处理器
func (mc *MiddlewareChain) Build(handler RequestHandler) RequestHandler {
	// 从后往前包装中间件
	for i := len(mc.middlewares) - 1; i >= 0; i-- {
		handler = mc.middlewares[i](handler)
	}
	return handler
}

// BreakerMiddleware 熔断中间件
func BreakerMiddleware(circuit *breaker.Circuit) Middleware {
	return func(next RequestHandler) RequestHandler {
		return func(ctx context.Context, req *Request) (*Response, error) {
			var resp *Response
			var err error

			breakerErr := circuit.Execute(func() error {
				resp, err = next(ctx, req)
				return err
			})

			if breakerErr != nil {
				return nil, fmt.Errorf("熔断器拦截: %w", breakerErr)
			}

			return resp, err
		}
	}
}

// RetryMiddleware 重试中间件
//
// 只对传输层错误重试，且只看 ctx 是否已取消：
//
// 此前这里用的是 go-toolbox 的 retry.Runner，而那个 Runner 提供的是「超时 + panic
// 捕获」，并没有「重试」语义 —— 它把函数执行一次就返回于是 advanced.enable_retry
// 与 max_retries 写了也白写，一次失败就是一次失败，配置项完全是死的
// 重试策略本身很简单（次数 + 固定间隔），直接实现比再接一层更清楚
//
// maxRetries 为「首次之外的重试次数」，0 表示不重试
func RetryMiddleware(maxRetries int, interval time.Duration) Middleware {
	return func(next RequestHandler) RequestHandler {
		return func(ctx context.Context, req *Request) (*Response, error) {
			if maxRetries <= 0 {
				return next(ctx, req)
			}

			var resp *Response
			var err error
			for attempt := 0; attempt <= maxRetries; attempt++ {
				resp, err = next(ctx, req)
				if err == nil {
					return resp, nil
				}
				// ctx 已取消/超时就不再重试：继续打只会把取消后的失败算进统计
				if ctx.Err() != nil || attempt == maxRetries {
					break
				}
				if interval > 0 && !waitCtx(ctx, interval) {
					break
				}
			}
			return resp, err
		}
	}
}

// workerClientKey 上下文里携带 Worker 自己的连接
type workerClientKey struct{}

// withWorkerClient 让本 Worker 的请求走它自己的连接（仅会话型协议）
func withWorkerClient(ctx context.Context, client Client) context.Context {
	return context.WithValue(ctx, workerClientKey{}, client)
}

// ClientMiddleware 客户端执行中间件（最底层）
//
// 会话型协议（WebSocket / MQTT）的请求由 Worker 自己的连接发出，否则 N 个并发会挤在
// 同一条连接上，broker 只看到一个在线用户；其余协议走共享客户端与它的连接池
func ClientMiddleware(shared Client) RequestHandler {
	return func(ctx context.Context, req *Request) (*Response, error) {
		if own, ok := ctx.Value(workerClientKey{}).(Client); ok {
			return own.Send(ctx, req)
		}
		return shared.Send(ctx, req)
	}
}
