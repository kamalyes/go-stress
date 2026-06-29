/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\distributed\master\task_ops.go
 * @Description: 任务的领域操作：按配置创建、复制配置重试，HTTP 与 control 的 RPC 共用同一份实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"errors"
	"fmt"
	"os"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
)

// 任务领域操作的可预期失败
//
// 调用方（HTTP handler / RPC）据此映射状态码，不必再各写一份状态判断。
//
// [EN] Expected failures of the task domain operations. Callers (HTTP handlers and RPCs) map them to status
// [EN] codes instead of repeating the state checks.
var (
	// ErrTaskNotFound 任务不存在 | [EN] task not found
	ErrTaskNotFound = errors.New("task not found")
	// ErrTaskConfigInvalid 任务配置无法解析 | [EN] task config cannot be parsed
	ErrTaskConfigInvalid = errors.New("invalid task config")
	// ErrTaskNotRetryable 任务不是终态，不能重试 | [EN] task is not in a retryable state
	ErrTaskNotRetryable = errors.New("task is not retryable")
)

// CreateTaskFromConfig 解析配置、入库排队，并为运行历史建档
//
// 只创建不启动：是否分发由调用方显式触发。
//
// [EN] Parses the config, queues the task and records it for the run history. It never starts the task;
// [EN] dispatching is an explicit follow-up call.
func (m *Master) CreateTaskFromConfig(configFile string) (*proto.Task, error) {
	task, err := loadTaskFromConfig(m, configFile)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTaskConfigInvalid, err)
	}
	if err := m.GetTaskQueue().Submit(task); err != nil {
		return nil, fmt.Errorf("创建任务失败: %w", err)
	}
	// Run 记录建档：即使还没启动，也能在历史列表里看到这份待执行配置
	if m.runRecorder != nil {
		m.runRecorder.Observe(task)
	}
	m.logger.InfoKV("Task created", "task_id", task.Id, "protocol", task.Protocol)
	return task, nil
}

// RetryTask 复制原任务配置生成一条新记录
//
// 只有终态任务可以重试；新任务带上 retry 元数据，便于追踪来源。
//
// [EN] Copies the config of a terminal task into a new record carrying retry metadata so its origin stays
// [EN] traceable.
func (m *Master) RetryTask(taskID string) (*proto.Task, error) {
	oldTask, ok := m.GetTaskQueue().Get(taskID)
	if !ok || oldTask == nil {
		return nil, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}

	switch oldTask.State {
	case proto.TaskState_TASK_STATE_COMPLETED, proto.TaskState_TASK_STATE_FAILED, proto.TaskState_TASK_STATE_STOPPED:
	default:
		return nil, fmt.Errorf("%w: task is %s, can only retry completed/failed/stopped tasks",
			ErrTaskNotRetryable, oldTask.State)
	}

	task := &proto.Task{
		Id:           m.idGenerator.GenerateRequestID(),
		Protocol:     oldTask.Protocol,
		Target:       oldTask.Target,
		TotalWorkers: oldTask.TotalWorkers,
		ConfigData:   oldTask.ConfigData,
		Metadata: map[string]string{
			"retry_from":   oldTask.Id,
			"retry_reason": string(oldTask.State),
		},
	}
	if err := m.GetTaskQueue().Submit(task); err != nil {
		return nil, fmt.Errorf("提交重试任务失败: %w", err)
	}
	m.logger.InfoKV("Retry task created", "original_task_id", oldTask.Id, "new_task_id", task.Id)
	return task, nil
}

// loadTaskFromConfig 解析任务配置(支持 YAML 字符串、JSON 字符串或文件路径)
//
// 放在包级而不是 HTTP 服务器的方法上：control 侧 CreateTask 走 RPC，同样需要这份解析，
// 与 HTTP 边缘共用一处，不复制配置加载流程。
//
// [EN] Resolves a task config (YAML string, JSON string or file path). It lives at package level because
// [EN] CreateTask on the control side needs the same parsing over RPC, so the loader is shared, not copied.
func loadTaskFromConfig(m *Master, configInput string) (*proto.Task, error) {
	// 创建配置加载器（复用单机模式的完整逻辑）
	loader := config.NewLoader()

	var cfg *config.Config
	var err error

	// 优先尝试作为文件路径
	if _, statErr := os.Stat(configInput); statErr == nil {
		// 使用标准 LoadFromFile，包含完整的变量解析、API合并、验证流程
		cfg, err = loader.LoadFromFile(configInput)
		if err != nil {
			return nil, fmt.Errorf("failed to load config file: %w", err)
		}
		return m.BuildTask(cfg)
	}

	// 不是文件，尝试作为 YAML 字符串解析
	cfg, err = loader.LoadFromBytes([]byte(configInput), "yaml")
	if err == nil {
		return m.BuildTask(cfg)
	}
	yamlErr := err

	// YAML 解析失败，尝试 JSON
	cfg, err = loader.LoadFromBytes([]byte(configInput), "json")
	if err == nil {
		return m.BuildTask(cfg)
	}
	jsonErr := err

	return nil, fmt.Errorf("invalid config: YAML error: %v, JSON error: %v", yamlErr, jsonErr)
}
