/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\control\console.go
 * @Description: 控制台取数与节点运维 RPC：健康检查、资源历史、驱逐/恢复、重试、报告、实时统计
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"context"
	"errors"

	proto "github.com/kamalyes/go-stress/apis"
	controlpb "github.com/kamalyes/go-stress/apis/control"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// GetHealth 健康检查
//
// 返回 master 视角的存活信息，控制台顶栏据此显示「已连接 / 断开」。
//
// [EN] Health probe from master's point of view; the console header uses it to show connected or not.
func (s *Service) GetHealth(ctx context.Context, _ *controlpb.GetHealthRequest) (*controlpb.GetHealthResponse, error) {
	return &controlpb.GetHealthResponse{
		Status: "ok",
		Slaves: int32(len(s.sched.Slaves())),
		Time:   timestamppb.Now(),
	}, nil
}

// GetSlaveHistory 节点资源采样历史
//
// limit 缺省 60，上限 120，避免一次把整段历史拉回页面。
//
// [EN] Resource sampling history of one slave. The limit defaults to 60 and is capped at 120 so a page
// [EN] never pulls the whole history at once.
func (s *Service) GetSlaveHistory(ctx context.Context, req *controlpb.GetSlaveHistoryRequest) (*controlpb.GetSlaveHistoryResponse, error) {
	if s.sched.GetSlave(req.GetSlaveId()) == nil {
		return nil, bizerr.SlaveNotFound.Err(bizerr.Args{"id": req.GetSlaveId()})
	}

	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 60
	}
	if limit > 120 {
		limit = 120
	}

	points := s.sched.ResourceHistory(req.GetSlaveId(), limit)
	return &controlpb.GetSlaveHistoryResponse{SlaveId: req.GetSlaveId(), Points: points}, nil
}

// EvictSlave 强制下线并拉黑
//
// 节点仍有任务在跑时必须显式 force，避免误杀正在压测的进程。
//
// [EN] Evicts and blocks a slave. An explicit force is required while tasks still run so a load test is
// [EN] never killed by accident.
func (s *Service) EvictSlave(ctx context.Context, req *controlpb.EvictSlaveRequest) (*controlpb.EvictSlaveResponse, error) {
	slave := s.sched.GetSlave(req.GetSlaveId())
	if slave == nil {
		return nil, bizerr.SlaveNotFound.Err(bizerr.Args{"id": req.GetSlaveId()})
	}

	if len(slave.RunningTasks) > 0 && !req.GetForce() {
		return nil, bizerr.SlaveBusy.Err(bizerr.Args{"count": len(slave.RunningTasks)})
	}

	if err := s.sched.Evict(req.GetSlaveId()); err != nil {
		return nil, bizerr.SlaveNotFound.Wrap(err, bizerr.Args{"id": req.GetSlaveId()})
	}
	s.logger.InfoKV("Slave evicted", "slave_id", req.GetSlaveId(), "force", req.GetForce(), "running_tasks", len(slave.RunningTasks))

	return &controlpb.EvictSlaveResponse{
		Message:      "节点已强制下线并拉黑；恢复接入请调用 restore",
		RunningTasks: int32(len(slave.RunningTasks)),
	}, nil
}

// RestoreSlave 解除拉黑
// [EN] Unblocks a slave
func (s *Service) RestoreSlave(ctx context.Context, req *controlpb.RestoreSlaveRequest) (*controlpb.RestoreSlaveResponse, error) {
	if err := s.sched.Unblock(req.GetSlaveId()); err != nil {
		return nil, bizerr.SlaveNotFound.Wrap(err, bizerr.Args{"id": req.GetSlaveId()})
	}
	s.logger.InfoKV("Slave unblocked", "slave_id", req.GetSlaveId())
	return &controlpb.RestoreSlaveResponse{Message: "已解除拉黑，节点下次心跳会重新注册"}, nil
}

