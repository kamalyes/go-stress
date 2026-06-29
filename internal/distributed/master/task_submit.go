/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\internal\distributed\master\task_submit.go
 * @Description: 任务构建、提交与启动选项
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"encoding/json"
	"fmt"
	"strconv"

	pb "github.com/kamalyes/go-stress/apis"
	configpkg "github.com/kamalyes/go-stress/internal/config"
	_ "github.com/kamalyes/go-stress/pkg/output/all"
	"github.com/kamalyes/go-toolbox/pkg/errorx"
	"github.com/kamalyes/go-toolbox/pkg/mathx"
)

// taskTarget 任务的压测目标：单接口取完整 URL，多接口取公共 Host，都没有时取第一个接口的地址
func taskTarget(cfg *configpkg.Config) string {
	if cfg.URL != "" {
		return cfg.URL
	}
	if cfg.Host != "" {
		return cfg.Host
	}
	for _, api := range cfg.APIs {
		if api.URL != "" {
			return api.URL
		}
	}
	return ""
}

// taskDurationSeconds 估算任务时长（秒），供面板展示与容量规划读取
//
// 优先取配置里的 duration；只给了请求数时按「每并发每请求约 1 秒」粗估，
// 仍为 0 时退回 60 秒真正的停止条件由下发给 Slave 的那份配置决定，
// 此处只求「面板上的数字与实际量级一致」
func taskDurationSeconds(cfg *configpkg.Config) int {
	if cfg == nil {
		return 0
	}
	if seconds := int(cfg.Duration.Seconds()); seconds > 0 {
		return seconds
	}
	// 只配置 advanced.stages 时，总时长取各有效阶段之和，与执行器口径一致
	// [EN] With only advanced.stages configured, total duration is the sum of valid stages.
	if cfg.Advanced != nil {
		if seconds := int(cfg.Advanced.StagesDuration().Seconds()); seconds > 0 {
			return seconds
		}
	}
	if cfg.Requests == 0 {
		return 0
	}
	if cfg.Concurrency == 0 {
		return 60
	}
	if seconds := int(cfg.Requests / cfg.Concurrency); seconds > 0 {
		return seconds
	}
	return 60
}

// SubmitConfig 提交配置（推荐使用，直接接受 config.Config）
func (m *Master) SubmitConfig(cfg *configpkg.Config) (string, error) {
	// 下发前先加密连接信息里的密码/DSN：
	// 配置会经 gRPC 明文通道送到各 Slave，并在任务队列里驻留，
	// 明文密码等于把数据源账号摊在网络上
	if err := configpkg.SealConfigConnections(cfg, m.connKey); err != nil {
		return "", errorx.WrapError("failed to encrypt connection secrets", err)
	}

	// 序列化配置
	configData, err := json.Marshal(cfg)
	if err != nil {
		return "", errorx.WrapError("failed to marshal config", err)
	}

	// 转换为 Task
	task := &pb.Task{
		Id:           m.idGenerator.GenerateRequestID(),
		Protocol:     string(cfg.Protocol),
		Target:       taskTarget(cfg),
		TotalWorkers: int32(cfg.Concurrency),
		// 此前这里填的是 cfg.Requests —— 把「请求数」当成「时长（秒）」，
		// 面板与容量规划读到的时长于是完全对不上
		Duration:   int32(taskDurationSeconds(cfg)),
		ConfigData: configData,
	}

	if err := m.SubmitTask(task); err != nil {
		return "", err
	}

	return task.Id, nil
}

// SubmitTask 提交任务（不立即执行,等待手动启动）
func (m *Master) SubmitTask(task *pb.Task) error {
	return m.SubmitTaskWithOptions(task, false)
}

// SubmitTaskWithOptions 提交任务并指定是否自动执行
func (m *Master) SubmitTaskWithOptions(task *pb.Task, autoStart bool) error {
	// 使用 mathx.IfEmpty 确保有 task.ID
	task.Id = mathx.IfEmpty(task.Id, m.idGenerator.GenerateRequestID())

	// 提交到任务队列
	if err := m.taskQueue.Submit(task); err != nil {
		return errorx.WrapError("failed to submit task", err)
	}

	// 根据参数决定是否立即执行
	if autoStart {
		go m.processTask(task)
	} else {
		m.logger.InfoKV("Task submitted, waiting for manual start",
			"task_id", task.Id,
			"required_slaves", m.getRequiredSlaveCount(task),
			"available_slaves", m.slavePool.Count())
	}

	return nil
}

// GenerateTaskID 生成任务ID（对外暴露）
func (m *Master) GenerateTaskID() string {
	return m.idGenerator.GenerateRequestID()
}

