/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\internal\distributed\slave\task_exec.go
 * @Description: 子任务执行、停止与完成上报
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/executor"
	"github.com/kamalyes/go-stress/pkg/protocol"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	"google.golang.org/protobuf/proto"
)

// applyDistributedConcurrency 将 Master 均分后的 WorkerCount 写回任务配置的总并发，
// 并把 target_qps 与各阶段速率按同一份额缩放
// 仅当 WorkerCount 为正数时覆盖，未切分或异常值保持原配置不变
//
// 速率必须随并发一起切分：Master 下发的 ConfigData 是整份任务配置，target_qps / stages
// 写的是全局到达率；若只切并发不切速率，每个 Slave 都按全局速率发压，实际速率被放大为
// 全局速率 × 节点数（20 个 Slave 跑 target_qps=100 实际是 2000 QPS）
// 份额取 WorkerCount / 原始总并发，与平均、权重两种分片策略都一致
//
// [EN] applyDistributedConcurrency writes the per-node WorkerCount split by Master back to
// the task config concurrency and scales target_qps and stage rates by the same share.
// It only overrides when WorkerCount > 0; otherwise the original config stays untouched.
// Rates are global in the shipped config; without scaling every Slave would push the full
// rate and the real rate would become rate × node count.
func applyDistributedConcurrency(cfg *config.Config, workerCount int32) {
	if cfg == nil || workerCount <= 0 {
		return
	}
	total := cfg.Concurrency
	cfg.Concurrency = uint64(workerCount)
	// 并发上限按并发同比例分给各节点，至少保留本节点的起始并发
	if cfg.Advanced != nil && cfg.Advanced.MaxConcurrency > 0 && total > 0 {
		cfg.Advanced.MaxConcurrency = max(uint64(workerCount), cfg.Advanced.MaxConcurrency*uint64(workerCount)/total)
	}

	// 原始总并发缺失或不大于本节点份额时无从推算比例（单节点或旧 Master），速率保持不变
	if total == 0 || uint64(workerCount) >= total {
		return
	}
	share := float64(workerCount) / float64(total)
	cfg.APIs = scaleRendezvous(cfg.APIs, share)
	if cfg.Advanced != nil {
		cfg.Advanced.TargetQPS *= share
		cfg.Advanced.Stages = scaleStages(cfg.Advanced.Stages, share)
	}
	// 多场景：每个场景的并发与速率按同一份额缩放，场景之间的比例在各节点上保持一致；
	// 各场景并发取整后之和才是本节点实际起的 worker 数
	if len(cfg.Scenarios) > 0 {
		scenarios := make([]config.ScenarioConfig, len(cfg.Scenarios))
		var sum uint64
		for i, sc := range cfg.Scenarios {
			sc.Concurrency = max(1, uint64(math.Round(float64(sc.Concurrency)*share)))
			sc.TargetQPS *= share
			sc.Stages = scaleStages(sc.Stages, share)
			scenarios[i] = sc
			sum += sc.Concurrency
		}
		cfg.Scenarios = scenarios
		cfg.Concurrency = sum
	}
}

// scaleRendezvous 集合点每批人数按并发份额分到本节点（至少 1 人）
//
// 与并发用同一种取整：人数不超过并发的配置，缩放后在每个节点上依然不超过
// 接口切片与集合点配置都拷贝一份再改，它们可能与调用方共享
func scaleRendezvous(apis []config.APIConfig, share float64) []config.APIConfig {
	out := apis
	for i, api := range apis {
		if api.Rendezvous == nil {
			continue
		}
		if &out[0] == &apis[0] {
			out = append([]config.APIConfig(nil), apis...)
		}
		r := *api.Rendezvous
		r.Size = max(1, int(math.Round(float64(r.Size)*share)))
		out[i].Rendezvous = &r
	}
	return out
}

// scaleStages 按份额缩放各阶段速率；拷贝一份再改，Stages 可能与调用方共享底层数组
func scaleStages(stages []config.Stage, share float64) []config.Stage {
	if len(stages) == 0 {
		return stages
	}
	out := make([]config.Stage, len(stages))
	for i, s := range stages {
		s.TargetQPS *= share
		out[i] = s
	}
	return out
}

