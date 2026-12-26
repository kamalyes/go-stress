/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-24 00:21:29
 * @FilePath: \go-stress\distributed\master\service.go
 * @Description: Master gRPC 服务实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/constants"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/output"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/kamalyes/go-toolbox/pkg/sign"
)

// MasterServiceServer Master 服务实现
type MasterServiceServer struct {
	pb.UnimplementedMasterServiceServer
	master *Master
	logger logger.ILogger
}

// NewMasterServiceServer 创建 Master 服务
func NewMasterServiceServer(master *Master, log logger.ILogger) *MasterServiceServer {
	return &MasterServiceServer{
		master: master,
		logger: log,
	}
}

// RegisterSlave 注册 Slave
func (s *MasterServiceServer) RegisterSlave(ctx context.Context, req *pb.RegisterSlaveRequest) (*pb.RegisterSlaveResponse, error) {
	s.logger.InfoContextKV(ctx, "Slave registering",
		"slave_id", req.SlaveId,
		"hostname", req.Hostname,
		"ip", req.Ip)

	// 转换为内部类型
	slaveInfo := &pb.SlaveInfo{
		Id:            req.SlaveId,
		Hostname:      req.Hostname,
		Ip:            req.Ip,
		GrpcPort:      req.GrpcPort,
		CpuCores:      req.CpuCores,
		Memory:        req.Memory,
		Version:       req.Version,
		Region:        req.Region,
		Labels:        req.Labels,
		State:         pb.AgentState_AGENT_STATE_IDLE,
		RegisteredAt:  tsOf(time.Now()),
		LastHeartbeat: tsOf(time.Now()),
	}

	// 注册到池中
	if err := s.master.GetSlavePool().Register(slaveInfo); err != nil {
		s.logger.ErrorContextKV(ctx, "Failed to register slave",
			"slave_id", req.SlaveId,
			"error", err)
		return &pb.RegisterSlaveResponse{
			Success: false,
			Message: err.Error(),
		}, err
	}

	s.logger.InfoContextKV(ctx, "Slave registered successfully", "slave_id", req.SlaveId)

	return &pb.RegisterSlaveResponse{
		Success:           true,
		Message:           "Registered successfully",
		Token:             s.generateToken(req.SlaveId),
		HeartbeatInterval: 5, // 5 seconds
	}, nil
}

// Heartbeat 心跳处理
func (s *MasterServiceServer) Heartbeat(ctx context.Context, req *pb.HeartbeatRequest) (*pb.HeartbeatResponse, error) {
	// 更新心跳时间
	if err := s.master.slavePool.UpdateHeartbeat(req.SlaveId); err != nil {
		return &pb.HeartbeatResponse{
			Ok:      false,
			Message: err.Error(),
		}, nil
	}

	// 更新状态：资源快照与节点自报状态一起落库
	if req.Status != nil {
		s.recordHeartbeatStatus(ctx, req)

		state := req.Status.State
		if slave, ok := s.master.slavePool.Get(req.SlaveId); ok {
			state = reconcileHeartbeatState(slave, state)
		}
		s.master.slavePool.UpdateState(req.SlaveId, state)
	}

	return &pb.HeartbeatResponse{
		Ok:      true,
		Message: "OK",
	}, nil
}

// reconcileHeartbeatState 用 Master 侧任务队列校准心跳上报的节点状态
//
// 心跳与任务完成/派发存在并发：任务已完成但旧心跳仍带 RUNNING 时不能把节点改回忙碌；
// 任务刚派发但旧心跳仍带 IDLE 时也不能把节点提前放回空闲池
//
// [EN] Reconciles heartbeat-reported state with the master's task list: stale RUNNING after a
// task finished stays IDLE, and stale IDLE after dispatch keeps the slave busy.
func reconcileHeartbeatState(slave *pb.SlaveInfo, reported pb.AgentState) pb.AgentState {
	if slave == nil {
		return reported
	}
	if len(slave.RunningTasks) == 0 {
		switch reported {
		case pb.AgentState_AGENT_STATE_RUNNING,
			pb.AgentState_AGENT_STATE_BUSY,
			pb.AgentState_AGENT_STATE_OVERLOADED:
			return pb.AgentState_AGENT_STATE_IDLE
		}
		return reported
	}
	if reported == pb.AgentState_AGENT_STATE_IDLE {
		return slave.State
	}
	return reported
}

