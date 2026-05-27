/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\plan\service.go
 * @Description: 计划库领域服务：计划存储、运行器与 RPC 实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package plan

import (
	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreplan "github.com/kamalyes/go-stress/internal/core/plan"
)

// Settings 计划 RPC 服务构造参数
//
// [EN] Dependencies of the plan RPC service.
type Settings struct {
	Logger   logger.ILogger
	Store    *coreplan.PlanStore
	Runner   *coreplan.PlanRunner
	Database bool
	RunsDir  string
}

// Service 计划库 RPC 服务实现：只做协议转换与错误映射，领域规则在 internal/core/plan
//
// [EN] Plan RPC service: protocol conversion and error mapping only; domain rules live in
// [EN] internal/core/plan.
type Service struct {
	consolepb.UnimplementedPlanServiceServer

	logger   logger.ILogger
	store    *coreplan.PlanStore
	runner   *coreplan.PlanRunner
	database bool
	runsDir  string
}

// PlanStore 返回底层计划库：趋势接口与运维脚本在服务层外读取计划状态
//
// [EN] Exposes the underlying plan store for trend and ops endpoints.
func (s *Service) PlanStore() *coreplan.PlanStore { return s.store }

// New 创建计划 RPC 服务
//
// [EN] Creates the plan RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	return &Service{
		logger:   log,
		store:    settings.Store,
		runner:   settings.Runner,
		database: settings.Database,
		runsDir:  settings.RunsDir,
	}
}
