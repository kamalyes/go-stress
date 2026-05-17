/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\business\datasource.go
 * @Description: 公共数据源与 SQL / Redis / Kafka 工作台 RPC 实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package datasource

import (
	"context"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	coredatasource "github.com/kamalyes/go-stress/internal/core/datasource"
	"github.com/kamalyes/go-stress/internal/infra/database"
	"github.com/kamalyes/go-stress/internal/infra/kafka"
	"github.com/kamalyes/go-stress/internal/infra/redis"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
	"github.com/kamalyes/go-stress/internal/server/service/common"
)

// ListDataSources 数据源列表
//
// [EN] Lists shared data sources.
func (s *Service) ListDataSources(_ context.Context, _ *consolepb.ListDataSourcesRequest) (*consolepb.ListDataSourcesResponse, error) {
	store, err := s.dataSources()
	if err != nil {
		return nil, err
	}
	items := store.List()
	return &consolepb.ListDataSourcesResponse{Items: dataSourcesToPB(items), Total: int32(len(items))}, nil
}

// UpsertDataSource 保存数据源（按名称覆盖）
//
// [EN] Saves a data source by name.
func (s *Service) UpsertDataSource(_ context.Context, req *consolepb.DataSource) (*consolepb.DataSource, error) {
	store, err := s.dataSources()
	if err != nil {
		return nil, err
	}
	item := dataSourceFromPB(req)
	saved, err := store.Upsert(item)
	if err != nil {
		return nil, common.Invalid(err)
	}
	s.logger.InfoKV("数据源已保存", "name", saved.Name, "type", saved.Type)
	return dataSourceToPB(saved), nil
}

// TestDataSource 试连一个数据源
//
// [EN] Tests connectivity of the posted data source.
func (s *Service) TestDataSource(ctx context.Context, req *consolepb.DataSource) (*consolepb.DataSourceTestResult, error) {
	item := dataSourceFromPB(req)
	result := coredatasource.TestDataSource(ctx, item)
	return testResultToPB(result), nil
}

// GetDataSource 数据源详情
//
// [EN] Gets one data source.
func (s *Service) GetDataSource(_ context.Context, req *consolepb.GetDataSourceRequest) (*consolepb.DataSource, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	return dataSourceToPB(item), nil
}

// DeleteDataSource 删除数据源
//
// [EN] Deletes a data source.
func (s *Service) DeleteDataSource(_ context.Context, req *consolepb.DeleteDataSourceRequest) (*consolepb.DeleteDataSourceResponse, error) {
	store, err := s.dataSources()
	if err != nil {
		return nil, err
	}
	name := req.GetName()
	if _, ok := store.Get(name); !ok {
		return nil, common.NotFound("数据源不存在: " + name)
	}
	if err := store.Delete(name); err != nil {
		return nil, common.ConversionFailed(err)
	}
	s.logger.InfoKV("数据源已删除", "name", name)
	return &consolepb.DeleteDataSourceResponse{Deleted: name}, nil
}

// SqlQuery 执行一条 SQL
//
// [EN] Executes a SQL statement.
func (s *Service) SqlQuery(ctx context.Context, req *consolepb.SqlQueryRequest) (*consolepb.SqlQueryResult, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	input := queryInputFromPB(req)
	result, err := database.Query(ctx, item.ConnConfig, input)
	if err != nil {
		return nil, common.Invalid(err)
	}
	s.logger.InfoKV("SQL 已执行", "datasource", item.Name, "row_count", result.RowCount)
	return queryResultToPB(result), nil
}

// GetSqlSchema 读取库表结构
//
// [EN] Inspects database schema.
func (s *Service) GetSqlSchema(ctx context.Context, req *consolepb.SqlSchemaRequest) (*consolepb.SqlSchema, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	schema, err := database.InspectSchema(ctx, item.ConnConfig, strings.TrimSpace(req.GetTable()))
	if err != nil {
		return nil, common.Invalid(err)
	}
	return schemaToPB(schema), nil
}

