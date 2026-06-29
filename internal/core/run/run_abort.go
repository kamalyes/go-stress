/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\internal\core\run\run_abort.go
 * @Description: 运行中止与拐点判定
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package run

import (
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// JudgeAbort 运行中停止判定：阈值熔断与破坏点，Master 对每个运行中的任务每秒调用一次
//
// 用全局聚合数据判定，而不是让每个 Slave 各看自己那一份：各节点数据量不同，
// 各自判定会出现一部分节点停了、另一部分还在压的情况
// 触发时记下原因，终态报告据此写入 aborted / breakpoint；返回的原因供 Master 打日志与停任务
//
// [EN] Stop judge (abort-on-threshold and breakpoint) called by the master once per second per running task.
func (s *RunStore) JudgeAbort(task *proto.Task, stats *proto.AggregatedStats) (string, bool) {
	if task == nil || stats == nil {
		return "", false
	}
	cfg := s.abortConfigOf(task)
	if cfg == nil {
		return "", false
	}
	if reason, stop := s.judgeBreakpoint(task, cfg); stop {
		return reason, true
	}
	if !cfg.AbortActive() {
		return "", false
	}
	if _, done := s.aborts.Load(task.Id); done {
		return "", false
	}
	started := TimeOf(task.StartedAt)
	if started.IsZero() {
		return "", false
	}
	elapsed := time.Since(started)
	report := buildReportFromStats(stats, task)
	s.applyDistribution(report, task.Id, cfg)
	info := statistics.CheckAbort(cfg.Thresholds, report, elapsed,
		statistics.AbortPolicy{Delay: cfg.AbortOnFail.Delay, MinRequests: cfg.AbortOnFail.MinRequests})
	if info == nil {
		return "", false
	}
	if _, loaded := s.aborts.LoadOrStore(task.Id, info); loaded {
		return "", false
	}
	return "阈值熔断：" + info.Reason, true
}

// judgeBreakpoint 按全部节点汇总的秒级时序判定破坏点
//
// 最后一个窗口还在等各节点上报，不完整，不参与判定
func (s *RunStore) judgeBreakpoint(task *proto.Task, cfg *config.Config) (string, bool) {
	if !cfg.BreakpointActive() || s.seriesSource == nil {
		return "", false
	}
	if _, done := s.breaks.Load(task.Id); done {
		return "", false
	}
	ts := s.seriesSource(task.Id)
	if ts == nil || len(ts.Points) < 2 {
		return "", false
	}
	points := make([]statistics.TimeSeriesPoint, 0, len(ts.Points)-1)
	for _, p := range ts.Points[:len(ts.Points)-1] {
		if p != nil {
			points = append(points, statistics.TimeSeriesPoint{T: p.T, Req: p.Req, Err: p.Err, QPS: p.Qps, P95: p.P95, VU: p.Vu})
		}
	}
	res := statistics.JudgeBreakpoint(points, ts.IntervalSec, 0, cfg.Breakpoint.Spec())
	if !res.Broke {
		return "", false
	}
	if _, loaded := s.breaks.LoadOrStore(task.Id, res); loaded {
		return "", false
	}
	return "已到破坏点：" + res.Reason, true
}

// abortConfigOf 取任务配置（带缓存）；未开启熔断返回 nil
func (s *RunStore) abortConfigOf(task *proto.Task) *config.Config {
	if v, ok := s.abortCfgs.Load(task.Id); ok {
		cfg, _ := v.(*config.Config)
		return cfg
	}
	cfg := taskConfigOf(task)
	if cfg != nil && !cfg.AbortActive() && !cfg.BreakpointActive() {
		cfg = nil
	}
	s.abortCfgs.Store(task.Id, cfg)
	return cfg
}
