/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\plan\ports.go
 * @Description: 计划领域依赖的调度窄端口：建任务、入队、启动、停止与运行记录，由装配层注入
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
)

// TaskRuntime 计划执行所需的调度端口
//
// [EN] Scheduling port required by plan execution.
type TaskRuntime interface {
	BuildTask(cfg *config.Config) (*proto.Task, error)
	SubmitTask(task *proto.Task) error
	GetTask(taskID string) (*proto.Task, bool)
	CancelTask(taskID string) error
	StartTask(taskID string, slaveIDs []string, region string) error
	StopTask(taskID string) error
	ObserveRun(task *proto.Task)
	GetRun(taskID string) (*proto.RunRecord, bool)
}
