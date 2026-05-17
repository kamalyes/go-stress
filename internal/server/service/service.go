/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\service.go
 * @Description: 服务层组合：统一承载控制台全部 gRPC 服务实现，启动层只装配一个 Service
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package service

import (
	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/assistant"
	coreapidef "github.com/kamalyes/go-stress/internal/core/apidef"
	coredatasource "github.com/kamalyes/go-stress/internal/core/datasource"
	coreplan "github.com/kamalyes/go-stress/internal/core/plan"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/server/service/apidef"
	"github.com/kamalyes/go-stress/internal/server/service/datasource"
	flowservice "github.com/kamalyes/go-stress/internal/server/service/flow"
	"github.com/kamalyes/go-stress/internal/server/service/imports"
	"github.com/kamalyes/go-stress/internal/server/service/plan"
	"github.com/kamalyes/go-stress/internal/server/service/record"
	"github.com/kamalyes/go-stress/internal/server/service/swagger"
	"github.com/kamalyes/go-stress/internal/server/service/testcase"
)

// Deps 服务层组合依赖：领域存储与窄端口由装配层注入，服务层不再反向依赖 master
//
// [EN] Dependencies used to compose every console gRPC service. Domain stores and narrow ports are
// [EN] injected by the assembly layer; the service layer no longer reaches back into master.
type Deps struct {
	Logger           logger.ILogger
	Record           *record.Service
	Cases            *coretestcase.Store
	ApiDefs          *coreapidef.APIDefStore
	DataSources      *coredatasource.DataSourceStore
	Secrets          coretestcase.SecretStore
	Runs             coretestcase.RunLookup
	Tasks            coretestcase.TaskLookup
	Runtime          coretestcase.TaskRuntime
	PlanRuntime      coreplan.TaskRuntime
	SwaggerSchedules *swagger.SwaggerScheduleStore
	Plans            *coreplan.PlanStore
	PlanRunner       *coreplan.PlanRunner
	Assistant        *assistant.Service
	Database         bool
}

// 组合内嵌别名：避免多个子服务同名字段冲突，同时把方法提升到顶层 Service
//
// [EN] Embedding aliases prevent field-name clashes between sub-services while promoting all
// [EN] RPC methods onto the composite Service.
type (
	recordService     = record.Service
	caseService       = testcase.Service
	apiDefService     = apidef.Service
	planService       = plan.Service
	dataSourceService = datasource.Service
	importService     = imports.Service
	flowService       = flowservice.Service
)

// Service 控制台服务层组合：一份实现承载全部业务 gRPC 接口
//
// [EN] Console service composition implementing every business gRPC interface.
type Service struct {
	*recordService
	*caseService
	*apiDefService
	*planService
	*dataSourceService
	*importService
	*flowService
}

// 编译期校验组合结果实现全部生成的服务接口
//
// [EN] Compile-time checks that the composite satisfies all generated server interfaces.
var (
	_ consolepb.RecordServiceServer     = (*Service)(nil)
	_ consolepb.CaseServiceServer       = (*Service)(nil)
	_ consolepb.ApiDefServiceServer     = (*Service)(nil)
	_ consolepb.PlanServiceServer       = (*Service)(nil)
	_ consolepb.DataSourceServiceServer = (*Service)(nil)
	_ consolepb.ImportServiceServer     = (*Service)(nil)
	_ consolepb.FlowServiceServer       = (*Service)(nil)
)

// New 组合全部控制台服务
//
// [EN] Composes all console services from their dependencies.
func New(deps Deps) *Service {
	var caseRefs func(string) []*consolepb.CaseReference
	if deps.Plans != nil {
		caseRefs = deps.Plans.ReferencesForCase
	}
	return &Service{
		recordService: deps.Record,
		caseService: testcase.New(testcase.Settings{
			Store:            deps.Cases,
			ApiDefs:          deps.ApiDefs,
			Secrets:          deps.Secrets,
			Runs:             deps.Runs,
			Tasks:            deps.Tasks,
			Runtime:          deps.Runtime,
			Logger:           deps.Logger,
			CaseReferences:   caseRefs,
			SwaggerSchedules: deps.SwaggerSchedules,
		}),
		apiDefService: apidef.New(apidef.Settings{
			Store:  deps.ApiDefs,
			Logger: deps.Logger,
			Cases:  deps.Cases,
		}),
		planService: plan.New(plan.Settings{
			Logger:   deps.Logger,
			Store:    deps.Plans,
			Runner:   deps.PlanRunner,
			Database: deps.Database,
		}),
		dataSourceService: datasource.New(datasource.Settings{
			Store:     deps.DataSources,
			Logger:    deps.Logger,
			Assistant: deps.Assistant,
		}),
		importService: imports.New(imports.Settings{Logger: deps.Logger}),
		flowService: flowservice.New(flowservice.Settings{
			Store:   deps.Cases,
			Secrets: deps.Secrets,
			Logger:  deps.Logger,
		}),
	}
}
