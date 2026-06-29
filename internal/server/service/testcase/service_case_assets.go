/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\testcase\service_case_assets.go
 * @Description: 用例资产台账 RPC：筛选列表、属性更新与 CSV 导入导出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/model"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"github.com/kamalyes/go-stress/internal/server/service/common"
	"google.golang.org/genproto/googleapis/api/httpbody"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// ListCaseAssets 用例资产台账列表
//
// [EN] Lists case assets with optional filters.
func (s *Service) ListCaseAssets(_ context.Context, req *consolepb.ListCaseAssetsRequest) (*consolepb.ListCaseAssetsResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	priority := common.PriorityToString(req.GetPriority())
	testType := common.TestTypeToString(req.GetTestType())
	list := s.store.ListBySuite(req.GetSuite())
	out := make([]*consolepb.CaseAsset, 0, len(list))
	for _, item := range list {
		if priority != "" && item.Priority != priority {
			continue
		}
		if testType != "" && item.TestType != testType {
			continue
		}
		out = append(out, caseAssetToPB(item))
	}
	return &consolepb.ListCaseAssetsResponse{Cases: out}, nil
}

// UpdateCaseAsset 更新用例资产属性
//
// [EN] Updates case asset attributes.
func (s *Service) UpdateCaseAsset(_ context.Context, req *consolepb.UpdateCaseAssetRequest) (*consolepb.UpdateCaseAssetResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	updated, err := s.store.UpdateAsset(req.GetCaseId(), coretestcase.CaseAsset{
		TestType:     common.TestTypeToString(req.GetTestType()),
		Priority:     common.PriorityToString(req.GetPriority()),
		Suite:        req.GetSuite(),
		ReviewStatus: common.ReviewStatusToString(req.GetReviewStatus()),
		Owner:        req.GetOwner(),
		Tags:         req.GetTags(),
	})
	if err != nil {
		return nil, invalid(err)
	}
	return &consolepb.UpdateCaseAssetResponse{Ok: true, Case: caseAssetToPB(updated)}, nil
}

// ExportCaseAssets 导出用例资产 CSV（Excel 兼容，带 BOM）
//
// [EN] Exports case assets as Excel-compatible CSV.
func (s *Service) ExportCaseAssets(ctx context.Context, req *consolepb.ExportCaseAssetsRequest) (*httpbody.HttpBody, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	data := coretestcase.ExportCasesCSV(s.store.ListBySuite(req.GetSuite()))
	filename := "case-assets.csv"
	if suite := strings.TrimSpace(req.GetSuite()); suite != "" {
		filename = fmt.Sprintf("case-assets-%s.csv", suite)
	}
	if err := grpc.SetHeader(ctx, metadata.Pairs("content-disposition",
		fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, filename, url.PathEscape(filename)))); err != nil {
		s.logger.WarnKV("写入导出响应头失败", "error", err)
	}
	return &httpbody.HttpBody{ContentType: "text/csv; charset=utf-8", Data: data}, nil
}

// ImportCaseAssets 导入用例资产 CSV 新建用例
//
// [EN] Imports case assets from CSV and creates cases.
func (s *Service) ImportCaseAssets(_ context.Context, req *consolepb.ImportCaseAssetsRequest) (*consolepb.ImportCaseAssetsResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	imported, rowErrs, err := s.store.ImportAssetsCSV([]byte(req.GetCsv()), req.GetFolderId())
	if err != nil {
		return nil, invalid(err)
	}
	return &consolepb.ImportCaseAssetsResponse{Ok: true, Imported: imported, Errors: rowErrs}, nil
}

// caseAssetToPB 用例领域模型转资产协议
//
// [EN] Converts a case domain model into its asset proto message.
func caseAssetToPB(item *model.Case) *consolepb.CaseAsset {
	if item == nil {
		return nil
	}
	return &consolepb.CaseAsset{
		Id:           item.ID,
		Name:         item.Name,
		Description:  item.Description,
		TestType:     common.TestTypeFromString(item.TestType),
		Priority:     common.PriorityFromString(item.Priority),
		Suite:        item.Suite,
		ReviewStatus: common.ReviewStatusFromString(item.ReviewStatus),
		Owner:        item.Owner,
		Tags:         append([]string(nil), item.Tags...),
		UpdatedAt:    common.TimeOrNil(item.UpdatedAt),
	}
}