// SqlAssist AI 生成 SQL
//
// [EN] Generates SQL from natural language.
func (s *Service) SqlAssist(ctx context.Context, req *consolepb.SqlAssistRequest) (*consolepb.SqlAssistResponse, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	if s.assistant == nil {
		return nil, bizerr.Unavailable.Err()
	}
	input := sqlAssistInputFromPB(req)
	input.DataSource = item.Name
	if strings.TrimSpace(input.Dialect) == "" {
		input.Dialect = item.SQLDriver()
	}
	result, err := s.assistant.GenerateSQL(ctx, input)
	if err != nil {
		return nil, common.Invalid(err)
	}
	return sqlAssistResultToPB(result), nil
}

// GetSqlTable 读取表信息
//
// [EN] Inspects one table.
func (s *Service) GetSqlTable(ctx context.Context, req *consolepb.SqlTableRequest) (*consolepb.SqlTableInfo, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	info, err := database.InspectTable(ctx, item.ConnConfig, strings.TrimSpace(req.GetTable()))
	if err != nil {
		return nil, common.Invalid(err)
	}
	return tableInfoToPB(info), nil
}

// SqlEr 读取 ER 图
//
// [EN] Reads the ER diagram.
func (s *Service) SqlEr(ctx context.Context, req *consolepb.SqlErRequest) (*consolepb.ErDiagram, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	diagram, err := database.ER(ctx, item.ConnConfig)
	if err != nil {
		return nil, common.Invalid(err)
	}
	return erToPB(diagram), nil
}

// SqlRowUpdate 行更新
//
// [EN] Updates a row by primary key.
func (s *Service) SqlRowUpdate(ctx context.Context, req *consolepb.SqlRowUpdateRequest) (*consolepb.SqlWriteResult, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	input, err := rowUpdateInputFromPB(req)
	if err != nil {
		return nil, common.Invalid(err)
	}
	result, err := database.UpdateRow(ctx, item.ConnConfig, input)
	if err != nil {
		return nil, common.Invalid(err)
	}
	s.logger.InfoKV("SQL 行更新完成", "datasource", item.Name, "table", input.Table)
	return writeResultToPB(result), nil
}

// SqlRowsInsert 批量插入
//
// [EN] Inserts rows in batch.
func (s *Service) SqlRowsInsert(ctx context.Context, req *consolepb.SqlRowsInsertRequest) (*consolepb.SqlWriteResult, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	input, err := rowsInputFromPB(req)
	if err != nil {
		return nil, common.Invalid(err)
	}
	result, err := database.InsertRows(ctx, item.ConnConfig, input)
	if err != nil {
		return nil, common.Invalid(err)
	}
	s.logger.InfoKV("SQL 批量插入完成", "datasource", item.Name, "table", input.Table)
	return writeResultToPB(result), nil
}

// RedisCommand 执行 Redis 命令
//
// [EN] Executes a Redis command.
func (s *Service) RedisCommand(ctx context.Context, req *consolepb.RedisCommandRequest) (*consolepb.RedisResult, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	result, err := redis.Exec(ctx, item.ConnConfig, req.GetCommand())
	if err != nil {
		return nil, common.Invalid(err)
	}
	return redisResultToPB(result), nil
}

// KafkaTopics Kafka topic 列表
//
// [EN] Lists Kafka topics.
func (s *Service) KafkaTopics(ctx context.Context, req *consolepb.GetDataSourceRequest) (*consolepb.KafkaTopicsResponse, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	topics, err := kafka.Topics(ctx, item.ConnConfig)
	if err != nil {
		return nil, common.Invalid(err)
	}
	return &consolepb.KafkaTopicsResponse{Topics: kafkaTopicsToPB(topics)}, nil
}

// KafkaMessages Kafka 最近消息
//
// [EN] Reads recent Kafka messages.
func (s *Service) KafkaMessages(ctx context.Context, req *consolepb.KafkaMessagesRequest) (*consolepb.KafkaMessagesResponse, error) {
	item, err := s.dataSource(req.GetName())
	if err != nil {
		return nil, err
	}
	messages, err := kafka.RecentMessages(ctx, item.ConnConfig, req.GetTopic(), int(req.GetLimit()))
	if err != nil {
		return nil, common.Invalid(err)
	}
	return &consolepb.KafkaMessagesResponse{Messages: kafkaMessagesToPB(messages)}, nil
}
