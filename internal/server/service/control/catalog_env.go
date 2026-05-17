/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\control\catalog_env.go
 * @Description: 控制面环境配置 RPC：列表、保存与删除
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package control

import (
	"context"

	controlpb "github.com/kamalyes/go-stress/apis/control"
	coreenvironment "github.com/kamalyes/go-stress/internal/core/environment"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
)

func environmentToPB(item coreenvironment.Environment) *controlpb.EnvironmentConfig {
	return &controlpb.EnvironmentConfig{
		Name:        item.Name,
		Description: item.Description,
		Host:        item.Host,
		Headers:     item.Headers,
		Variables:   item.Variables,
		Secrets:     item.Secrets,
		UpdatedAt:   toPBTimestamp(item.UpdatedAt),
	}
}

// ListEnvironments 全局环境配置清单
func (s *Service) ListEnvironments(ctx context.Context, _ *controlpb.ListEnvironmentsRequest) (*controlpb.ListEnvironmentsResponse, error) {
	if s.environments == nil {
		return &controlpb.ListEnvironmentsResponse{}, nil
	}
	items := s.environments.List()
	resp := &controlpb.ListEnvironmentsResponse{
		Total:        int32(len(items)),
		Environments: make([]*controlpb.EnvironmentConfig, 0, len(items)),
	}
	for _, item := range items {
		resp.Environments = append(resp.Environments, environmentToPB(item))
	}
	return resp, nil
}

// SaveEnvironment 新增或覆盖环境配置
func (s *Service) SaveEnvironment(ctx context.Context, req *controlpb.SaveEnvironmentRequest) (*controlpb.SaveEnvironmentResponse, error) {
	if s.environments == nil {
		return nil, bizerr.EnvironmentUnavailable.Err()
	}
	saved, err := s.environments.Save(coreenvironment.Environment{
		Name:        req.GetName(),
		Description: req.GetDescription(),
		Host:        req.GetHost(),
		Headers:     req.GetHeaders(),
		Variables:   req.GetVariables(),
		Secrets:     req.GetSecrets(),
	})
	if err != nil {
		return nil, bizerr.EnvironmentInvalid.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	return &controlpb.SaveEnvironmentResponse{Environment: environmentToPB(*saved)}, nil
}

// DeleteEnvironment 删除环境配置
func (s *Service) DeleteEnvironment(ctx context.Context, req *controlpb.DeleteEnvironmentRequest) (*controlpb.DeleteEnvironmentResponse, error) {
	if s.environments == nil {
		return nil, bizerr.EnvironmentUnavailable.Err()
	}
	if err := s.environments.Delete(req.GetName()); err != nil {
		return nil, bizerr.EnvironmentNotFound.Wrap(err, bizerr.Args{"message": err.Error()})
	}
	return &controlpb.DeleteEnvironmentResponse{Message: "环境已删除"}, nil
}
