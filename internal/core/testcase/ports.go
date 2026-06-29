/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\ports.go
 * @Description: 用例领域依赖的窄端口：调度、运行记录与凭证，由装配层注入
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
)

// SecretApplier 凭证注入端口
//
// [EN] Secret injection port.
type SecretApplier interface {
	Apply(cfg *config.Config) []string
}

// SecretLookup 凭证存在性查询端口
//
// [EN] Secret existence lookup port.
type SecretLookup interface {
	Has(name string) bool
}

// SecretStore 凭证查询与注入端口的合集
//
// [EN] Combined secret lookup and injection port.
type SecretStore interface {
	SecretLookup
	SecretApplier
}

// RunLookup 运行记录查询端口
//
// [EN] Run record lookup port.
type RunLookup interface {
	Get(taskID string) (*proto.RunRecord, bool)
	List() []*proto.RunRecord
}

// TaskLookup 任务查询端口
//
// [EN] Task lookup port.
type TaskLookup interface {
	Get(taskID string) (*proto.Task, bool)
}

// TaskRuntime 调度端口：用例试跑所需的建任务、入队、建档与启动
//
// [EN] Scheduling port for case runs: build a task, enqueue it, record it and start it.
type TaskRuntime interface {
	BuildTask(cfg *config.Config) (*proto.Task, error)
	SubmitTask(task *proto.Task) error
	ObserveRun(task *proto.Task)
	StartTask(taskID string, slaveIDs []string, region string) error
}
