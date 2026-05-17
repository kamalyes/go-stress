/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\exports.go
 * @Description: 服务层统一导出：启动层只 import service，不直接依赖各业务子包
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package service

import (
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/server/service/apidef"
	"github.com/kamalyes/go-stress/internal/server/service/control"
	"github.com/kamalyes/go-stress/internal/server/service/datasource"
	"github.com/kamalyes/go-stress/internal/server/service/flow"
	"github.com/kamalyes/go-stress/internal/server/service/plan"
	"github.com/kamalyes/go-stress/internal/server/service/record"
	"github.com/kamalyes/go-stress/internal/server/service/swagger"
	"github.com/kamalyes/go-stress/internal/server/service/testcase"
)

// 服务层类型导出：装配层通过 service 包即可完成存储、服务与报表流程组装
//
// [EN] Exported service-layer types so the assembly layer only imports the service package.
type (
	RecordService        = record.Service
	RecordSettings       = record.Settings
	CaseService          = testcase.Service
	CaseSettings         = testcase.Settings
	ApiDefService        = apidef.Service
	ApiDefSettings       = apidef.Settings
	DataSourceService    = datasource.Service
	DataSourceSettings   = datasource.Settings
	PlanService          = plan.Service
	PlanSettings         = plan.Settings
	ControlService       = control.Service
	ControlSettings      = control.Settings
	ControlScheduling    = control.Scheduling
	SwaggerScheduleStore = swagger.SwaggerScheduleStore
	FlowService          = flow.Service
	FlowSettings         = flow.Settings
)

// 构造入口导出：与类型一起收口，避免启动层到处散落子包 import
//
// [EN] Constructor exports; together with the types above the startup layer imports only this package.
var (
	NewRecord               = record.New
	NewControl              = control.New
	SwaggerStorePath        = swagger.StorePath
	NewSwaggerScheduleStore = swagger.NewSwaggerScheduleStore
)

// CaseMaxUploadBytes 用例 zip / Swagger 文档上传上限，传输层限流与业务校验共用
//
// [EN] Upload size cap shared by the transport body limit and case validation.
const CaseMaxUploadBytes = coretestcase.CaseMaxUploadBytes