// recordHeartbeatStatus 把心跳里的资源数据落到节点快照上
//
// 心跳只带 CPU/内存百分比与活跃任务数，内存总量沿用注册时上报的值，
// 否则详情页的「已用/总量」永远是空的
func (s *MasterServiceServer) recordHeartbeatStatus(ctx context.Context, req *pb.HeartbeatRequest) {
	usage := &pb.ResourceUsage{
		CpuPercent:    req.Status.CpuUsage,
		MemoryPercent: req.Status.MemoryUsage,
		ActiveTasks:   int32(req.Status.RunningWorkers),
		Timestamp:     tsOf(time.Now()),
	}

	if slave, ok := s.master.slavePool.Get(req.SlaveId); ok && slave != nil && slave.Memory > 0 {
		usage.MemoryTotal = slave.Memory
		usage.MemoryUsed = int64(float64(slave.Memory) * req.Status.MemoryUsage / 100)
	}

	if err := s.master.slavePool.UpdateRuntime(req.SlaveId, usage, req.Status.TotalRequests); err != nil {
		s.logger.WarnContextKV(ctx, "Failed to update slave resource usage",
			"slave_id", req.SlaveId,
			"error", err)
	}
}

// slaveStatsFromReport 把 Slave 上报的线格式统计转换为 Master 侧聚合统计
// 延迟维度（avg/min/max/p50/p90/p95/p99）必须全量转换，漏掉任意字段都会让最终报告失真
// [EN] slaveStatsFromReport converts wire-format stats reported by a Slave into Master-side
// aggregated stats. All latency metrics (avg/min/max/p50/p90/p95/p99) must be converted;
// dropping any field would distort the final report.
func slaveStatsFromReport(stats *pb.ReportStatsRequest) *pb.SlaveStats {
	if stats == nil {
		return nil
	}

	slaveStats := &pb.SlaveStats{
		SlaveId:         stats.SlaveId,
		TaskId:          stats.TaskId,
		TotalRequests:   stats.TotalRequests,
		SuccessRequests: stats.SuccessRequests,
		FailedRequests:  stats.FailedRequests,
		AvgLatency:      stats.AvgLatency,
		MinLatency:      stats.MinLatency,
		MaxLatency:      stats.MaxLatency,
		P50Latency:      stats.P50Latency,
		P90Latency:      stats.P90Latency,
		P95Latency:      stats.P95Latency,
		P99Latency:      stats.P99Latency,
		Qps:             stats.Qps,
		StatusCodes:     common.StatusCodesToInt32(stats.StatusCodes),
		ErrorTypes:      stats.ErrorTypes,
		ApiStats:        stats.ApiStats,
		LatencyBuckets:  stats.LatencyBuckets,
		FirstRequestMs:  stats.FirstRequestMs,
		LastRequestMs:   stats.LastRequestMs,
		WindowEndMs:     windowEndMsOf(stats.Timestamp),
		WindowStartMs:   stats.WindowStartMs,
		ApdexSatisfied:  stats.ApdexSatisfied,
		ApdexTolerating: stats.ApdexTolerating,
		ApdexFrustrated: stats.ApdexFrustrated,
		PhaseSums:       stats.PhaseSums,
		Pacing:          stats.Pacing,
		Generator:       stats.Generator,
		ActiveWorkers:   stats.ActiveWorkers,
		RxBytes:         stats.RxBytes,
		TxBytes:         stats.TxBytes,
		Txn:             stats.Txn,
		SlowSamples:     stats.SlowSamples,
		Rendezvous:      stats.Rendezvous,
		Cache:           stats.Cache,
	}

	// 计算成功率
	slaveStats.SuccessRate = types.SuccessRatePercent(slaveStats.SuccessRequests, slaveStats.TotalRequests)
	return slaveStats
}

