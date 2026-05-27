/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\requirement\service.go
 * @Description: 需求评审 RPC：评审落盘、详情、删除与草稿转正式用例
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package requirement

import (
	"context"
	"strings"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	corerequirement "github.com/kamalyes/go-stress/internal/core/requirement"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/repository"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"github.com/kamalyes/go-stress/internal/server/service/common"
)

// defaultDraftConfig 草稿没有配置时生成的最小可执行配置
//
// [EN] Minimal executable configuration used when a draft carries no config.
const defaultDraftConfig = `host: https://api.example.com
concurrency: 1
requests: 1
apis:
  - name: health
    method: GET
    path: /api/health
    verify:
      - type: STATUS_CODE
        expect: 200
`

// Settings 需求评审 RPC 服务构造参数
//
// [EN] Dependencies of the requirement RPC service.
type Settings struct {
	Logger       logger.ILogger
	Cases        *coretestcase.Store
	Requirements *repository.RequirementStore
}

// Service 需求评审 RPC 服务
//
// [EN] Requirement review RPC service.
type Service struct {
	consolepb.UnimplementedRequirementServiceServer

	logger       logger.ILogger
	cases        *coretestcase.Store
	requirements *repository.RequirementStore
}

// New 创建需求评审 RPC 服务
//
// [EN] Creates the requirement RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	requirements := settings.Requirements
	if requirements == nil {
		requirements = repository.NewRequirementStore(repository.DefaultRequirementDir())
	}
	return &Service{logger: log, cases: settings.Cases, requirements: requirements}
}

// ListRequirements 评审记录列表
//
// [EN] Lists requirement reviews.
func (s *Service) ListRequirements(_ context.Context, req *consolepb.ListRequirementsRequest) (*consolepb.ListRequirementsResponse, error) {
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 50
	}
	list, err := s.requirements.List(limit)
	if err != nil {
		return nil, common.Internal(err.Error())
	}
	out := make([]*consolepb.RequirementReview, 0, len(list))
	for i := range list {
		out = append(out, reviewToPB(&list[i]))
	}
	return &consolepb.ListRequirementsResponse{Reviews: out}, nil
}

// CreateRequirement 提交需求并评审
//
// [EN] Reviews a requirement and stores the result.
func (s *Service) CreateRequirement(_ context.Context, req *consolepb.CreateRequirementRequest) (*consolepb.CreateRequirementResponse, error) {
	if strings.TrimSpace(req.GetRequirement()) == "" {
		return nil, common.Argument("requirement 不能为空")
	}
	review := corerequirement.Analyze(req.GetTitle(), req.GetRequirement())
	if err := s.requirements.Save(review); err != nil {
		return nil, common.Internal(err.Error())
	}
	s.logger.InfoKV("需求评审已完成", "review_id", review.ID, "score", review.TotalScore)
	return &consolepb.CreateRequirementResponse{Ok: true, Review: reviewToPB(review)}, nil
}

// GetRequirement 评审详情
//
// [EN] Gets one requirement review.
func (s *Service) GetRequirement(_ context.Context, req *consolepb.GetRequirementRequest) (*consolepb.GetRequirementResponse, error) {
	review, err := s.requirements.Get(req.GetId())
	if err != nil {
		return nil, common.NotFound(err.Error())
	}
	return &consolepb.GetRequirementResponse{Review: reviewToPB(review)}, nil
}

// DeleteRequirement 删除评审记录
//
// [EN] Deletes a requirement review.
func (s *Service) DeleteRequirement(_ context.Context, req *consolepb.DeleteRequirementRequest) (*consolepb.DeleteRequirementResponse, error) {
	if err := s.requirements.Delete(req.GetId()); err != nil {
		return nil, common.Argument(err.Error())
	}
	return &consolepb.DeleteRequirementResponse{Ok: true}, nil
}