// ExecuteTask 执行任务 - 直接调用 executor.RunTask
func (s *Slave) ExecuteTask(taskConfig *pb.SubTask) error {
	// 先解析任务配置再占用 Slave 状态：旧实现在解析失败时已经把
	// State 置为 Running、currentTaskID 写入，却直接返回错误 ——
	// Slave 从此卡死在 "执行中"，拒绝一切后续任务直到重启
	var cfg config.Config
	if err := json.Unmarshal(taskConfig.Config, &cfg); err != nil {
		return fmt.Errorf("failed to parse task config: %w", err)
	}

	// 分布式模式下 WorkerCount 是 Master 按节点均分后的并发数，必须覆盖原始配置里的总并发
	// 否则每个 Slave 都会按总并发起 worker，实际并发被放大为 总并发 × 节点数
	// [EN] In distributed mode WorkerCount is the per-node concurrency split by Master and must
	// override the original total concurrency; otherwise every Slave spawns total concurrency
	// workers and the real concurrency becomes total × node count.
	applyDistributedConcurrency(&cfg, taskConfig.WorkerCount)

	// Master 下发时把连接密码/DSN 加密了，这里用同一把密钥解开再交给执行器
	//
	// 密钥不一致时直接失败而不是带着密文去连库：后者只会得到一堆
	// 「认证失败」，完全看不出根因在密钥上
	if err := config.OpenConfigConnections(&cfg, config.ConnectionKey()); err != nil {
		return fmt.Errorf("failed to decrypt connection secrets（请确认 Slave 的 %s 与 Master 一致）: %w",
			config.EnvConnectionKey, err)
	}

	// 🔥 重新创建变量解析器（分布式模式下序列化后需要重建）
	cfg.VarResolver = config.NewVariableResolver()

	// 自定义函数先于静态变量注册：变量值里也可以调用自定义函数
	if len(cfg.Functions) > 0 {
		if err := cfg.VarResolver.SetFunctions(cfg.Functions); err != nil {
			return fmt.Errorf("自定义函数配置错误: %w", err)
		}
	}

	// 🔥 将配置中的静态变量添加到解析器中
	cfg.VarResolver.SetVariables(cfg.Variables)

	// 设置实时报告端口（使用 Slave 配置的端口）
	if cfg.Advanced == nil {
		cfg.Advanced = &config.AdvancedConfig{}
	}
	cfg.Advanced.RealtimePort = s.config.RealtimePort

	// 加锁做 check-then-act：并发派发 / StopTask / 心跳失联中止
	// 都会触碰这些字段
	s.taskMu.Lock()
	if !s.running.Load() {
		s.taskMu.Unlock()
		return fmt.Errorf("slave is shutting down, reject task %s", taskConfig.TaskId)
	}
	if s.currentTaskID != "" {
		busy := s.currentTaskID
		s.taskMu.Unlock()
		return fmt.Errorf("slave is already executing task: %s", busy)
	}

	s.currentTaskID = taskConfig.TaskId
	s.info.State = pb.AgentState_AGENT_STATE_RUNNING

	// 任务独立的可取消 context，与 Slave 生命周期的 cancelFunc 分离
	ctx, cancel := context.WithCancel(context.Background())
	s.taskCancel = cancel
	done := make(chan struct{})
	s.taskDone = done
	s.taskMu.Unlock()

	// 设置 StatsBuffer 的任务 ID 与 Apdex 阈值（窗口聚合时逐条归类）
	s.statsBuffer.SetTaskID(taskConfig.TaskId)
	s.statsBuffer.SetApdexThreshold(cfg.ApdexT)
	// 发压记账：先清掉上一个任务的限流器，执行器建好新的限流器后再接回来
	s.collector.SetPacingSource(nil, 0, false)
	s.statsBuffer.SetPacingSource(s.collector.PacingSums)
	s.collector.SetRendezvousSource(nil)
	s.statsBuffer.SetRendezvousSource(s.collector.RendezvousSums)
	s.collector.SetCacheSource(nil)
	s.statsBuffer.SetCacheSource(s.collector.CacheSums)
	s.statsBuffer.SetWorkersSource(s.collector.ActiveWorkers)
	s.statsBuffer.SetNetSource(protocol.NetBytes)
	s.statsBuffer.SetTxnSource(s.collector.TxnSums)

	s.logger.InfoKV("Executing task",
		"task_id", taskConfig.TaskId,
		"workers", taskConfig.WorkerCount)

	// 设置外部上报器 - 传递 Add 方法作为回调
	s.collector.SetExternalReporter(s.statsBuffer.Add)

	// finishTask 清理任务态：仅当仍在执行该任务时生效，
	// 避免与 StopTask 竞态误清后续任务
	finishTask := func(state pb.AgentState) {
		s.taskMu.Lock()
		if s.currentTaskID == taskConfig.TaskId {
			s.currentTaskID = ""
			s.taskCancel = nil
			s.info.State = state
		}
		s.taskMu.Unlock()
	}

	// 使用 syncx.GoExecutor 在后台运行任务
	syncx.Go().
		OnError(func(err error) {
			if err != nil {
				s.logger.ErrorKV("Task execution failed", "error", err)
			}
			finishTask(pb.AgentState_AGENT_STATE_ERROR)
		}).
		OnPanic(func(r interface{}) {
			s.logger.ErrorKV("Task execution panicked", "panic", r)
			finishTask(pb.AgentState_AGENT_STATE_ERROR)
		}).
		ExecWithContext(func(execCtx context.Context) error {
			// 最后一次统计刷新之后才算结束：StopTask 在等这个信号
			defer close(done)
			// 🔥 直接调用 executor.RunTask
			result := executor.RunTask(executor.RunOptions{
				ConfigFunc:        func() *config.Config { return &cfg },
				Logger:            s.logger,
				StorageMode:       executor.StorageModeMemory, // Slave 使用内存模式
				IsDistributed:     true,                       // 分布式模式
				TaskID:            taskConfig.TaskId,          // 结果投递用任务 ID 归并
				NodeID:            s.config.SlaveID,           // 明细按节点区分，同机多个 Slave 不混在一起
				ExternalContext:   ctx,                        // 可取消的 context
				ExternalCollector: s.collector,                // 使用 Slave 的 Collector
				NoReport:          true,                       // 不生成报告文件
				NoPrint:           true,                       // 不打印报告
				NoWait:            true,                       // 不等待退出
			})

			// 任务结束后检查是否仍是当前任务：
			// - 正常完成 → 上报 Master 并清理
			// - 已被 StopTask/心跳失联中止 → 跳过上报（Master 侧已归档），
			//   只刷数据，避免在新主上产生 "孤儿完成" 告警
			s.taskMu.Lock()
			stillActive := s.currentTaskID == taskConfig.TaskId
			s.taskMu.Unlock()

			success := result.Error == nil
			if stillActive {
				s.reportTaskCompletion(taskConfig.TaskId, success, result.Error)
				finishTask(pb.AgentState_AGENT_STATE_IDLE)
			}

			// 最后刷新一次统计数据
			if flushErr := s.statsBuffer.Flush(); flushErr != nil {
				s.logger.WarnKV("Failed to flush final stats", "error", flushErr)
			}

			// 关闭统计流
			if closeErr := s.statsBuffer.CloseStream(); closeErr != nil {
				s.logger.WarnKV("Failed to close stats stream", "error", closeErr)
			}

			s.logger.InfoKV("Task execution completed", "task_id", taskConfig.TaskId, "success", success)
			return result.Error
		})

	return nil
}

