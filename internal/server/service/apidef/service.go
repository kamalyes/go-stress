/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\apidef\service.go
 * @Description: 接口定义 RPC 服务：定义 CRUD、引用关系与从定义生成用例
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package apidef

import (
	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreapidef "github.com/kamalyes/go-stress/internal/core/apidef"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
)

// Settings 接口定义 RPC 服务构造参数
//
// [EN] Dependencies of the API definition RPC service.
type Settings struct {
	Store  *coreapidef.APIDefStore
	Logger logger.ILogger
	Cases  *coretestcase.Store
}

// Service 接口定义 RPC 服务实现：只做协议转换，领域规则在 internal/core/apidef
//
// [EN] API definition RPC service: protocol conversion only; domain rules live in internal/core/apidef.
type Service struct {
	consolepb.UnimplementedApiDefServiceServer

	store  *coreapidef.APIDefStore
	logger logger.ILogger
	cases  *coretestcase.Store
}

// New 创建接口定义 RPC 服务
//
// [EN] Creates the API definition RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	return &Service{
		store:  settings.Store,
		logger: log,
		cases:  settings.Cases,
	}
}

// defs 接口定义存储
//
// [EN] Returns the API definition store.
func (s *Service) defs() (*coreapidef.APIDefStore, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	return s.store, nil
}