// ConvertRequirement 草稿转为正式用例
//
// [EN] Converts requirement drafts into formal cases.
func (s *Service) ConvertRequirement(_ context.Context, req *consolepb.ConvertRequirementRequest) (*consolepb.ConvertRequirementResponse, error) {
	if s.cases == nil {
		return nil, bizerr.Unavailable.Err()
	}
	store := s.requirements
	review, err := store.Get(req.GetId())
	if err != nil {
		return nil, common.NotFound(err.Error())
	}
	selected := make(map[string]bool, len(req.GetDraftIds()))
	for _, draftID := range req.GetDraftIds() {
		selected[draftID] = true
	}
	created := make([]*consolepb.ConvertedRequirementCase, 0, len(review.Drafts))
	caseIDs := make([]string, 0, len(review.Drafts))
	for _, draft := range review.Drafts {
		if len(selected) > 0 && !selected[draft.ID] {
			continue
		}
		content := draft.Config
		if strings.TrimSpace(content) == "" {
			content = defaultDraftConfig
		}
		resp, createErr := s.cases.Create(&consolepb.CreateCaseRequest{
			Name:         draft.Name,
			Description:  draft.Description,
			FolderId:     req.GetFolderId(),
			Content:      content,
			ReviewStatus: draft.ReviewStatus,
			Filename:     "config.yaml",
		})
		if createErr != nil {
			return nil, common.Argument("创建用例失败: " + createErr.Error())
		}
		caseID := resp.GetCase().GetId()
		if _, assetErr := s.cases.UpdateAsset(caseID, coretestcase.CaseAsset{
			TestType:     draft.TestType,
			Priority:     draft.Priority,
			Suite:        draft.Suite,
			ReviewStatus: draft.ReviewStatus,
		}); assetErr != nil {
			return nil, common.Argument("写入用例资产属性失败: " + assetErr.Error())
		}
		caseIDs = append(caseIDs, caseID)
		created = append(created, &consolepb.ConvertedRequirementCase{
			CaseId:   caseID,
			Name:     draft.Name,
			Priority: common.PriorityFromString(draft.Priority),
			Suite:    draft.Suite,
		})
	}
	updated, err := store.MarkConverted(req.GetId(), caseIDs)
	if err != nil {
		return nil, common.Internal(err.Error())
	}
	s.logger.InfoKV("需求草稿已转为用例", "review_id", updated.ID, "cases", len(caseIDs))
	return &consolepb.ConvertRequirementResponse{
		Ok:      true,
		Created: created,
		Review:  reviewToPB(updated),
	}, nil
}

// reviewToPB 需求评审领域模型转协议
//
// [EN] Converts a requirement review domain value into its proto message.
func reviewToPB(review *model.RequirementReview) *consolepb.RequirementReview {
	if review == nil {
		return nil
	}
	out := &consolepb.RequirementReview{
		Id:             review.ID,
		Title:          review.Title,
		Requirement:    review.Requirement,
		TotalScore:     int32(review.TotalScore),
		Grade:          gradeToPB(review.Grade),
		Status:         requirementStatusToPB(review.Status),
		ConvertedCases: append([]string(nil), review.ConvertedCases...),
		CreatedAt:      common.TimeOrNil(review.CreatedAt),
		UpdatedAt:      common.TimeOrNil(review.UpdatedAt),
	}
	out.Dimensions = make([]*consolepb.RequirementDimension, 0, len(review.Dimensions))
	for _, dim := range review.Dimensions {
		out.Dimensions = append(out.Dimensions, &consolepb.RequirementDimension{
			Key:        dimensionKeyToPB(dim.Key),
			Name:       dim.Name,
			Score:      int32(dim.Score),
			Reason:     dim.Reason,
			Suggestion: dim.Suggestion,
		})
	}
	out.TestPoints = make([]*consolepb.RequirementTestPoint, 0, len(review.TestPoints))
	for _, point := range review.TestPoints {
		out.TestPoints = append(out.TestPoints, &consolepb.RequirementTestPoint{
			Id:       point.ID,
			Title:    point.Title,
			Type:     testPointTypeToPB(point.Type),
			Priority: common.PriorityFromString(point.Priority),
			Expected: point.Expected,
			Source:   point.Source,
		})
	}
	out.Drafts = make([]*consolepb.RequirementCaseDraft, 0, len(review.Drafts))
	for _, draft := range review.Drafts {
		item := &consolepb.RequirementCaseDraft{
			Id:           draft.ID,
			TestPointId:  draft.TestPointID,
			Name:         draft.Name,
			Description:  draft.Description,
			TestType:     common.TestTypeFromString(draft.TestType),
			Priority:     common.PriorityFromString(draft.Priority),
			Suite:        draft.Suite,
			ReviewStatus: common.ReviewStatusFromString(draft.ReviewStatus),
			Config:       draft.Config,
		}
		item.Steps = make([]*consolepb.RequirementDraftStep, 0, len(draft.Steps))
		for _, step := range draft.Steps {
			item.Steps = append(item.Steps, &consolepb.RequirementDraftStep{
				Action:   step.Action,
				Expected: step.Expected,
			})
		}
		out.Drafts = append(out.Drafts, item)
	}
	return out
}

