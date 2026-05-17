/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\control\service.go
 * @Description: ControlService 实现：control 边缘调用的 RPC 入口，只做取数、转发与传输层转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"context"
	"errors"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	controlpb "github.com/kamalyes/go-stress/apis/control"
	coreenvironment "github.com/kamalyes/go-stress/internal/core/environment"
	corenotify "github.com/kamalyes/go-stress/internal/core/notify"
	corerun "github.com/kamalyes/go-stress/internal/core/run"
	coresecret "github.com/kamalyes/go-stress/internal/core/secret"
	repo "github.com/kamalyes/go-stress/internal/repository"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
)

// Settings 控制面 RPC 服务构造参数：领域存储与调度窄端口由装配层注入
//
// [EN] Control-plane RPC service dependencies; domain stores and the scheduling port are injected by
// [EN] the assembly layer.
type Settings struct {
	Scheduling   Scheduling
	Runs         *corerun.RunStore
	Folders      repo.FolderRepository
	Secrets      *coresecret.SecretStore
	Environments *coreenvironment.Store
	Notify       *corenotify.NotifyStore
	Logger       logger.ILogger
}

// Service control 边缘调用 master 的 RPC 入口
//
// 它不持有任何业务状态：读的是调度端口与领域存储已经维护的数据，写操作转发给领域方法，
// 业务规则留在 internal/core，这里只负责把结果转成 proto 消息。
//
// [EN] The RPC entry control uses. It holds no business state: reads come from the scheduling port and
// [EN] domain stores, writes are forwarded to domain methods, and business rules stay in internal/core
// [EN] while this layer only converts results into proto messages.
type Service struct {
	controlpb.UnimplementedControlServiceServer

	sched        Scheduling
	runs         *corerun.RunStore
	folders      repo.FolderRepository
	secrets      *coresecret.SecretStore
	environments *coreenvironment.Store
	notify       *corenotify.NotifyStore
	feed         *ConsoleFeed
	logger       logger.ILogger
}

// New 创建 ControlService
//
// [EN] Creates the ControlService.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	return &Service{
		sched:        settings.Scheduling,
		runs:         settings.Runs,
		folders:      settings.Folders,
		secrets:      settings.Secrets,
		environments: settings.Environments,
		notify:       settings.Notify,
		feed:         NewConsoleFeed(settings.Scheduling, settings.Runs),
		logger:       log,
	}
}

// ListSlaves 节点列表
// [EN] Slave list
func (s *Service) ListSlaves(ctx context.Context, _ *controlpb.ListSlavesRequest) (*controlpb.ListSlavesResponse, error) {
	slaves := s.sched.Slaves()

	resp := &controlpb.ListSlavesResponse{
		Total:   int32(len(slaves)),
		Slaves:  slaves,
		Blocked: s.sched.BlockedSlaves(),
		Stats:   toPBStateCounts(summarizeSlaves(slaves)),
	}
	return resp, nil
}

// GetSlave 单节点详情
// [EN] Single slave detail
func (s *Service) GetSlave(ctx context.Context, req *controlpb.GetSlaveRequest) (*controlpb.GetSlaveResponse, error) {
	slave := s.sched.GetSlave(req.GetSlaveId())
	if slave == nil {
		return nil, bizerr.SlaveNotFound.Err(bizerr.Args{"id": req.GetSlaveId()})
	}
	return &controlpb.GetSlaveResponse{Slave: slave}, nil
}

// DrainSlave 驱逐节点
// [EN] Drain a slave
func (s *Service) DrainSlave(ctx context.Context, req *controlpb.DrainSlaveRequest) (*controlpb.DrainSlaveResponse, error) {
	if err := s.sched.SetDraining(req.GetSlaveId(), true); err != nil {
		return nil, bizerr.SlaveNotFound.Wrap(err, bizerr.Args{"id": req.GetSlaveId()})
	}
	s.logger.InfoKV("Slave drained", "slave_id", req.GetSlaveId())
	return &controlpb.DrainSlaveResponse{Message: "slave drained"}, nil
}

// UndrainSlave 取消驱逐
// [EN] Undrain a slave
func (s *Service) UndrainSlave(ctx context.Context, req *controlpb.UndrainSlaveRequest) (*controlpb.UndrainSlaveResponse, error) {
	if err := s.sched.SetDraining(req.GetSlaveId(), false); err != nil {
		return nil, bizerr.SlaveNotFound.Wrap(err, bizerr.Args{"id": req.GetSlaveId()})
	}
	s.logger.InfoKV("Slave undrained", "slave_id", req.GetSlaveId())
	return &controlpb.UndrainSlaveResponse{Message: "slave undrained"}, nil
}

// ListTasks 任务列表
// [EN] Task list
func (s *Service) ListTasks(ctx context.Context, _ *controlpb.ListTasksRequest) (*controlpb.ListTasksResponse, error) {
	tasks := s.sched.Tasks()

	return &controlpb.ListTasksResponse{Total: int32(len(tasks)), Tasks: tasks}, nil
}

