/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\regression\service.go
 * @Description: 证据回归库 RPC：报告生成规格、列表、删除与单条重放
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package regression

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreregression "github.com/kamalyes/go-stress/internal/core/regression"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/repository"
	"github.com/kamalyes/go-stress/internal/server/service/common"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// Settings 回归库 RPC 服务构造参数
//
// [EN] Dependencies of the regression RPC service.
type Settings struct {
	Logger      logger.ILogger
	RunsDir     string
	Regressions *repository.RegressionStore
}

// Service 证据回归库 RPC 服务
//
// [EN] Evidence regression library RPC service.
type Service struct {
	consolepb.UnimplementedRegressionServiceServer

	logger      logger.ILogger
	runsDir     string
	regressions *repository.RegressionStore
}

// New 创建证据回归库 RPC 服务
//
// [EN] Creates the regression RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	regressions := settings.Regressions
	if regressions == nil {
		regressions = repository.NewRegressionStore(repository.DefaultRegressionDir())
	}
	return &Service{logger: log, runsDir: settings.RunsDir, regressions: regressions}
}

// ListRegressions 回归规格列表
//
// [EN] Lists regression specs.
func (s *Service) ListRegressions(_ context.Context, _ *consolepb.ListRegressionsRequest) (*consolepb.ListRegressionsResponse, error) {
	specs, err := s.regressions.List()
	if err != nil {
		return nil, common.Internal(err.Error())
	}
	out := make([]*consolepb.RegressionSpec, 0, len(specs))
	for i := range specs {
		out = append(out, specToPB(&specs[i]))
	}
	return &consolepb.ListRegressionsResponse{Specs: out}, nil
}

// CreateRegressions 从运行报告生成回归规格或直接保存单条规格
//
// [EN] Builds specs from a run report or saves one spec directly.
func (s *Service) CreateRegressions(_ context.Context, req *consolepb.CreateRegressionsRequest) (*consolepb.CreateRegressionsResponse, error) {
	store := s.regressions
	if req.GetSpec() != nil {
		saved, err := store.Save(specFromPB(req.GetSpec()))
		if err != nil {
			return nil, common.Argument(err.Error())
		}
		return &consolepb.CreateRegressionsResponse{
			Ok:    true,
			Specs: []*consolepb.RegressionSpec{specToPB(&saved)},
		}, nil
	}
	runID := strings.TrimSpace(req.GetRunId())
	if runID == "" {
		return nil, common.Argument("请提供 run_id 或 spec")
	}
	data, err := os.ReadFile(filepath.Join(s.runsDir, runID, statistics.ArtifactJSON))
	if err != nil {
		return nil, common.NotFound("找不到运行报告: " + runID)
	}
	var report statistics.Report
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, common.Argument("解析报告失败: " + err.Error())
	}
	levels := coreregression.ClassifyEvidence(&report)
	specs := coreregression.FromReport(&report, runID)
	save := true
	if req.Save != nil {
		save = req.GetSave()
	}
	if save && len(specs) > 0 {
		saved, err := store.SaveAll(specs)
		if err != nil {
			return nil, common.Internal(err.Error())
		}
		specs = saved
	}
	out := make([]*consolepb.RegressionSpec, 0, len(specs))
	for i := range specs {
		out = append(out, specToPB(&specs[i]))
	}
	return &consolepb.CreateRegressionsResponse{
		Ok:    true,
		Specs: out,
		Levels: &consolepb.EvidenceLevels{
			L1: int32(levels.L1),
			L2: int32(levels.L2),
			L3: int32(levels.L3),
			L4: int32(levels.L4),
		},
		Saved: save,
	}, nil
}

// DeleteRegression 删除回归规格
//
// [EN] Deletes a regression spec.
func (s *Service) DeleteRegression(_ context.Context, req *consolepb.DeleteRegressionRequest) (*consolepb.DeleteRegressionResponse, error) {
	if err := s.regressions.Delete(req.GetId()); err != nil {
		return nil, common.Argument(err.Error())
	}
	return &consolepb.DeleteRegressionResponse{Ok: true}, nil
}