// dimensionKeyToPB 评分维度键转枚举
//
// [EN] Converts a dimension key literal into its enum.
func dimensionKeyToPB(key string) consolepb.RequirementDimensionKey {
	switch key {
	case corerequirement.DimClarity:
		return consolepb.RequirementDimensionKey_REQUIREMENT_DIMENSION_KEY_CLARITY
	case corerequirement.DimTestability:
		return consolepb.RequirementDimensionKey_REQUIREMENT_DIMENSION_KEY_TESTABILITY
	case corerequirement.DimBoundary:
		return consolepb.RequirementDimensionKey_REQUIREMENT_DIMENSION_KEY_BOUNDARY
	case corerequirement.DimDependency:
		return consolepb.RequirementDimensionKey_REQUIREMENT_DIMENSION_KEY_DEPENDENCY
	case corerequirement.DimPerformance:
		return consolepb.RequirementDimensionKey_REQUIREMENT_DIMENSION_KEY_PERFORMANCE
	case corerequirement.DimSecurity:
		return consolepb.RequirementDimensionKey_REQUIREMENT_DIMENSION_KEY_SECURITY
	default:
		return consolepb.RequirementDimensionKey_REQUIREMENT_DIMENSION_KEY_UNSPECIFIED
	}
}

// testPointTypeToPB 测试点类型转枚举
//
// [EN] Converts a test point type literal into its enum.
func testPointTypeToPB(value string) consolepb.RequirementTestPointType {
	switch value {
	case corerequirement.PointPositive:
		return consolepb.RequirementTestPointType_REQUIREMENT_TEST_POINT_TYPE_POSITIVE
	case corerequirement.PointNegative:
		return consolepb.RequirementTestPointType_REQUIREMENT_TEST_POINT_TYPE_NEGATIVE
	case corerequirement.PointBoundary:
		return consolepb.RequirementTestPointType_REQUIREMENT_TEST_POINT_TYPE_BOUNDARY
	case corerequirement.PointPerformance:
		return consolepb.RequirementTestPointType_REQUIREMENT_TEST_POINT_TYPE_PERFORMANCE
	case corerequirement.PointSecurity:
		return consolepb.RequirementTestPointType_REQUIREMENT_TEST_POINT_TYPE_SECURITY
	default:
		return consolepb.RequirementTestPointType_REQUIREMENT_TEST_POINT_TYPE_UNSPECIFIED
	}
}

// gradeToPB 评审等级转枚举
//
// [EN] Converts a grade literal into its enum.
func gradeToPB(grade string) consolepb.RequirementGrade {
	switch grade {
	case "A":
		return consolepb.RequirementGrade_REQUIREMENT_GRADE_A
	case "B":
		return consolepb.RequirementGrade_REQUIREMENT_GRADE_B
	case "C":
		return consolepb.RequirementGrade_REQUIREMENT_GRADE_C
	case "D":
		return consolepb.RequirementGrade_REQUIREMENT_GRADE_D
	default:
		return consolepb.RequirementGrade_REQUIREMENT_GRADE_UNSPECIFIED
	}
}

// requirementStatusToPB 评审状态转枚举
//
// [EN] Converts a requirement status literal into its enum.
func requirementStatusToPB(status string) consolepb.RequirementStatus {
	switch status {
	case "reviewed":
		return consolepb.RequirementStatus_REQUIREMENT_STATUS_REVIEWED
	case "converted":
		return consolepb.RequirementStatus_REQUIREMENT_STATUS_CONVERTED
	default:
		return consolepb.RequirementStatus_REQUIREMENT_STATUS_UNSPECIFIED
	}
}
