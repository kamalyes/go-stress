/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\executor\middleware_test.go
 * @Description: 重试中间件行为测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestRetryMiddlewareRetriesUntilSuccess 失败后按次数重试，成功后立即返回
func TestRetryMiddlewareRetriesUntilSuccess(t *testing.T) {
	var calls atomic.Int64
	handler := RetryMiddleware(3, 0)(func(ctx context.Context, req *Request) (*Response, error) {
		if calls.Add(1) < 3 {
			return nil, errors.New("boom")
		}
		return &Response{StatusCode: 200}, nil
	})

	resp, err := handler(context.Background(), &Request{})
	assert.NoError(t, err, "第 3 次应成功")
	assert.EqualValues(t, 3, calls.Load(), "首次 + 2 次重试")
	assert.Equal(t, 200, resp.StatusCode)
}

// TestRetryMiddlewareExhausted 重试次数用尽后返回最后一次的错误，且不多发
func TestRetryMiddlewareExhausted(t *testing.T) {
	var calls atomic.Int64
	handler := RetryMiddleware(2, 0)(func(ctx context.Context, req *Request) (*Response, error) {
		calls.Add(1)
		return nil, errors.New("always")
	})

	_, err := handler(context.Background(), &Request{})
	assert.Error(t, err)
	assert.EqualValues(t, 3, calls.Load(), "maxRetries=2 表示总共 3 次尝试")
}

// TestRetryMiddlewareDisabled maxRetries<=0 时只执行一次
func TestRetryMiddlewareDisabled(t *testing.T) {
	var calls atomic.Int64
	handler := RetryMiddleware(0, 0)(func(ctx context.Context, req *Request) (*Response, error) {
		calls.Add(1)
		return nil, errors.New("boom")
	})

	_, err := handler(context.Background(), &Request{})
	assert.Error(t, err)
	assert.EqualValues(t, 1, calls.Load())
}

// TestRetryMiddlewareStopsOnCancel ctx 取消后不再重试，避免把取消后的失败算进统计
func TestRetryMiddlewareStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var calls atomic.Int64
	handler := RetryMiddleware(5, 10*time.Millisecond)(func(ctx context.Context, req *Request) (*Response, error) {
		calls.Add(1)
		cancel() // 第一次就取消
		return nil, ctx.Err()
	})

	_, err := handler(ctx, &Request{})
	assert.Error(t, err)
	assert.EqualValues(t, 1, calls.Load(), "取消后必须停止重试")
}
