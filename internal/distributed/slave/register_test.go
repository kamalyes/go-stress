/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 15:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 15:50:00
 * @FilePath: \go-stress\internal\distributed\slave\register_test.go
 * @Description: 测试 register.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestIsMasterUnreachable 只有「连不上」类错误才重试注册，明确拒绝照常失败
func TestIsMasterUnreachable(t *testing.T) {
	unavailable := status.Error(codes.Unavailable, "connection refused")
	assert.True(t, isMasterUnreachable(fmt.Errorf("failed to register: %w", unavailable)))
	assert.True(t, isMasterUnreachable(status.Error(codes.DeadlineExceeded, "timeout")))
	assert.False(t, isMasterUnreachable(fmt.Errorf("failed to register: %w", status.Error(codes.PermissionDenied, "bad secret"))))
	assert.False(t, isMasterUnreachable(errors.New("registration rejected: blocked")))
}
