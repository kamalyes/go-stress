/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\executor\ratelimit_stage_test.go
 * @Description: 分阶段限流器插值测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStageRateLimiterQPSAt 校验阶段内线性插值与阶段后保持末值
func TestStageRateLimiterQPSAt(t *testing.T) {
	limiter := NewStageRateLimiter([]config.Stage{
		{Duration: time.Second, TargetQPS: 100},
		{Duration: time.Second, TargetQPS: 200},
	})
	require.NotNil(t, limiter)
	assert.InDelta(t, 200, limiter.QPS(), 0.001, "QPS 取峰值")

	assert.InDelta(t, 50, limiter.qpsAt(500*time.Millisecond), 0.001, "第一阶段中点")
	assert.InDelta(t, 150, limiter.qpsAt(1500*time.Millisecond), 0.001, "第二阶段中点")
	assert.InDelta(t, 200, limiter.qpsAt(5*time.Second), 0.001, "超出后保持末阶段速率")
	assert.InDelta(t, 0, limiter.qpsAt(0), 0.001, "起点为 0")
}

// TestStageRateLimiterInvalid 无效阶段退化为不限速，避免 1 QPS 跑完整场
func TestStageRateLimiterInvalid(t *testing.T) {
	assert.Nil(t, NewStageRateLimiter(nil))
	assert.Nil(t, NewStageRateLimiter([]config.Stage{
		{Duration: 0, TargetQPS: 100},
		{Duration: time.Second, TargetQPS: 0},
	}))
}

// TestStageRateLimiterTimeForRequest 第 n 个请求的时刻由速率曲线积分反解
//
// 从 0 线性爬到 100 QPS、跨度 0.5s：累计需求 F(t)=100t²，
// 第 1 个请求应在 0.1s、第 25 个应在 0.5s（整段恰好放出 25 个）
func TestStageRateLimiterTimeForRequest(t *testing.T) {
	limiter := NewStageRateLimiter([]config.Stage{{Duration: 500 * time.Millisecond, TargetQPS: 100}})
	require.NotNil(t, limiter)

	assert.InDelta(t, 0.1, limiter.timeForRequest(1), 1e-6, "第 1 个请求的时刻")
	assert.InDelta(t, 0.25, limiter.timeForRequest(6.25), 1e-6, "累计需求 6.25 时应在 0.25s")
	assert.InDelta(t, 0.5, limiter.timeForRequest(25), 1e-6, "整段刚好 25 个请求")

	// 超出全部阶段后按末阶段速率匀速继续
	assert.InDelta(t, 1.5, limiter.timeForRequest(125), 1e-6, "之后每秒 100 个")
}

// TestStageRateLimiterRampThroughput 爬坡阶段真按曲线放行，不会被起步下限拖成 1 QPS
//
// 此前是「上一个时刻 + 当下速率对应的间隔」，起点速率 0 兜底成 1 QPS，
// 游标立刻被推后一整秒：5s→10、5s→50 的两段配置，十秒里只发出 10 个请求
//
// 断言只卡「远高于 1 QPS」这个质变点，不做精确值比对：Windows CI 的定时器
// 粒度约 15ms，精确断言会把一个正确实现判成失败（本用例最初写 InDelta(25,3)，
// 在 Windows runner 上就是这类抖动）
func TestStageRateLimiterRampThroughput(t *testing.T) {
	limiter := NewStageRateLimiter([]config.Stage{{Duration: 500 * time.Millisecond, TargetQPS: 100}})
	require.NotNil(t, limiter)

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	var granted atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for released(limiter, ctx) {
				granted.Add(1)
			}
		}()
	}
	wg.Wait()

	total := granted.Load()
	// 曲线面积约 25 个；旧实现只有 1 个下限取 8 已经能锁住回归，
	// 又留足调度抖动与计时器粒度的余量
	assert.GreaterOrEqual(t, total, int64(8), "500ms 内的放行数应贴合曲线面积，而不是 1 QPS")
}

// TestStageRateLimiterCoolDown 速率下调的阶段同样按积分反解，不会算成负间隔
func TestStageRateLimiterCoolDown(t *testing.T) {
	limiter := NewStageRateLimiter([]config.Stage{
		{Duration: time.Second, TargetQPS: 100},
		{Duration: time.Second, TargetQPS: 10},
	})
	require.NotNil(t, limiter)

	// 第一段累计 50 个；第二段从 100 降到 10，平均 55，共 55 个
	assert.InDelta(t, 1.0, limiter.timeForRequest(50), 1e-6, "第一段结束时刻")
	assert.InDelta(t, 2.0, limiter.timeForRequest(105), 1e-6, "第二段结束时刻")
	// 末段速率 10 QPS：再多 10 个需要 1 秒
	assert.InDelta(t, 3.0, limiter.timeForRequest(115), 1e-6, "之后按末阶段速率匀速")
}

// TestStageRateLimiterStepMode 阶梯模式整段保持目标速率，到点直接切下一档
func TestStageRateLimiterStepMode(t *testing.T) {
	limiter := NewStageRateLimiter([]config.Stage{
		{Duration: time.Second, TargetQPS: 10, Mode: config.StageModeStep},
		{Duration: time.Second, TargetQPS: 20, Mode: config.StageModeStep},
		{Duration: time.Second, TargetQPS: 30, Mode: config.StageModeStep},
	})
	require.NotNil(t, limiter)

	assert.InDelta(t, 10, limiter.qpsAt(500*time.Millisecond), 1e-6, "第一阶段整段保持 10 QPS")
	assert.InDelta(t, 20, limiter.qpsAt(1500*time.Millisecond), 1e-6, "第二阶段整段保持 20 QPS")
	assert.InDelta(t, 30, limiter.qpsAt(2500*time.Millisecond), 1e-6, "第三阶段整段保持 30 QPS")
	assert.InDelta(t, 30, limiter.qpsAt(10*time.Second), 1e-6, "超出后保持末阶段速率")

	assert.InDelta(t, 0.1, limiter.timeForRequest(1), 1e-6, "第 1 个请求在 0.1s")
	assert.InDelta(t, 1.0, limiter.timeForRequest(10), 1e-6, "第 10 个请求在 1.0s 收尾")
	assert.InDelta(t, 1.05, limiter.timeForRequest(11), 1e-6, "第 11 个请求切到 20 QPS")
	assert.InDelta(t, 2.0, limiter.timeForRequest(30), 1e-6, "第二阶段结束时刻")
	assert.InDelta(t, 2.1, limiter.timeForRequest(33), 1e-6, "第 33 个请求切到 30 QPS")
}
