/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-06 00:00:00
 * @FilePath: \go-stress\executor\shared_vars_test.go
 * @Description: 共享变量表与单飞原语：整组只该做一次的动作，谁先到谁执行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSharedVarsSingleFlightExecutesOnce 并发到达的调用只该执行一次 fn
func TestSharedVarsSingleFlightExecutesOnce(t *testing.T) {
	s := NewSharedVars(map[string]string{"seed": "1"})
	observed := s.Generation()

	var calls atomic.Int64
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once

	const callers = 100
	var wg sync.WaitGroup
	var executedCount atomic.Int64
	errs := make(chan error, callers)

	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			executed, err := s.SingleFlight(context.Background(), observed, func(ctx context.Context) error {
				calls.Add(1)
				once.Do(func() { close(entered) })
				<-release
				s.Commit(map[string]string{"seed": "1", "token": "t2"})
				return nil
			})
			if executed {
				executedCount.Add(1)
			}
			if err != nil {
				errs <- err
			}
		}()
	}

	// 等第一个调用进入 fn，再放行：此时其余调用必然落在「等待」或「代数已前进」两个分支
	<-entered
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)

	assert.EqualValues(t, 1, calls.Load(), "上百个并发调用只能真正执行一次")
	assert.EqualValues(t, 1, executedCount.Load(), "只有执行者拿 executed=true")
	for err := range errs {
		require.NoError(t, err, "等待者应复用执行者的结论")
	}
	assert.Equal(t, "t2", s.Snapshot()["token"])
}

// TestSharedVarsSingleFlightSkipsWhenAdvanced 代数已前进时不该重复执行
func TestSharedVarsSingleFlightSkipsWhenAdvanced(t *testing.T) {
	s := NewSharedVars(map[string]string{"token": "t1"})
	observed := s.Generation()
	s.Commit(map[string]string{"token": "t2"})

	var calls atomic.Int64
	executed, err := s.SingleFlight(context.Background(), observed, func(ctx context.Context) error {
		calls.Add(1)
		return nil
	})

	require.NoError(t, err)
	assert.False(t, executed, "别人已经做完，本调用只需重放")
	assert.Zero(t, calls.Load())
}

// TestSharedVarsSingleFlightFailureAllowsRetry 失败不推进代数，下一次还能再试
func TestSharedVarsSingleFlightFailureAllowsRetry(t *testing.T) {
	s := NewSharedVars(map[string]string{"token": "t1"})
	observed := s.Generation()
	boom := errors.New("刷新被拒")

	var calls atomic.Int64
	executed, err := s.SingleFlight(context.Background(), observed, func(ctx context.Context) error {
		calls.Add(1)
		return boom
	})
	assert.True(t, executed)
	assert.ErrorIs(t, err, boom)
	assert.Equal(t, observed, s.Generation(), "失败不该推进代数")

	// 同一个观察值再调一次：应重新执行而不是被判成「别人已做完」
	executed, err = s.SingleFlight(context.Background(), observed, func(ctx context.Context) error {
		calls.Add(1)
		s.Commit(map[string]string{"token": "t2"})
		return nil
	})
	require.NoError(t, err)
	assert.True(t, executed)
	assert.EqualValues(t, 2, calls.Load(), "失败之后必须允许重试")
	assert.Equal(t, "t2", s.Snapshot()["token"])
}

// TestSharedVarsSingleFlightWaiterHonorsContext 等待中的调用应能被取消打断
func TestSharedVarsSingleFlightWaiterHonorsContext(t *testing.T) {
	s := NewSharedVars(nil)
	observed := s.Generation()

	entered := make(chan struct{})
	release := make(chan struct{})
	go func() {
		_, _ = s.SingleFlight(context.Background(), observed, func(ctx context.Context) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	executed, err := s.SingleFlight(ctx, observed, func(ctx context.Context) error {
		t.Error("正在执行中不应再次进入 fn")
		return nil
	})

	assert.False(t, executed)
	assert.ErrorIs(t, err, context.DeadlineExceeded, "等待者应按自己的 ctx 退出")
	close(release)
}

// TestSharedVarsSingleFlightNilReceiver 未注入共享表时退化为本地执行
func TestSharedVarsSingleFlightNilReceiver(t *testing.T) {
	var s *SharedVars

	calls := 0
	executed, err := s.SingleFlight(context.Background(), 0, func(ctx context.Context) error {
		calls++
		return nil
	})

	require.NoError(t, err)
	assert.True(t, executed, "没有共享表就没有可共享的结果，只能本地执行")
	assert.Equal(t, 1, calls)
	assert.Equal(t, uint64(0), s.Generation())
	assert.Empty(t, s.Snapshot())
}

// TestSharedVarsSyncSkipsWhenUnchanged 共享表没变时 Sync 只是一次原子读
func TestSharedVarsSyncSkipsWhenUnchanged(t *testing.T) {
	s := NewSharedVars(map[string]string{"a": "1"})
	dst := map[string]string{}

	gen := s.Sync(dst, 0)
	assert.Equal(t, "1", dst["a"])
	assert.Equal(t, s.Generation(), gen)

	// 本地改掉共享值后，同一代数再同步：不该被覆盖回去
	dst["a"] = "local"
	s.Sync(dst, gen)
	assert.Equal(t, "local", dst["a"], "代数相同说明共享表没变，不该重新合并")
}
