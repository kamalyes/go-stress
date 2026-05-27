/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\resilience\service.go
 * @Description: 长稳韧性 RPC：断点管理、策略校验与续压决策
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package resilience

import (
	"context"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreresilience "github.com/kamalyes/go-stress/internal/core/resilience"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/repository"
	"github.com/kamalyes/go-stress/internal/server/service/common"
)

// Settings 长稳韧性 RPC 服务构造参数
//
// [EN] Dependencies of the resilience RPC service.
type Settings struct {
	Logger      logger.ILogger
	Checkpoints *repository.ResilienceCheckpointStore
}

// Service 长稳韧性 RPC 服务
//
// [EN] Resilience RPC service.
type Service struct {
	consolepb.UnimplementedResilienceServiceServer

	logger      logger.ILogger
	checkpoints *repository.ResilienceCheckpointStore
}

// New 创建长稳韧性 RPC 服务
//
// [EN] Creates the resilience RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	checkpoints := settings.Checkpoints
	if checkpoints == nil {
		checkpoints = repository.NewResilienceCheckpointStore(repository.DefaultCheckpointDir())
	}
	return &Service{logger: log, checkpoints: checkpoints}
}

// ListResilienceCheckpoints 断点列表
//
// [EN] Lists checkpoints.
func (s *Service) ListResilienceCheckpoints(_ context.Context, _ *consolepb.ListResilienceCheckpointsRequest) (*consolepb.ListResilienceCheckpointsResponse, error) {
	list, err := s.checkpoints.List()
	if err != nil {
		return nil, common.Internal(err.Error())
	}
	out := make([]*consolepb.ResilienceCheckpoint, 0, len(list))
	for i := range list {
		out = append(out, checkpointToPB(&list[i]))
	}
	return &consolepb.ListResilienceCheckpointsResponse{Checkpoints: out}, nil
}

// SaveResilienceCheckpoint 保存断点快照
//
// [EN] Saves a checkpoint snapshot.
func (s *Service) SaveResilienceCheckpoint(_ context.Context, req *consolepb.ResilienceCheckpoint) (*consolepb.SaveResilienceCheckpointResponse, error) {
	saved, err := s.checkpoints.Save(checkpointFromPB(req))
	if err != nil {
		return nil, common.Argument(err.Error())
	}
	return &consolepb.SaveResilienceCheckpointResponse{Ok: true, Checkpoint: checkpointToPB(&saved)}, nil
}

// DeleteResilienceCheckpoint 删除断点
//
// [EN] Deletes a checkpoint.
func (s *Service) DeleteResilienceCheckpoint(_ context.Context, req *consolepb.DeleteResilienceCheckpointRequest) (*consolepb.DeleteResilienceCheckpointResponse, error) {
	if err := s.checkpoints.Delete(req.GetTaskId()); err != nil {
		return nil, common.Argument(err.Error())
	}
	return &consolepb.DeleteResilienceCheckpointResponse{Ok: true}, nil
}

// ValidateResiliencePolicy 校验长稳策略
//
// [EN] Validates a resilience policy.
func (s *Service) ValidateResiliencePolicy(_ context.Context, req *consolepb.ResiliencePolicy) (*consolepb.ResilienceValidationResponse, error) {
	policy := policyFromPB(req)
	if err := coreresilience.ValidatePolicy(policy); err != nil {
		return &consolepb.ResilienceValidationResponse{Ok: false, Error: err.Error()}, nil
	}
	return &consolepb.ResilienceValidationResponse{Ok: true}, nil
}

// DecideResilienceResume 续压决策
//
// [EN] Decides whether a checkpoint should resume.
func (s *Service) DecideResilienceResume(_ context.Context, req *consolepb.DecideResilienceResumeRequest) (*consolepb.DecideResilienceResumeResponse, error) {
	policy := policyFromPB(req.GetPolicy())
	checkpoint := checkpointFromPB(req.GetCheckpoint())
	resume, reason := coreresilience.DecideResume(policy, &checkpoint)
	return &consolepb.DecideResilienceResumeResponse{Resume: resume, Reason: reason}, nil
}

