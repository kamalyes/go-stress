/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:22:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:26:00
 * @FilePath: \go-stress\executor\chaos_test.go
 * @Description: 混沌注入中间件测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
)

func chaosNext() RequestHandler {
	return func(_ context.Context, _ *Request) (*Response, error) {
		return &Response{StatusCode: 200}, nil
	}
}

// TestChaosDrop 断连率 100% 时请求不会到达下一层
func TestChaosDrop(t *testing.T) {
	handler := ChaosMiddleware(&config.ChaosConfig{Enabled: true, DropRate: 1})(chaosNext())
	_, err := handler(context.Background(), &Request{})
	if err == nil || !strings.Contains(err.Error(), "注入连接中断") {
		t.Fatalf("应注入连接中断，实际: %v", err)
	}
}

// TestChaosError 错误率 100% 时返回 500 与失败
func TestChaosError(t *testing.T) {
	handler := ChaosMiddleware(&config.ChaosConfig{Enabled: true, ErrorRate: 1})(chaosNext())
	resp, err := handler(context.Background(), &Request{})
	if err == nil {
		t.Fatal("应返回注入错误")
	}
	if resp == nil || resp.StatusCode != 500 {
		t.Fatalf("应返回 500 响应，实际: %+v", resp)
	}
}

// TestChaosLatency 注入延迟生效
func TestChaosLatency(t *testing.T) {
	handler := ChaosMiddleware(&config.ChaosConfig{Enabled: true, Latency: 30 * time.Millisecond})(chaosNext())
	start := time.Now()
	if _, err := handler(context.Background(), &Request{}); err != nil {
		t.Fatalf("不应失败: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 25*time.Millisecond {
		t.Fatalf("延迟未生效: %v", elapsed)
	}
}

// TestChaosDisabled 未启用时不改变请求
func TestChaosDisabled(t *testing.T) {
	handler := ChaosMiddleware(&config.ChaosConfig{Enabled: false, DropRate: 1, ErrorRate: 1})(chaosNext())
	resp, err := handler(context.Background(), &Request{})
	if err != nil || resp == nil || resp.StatusCode != 200 {
		t.Fatalf("未启用时不应注入: resp=%+v err=%v", resp, err)
	}
}