// windowEndMsOf 把上报的 timestamp 统一成毫秒
//
// 旧版 Slave 按秒发送（与 proto 约定不符），按量级区分：小于 1e12 的视为秒
func windowEndMsOf(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	if ts < 1e12 {
		return ts * 1000
	}
	return ts
}

// ReportStats 接收统计数据流
func (s *MasterServiceServer) ReportStats(stream pb.MasterService_ReportStatsServer) error {
	for {
		stats, err := stream.Recv()
		if err == io.EOF {
			return stream.SendAndClose(&pb.ReportStatsResponse{
				Received: true,
				Message:  "Stats received",
			})
		}
		if err != nil {
			s.logger.ErrorContextKV(stream.Context(), "Error receiving stats", "error", err)
			return err
		}

		// 转换并收集统计数据
		slaveStats := slaveStatsFromReport(stats)

		s.master.collector.Collect(slaveStats)

		// 结果投递：Master 侧按 Slave 窗口转发，下游可按 run/slave 聚合
		if sink := s.master.OutputSink(); sink != nil {
			_ = output.EmitWindow(stream.Context(), sink, stats.TaskId, stats.SlaveId,
				"master", output.WindowFromSlaveStats(slaveStats))
		}
	}
}

// ReportTaskCompletion 接收任务完成通知
func (s *MasterServiceServer) ReportTaskCompletion(ctx context.Context, req *pb.ReportTaskCompletionRequest) (*pb.ReportTaskCompletionResponse, error) {
	s.logger.InfoContextKV(ctx, "Received task completion notification",
		"task_id", req.TaskId,
		"slave_id", req.SlaveId,
		"success", req.Success)

	// 任务完成后立即从节点运行队列移除并恢复空闲状态，
	// 否则下一次调度在心跳上报（默认 5s）之前会读到 RUNNING，导致串行计划下一阶段匹配不到节点
	// [EN] Remove the finished task and restore the slave to idle immediately; otherwise scheduling
	// before the next heartbeat (5s by default) still sees RUNNING and misses the slave.
	if err := s.master.slavePool.RemoveTask(req.SlaveId, req.TaskId); err != nil {
		s.logger.WarnContextKV(ctx, "Failed to clear completed task from slave",
			"slave_id", req.SlaveId,
			"task_id", req.TaskId,
			"error", err)
	}

	// 多节点任务要等全部已派发 Slave 上报后再归档：先上报的 Slave 不能代表整个任务结束，
	// 否则任务会被提前标记完成，后续 Slave 的失败也会被当成「孤儿完成」吞掉
	// [EN] Multi-slave tasks archive only after every dispatched slave reports; otherwise the
	// task completes early and later slave failures are swallowed as orphan completions.
	outcome := 1
	if !req.Success {
		outcome = -1
	}
	if decision, tracked := s.master.resolveTaskSlave(req.TaskId, req.SlaveId, outcome); tracked && decision == 0 {
		return &pb.ReportTaskCompletionResponse{
			Acknowledged: true,
			Message:      "Task completion recorded, waiting for other slaves",
		}, nil
	}

	// 只有第一次完成通知才触发报告生成：MoveToComplete 是每个 Slave 都会调，
	// 重复触发会反复重写同一份产物
	first := isFirstCompletion(s.master, req.TaskId)

	// 成功与失败只在迁移动作与原因上有差别，其余处理（孤儿容忍、延迟生成、
	// 回执）必须完全一致，因此合并成一条路径
	action := "complete"
	var moveErr error
	if req.Success {
		moveErr = s.master.taskQueue.MoveToComplete(req.TaskId)
	} else {
		action = "failed"
		reason := req.ErrorMessage
		if reason == "" {
			reason = "Task failed without error message"
		}
		moveErr = s.master.taskQueue.MoveToFailed(req.TaskId, reason)
	}

	if moveErr != nil {
		// 主备切换后的孤儿任务：新主内存态没有它，但统计已经聚合器归档，
		// 宽容确认，避免 Slave 反复收到失败回执
		if errors.Is(moveErr, ErrTaskNotFoundInRunning) {
			s.master.forgetTaskCompletion(req.TaskId)
			s.logger.WarnContextKV(ctx, "Task unknown to this master (likely after failover), acknowledged",
				"task_id", req.TaskId)
			return &pb.ReportTaskCompletionResponse{
				Acknowledged: true,
				Message:      "Task unknown to this master (likely after failover), stats already archived",
			}, nil
		}
		s.logger.ErrorContextKV(ctx, "Failed to move task to "+action, "task_id", req.TaskId, "error", moveErr)
		return &pb.ReportTaskCompletionResponse{
			Acknowledged: false,
			Message:      fmt.Sprintf("Failed to update task state: %v", moveErr),
		}, nil
	}

	if first {
		s.finalizeTask(req.TaskId)
	}

	return &pb.ReportTaskCompletionResponse{
		Acknowledged: true,
		Message:      "Task completion acknowledged",
	}, nil
}

