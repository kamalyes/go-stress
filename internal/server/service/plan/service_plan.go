/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\plan\service_plan.go
 * @Description: 计划库 RPC 实现：增删改查、手动触发与停止
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"context"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreplan "github.com/kamalyes/go-stress/internal/core/plan"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"github.com/kamalyes/go-stress/internal/server/service/common"
)

// ListPlans 计划列表
//
// [EN] Lists all plans.
func (s *Service) ListPlans(_ context.Context, _ *consolepb.ListPlansRequest) (*consolepb.ListPlansResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	plans := s.store.List()
	return &consolepb.ListPlansResponse{
		Plans:    plansToPB(plans),
		Total:    int32(len(plans)),
		BaseDir:  s.store.BaseDir(),
		Database: s.database,
	}, nil
}

// CreatePlan 新建计划
//
// [EN] Creates a plan.
func (s *Service) CreatePlan(_ context.Context, req *consolepb.CreatePlanRequest) (*consolepb.CreatePlanResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	in := planFromCreatePB(req)
	p, err := s.store.Create(&in)
	if err != nil {
		return nil, common.Invalid(err)
	}
	s.logger.InfoKV("计划已创建", "plan_id", p.ID, "name", p.Name)
	return &consolepb.CreatePlanResponse{Plan: planToPB(p)}, nil
}

// GetPlan 计划详情
//
// [EN] Gets one plan with its recent runs.
func (s *Service) GetPlan(_ context.Context, req *consolepb.GetPlanRequest) (*consolepb.GetPlanResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	p, ok := s.store.Get(req.GetId())
	if !ok {
		return nil, common.NotFound("计划不存在: " + req.GetId())
	}
	var runs []coreplan.RunBrief
	if s.runner != nil {
		runs = s.runner.RunBriefs(p.LastRunIDs)
	}
	return &consolepb.GetPlanResponse{Plan: planToPB(p), Runs: runBriefsToPB(runs)}, nil
}

// UpdatePlan 保存计划定义
//
// [EN] Updates a plan.
func (s *Service) UpdatePlan(_ context.Context, req *consolepb.UpdatePlanRequest) (*consolepb.UpdatePlanResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetId()
	if _, ok := s.store.Get(id); !ok {
		return nil, common.NotFound("计划不存在: " + id)
	}
	in := planFromUpdatePB(req)
	p, err := s.store.Update(id, &in)
	if err != nil {
		return nil, common.Invalid(err)
	}
	s.logger.InfoKV("计划已更新", "plan_id", p.ID, "name", p.Name)
	return &consolepb.UpdatePlanResponse{Plan: planToPB(p)}, nil
}

// DeletePlan 删除计划
//
// [EN] Deletes a plan.
func (s *Service) DeletePlan(_ context.Context, req *consolepb.DeletePlanRequest) (*consolepb.DeletePlanResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetId()
	if _, ok := s.store.Get(id); !ok {
		return nil, common.NotFound("计划不存在: " + id)
	}
	if err := s.store.Delete(id); err != nil {
		return nil, common.Invalid(err)
	}
	s.logger.InfoKV("计划已删除", "plan_id", id)
	return &consolepb.DeletePlanResponse{Message: "计划已删除"}, nil
}

// RunPlan 手动触发一次计划
//
// [EN] Triggers a plan manually.
func (s *Service) RunPlan(_ context.Context, req *consolepb.RunPlanRequest) (*consolepb.RunPlanResponse, error) {
	if s.runner == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetId()
	if err := s.runner.Run(id); err != nil {
		return nil, common.Invalid(err)
	}
	s.logger.InfoKV("计划已手动触发", "plan_id", id)
	return &consolepb.RunPlanResponse{PlanId: id, Started: true}, nil
}

// StopPlan 停止正在运行的实例
//
// [EN] Stops a running plan.
func (s *Service) StopPlan(_ context.Context, req *consolepb.StopPlanRequest) (*consolepb.StopPlanResponse, error) {
	if s.runner == nil {
		return nil, bizerr.Unavailable.Err()
	}
	id := req.GetId()
	if err := s.runner.Stop(id); err != nil {
		return nil, common.Invalid(err)
	}
	s.logger.InfoKV("计划已停止", "plan_id", id)
	return &consolepb.StopPlanResponse{PlanId: id, Stopped: true}, nil
}
