/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\cases\service_case_import.go
 * @Description: 用例导入（zip / Swagger / 定时同步）与接口定义同步的 RPC 实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"context"
	"errors"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
)

// ImportCasesZip 上传 zip 包导入用例
//
// [EN] Imports cases from an uploaded zip archive.
func (s *Service) ImportCasesZip(_ context.Context, req *consolepb.ImportCasesZipRequest) (*consolepb.ImportCasesResult, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	result, err := s.store.ImportZip(req)
	if err != nil {
		return nil, invalid(err)
	}
	return result, nil
}

// ImportCasesSwagger 从 Swagger / OpenAPI 文档导入用例或接口定义
//
// [EN] Imports a Swagger/OpenAPI document as cases or definitions.
func (s *Service) ImportCasesSwagger(_ context.Context, req *consolepb.ImportCasesSwaggerRequest) (*consolepb.SwaggerImportResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	out, err := s.store.ImportSwagger(req, s.defs())
	if err != nil {
		return nil, invalid(err)
	}
	// 定时导入只对 URL 来源有意义：文件是一次性输入，没有可重复拉取的地址
	source := strings.TrimSpace(req.GetSource())
	if out.GetCase() != nil && req.GetIntervalMinutes() > 0 && strings.Contains(source, "://") && s.swaggerSchedules != nil {
		schedule, err := s.swaggerSchedules.Create(&consolepb.CreateSwaggerScheduleRequest{
			Name:            out.GetCase().GetName(),
			SourceUrl:       source,
			BaseUrl:         req.GetBaseUrl(),
			Filter:          req.GetFilter(),
			CaseId:          out.GetCase().GetId(),
			IntervalMinutes: req.GetIntervalMinutes(),
		})
		if err == nil {
			out.Schedule = schedule
		}
	}
	return out, nil
}

// ImportCasesPostman 从 Postman Collection 导入用例或接口定义
//
// [EN] Imports a Postman collection as cases or definitions.
func (s *Service) ImportCasesPostman(_ context.Context, req *consolepb.ImportCasesPostmanRequest) (*consolepb.PostmanImportResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	out, err := s.store.ImportPostman(req, s.defs())
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}

// ListSwaggerSchedules 定时导入任务列表
//
// [EN] Lists Swagger import schedules.
func (s *Service) ListSwaggerSchedules(_ context.Context, _ *consolepb.ListSwaggerSchedulesRequest) (*consolepb.ListSwaggerSchedulesResponse, error) {
	if s.swaggerSchedules == nil {
		return nil, bizerr.Unavailable.Err()
	}
	items := s.swaggerSchedules.List()
	out := make([]*consolepb.SwaggerSchedule, 0, len(items))
	for _, item := range items {
		out = append(out, item.ToPB())
	}
	return &consolepb.ListSwaggerSchedulesResponse{Schedules: out}, nil
}

// CreateSwaggerSchedule 新建定时导入任务
//
// [EN] Creates a Swagger import schedule.
func (s *Service) CreateSwaggerSchedule(_ context.Context, req *consolepb.CreateSwaggerScheduleRequest) (*consolepb.CreateSwaggerScheduleResponse, error) {
	if s.store == nil || s.swaggerSchedules == nil {
		return nil, bizerr.Unavailable.Err()
	}
	// 目标用例必须真实存在，避免建出一条永远同步不了的定时任务
	if !s.store.HasCase(req.GetCaseId()) {
		return nil, invalid(errors.New("目标用例不存在"))
	}
	created, err := s.swaggerSchedules.Create(req)
	if err != nil {
		return nil, invalid(err)
	}
	return &consolepb.CreateSwaggerScheduleResponse{Schedule: created}, nil
}

// DeleteSwaggerSchedule 删除定时导入任务
//
// [EN] Deletes a Swagger import schedule.
func (s *Service) DeleteSwaggerSchedule(_ context.Context, req *consolepb.DeleteSwaggerScheduleRequest) (*consolepb.DeleteSwaggerScheduleResponse, error) {
	if s.swaggerSchedules == nil {
		return nil, bizerr.Unavailable.Err()
	}
	if !s.swaggerSchedules.Delete(req.GetScheduleId()) {
		return nil, bizerr.CaseScheduleNotFound.Err()
	}
	return &consolepb.DeleteSwaggerScheduleResponse{Message: "定时导入任务已删除"}, nil
}

// SyncSwaggerSchedule 立即同步一次
//
// [EN] Syncs a Swagger import schedule once.
func (s *Service) SyncSwaggerSchedule(ctx context.Context, req *consolepb.SyncSwaggerScheduleRequest) (*consolepb.SyncSwaggerScheduleResponse, error) {
	if s.swaggerSchedules == nil {
		return nil, bizerr.Unavailable.Err()
	}
	if err := s.syncSwaggerSchedule(ctx, req.GetScheduleId()); err != nil {
		return nil, invalid(err)
	}
	item, _ := s.swaggerSchedules.Get(req.GetScheduleId())
	return &consolepb.SyncSwaggerScheduleResponse{Schedule: item.ToPB()}, nil
}

// PreviewCaseSync 预览用例内接口与定义当前版本的差异
//
// [EN] Previews the diff between a case API and its definition.
func (s *Service) PreviewCaseSync(_ context.Context, req *consolepb.PreviewCaseSyncRequest) (*consolepb.PreviewCaseSyncResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	if strings.TrimSpace(req.GetApi()) == "" {
		return nil, invalid(errors.New("缺少接口名"))
	}
	if !s.store.HasCase(req.GetCaseId()) {
		return nil, caseNotFound(req.GetCaseId())
	}
	out, err := s.store.PreviewSyncAPI(req, s.defs())
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}

// SyncCaseAPI 把用例内接口同步为定义当前版本
//
// [EN] Syncs a case API to the current definition version.
func (s *Service) SyncCaseAPI(_ context.Context, req *consolepb.SyncCaseAPIRequest) (*consolepb.SyncCaseAPIResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	if strings.TrimSpace(req.GetApi()) == "" {
		return nil, invalid(errors.New("缺少接口名"))
	}
	if !s.store.HasCase(req.GetCaseId()) {
		return nil, caseNotFound(req.GetCaseId())
	}
	out, err := s.store.SyncAPI(req, s.defs())
	if err != nil {
		return nil, invalid(err)
	}
	return out, nil
}