// policyFromPB 策略协议转领域模型
//
// [EN] Converts a proto policy into the domain value.
func policyFromPB(req *consolepb.ResiliencePolicy) *model.ResiliencePolicy {
	if req == nil {
		return &model.ResiliencePolicy{}
	}
	return &model.ResiliencePolicy{
		CheckpointIntervalSeconds: int(req.GetCheckpointIntervalSeconds()),
		PauseWindows:              append([]string(nil), req.GetPauseWindows()...),
		ResumeOnRestart:           req.GetResumeOnRestart(),
		MaxAttempts:               int(req.GetMaxAttempts()),
		MaxErrorRate:              req.GetMaxErrorRate(),
	}
}

// checkpointFromPB 断点协议转领域模型
//
// [EN] Converts a proto checkpoint into the domain value.
func checkpointFromPB(req *consolepb.ResilienceCheckpoint) model.ResilienceCheckpoint {
	if req == nil {
		return model.ResilienceCheckpoint{}
	}
	return model.ResilienceCheckpoint{
		TaskID:            req.GetTaskId(),
		PlanID:            req.GetPlanId(),
		TotalRequests:     req.GetTotalRequests(),
		CompletedRequests: req.GetCompletedRequests(),
		ElapsedMS:         req.GetElapsedMs(),
		Phase:             phaseToString(req.GetPhase()),
		PausedReason:      req.GetPausedReason(),
		Attempts:          int(req.GetAttempts()),
		StartedAt:         common.TimeFromPB(req.GetStartedAt()),
		UpdatedAt:         common.TimeFromPB(req.GetUpdatedAt()),
	}
}

// checkpointToPB 断点领域模型转协议
//
// [EN] Converts a checkpoint domain value into its proto message.
func checkpointToPB(checkpoint *model.ResilienceCheckpoint) *consolepb.ResilienceCheckpoint {
	if checkpoint == nil {
		return nil
	}
	return &consolepb.ResilienceCheckpoint{
		TaskId:            checkpoint.TaskID,
		PlanId:            checkpoint.PlanID,
		TotalRequests:     checkpoint.TotalRequests,
		CompletedRequests: checkpoint.CompletedRequests,
		ElapsedMs:         checkpoint.ElapsedMS,
		Phase:             phaseToPB(checkpoint.Phase),
		PausedReason:      checkpoint.PausedReason,
		Attempts:          int32(checkpoint.Attempts),
		StartedAt:         common.TimeOrNil(checkpoint.StartedAt),
		UpdatedAt:         common.TimeOrNil(checkpoint.UpdatedAt),
	}
}

// phaseToPB 断点阶段字面量转枚举
//
// [EN] Converts a phase literal into its enum.
func phaseToPB(phase string) consolepb.ResiliencePhase {
	switch phase {
	case coreresilience.PhaseRunning:
		return consolepb.ResiliencePhase_RESILIENCE_PHASE_RUNNING
	case coreresilience.PhasePaused:
		return consolepb.ResiliencePhase_RESILIENCE_PHASE_PAUSED
	case coreresilience.PhaseDone:
		return consolepb.ResiliencePhase_RESILIENCE_PHASE_DONE
	default:
		return consolepb.ResiliencePhase_RESILIENCE_PHASE_UNSPECIFIED
	}
}

// phaseToString 断点阶段枚举转字面量
//
// [EN] Converts a phase enum into the domain literal.
func phaseToString(phase consolepb.ResiliencePhase) string {
	switch phase {
	case consolepb.ResiliencePhase_RESILIENCE_PHASE_RUNNING:
		return coreresilience.PhaseRunning
	case consolepb.ResiliencePhase_RESILIENCE_PHASE_PAUSED:
		return coreresilience.PhasePaused
	case consolepb.ResiliencePhase_RESILIENCE_PHASE_DONE:
		return coreresilience.PhaseDone
	default:
		return ""
	}
}
