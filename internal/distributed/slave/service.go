/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 16:00:00
 * @FilePath: \go-stress\distributed\slave\service.go
 * @Description: Slave gRPC 服务实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"context"
	"fmt"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// SlaveServiceServer Slave 服务实现
type SlaveServiceServer struct {
	pb.UnimplementedSlaveServiceServer
	slave  *Slave
	logger logger.ILogger
}

// NewSlaveServiceServer 创建 Slave 服务
func NewSlaveServiceServer(slave *Slave, log logger.ILogger) *SlaveServiceServer {
	return &SlaveServiceServer{
		slave:  slave,
		logger: log,
	}
}

// ExecuteTask 执行任务
func (s *SlaveServiceServer) ExecuteTask(ctx context.Context, req *pb.ExecuteTaskRequest) (*pb.ExecuteTaskResponse, error) {
	s.logger.InfoContextKV(ctx, "Received task execution request",
		"task_id", req.TaskId,
		"workers", req.WorkerCount)

	// 转换为内部类型
	subTask := &pb.SubTask{
		TaskId:      req.TaskId,
		SubTaskId:   fmt.Sprintf("%s-%s", req.TaskId, s.slave.info.Id),
		SlaveId:     s.slave.info.Id,
		WorkerCount: int32(req.WorkerCount),
		Config:      req.ConfigData,
	}

	// 执行任务
	if err := s.slave.ExecuteTask(subTask); err != nil {
		s.logger.ErrorContextKV(ctx, "Failed to execute task",
			"task_id", req.TaskId,
			"error", err)
		return &pb.ExecuteTaskResponse{
			Accepted: false,
			Message:  err.Error(),
			TaskId:   req.TaskId,
		}, nil
	}

	s.logger.InfoContextKV(ctx, "Task accepted",
		"task_id", req.TaskId,
		"workers", req.WorkerCount)

	return &pb.ExecuteTaskResponse{
		Accepted: true,
		Message:  "Task accepted",
		TaskId:   req.TaskId,
	}, nil
}

// StopTask 停止任务
func (s *SlaveServiceServer) StopTask(ctx context.Context, req *pb.SlaveServiceStopTaskRequest) (*pb.SlaveServiceStopTaskResponse, error) {
	s.logger.InfoContextKV(ctx, "Received task stop request",
		"task_id", req.TaskId,
		"force", req.Force)

	if err := s.slave.StopTask(req.TaskId); err != nil {
		s.logger.ErrorContextKV(ctx, "Failed to stop task",
			"task_id", req.TaskId,
			"error", err)
		return &pb.SlaveServiceStopTaskResponse{
			Stopped: false,
			Message: err.Error(),
		}, nil
	}

	s.logger.InfoContextKV(ctx, "Task stopped", "task_id", req.TaskId)

	return &pb.SlaveServiceStopTaskResponse{
		Stopped: true,
		Message: "Task stopped successfully",
	}, nil
}

// GetStatus 获取状态
func (s *SlaveServiceServer) GetStatus(ctx context.Context, req *pb.GetStatusRequest) (*pb.GetStatusResponse, error) {
	status := s.slave.getStatus()

	// 获取资源使用情况
	var cpuUsage, memUsage float64
	var runningWorkers int64
	if s.slave.monitor != nil {
		if usage, err := s.slave.monitor.GetResourceUsage(); err == nil {
			cpuUsage = usage.CpuPercent
			memUsage = usage.MemoryPercent
			runningWorkers = int64(usage.ActiveTasks)
		}
	}

	return &pb.GetStatusResponse{
		SlaveId:        status.Id,
		State:          status.State,
		CurrentTaskId:  status.CurrentTaskId,
		CpuUsage:       cpuUsage,
		MemoryUsage:    memUsage,
		RunningWorkers: runningWorkers,
		TotalRequests:  status.TotalRequests,
		Timestamp:      status.LastHeartbeat.GetSeconds(),
	}, nil
}

