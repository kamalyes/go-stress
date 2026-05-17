/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\cases\service_case_debug.go
 * @Description: 用例单接口调试与调试保存的 RPC 实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"context"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
)

// DebugCase 用用例里的单个接口发一次真实请求
//
// [EN] Sends a single real request for one API of the case.
func (s *Service) DebugCase(ctx context.Context, req *consolepb.DebugCaseRequest) (*consolepb.CaseDebugResult, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	if !s.store.HasCase(req.GetCaseId()) {
		return nil, caseNotFound(req.GetCaseId())
	}
	result, err := s.store.Debug(ctx, req, s.secrets)
	if err != nil {
		return nil, invalid(err)
	}
	return result, nil
}

// SaveCaseFromDebug 把调试请求沉淀成一个单接口用例
//
// [EN] Saves a debugged request as a new case.
func (s *Service) SaveCaseFromDebug(_ context.Context, req *consolepb.SaveCaseFromDebugRequest) (*consolepb.SaveCaseFromDebugResponse, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	created, err := s.store.SaveDebugCase(req)
	if err != nil {
		return nil, invalid(err)
	}
	return created, nil
}