// stopFlushTimeout StopTask 等任务协程完成最后一次统计刷新的上限
//
// 取消后 Worker 很快退出，正常几百毫秒内结束；上限只防执行器卡死时 Stop RPC 跟着卡住
var stopFlushTimeout = 10 * time.Second

// StopTask 停止任务
func (s *Slave) StopTask(taskID string) error {
	s.taskMu.Lock()
	current := s.currentTaskID
	var taskCancel context.CancelFunc
	var taskDone chan struct{}
	if current == taskID {
		taskCancel = s.taskCancel
		taskDone = s.taskDone
		// 先清理任务态再取消 context，避免任务协程的完成回调
		// 与本函数竞态重复清理/误报完成
		s.currentTaskID = ""
		s.taskCancel = nil
		s.info.State = pb.AgentState_AGENT_STATE_IDLE
	}
	s.taskMu.Unlock()

	if current != taskID {
		if current == "" {
			return fmt.Errorf("no task is running")
		}
		return fmt.Errorf("task %s is not running (current: %s)", taskID, current)
	}

	s.logger.InfoKV("Stopping task", "task_id", taskID)

	// 调用任务自己的取消函数停止 Executor
	if taskCancel != nil {
		taskCancel()
	}

	// 等任务协程收尾：它会带着本任务 ID 做最后一次刷新。若在这之前就清空任务 ID，
	// 最后不到一秒内已完成的请求会因「无归属任务」被丢弃（实测熔断时丢了近两成）
	if taskDone != nil {
		select {
		case <-taskDone:
		case <-time.After(stopFlushTimeout):
			s.logger.WarnKV("等待任务收尾超时，末尾统计可能不完整", "task_id", taskID, "timeout", stopFlushTimeout)
		}
	}

	s.statsBuffer.ClearTaskID(taskID)

	// 关闭统计流
	if err := s.statsBuffer.CloseStream(); err != nil {
		s.logger.WarnKV("Failed to close stats stream", "error", err)
	}

	return nil
}