// UpdateConfig 更新配置
func (s *SlaveServiceServer) UpdateConfig(ctx context.Context, req *pb.UpdateConfigRequest) (*pb.UpdateConfigResponse, error) {
	s.logger.InfoContextKV(ctx, "Received config update request",
		"slave_id", req.SlaveId,
		"config_keys", len(req.Config))

	// 只记录键名，不记录取值：配置里可能带连接串、密码等敏感项，
	// 而这些日志会被收集、转发、长期留存
	keys := make([]string, 0, len(req.Config))
	for key := range req.Config {
		keys = append(keys, key)
	}

	// 热更新尚未实现，明确拒绝而不是回一个假的 success ——
	// 后者会让调用方以为配置已生效，实际下发的值被静默丢弃
	s.logger.WarnContextKV(ctx, "Config update is not supported yet",
		"slave_id", req.SlaveId, "keys", keys)

	return &pb.UpdateConfigResponse{
		Success: false,
		Message: "Slave 暂不支持在线更新配置：请停止当前任务后重新下发任务配置，或重启 Slave",
	}, nil
}

// GetRequestDetails 获取请求详情
func (s *SlaveServiceServer) GetRequestDetails(ctx context.Context, req *pb.GetRequestDetailsRequest) (*pb.GetRequestDetailsResponse, error) {
	s.logger.DebugContextKV(ctx, "Received details query request",
		"slave_id", req.SlaveId,
		"task_id", req.TaskId,
		"offset", req.Offset,
		"limit", req.Limit,
		"status", req.Status)

	// 验证 slave_id
	if req.SlaveId != s.slave.info.Id {
		return &pb.GetRequestDetailsResponse{
			Total:  0,
			Offset: req.Offset,
			Limit:  req.Limit,
		}, fmt.Errorf("slave_id mismatch: expected %s, got %s", s.slave.info.Id, req.SlaveId)
	}

	// 限制每次最多返回 1000 条
	limit := int(req.Limit)
	if limit <= 0 || limit > 1000 {
		limit = 100
	}

	// 解析状态过滤参数（与实时报告、Master 查询共用同一份映射）
	statusFilter := statistics.ParseStatusFilter(req.Status)

	// 从 Collector 获取存储
	collector := s.slave.GetCollector()
	if collector == nil {
		s.logger.WarnContext(ctx, "Collector is nil, no task executed yet")
		return &pb.GetRequestDetailsResponse{
			Total:  0,
			Offset: req.Offset,
			Limit:  int32(limit),
		}, nil
	}

	// 查询详情
	details := collector.GetRequestDetails(int(req.Offset), limit, statusFilter, req.SlaveId, req.TaskId)
	totalCount := collector.GetRequestDetailsCount(statusFilter, req.SlaveId, req.TaskId)

	s.logger.InfoContextKV(ctx, "Queried details from collector",
		"total_count", totalCount,
		"details_count", len(details),
		"offset", req.Offset,
		"limit", limit,
		"status_filter", statusFilter)

	// 获取实际计数器数据
	metrics := collector.GetMetrics()

	// 转换为 proto 消息
	pbDetails := make([]*pb.RequestDetail, 0, len(details))
	for _, d := range details {
		pbDetails = append(pbDetails, &pb.RequestDetail{
			Id:              d.ID,
			Timestamp:       d.Timestamp.UnixMilli(),
			Duration:        int64(d.Duration),
			StatusCode:      int32(d.StatusCode),
			Success:         d.Success,
			Skipped:         d.Skipped,
			SkipReason:      d.SkipReason,
			GroupId:         d.GroupID,
			ApiName:         d.APIName,
			Error:           d.ErrorMsg,
			Size:            d.Size,
			Url:             d.URL,
			Method:          d.Method,
			Query:           d.Query,
			Headers:         d.Headers,
			Body:            d.Body,
			ResponseBody:    d.ResponseBody,
			ResponseHeaders: d.ResponseHeaders,
			ExtractedVars:   d.ExtractedVars,

			// 追踪 ID 与验证明细此前没带过来，于是 Master 的下钻只能看到
			// 「失败了」，看不到追踪线索，也看不到哪条断言没过
			TraceId:           d.TraceID,
			ServerTraceId:     d.ServerTraceID,
			ServerTraceHeader: d.ServerTraceHeader,
			Verifications:     common.VerificationsToProto(d.Verifications),
		})
	}

	return &pb.GetRequestDetailsResponse{
		Total:         int32(totalCount),
		Offset:        req.Offset,
		Limit:         int32(limit),
		Details:       pbDetails,
		TotalRequests: int64(metrics.TotalRequests),
		SuccessCount:  int64(metrics.SuccessRequests),
		FailedCount:   int64(metrics.FailedRequests),
		SkippedCount:  int64(metrics.TotalRequests - metrics.SuccessRequests - metrics.FailedRequests),
	}, nil
}
