/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\egress\service.go
 * @Description: 出口治理 RPC：回执查询、策略校验与代理探测
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package egress

import (
	"context"
	"time"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreegress "github.com/kamalyes/go-stress/internal/core/egress"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/repository"
	"github.com/kamalyes/go-stress/internal/server/service/common"
)

// Settings 出口治理 RPC 服务构造参数
//
// [EN] Dependencies of the egress RPC service.
type Settings struct {
	Logger   logger.ILogger
	Receipts *repository.EgressReceiptStore
}

// Service 出口治理 RPC 服务
//
// [EN] Egress governance RPC service.
type Service struct {
	consolepb.UnimplementedEgressServiceServer

	logger   logger.ILogger
	receipts *repository.EgressReceiptStore
}

// New 创建出口治理 RPC 服务
//
// [EN] Creates the egress RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	receipts := settings.Receipts
	if receipts == nil {
		receipts = repository.DefaultEgressReceiptStore()
	}
	return &Service{logger: log, receipts: receipts}
}

// ListEgressReceipts 最近出口回执
//
// [EN] Lists recent egress receipts.
func (s *Service) ListEgressReceipts(_ context.Context, req *consolepb.ListEgressReceiptsRequest) (*consolepb.ListEgressReceiptsResponse, error) {
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 100
	}
	receipts := s.receipts.List(limit)
	out := make([]*consolepb.EgressReceipt, 0, len(receipts))
	for _, receipt := range receipts {
		out = append(out, &consolepb.EgressReceipt{
			Id:      receipt.ID,
			TaskId:  receipt.TaskID,
			Target:  receipt.Target,
			Mode:    modeToPB(receipt.Mode),
			Proxy:   receipt.Proxy,
			Jump:    receipt.Jump,
			At:      common.TimeOrNil(receipt.At),
			Success: receipt.Success,
		})
	}
	return &consolepb.ListEgressReceiptsResponse{Receipts: out}, nil
}

// ValidateEgressPolicy 校验出口策略
//
// [EN] Validates an egress policy.
func (s *Service) ValidateEgressPolicy(_ context.Context, req *consolepb.EgressConfig) (*consolepb.EgressValidationResponse, error) {
	cfg := configFromPB(req)
	if err := coreegress.ValidateConfig(cfg); err != nil {
		return &consolepb.EgressValidationResponse{Ok: false, Error: err.Error()}, nil
	}
	return &consolepb.EgressValidationResponse{Ok: true}, nil
}

// TestEgressProxy 探测代理连通性
//
// [EN] Probes proxy connectivity.
func (s *Service) TestEgressProxy(ctx context.Context, req *consolepb.TestEgressProxyRequest) (*consolepb.EgressValidationResponse, error) {
	if err := coreegress.TestProxy(ctx, req.GetProxy(), req.GetProbeUrl(), 5*time.Second); err != nil {
		return &consolepb.EgressValidationResponse{Ok: false, Error: err.Error()}, nil
	}
	return &consolepb.EgressValidationResponse{Ok: true}, nil
}

// configFromPB 出口策略协议转领域配置
//
// [EN] Converts a proto egress policy into the domain config.
func configFromPB(req *consolepb.EgressConfig) *model.EgressConfig {
	if req == nil {
		return &model.EgressConfig{}
	}
	cfg := &model.EgressConfig{
		Mode:           modeToString(req.GetMode()),
		Proxies:        append([]string(nil), req.GetProxies()...),
		Strategy:       strategyToString(req.GetStrategy()),
		RequireReceipt: req.GetRequireReceipt(),
	}
	if jump := req.GetSshJump(); jump != nil {
		cfg.SSHJump = &model.EgressSSHJump{
			Host:    jump.GetHost(),
			Port:    int(jump.GetPort()),
			User:    jump.GetUser(),
			KeyPath: jump.GetKeyPath(),
		}
	}
	return cfg
}

// modeToPB 出口模式字面量转枚举
//
// [EN] Converts an egress mode literal into its enum.
func modeToPB(mode string) consolepb.EgressMode {
	switch mode {
	case coreegress.ModeDirect:
		return consolepb.EgressMode_EGRESS_MODE_DIRECT
	case coreegress.ModeProxy:
		return consolepb.EgressMode_EGRESS_MODE_PROXY
	default:
		return consolepb.EgressMode_EGRESS_MODE_UNSPECIFIED
	}
}

// modeToString 出口模式枚举转字面量
//
// [EN] Converts an egress mode enum into the domain literal.
func modeToString(mode consolepb.EgressMode) string {
	switch mode {
	case consolepb.EgressMode_EGRESS_MODE_DIRECT:
		return coreegress.ModeDirect
	case consolepb.EgressMode_EGRESS_MODE_PROXY:
		return coreegress.ModeProxy
	default:
		return ""
	}
}

// strategyToString 代理策略枚举转字面量
//
// [EN] Converts an egress strategy enum into the domain literal.
func strategyToString(strategy consolepb.EgressStrategy) string {
	switch strategy {
	case consolepb.EgressStrategy_EGRESS_STRATEGY_ROUND_ROBIN:
		return coreegress.StrategyRoundRobin
	case consolepb.EgressStrategy_EGRESS_STRATEGY_RANDOM:
		return coreegress.StrategyRandom
	default:
		return ""
	}
}
