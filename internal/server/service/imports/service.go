/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\imports\service.go
 * @Description: 导入与工具箱领域服务：函数手册、HAR、JMeter、gRPC 探测与 Swagger
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package imports

import (
	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
)

// Settings 导入工具箱服务构造参数
//
// [EN] Dependencies of the import toolbox service.
type Settings struct {
	Logger  logger.ILogger
	Cases   *coretestcase.Store
	ApiDefs *apidef.APIDefStore
}

// Service 导入工具箱服务实现
//
// [EN] Import toolbox service implementation.
type Service struct {
	consolepb.UnimplementedImportServiceServer

	logger  logger.ILogger
	cases   *coretestcase.Store
	apiDefs *apidef.APIDefStore
}

// New 创建导入工具箱服务
//
// [EN] Creates the import toolbox service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	return &Service{logger: log, cases: settings.Cases, apiDefs: settings.ApiDefs}
}