// UnregisterSlave 注销 Slave
func (s *MasterServiceServer) UnregisterSlave(ctx context.Context, req *pb.UnregisterSlaveRequest) (*pb.UnregisterSlaveResponse, error) {
	s.logger.InfoContextKV(ctx, "Slave unregistering",
		"slave_id", req.SlaveId,
		"reason", req.Reason)

	// Slave 主动下线：它的连接不会再用，及时关掉
	s.master.DropSlaveClient(req.SlaveId)
	if err := s.master.slavePool.Unregister(req.SlaveId); err != nil {
		return &pb.UnregisterSlaveResponse{
			Success: false,
			Message: err.Error(),
		}, nil
	}

	return &pb.UnregisterSlaveResponse{
		Success: true,
		Message: "Unregistered successfully",
	}, nil
}

// generateToken 生成认证 token
// 使用 HMAC-SHA256 签名算法生成带过期时间的 token
func (s *MasterServiceServer) generateToken(slaveID string) string {
	// 使用 sign 模块创建签名客户端
	type TokenPayload struct {
		SlaveID string `json:"slave_id"`
	}

	// 从配置读取密钥和过期时间
	secretKey := s.master.config.Secret
	if secretKey == "" {
		secretKey = constants.DefaultTokenSecret
	}

	tokenExpiration := s.master.config.TokenExpiration
	if tokenExpiration == 0 {
		tokenExpiration = 24 * time.Hour // 默认 24 小时
	}

	tokenIssuer := s.master.config.TokenIssuer
	if tokenIssuer == "" {
		tokenIssuer = constants.DefaultTokenIssuer
	}

	client := sign.NewSignerClient[TokenPayload]().
		WithSecretKey([]byte(secretKey)).
		WithExpiration(tokenExpiration).
		WithIssuer(tokenIssuer)

	// 设置算法为 HMAC-SHA256
	if _, err := client.WithAlgorithm(sign.AlgorithmSHA256); err != nil {
		// 降级为简单格式
		return fmt.Sprintf("token-%s-%d", slaveID, time.Now().Unix())
	}

	// 生成 token
	token, err := client.Create(TokenPayload{SlaveID: slaveID})
	if err != nil {
		// 降级为简单格式
		return fmt.Sprintf("token-%s-%d", slaveID, time.Now().Unix())
	}

	return token
}

// isFirstCompletion 判断这是不是该任务的第一个完成通知
//
// MoveToComplete 由每个 Slave 各调一次，只有第一次能从 running 里找到任务
func isFirstCompletion(m *Master, taskID string) bool {
	task, ok := m.taskQueue.Get(taskID)
	return ok && task != nil && task.State == pb.TaskState_TASK_STATE_RUNNING
}

// finalizeTask 延迟生成终态报告
func (s *MasterServiceServer) finalizeTask(taskID string) {
	s.master.finalizeTaskReport(taskID)
}

// convertStatusCodes 转换状态码
