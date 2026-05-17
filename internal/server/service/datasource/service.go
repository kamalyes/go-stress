/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\datasource\service.go
 * @Description: 数据源 RPC 服务：公共数据源与 SQL / Redis / Kafka 工作台
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package datasource

import (
	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/assistant"
	coredatasource "github.com/kamalyes/go-stress/internal/core/datasource"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"github.com/kamalyes/go-stress/internal/server/service/common"
)

// Settings 数据源 RPC 服务构造参数
//
// [EN] Dependencies of the data source RPC service.
type Settings struct {
	Store     *coredatasource.DataSourceStore
	Logger    logger.ILogger
	Assistant *assistant.Service
}

// Service 数据源 RPC 服务实现：只做协议转换，领域规则在 internal/core/datasource
//
// [EN] Data source RPC service: protocol conversion only; domain rules live in internal/core/datasource.
type Service struct {
	consolepb.UnimplementedDataSourceServiceServer

	store     *coredatasource.DataSourceStore
	logger    logger.ILogger
	assistant *assistant.Service
}

// New 创建数据源 RPC 服务
//
// [EN] Creates the data source RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	return &Service{
		store:     settings.Store,
		logger:    log,
		assistant: settings.Assistant,
	}
}

// dataSources 公共数据源存储
//
// [EN] Returns the shared data source store.
func (s *Service) dataSources() (*coredatasource.DataSourceStore, error) {
	if s.store == nil {
		return nil, bizerr.Unavailable.Err()
	}
	return s.store, nil
}

// dataSource 按名称取一个数据源
//
// [EN] Loads one data source by name.
func (s *Service) dataSource(name string) (coredatasource.DataSource, error) {
	store, err := s.dataSources()
	if err != nil {
		return coredatasource.DataSource{}, err
	}
	item, ok := store.Get(name)
	if !ok {
		return coredatasource.DataSource{}, common.NotFound("数据源不存在: " + name)
	}
	return item, nil
}