// ReplayRegression 重放单条回归规格
//
// [EN] Replays one regression spec.
func (s *Service) ReplayRegression(ctx context.Context, req *consolepb.ReplayRegressionRequest) (*consolepb.ReplayRegressionResponse, error) {
	spec, err := s.regressions.Get(req.GetId())
	if err != nil {
		return nil, common.NotFound(err.Error())
	}
	result := coreregression.Replay(ctx, spec, 10*time.Second)
	return &consolepb.ReplayRegressionResponse{Ok: true, Result: replayToPB(&result)}, nil
}

// specToPB 回归规格领域模型转协议
//
// [EN] Converts a regression spec domain value into its proto message.
func specToPB(spec *model.RegressionSpec) *consolepb.RegressionSpec {
	if spec == nil {
		return nil
	}
	headers := make(map[string]string, len(spec.Headers))
	for key, value := range spec.Headers {
		headers[key] = value
	}
	return &consolepb.RegressionSpec{
		Id:             spec.ID,
		Name:           spec.Name,
		SourceRunId:    spec.SourceRunID,
		EvidenceLevel:  evidenceLevelToPB(spec.EvidenceLevel),
		Method:         spec.Method,
		Url:            spec.URL,
		Headers:        headers,
		Body:           spec.Body,
		ExpectedStatus: int32(spec.ExpectedStatus),
		ErrorMsg:       spec.ErrorMsg,
		CreatedAt:      common.TimeOrNil(spec.CreatedAt),
	}
}

// specFromPB 协议回归规格转领域模型
//
// [EN] Converts a proto regression spec into the domain value.
func specFromPB(spec *consolepb.RegressionSpec) model.RegressionSpec {
	if spec == nil {
		return model.RegressionSpec{}
	}
	return model.RegressionSpec{
		ID:             spec.GetId(),
		Name:           spec.GetName(),
		SourceRunID:    spec.GetSourceRunId(),
		EvidenceLevel:  evidenceLevelToString(spec.GetEvidenceLevel()),
		Method:         spec.GetMethod(),
		URL:            spec.GetUrl(),
		Headers:        spec.GetHeaders(),
		Body:           spec.GetBody(),
		ExpectedStatus: int(spec.GetExpectedStatus()),
		ErrorMsg:       spec.GetErrorMsg(),
		CreatedAt:      common.TimeFromPB(spec.GetCreatedAt()),
	}
}

// replayToPB 重放结果转协议
//
// [EN] Converts a replay result into its proto message.
func replayToPB(result *model.RegressionReplayResult) *consolepb.RegressionReplayResult {
	if result == nil {
		return nil
	}
	return &consolepb.RegressionReplayResult{
		SpecId:         result.SpecID,
		Passed:         result.Passed,
		StatusCode:     int32(result.StatusCode),
		ExpectedStatus: int32(result.ExpectedStatus),
		ElapsedMs:      result.ElapsedMS,
		BodySnippet:    result.BodySnippet,
		Error:          result.Error,
		ReplayedAt:     result.ReplayedAt,
	}
}

// evidenceLevelToPB 证据分级字面量转枚举
//
// [EN] Converts an evidence level literal into its enum.
func evidenceLevelToPB(level string) consolepb.EvidenceLevel {
	switch strings.ToUpper(strings.TrimSpace(level)) {
	case coreregression.LevelL1:
		return consolepb.EvidenceLevel_EVIDENCE_LEVEL_L1
	case coreregression.LevelL2:
		return consolepb.EvidenceLevel_EVIDENCE_LEVEL_L2
	case coreregression.LevelL3:
		return consolepb.EvidenceLevel_EVIDENCE_LEVEL_L3
	case coreregression.LevelL4:
		return consolepb.EvidenceLevel_EVIDENCE_LEVEL_L4
	default:
		return consolepb.EvidenceLevel_EVIDENCE_LEVEL_UNSPECIFIED
	}
}

// evidenceLevelToString 证据分级枚举转领域字面量
//
// [EN] Converts an evidence level enum into the domain literal.
func evidenceLevelToString(level consolepb.EvidenceLevel) string {
	switch level {
	case consolepb.EvidenceLevel_EVIDENCE_LEVEL_L1:
		return coreregression.LevelL1
	case consolepb.EvidenceLevel_EVIDENCE_LEVEL_L2:
		return coreregression.LevelL2
	case consolepb.EvidenceLevel_EVIDENCE_LEVEL_L3:
		return coreregression.LevelL3
	case consolepb.EvidenceLevel_EVIDENCE_LEVEL_L4:
		return coreregression.LevelL4
	default:
		return ""
	}
}