// reportTaskCompletion 向 Master 报告任务完成
func (s *Slave) reportTaskCompletion(taskID string, success bool, taskErr error) {
	if s.masterClient == nil {
		s.logger.WarnKV("Master client is nil, cannot report task completion", "task_id", taskID)
		return
	}

	errorMsg := ""
	if taskErr != nil {
		errorMsg = taskErr.Error()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req := &pb.ReportTaskCompletionRequest{
		SlaveId:      s.info.Id,
		TaskId:       taskID,
		Success:      success,
		ErrorMessage: errorMsg,
		CompletedAt:  time.Now().UnixMilli(),
	}

	s.logger.InfoKV("Reporting task completion to Master",
		"task_id", taskID,
		"success", success,
		"error", errorMsg)

	resp, err := s.masterClient.ReportTaskCompletion(ctx, req)
	if err != nil {
		s.logger.ErrorKV("Failed to report task completion", "task_id", taskID, "error", err)
		return
	}

	if !resp.Acknowledged {
		s.logger.WarnKV("Master did not acknowledge task completion",
			"task_id", taskID,
			"message", resp.Message)
	} else {
		s.logger.InfoKV("Task completion acknowledged by Master", "task_id", taskID)
	}
}

// getStatus 获取 Slave 状态
func (s *Slave) getStatus() *pb.SlaveInfo {
	// 整份拷贝必须在锁内完成：State 由任务协程（ExecuteTask/StopTask/完成回调）
	// 并发写入，锁外 `status := *s.info` 会读到写了一半的结构，
	// 而随后的 `s.info.State` 再读一次也改变不了这一点
	s.taskMu.Lock()
	// pb 消息内含 protoimpl 状态与互斥量，按值拷贝会连锁一起复制，
	// 这里用 proto.Clone 做一次深拷贝再读出
	status := proto.Clone(s.info).(*pb.SlaveInfo)
	status.CurrentTaskId = s.currentTaskID
	s.taskMu.Unlock()

	// 获取实时的 CPU 使用情况
	if cpuPercents, err := cpu.Percent(0, false); err == nil && len(cpuPercents) > 0 {
		status.ResourceUsage = &pb.ResourceUsage{
			CpuPercent: cpuPercents[0],
		}
	}

	// 获取实时的内存使用情况
	if v, err := mem.VirtualMemory(); err == nil {
		if status.ResourceUsage == nil {
			status.ResourceUsage = &pb.ResourceUsage{}
		}
		status.ResourceUsage.MemoryPercent = v.UsedPercent
		status.ResourceUsage.MemoryUsed = int64(v.Used)
	}

	return status
}
