/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\distributed\master\ports.go
 * @Description: 调度层接受装配层注入的窄端口：运行记录与凭证注入，避免依赖 core 具体实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	proto "github.com/kamalyes/go-stress/apis"
	configpkg "github.com/kamalyes/go-stress/internal/config"
)

// RunRecorder 运行记录端口：调度层只负责在任务状态变化时通知，不持有存储
//
// [EN] Run record port: master only reports task state transitions and owns no storage.
type RunRecorder interface {
	// Observe 记录任务状态变化 | [EN] records a task state change
	Observe(task *proto.Task) *proto.RunRecord
	// FinalizeAsync 延迟生成终态报告 | [EN] schedules terminal report generation
	FinalizeAsync(taskID string, getTask func(string) (*proto.Task, bool),
		getStats func(string) (*proto.AggregatedStats, bool))
	// Get 查询单轮运行记录 | [EN] looks up one run record
	Get(taskID string) (*proto.RunRecord, bool)
	// Cleanup 清理过期运行记录与产物 | [EN] removes expired records and artifacts
	Cleanup()
}

// SecretApplier 凭证注入端口：构建任务前把配置里的凭证模板替换成实际值
//
// [EN] Secret injection port applied to a config before building a task.
type SecretApplier interface {
	// Apply 替换配置中的凭证模板并返回命中的凭证名 | [EN] replaces secret templates and returns used keys
	Apply(cfg *configpkg.Config) []string
}

// SetRunRecorder 注入运行记录端口
//
// [EN] Injects the run recorder port.
func (m *Master) SetRunRecorder(r RunRecorder) {
	m.runRecorder = r
}

// SetSecretApplier 注入凭证注入端口
//
// [EN] Injects the secret applier port.
func (m *Master) SetSecretApplier(s SecretApplier) {
	m.secretApplier = s
}

// AbortJudge 阈值熔断判定端口：返回需要中止的原因
//
// 判定口径（达标线解析、报告构建）在运行记录层，调度层只负责按时巡检与停任务
//
// [EN] Abort-on-threshold judge port; returns the reason when the task should be stopped.
type AbortJudge func(task *proto.Task, stats *proto.AggregatedStats) (reason string, abort bool)

// SetAbortJudge 注入阈值熔断判定
//
// [EN] Injects the abort-on-threshold judge.
func (m *Master) SetAbortJudge(j AbortJudge) {
	m.abortJudge = j
}
