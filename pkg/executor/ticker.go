/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\executor\ticker.go
 * @Description: 后台保活任务（script.tick + script.on_tick）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// maxTickBackoffShift 连续失败时的最大退避倍数（按 2 的幂算）
const maxTickBackoffShift = 3

// ScriptTicker 后台保活任务
//
// 全局只有一个：整个压测共用一份会话，因此也只该有一个人去换它
// 让每个 Worker 各起一个定时器是这类需求最容易踩的坑——
// -c 1000 时等于每 30 秒把同一个保活接口打 1000 次
//
// 与请求钩子的分工：
//   - 保活任务负责「过期之前换好」，写进跨 Worker 的共享变量表
//   - 请求侧命中触发状态码时的令牌续期负责「万一还是过期了」的兜底
type ScriptTicker struct {
	hooks   *scriptHooks
	session scripting.Session
	// ticker 同一份运行态的后台入口（所有内置引擎都实现）
	ticker    scripting.Ticker
	statics   map[string]string
	shared    *SharedVars
	collector *statistics.Collector
	logger    logger.ILogger

	// ready 是否已经成功执行过一轮（只在本协程内读写）
	ready bool
}

// NewScriptTicker 创建后台保活任务
//
// 没有配置 on_tick 时返回 nil：调用方 Start 一个 nil 接收者是安全的，
// 因此「有没有配保活」不需要在调用处再判一次
func NewScriptTicker(runner *ScriptRunner, shared *SharedVars,
	collector *statistics.Collector, log logger.ILogger) *ScriptTicker {
	hooks := runner.GlobalTickHooks()
	if hooks == nil {
		return nil
	}
	session := hooks.Engine.NewSession(scripting.SessionOptions{
		Logger:  log,
		Statics: runner.Statics(),
		Command: hooks.Command,
		Env:     hooks.Env,
	})
	ticker, ok := session.(scripting.Ticker)
	if !ok {
		// 新引擎若没实现后台入口，宁可不跑也不要假装在跑
		session.Close()
		log.Warnf("⚠️  脚本引擎 %q 不支持后台保活，script.on_tick 已忽略", hooks.Engine.Name())
		return nil
	}
	return &ScriptTicker{
		hooks:     hooks,
		session:   session,
		ticker:    ticker,
		statics:   runner.Statics(),
		shared:    shared,
		collector: collector,
		logger:    log,
	}
}

// Interval 保活任务的执行间隔
func (t *ScriptTicker) Interval() time.Duration {
	if t == nil {
		return 0
	}
	return t.hooks.TickInterval
}

// Start 启动后台协程，返回的函数会取消并等待它退出
//
// 首轮同步执行：压测开跑前就把会话准备好否则前几百条请求会拿着空令牌打过去——
// 一条失败不算事故，一片 401 才是；首轮失败只记一条告警，之后交给退避重试
//
// 停止必须是「先停后关」：退出时如果直接关掉运行态，正在执行的保活脚本
// 会撞上已经释放的 VM/解释器
func (t *ScriptTicker) Start(ctx context.Context) func() {
	if t == nil || t.Interval() <= 0 {
		return func() {}
	}
	if err := t.runOnce(ctx); err != nil && ctx.Err() == nil {
		if errors.Is(err, scripting.ErrTickNotDeclared) {
			// 脚本没写保活入口：不必起循环，也不该按间隔反复失败刷日志
			t.logger.Warnf("⚠️  后台保活任务已停止: %v", err)
			t.session.Close()
			return func() {}
		}
		t.warnFailure(err, 1)
	}

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		t.loop(runCtx)
	}()
	return func() {
		cancel()
		<-done
	}
}

// loop 按间隔执行保活脚本，失败按指数退避
func (t *ScriptTicker) loop(ctx context.Context) {
	defer t.session.Close()

	interval := t.Interval()
	failures := 0
	// 首轮已在 Start 里同步跑过，这里从「一个间隔之后」开始
	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if ctx.Err() != nil {
			return
		}

		err := t.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, scripting.ErrTickNotDeclared) {
			// 脚本没写保活入口：继续按间隔空跑没有意义，只会把日志刷满
			t.logger.Warnf("⚠️  后台保活任务已停止: %v", err)
			return
		}

		wait := interval
		if err != nil {
			failures++
			t.warnFailure(err, failures)
			wait = tickBackoff(interval, failures)
		} else {
			if failures > 0 {
				t.logger.Infof("✅ 后台保活任务已恢复（此前连续失败 %d 次）", failures)
			}
			failures = 0
		}
		timer.Reset(wait)
	}
}

// runOnce 执行一遍保活脚本，成功时把结果写回共享变量表
func (t *ScriptTicker) runOnce(ctx context.Context) error {
	vars := t.shared.Snapshot()
	// 静态变量兜底：保活脚本要读配置里的 base_url / 凭证之类，
	// 但共享表里已有的值优先——那才是运行期最新的
	for key, value := range t.statics {
		if _, ok := vars[key]; !ok {
			vars[key] = value
		}
	}

	start := time.Now()
	err := t.ticker.Tick(ctx, t.hooks.Tick, t.hooks.TickTimeout, vars)
	if err != nil {
		t.collector.AddScriptTick(true)
		return err
	}

	t.shared.Commit(vars)
	t.collector.AddScriptTick(false)

	if !t.ready {
		t.ready = true
		t.logger.InfoKV("🫀 后台保活任务已就绪",
			"interval", t.Interval(), "cost", time.Since(start))
	} else {
		t.logger.Debugf("🫀 后台保活任务执行成功（耗时 %s）", time.Since(start))
	}
	return nil
}

// warnFailure 输出失败日志，同一种失败连续出现时限频
func (t *ScriptTicker) warnFailure(err error, failures int) {
	if failures <= 3 || failures%10 == 0 {
		t.logger.Warnf("⚠️  后台保活任务执行失败（连续 %d 次）: %v", failures, err)
	}
}

// tickBackoff 连续失败后的等待时间：每次翻倍，最多 8 个间隔
//
// 保活脚本失败通常是「对端挂了」：继续按原间隔猛打既没用，也会把
// 对方的错误日志淹掉；退避一轮再试，恢复后立刻回到正常间隔
func tickBackoff(interval time.Duration, failures int) time.Duration {
	if failures <= 1 {
		return interval
	}
	limit := interval << maxTickBackoffShift
	wait := interval
	for i := 1; i < failures && wait < limit; i++ {
		wait <<= 1
	}
	if wait > limit {
		wait = limit
	}
	return wait
}