// CreateTask 创建任务：只入库排队
// [EN] Creates a task; it is queued only
func (s *Service) CreateTask(ctx context.Context, req *controlpb.CreateTaskRequest) (*controlpb.CreateTaskResponse, error) {
	task, err := s.sched.CreateTaskFromConfig(req.GetConfigFile())
	if err != nil {
		if errors.Is(err, ErrTaskConfigInvalid) {
			return nil, bizerr.ConsoleArgument.Wrap(err, bizerr.Args{"message": err.Error()})
		}
		return nil, bizerr.ConsoleInternal.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	return &controlpb.CreateTaskResponse{
		TaskId:  task.Id,
		Message: "Task created successfully, use StartTask to start execution",
	}, nil
}

// GetTask 任务详情
// [EN] Single task detail
func (s *Service) GetTask(ctx context.Context, req *controlpb.GetTaskRequest) (*controlpb.GetTaskResponse, error) {
	task, ok := s.sched.GetTask(req.GetTaskId())
	if !ok || task == nil {
		return nil, bizerr.TaskNotFound.Err(bizerr.Args{"id": req.GetTaskId()})
	}
	return &controlpb.GetTaskResponse{Task: task}, nil
}

// StartTask 启动任务：按入参选点，未指定则由选点策略决定
// [EN] Starts a task; explicit slaves win, otherwise the selector decides
func (s *Service) StartTask(ctx context.Context, req *controlpb.StartTaskRequest) (*controlpb.StartTaskResponse, error) {
	task, ok := s.sched.GetTask(req.GetTaskId())
	if !ok || task == nil {
		return nil, bizerr.TaskNotFound.Err(bizerr.Args{"id": req.GetTaskId()})
	}
	if task.State != proto.TaskState_TASK_STATE_PENDING {
		return nil, bizerr.TaskStateConflict.Err(bizerr.Args{"state": task.State.String()})
	}

	if err := s.sched.StartTask(req.GetTaskId(), req.GetSlaveIds(), req.GetSlaveRegion()); err != nil {
		return nil, bizerr.TaskStartFailed.Wrap(err, bizerr.Args{"error": err.Error()})
	}
	s.logger.InfoKV("Task started", "task_id", req.GetTaskId(), "slave_ids", req.GetSlaveIds())

	return &controlpb.StartTaskResponse{Message: "Task started"}, nil
}

// StopTask 停止任务
// [EN] Stops a task
func (s *Service) StopTask(ctx context.Context, req *controlpb.StopTaskRequest) (*controlpb.StopTaskResponse, error) {
	if err := s.sched.StopTask(req.GetTaskId()); err != nil {
		return nil, bizerr.TaskStopFailed.Wrap(err, bizerr.Args{"error": err.Error()})
	}
	return &controlpb.StopTaskResponse{Message: "Task stopped"}, nil
}

// ListRuns 运行历史
// [EN] Run history
func (s *Service) ListRuns(ctx context.Context, _ *controlpb.ListRunsRequest) (*controlpb.ListRunsResponse, error) {
	var runs []*proto.RunRecord
	if s.runs != nil {
		runs = s.runs.List()
	}

	return &controlpb.ListRunsResponse{Total: int32(len(runs)), Runs: runs}, nil
}

// GetRun 单轮运行详情
// [EN] Single run detail
func (s *Service) GetRun(ctx context.Context, req *controlpb.GetRunRequest) (*controlpb.GetRunResponse, error) {
	if s.runs == nil {
		return nil, bizerr.RunNotFound.Err(bizerr.Args{"id": req.GetRunId()})
	}
	rec, ok := s.runs.Get(req.GetRunId())
	if !ok || rec == nil {
		return nil, bizerr.RunNotFound.Err(bizerr.Args{"id": req.GetRunId()})
	}
	return &controlpb.GetRunResponse{Run: rec}, nil
}

// WatchConsole 控制台实时通道
//
// 每秒推一帧：scope=report 只带 realtime，scope=events 只带终态事件，其余推整帧快照。
// 事件环按连接各自持有，因此每帧先从任务队列推进一次状态再取增量。
//
// [EN] Pushes one frame per second: scope=report carries realtime only, scope=events only terminal events,
// [EN] otherwise a full snapshot. Each connection owns its event ring, so every frame advances the queue
// [EN] state before taking the increment.
func (s *Service) WatchConsole(req *controlpb.WatchConsoleRequest, stream controlpb.ControlService_WatchConsoleServer) error {
	ctx := stream.Context()
	slaveID, taskID, scope := req.GetSlaveId(), req.GetTaskId(), req.GetScope()
	eventsOnly := scope == "events"
	// 只推送连接建立之后产生的终态事件
	lastEvent := s.feed.EventsCursor()

	push := func() error {
		if scope == "report" {
			payload, ok := s.feed.RealtimePayloadFor(slaveID, taskID)
			if !ok {
				// Slave 尚未上报过不是错误：推空载荷先把页面骨架画出来
				payload = &proto.RealtimePayload{SlaveId: slaveID, TaskId: taskID}
			}
			return stream.Send(&controlpb.WatchConsoleResponse{
				Realtime:   payload,
				ServerTime: time.Now().Unix(),
			})
		}

		frame := s.feed.BuildFrame(slaveID, taskID, eventsOnly)
		frame.Events, lastEvent = s.feed.EventsSince(lastEvent)
		return stream.Send(frame)
	}

	if err := push(); err != nil {
		return err
	}

	ticker := time.NewTicker(ConsoleStreamInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.feed.ObserveTaskEvents(s.sched.Tasks())
			if err := push(); err != nil {
				return err
			}
		}
	}
}
