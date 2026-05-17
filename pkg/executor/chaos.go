/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:00:00
 * @FilePath: \go-stress\executor\chaos.go
 * @Description: 混沌注入中间件：延迟、错误响应与连接中断
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
)

// ChaosMiddleware 混沌注入中间件
//
// 放在最内层（紧贴客户端），使重试、熔断这些「被测容错逻辑」能真实感知到
// 注入的故障：先掷骰决定是否断开，再叠加延迟，最后决定是否返回错误响应
func ChaosMiddleware(cfg *config.ChaosConfig) Middleware {
	return func(next RequestHandler) RequestHandler {
		if cfg == nil || !cfg.Enabled {
			return next
		}
		return func(ctx context.Context, req *Request) (*Response, error) {
			// 1. 连接中断：不产生响应，直接以传输错误计
			if cfg.DropRate > 0 && rand.Float64() < cfg.DropRate {
				return nil, fmt.Errorf("chaos: 注入连接中断")
			}

			// 2. 延迟：基准值 + [-jitter, +jitter] 均匀抖动
			delay := cfg.Latency
			if cfg.Jitter > 0 {
				delay += time.Duration((rand.Float64()*2 - 1) * float64(cfg.Jitter))
			}
			if delay > 0 {
				timer := time.NewTimer(delay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return nil, ctx.Err()
				case <-timer.C:
				}
			}

			// 3. 错误响应：返回 500 并带上注入文案，让报告里既能看到状态码也能看到原因
			if cfg.ErrorRate > 0 && rand.Float64() < cfg.ErrorRate {
				message := cfg.ErrorMessage
				if message == "" {
					message = "chaos: 注入错误响应"
				}
				return &Response{
					StatusCode: 500,
					Body:       []byte(message),
					Duration:   delay,
				}, fmt.Errorf("%s", message)
			}

			return next(ctx, req)
		}
	}
}