// BuildTask 由配置构建可下发的任务
//
// 控制台试跑与计划执行共用同一份构造逻辑：凭证注入、连接信息加密、
// 时长估算与目标速率元数据都在这里完成，两条入口因此不会给出不同的任务
func (m *Master) BuildTask(cfg *configpkg.Config) (*pb.Task, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	// 凭证注入：把 {{env "X"}} / {{.Env.X}} 换成控制台凭证库里的实际值
	//
	// 必须在加密连接信息之前完成：凭证可能正是 connections.password 的来源，
	// 替换之后再 seal，密文里才是最终值
	if m.secretApplier != nil {
		if applied := m.secretApplier.Apply(cfg); len(applied) > 0 {
			m.logger.DebugKV("已注入控制台凭证", "keys", applied)
		}
	}

	// 下发前加密连接信息里的密码/DSN
	//
	// 任务配置会经 gRPC 明文通道送到各 Slave，并在任务队列里驻留；
	// Slave 用同一把密钥解开再连库，网络与内存里都不出现明文
	if err := configpkg.SealConfigConnections(cfg, m.connKey); err != nil {
		return nil, fmt.Errorf("failed to encrypt connection secrets: %w", err)
	}

	configData, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}

	task := &pb.Task{
		Id:           m.idGenerator.GenerateRequestID(),
		Protocol:     string(cfg.Protocol),
		Target:       taskTarget(cfg),
		TotalWorkers: int32(cfg.Concurrency),
		Duration:     int32(taskDurationSeconds(cfg)),
		ConfigData:   configData,
		Metadata:     map[string]string{},
	}
	if cfg.Advanced != nil {
		task.RampUp = int32(cfg.Advanced.RampUp.Seconds())
		// 目标速率写进元数据：/metrics 的 expected_qps 与容量规划都要读它
		// （分阶段负载取峰值，固定速率取 target_qps）
		target := cfg.Advanced.TargetQPS
		if peak := cfg.Advanced.StagesPeakQPS(); peak > target {
			target = peak
		}
		if target > 0 {
			task.Metadata["target_qps"] = strconv.FormatFloat(target, 'f', -1, 64)
		}
	}

	return task, nil
}

// TaskStartOptions 任务启动选项
type TaskStartOptions struct {
	SlaveIDs    []string // 指定 Slave ID 列表（可选）
	SlaveRegion string   // 指定区域（可选）
}

// StartTaskWithOptions 启动指定任务（支持 Slave 过滤）
func (m *Master) StartTaskWithOptions(taskID string, options *TaskStartOptions) error {
	task, exists := m.taskQueue.Get(taskID)
	if !exists {
		return fmt.Errorf("task %s not found", taskID)
	}

	if task.State != pb.TaskState_TASK_STATE_PENDING {
		return fmt.Errorf("task %s is not in pending state (current: %s)", taskID, task.State)
	}

	// 根据选项过滤 Slave
	var slaves []*pb.SlaveInfo
	if options != nil {
		slaves = m.filterSlaves(options)
		if len(slaves) == 0 {
			return fmt.Errorf("no slaves match the filter criteria")
		}
	} else {
		// 使用默认策略选择 Slave
		required := m.getRequiredSlaveCount(task)
		slaves = m.slavePool.Select(required)
		if len(slaves) == 0 {
			return fmt.Errorf("no available slaves")
		}
	}

	m.logger.InfoKV("Task starting",
		"task_id", taskID,
		"slave_count", len(slaves),
		"slave_ids", m.getSlaveIDs(slaves))

	// 异步执行任务（传入过滤后的 Slave 列表）
	go m.processTaskWithSlaves(task, slaves)

	// 建档：此时任务已进入 running，Run 记录从这一刻开始可查
	if m.runRecorder != nil {
		m.runRecorder.Observe(task)
	}

	return nil
}

// filterSlaves 根据选项过滤 Slave
func (m *Master) filterSlaves(options *TaskStartOptions) []*pb.SlaveInfo {
	// 被驱逐的节点连手工指定也不能分配：否则「驱逐」在指定 ID 的入口直接失效
	allSlaves := make([]*pb.SlaveInfo, 0)
	for _, slave := range m.slavePool.GetAllSlaves() {
		if slave.Draining {
			continue
		}
		allSlaves = append(allSlaves, slave)
	}
	var filtered []*pb.SlaveInfo

	m.logger.DebugKV("Filtering slaves",
		"total_slaves", len(allSlaves),
		"requested_ids", options.SlaveIDs,
		"requested_region", options.SlaveRegion)

	// 如果指定了 Slave ID 列表
	if len(options.SlaveIDs) > 0 {
		slaveIDSet := make(map[string]bool)
		for _, id := range options.SlaveIDs {
			slaveIDSet[id] = true
		}

		for _, slave := range allSlaves {
			m.logger.DebugKV("Checking slave",
				"slave_id", slave.Id,
				"state", slave.State,
				"requested", slaveIDSet[slave.Id])

			if slaveIDSet[slave.Id] && slave.State == pb.AgentState_AGENT_STATE_IDLE {
				filtered = append(filtered, slave)
			}
		}

		m.logger.DebugKV("Filtered slaves by ID",
			"requested_count", len(options.SlaveIDs),
			"matched_count", len(filtered))
		return filtered
	}

	// 如果指定了区域
	if options.SlaveRegion != "" {
		for _, slave := range allSlaves {
			if slave.Region == options.SlaveRegion && slave.State == pb.AgentState_AGENT_STATE_IDLE {
				filtered = append(filtered, slave)
			}
		}
		return filtered
	}

	// 没有过滤条件，返回所有空闲 Slave
	for _, slave := range allSlaves {
		if slave.State == pb.AgentState_AGENT_STATE_IDLE {
			filtered = append(filtered, slave)
		}
	}
	return filtered
}

// getSlaveIDs 提取 Slave ID 列表
func (m *Master) getSlaveIDs(slaves []*pb.SlaveInfo) []string {
	ids := make([]string, len(slaves))
	for i, slave := range slaves {
		ids[i] = slave.Id
	}
	return ids
}

// StartAllPendingTasks 启动所有待执行的任务
func (m *Master) StartAllPendingTasks() (started []string, failed map[string]string) {
	pendingTasks := m.taskQueue.GetPending()
	started = make([]string, 0)
	failed = make(map[string]string)

	for _, task := range pendingTasks {
		if err := m.StartTaskWithOptions(task.Id, nil); err != nil {
			failed[task.Id] = err.Error()
			m.logger.WarnKV("Failed to start task", "task_id", task.Id, "error", err)
		} else {
			started = append(started, task.Id)
		}
	}

	return started, failed
}