// RetryTask 重试任务
//
// 状态校验与配置复制都在计划领域方法里，这里只映射状态码。
//
// [EN] Retrying a task. State checks and config copying live in the domain method; this only maps the
// [EN] outcome to a status code.
func (s *Service) RetryTask(ctx context.Context, req *controlpb.RetryTaskRequest) (*controlpb.RetryTaskResponse, error) {
	task, err := s.sched.RetryTask(req.GetTaskId())
	if err != nil {
		switch {
		case errors.Is(err, ErrTaskNotFound):
			return nil, bizerr.TaskNotFound.Wrap(err, bizerr.Args{"id": req.GetTaskId()})
		case errors.Is(err, ErrTaskNotRetryable):
			return nil, bizerr.TaskNotRetryable.Wrap(err, bizerr.Args{"message": err.Error()})
		default:
			return nil, bizerr.ConsoleInternal.Wrap(err, bizerr.Args{"message": err.Error()})
		}
	}

	return &controlpb.RetryTaskResponse{
		OriginalTaskId: req.GetTaskId(),
		NewTaskId:      task.Id,
		Message:        "Task retry submitted successfully",
		State:          proto.TaskState_TASK_STATE_PENDING,
	}, nil
}

// GetTaskReport 任务报告
//
// 任务还没有上报数据时返回 FailedPrecondition，页面据此提示「暂无统计数据」，
// 而不是把它当成服务端故障。
//
// [EN] Task report. While the task has not reported anything it answers FailedPrecondition so the page
// [EN] can say "no data yet" instead of treating it as a server failure.
func (s *Service) GetTaskReport(ctx context.Context, req *controlpb.GetTaskReportRequest) (*controlpb.GetTaskReportResponse, error) {
	task, ok := s.sched.GetTask(req.GetTaskId())
	if !ok || task == nil {
		return nil, bizerr.TaskNotFound.Err(bizerr.Args{"id": req.GetTaskId()})
	}

	stats, ok := s.sched.Aggregation(req.GetTaskId())
	if !ok || stats == nil || stats.TotalRequests == 0 {
		return nil, bizerr.TaskNoStats.Err(bizerr.Args{"state": task.State.String()})
	}

	if s.runs == nil {
		return nil, bizerr.RunStoreUnavailable.Err()
	}
	rec, err := s.runs.EnsureFinalized(task, stats)
	if err != nil {
		s.logger.ErrorKV("生成报告失败", "task_id", req.GetTaskId(), "error", err)
		return nil, bizerr.ReportGenerateFailed.Wrap(err, bizerr.Args{"message": err.Error()})
	}

	return &controlpb.GetTaskReportResponse{
		TaskId:      req.GetTaskId(),
		State:       task.State,
		ReportUrl:   rec.ReportUrl,
		GeneratedAt: rec.GeneratedAt,
		Summary:     rec.Summary,
		Artifacts: map[string]string{
			"html":     "/runs/" + req.GetTaskId() + "/" + statistics.ArtifactHTML,
			"json":     "/runs/" + req.GetTaskId() + "/" + statistics.ArtifactJSON,
			"junit":    "/runs/" + req.GetTaskId() + "/" + statistics.ArtifactJUnit,
			"manifest": "/runs/" + req.GetTaskId() + "/" + statistics.ArtifactManif,
		},
	}, nil
}

// GetRealtimeStats 聚合实时统计
//
// 与实时通道共用 ConsoleFeed 的同一份取数：总览页首屏与 SSE 帧不会出现两套口径。
//
// [EN] Aggregated realtime statistics sharing ConsoleFeed with the live channel, so the overview's first
// [EN] paint and the SSE frames never disagree.
func (s *Service) GetRealtimeStats(ctx context.Context, req *controlpb.GetRealtimeStatsRequest) (*controlpb.GetRealtimeStatsResponse, error) {
	payload, ok := s.feed.RealtimePayloadFor(req.GetSlaveId(), req.GetTaskId())
	if !ok {
		return nil, bizerr.SlaveNotFound.Err(bizerr.Args{"id": req.GetSlaveId()})
	}
	return &controlpb.GetRealtimeStatsResponse{Realtime: payload}, nil
}
