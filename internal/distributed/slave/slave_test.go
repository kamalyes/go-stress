/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 15:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 15:50:00
 * @FilePath: \go-stress\distributed\slave\slave_test.go
 * @Description: Slave 分布式并发覆盖逻辑测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"context"
	"net"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/stretchr/testify/require"

	"github.com/stretchr/testify/assert"
)

// stubListenRetry 缩短退避并替换 listenFunc，返回还原函数
func stubListenRetry(t *testing.T, fn func(addr string) (net.Listener, error), window time.Duration) {
	t.Helper()
	origFn, origFirst, origMax, origWindow := listenFunc, listenRetryFirst, listenRetryMax, listenRetryWindow
	listenFunc, listenRetryFirst, listenRetryMax, listenRetryWindow = fn, time.Millisecond, 2*time.Millisecond, window
	t.Cleanup(func() {
		listenFunc, listenRetryFirst, listenRetryMax, listenRetryWindow = origFn, origFirst, origMax, origWindow
	})
}

func TestListenWithRetryWaitsForBusyPort(t *testing.T) {
	calls := 0
	stubListenRetry(t, func(addr string) (net.Listener, error) {
		calls++
		if calls < 3 {
			return nil, &net.OpError{Op: "listen", Err: os.NewSyscallError("bind", syscall.EADDRINUSE)}
		}
		return net.Listen("tcp", "127.0.0.1:0")
	}, time.Second)

	s := &Slave{config: &common.SlaveConfig{GRPCPort: 19091}, info: &pb.SlaveInfo{Id: "t"}, logger: logger.NewEmptyLogger()}
	lis, err := s.listenWithRetry(context.Background())
	require.NoError(t, err)
	defer lis.Close()
	assert.Equal(t, 3, calls, "端口被占用时应重试直到成功")
}

func TestListenWithRetryGivesUp(t *testing.T) {
	busy := &net.OpError{Op: "listen", Err: os.NewSyscallError("bind", syscall.EADDRINUSE)}
	stubListenRetry(t, func(string) (net.Listener, error) { return nil, busy }, 20*time.Millisecond)
	s := &Slave{config: &common.SlaveConfig{GRPCPort: 19091}, info: &pb.SlaveInfo{Id: "t"}, logger: logger.NewEmptyLogger()}
	_, err := s.listenWithRetry(context.Background())
	require.Error(t, err)
	assert.ErrorIs(t, err, syscall.EADDRINUSE, "超过等待窗口应返回原始错误")
}

func TestListenWithRetryNoRetryOnOtherErrors(t *testing.T) {
	calls := 0
	stubListenRetry(t, func(string) (net.Listener, error) {
		calls++
		return nil, &net.OpError{Op: "listen", Err: os.NewSyscallError("bind", syscall.EACCES)}
	}, time.Second)
	s := &Slave{config: &common.SlaveConfig{GRPCPort: 80}, info: &pb.SlaveInfo{Id: "t"}, logger: logger.NewEmptyLogger()}
	_, err := s.listenWithRetry(context.Background())
	require.Error(t, err)
	assert.Equal(t, 1, calls, "权限不足等错误不应重试")
}
