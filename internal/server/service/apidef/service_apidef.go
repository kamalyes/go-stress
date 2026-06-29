/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\business\apidef.go
 * @Description: 接口定义 RPC 实现：定义 CRUD、引用关系与从定义生成用例
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package apidef

import (
	"context"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"github.com/kamalyes/go-stress/internal/server/service/common"
)

// ListApiDefs 接口定义列表
//
// [EN] Lists all API definitions.
func (s *Service) ListApiDefs(_ context.Context, _ *consolepb.ListApiDefsRequest) (*consolepb.ListApiDefsResponse, error) {
	store, err := s.defs()
	if err != nil {
		return nil, err
	}
	defs := store.List()
	return &consolepb.ListApiDefsResponse{Definitions: apiDefsToPB(defs), Total: int32(len(defs))}, nil
}

// CreateApiDef 新建接口定义
//
// [EN] Creates an API definition.
func (s *Service) CreateApiDef(_ context.Context, req *consolepb.CreateApiDefRequest) (*consolepb.CreateApiDefResponse, error) {
	store, err := s.defs()
	if err != nil {
		return nil, err
	}
	def, err := store.Create(apiDefInputFromCreatePB(req))
	if err != nil {
		return nil, common.Invalid(err)
	}
	return &consolepb.CreateApiDefResponse{Definition: apiDefToPB(def)}, nil
}

// GetApiDef 接口定义详情
//
// [EN] Gets one API definition.
func (s *Service) GetApiDef(_ context.Context, req *consolepb.GetApiDefRequest) (*consolepb.GetApiDefResponse, error) {
	store, err := s.defs()
	if err != nil {
		return nil, err
	}
	def, ok := store.Get(req.GetId())
	if !ok {
		return nil, common.NotFound("接口定义不存在: " + req.GetId())
	}
	return &consolepb.GetApiDefResponse{Definition: apiDefToPB(def)}, nil
}

// UpdateApiDef 更新接口定义
//
// [EN] Updates an API definition and bumps its version.
func (s *Service) UpdateApiDef(_ context.Context, req *consolepb.UpdateApiDefRequest) (*consolepb.UpdateApiDefResponse, error) {
	store, err := s.defs()
	if err != nil {
		return nil, err
	}
	id := req.GetId()
	if _, ok := store.Get(id); !ok {
		return nil, common.NotFound("接口定义不存在: " + id)
	}
	def, err := store.Update(id, apiDefInputFromUpdatePB(req))
	if err != nil {
		return nil, common.Invalid(err)
	}
	return &consolepb.UpdateApiDefResponse{Definition: apiDefToPB(def)}, nil
}

// DeleteApiDef 删除接口定义
//
// [EN] Deletes an API definition.
func (s *Service) DeleteApiDef(_ context.Context, req *consolepb.DeleteApiDefRequest) (*consolepb.DeleteApiDefResponse, error) {
	store, err := s.defs()
	if err != nil {
		return nil, err
	}
	id := req.GetId()
	if _, ok := store.Get(id); !ok {
		return nil, common.NotFound("接口定义不存在: " + id)
	}
	if err := store.Delete(id); err != nil {
		return nil, common.Invalid(err)
	}
	return &consolepb.DeleteApiDefResponse{Message: "接口定义已删除"}, nil
}

// ListApiDefReferences 引用该定义的用例清单
//
// [EN] Lists cases referencing a definition.
func (s *Service) ListApiDefReferences(_ context.Context, req *consolepb.ListApiDefReferencesRequest) (*consolepb.ListApiDefReferencesResponse, error) {
	store, err := s.defs()
	if err != nil {
		return nil, err
	}
	def, ok := store.Get(req.GetId())
	if !ok {
		return nil, common.NotFound("接口定义不存在: " + req.GetId())
	}
	if s.cases == nil {
		return nil, bizerr.Unavailable.Err()
	}
	refs := s.cases.DefinitionReferences(def)
	return &consolepb.ListApiDefReferencesResponse{References: defRefsToPB(refs)}, nil
}

// CreateCaseFromApiDef 从定义生成用例
//
// [EN] Creates a case from an API definition.
func (s *Service) CreateCaseFromApiDef(_ context.Context, req *consolepb.CreateCaseFromApiDefRequest) (*consolepb.CreateCaseFromApiDefResponse, error) {
	store, err := s.defs()
	if err != nil {
		return nil, err
	}
	def, ok := store.Get(req.GetId())
	if !ok {
		return nil, common.NotFound("接口定义不存在: " + req.GetId())
	}
	if s.cases == nil {
		return nil, bizerr.Unavailable.Err()
	}
	c, err := s.cases.CreateFromDef(def, req.GetName(), req.GetFolderId())
	if err != nil {
		return nil, common.Invalid(err)
	}
	return &consolepb.CreateCaseFromApiDefResponse{Case: c.ToItem(nil)}, nil
}
