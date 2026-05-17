/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\server\service\datasource\convert.go
 * @Description: 数据源与 SQL / Redis / Kafka 工作台领域类型与 proto 之间的显式转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package datasource

import (
	"fmt"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/assistant"
	coredatasource "github.com/kamalyes/go-stress/internal/core/datasource"
	"github.com/kamalyes/go-stress/internal/infra/database"
	"github.com/kamalyes/go-stress/internal/infra/kafka"
	"github.com/kamalyes/go-stress/internal/infra/redis"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// dataSourceToPB 领域数据源转协议
//
// [EN] Converts a domain data source into its proto message.
func dataSourceToPB(item coredatasource.DataSource) *consolepb.DataSource {
	out := &consolepb.DataSource{
		Name:            item.Name,
		Type:            dataSourceTypeToPB(item.Type),
		Driver:          sqlDriverToPB(item.Driver),
		Dsn:             item.DSN,
		MaxOpenConns:    int32(item.MaxOpenConns),
		MaxIdleConns:    int32(item.MaxIdleConns),
		ConnMaxLifetime: float64(item.ConnMaxLifetime),
		Addr:            item.Addr,
		Username:        item.Username,
		Password:        item.Password,
		Db:              int32(item.DB),
		Tls:             item.TLS,
		Brokers:         append([]string(nil), item.Brokers...),
		ClientId:        item.ClientID,
		SaslMechanism:   kafkaSaslMechanismToPB(item.SASLMechanism),
	}
	if !item.UpdatedAt.IsZero() {
		out.UpdatedAt = timestamppb.New(item.UpdatedAt)
	}
	return out
}

// dataSourcesToPB 领域数据源列表转协议
//
// [EN] Converts a slice of data sources into proto messages.
func dataSourcesToPB(items []coredatasource.DataSource) []*consolepb.DataSource {
	out := make([]*consolepb.DataSource, 0, len(items))
	for _, item := range items {
		out = append(out, dataSourceToPB(item))
	}
	return out
}

// dataSourceFromPB 协议数据源转领域
//
// [EN] Converts a proto data source into the domain struct.
func dataSourceFromPB(req *consolepb.DataSource) coredatasource.DataSource {
	item := coredatasource.DataSource{
		Name: req.GetName(),
	}
	item.Type = dataSourceTypeFromPB(req.GetType())
	item.Driver = sqlDriverFromPB(req.GetDriver())
	item.DSN = req.GetDsn()
	item.MaxOpenConns = int(req.GetMaxOpenConns())
	item.MaxIdleConns = int(req.GetMaxIdleConns())
	item.ConnMaxLifetime = time.Duration(req.GetConnMaxLifetime())
	item.Addr = req.GetAddr()
	item.Username = req.GetUsername()
	item.Password = req.GetPassword()
	item.DB = int(req.GetDb())
	item.TLS = req.GetTls()
	item.Brokers = append([]string(nil), req.GetBrokers()...)
	item.ClientID = req.GetClientId()
	item.SASLMechanism = kafkaSaslMechanismFromPB(req.GetSaslMechanism())
	if req.GetUpdatedAt() != nil {
		item.UpdatedAt = req.GetUpdatedAt().AsTime()
	}
	return item
}

// testResultToPB 试连结果转协议
//
// [EN] Converts a connectivity test result into proto.
func testResultToPB(result coredatasource.DataSourceTestResult) *consolepb.DataSourceTestResult {
	return &consolepb.DataSourceTestResult{
		Ok:        result.OK,
		Message:   result.Message,
		LatencyMs: result.LatencyMs,
	}
}

// queryInputFromPB 查询请求转领域入参
//
// [EN] Converts a SQL query request into the infrastructure input.
func queryInputFromPB(req *consolepb.SqlQueryRequest) database.QueryInput {
	return database.QueryInput{
		SQL:   req.GetSql(),
		Limit: int(req.GetLimit()),
	}
}

// queryResultToPB 查询结果转协议
//
// [EN] Converts a SQL query result into proto.
func queryResultToPB(result database.QueryResult) *consolepb.SqlQueryResult {
	out := &consolepb.SqlQueryResult{
		Columns:      queryColumnsToPB(result.Columns),
		Rows:         stringRowsToPB(result.Rows),
		RowCount:     int32(result.RowCount),
		Truncated:    result.Truncated,
		AffectedRows: float64(result.AffectedRows),
		ElapsedMs:    result.ElapsedMs,
		Statement:    statementKindToPB(result.Statement),
	}
	return out
}

// queryColumnsToPB 结果列转协议
//
// [EN] Converts query columns into proto messages.
func queryColumnsToPB(items []database.Column) []*consolepb.SqlColumn {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.SqlColumn, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.SqlColumn{Name: item.Name, Type: item.Type})
	}
	return out
}

// stringRowsToPB 字符串矩阵转 proto 列表：nil 单元格表示 SQL NULL
//
// [EN] Converts a cell matrix into proto list values; nil cells become null.
func stringRowsToPB(rows [][]*string) []*structpb.ListValue {
	if len(rows) == 0 {
		return nil
	}
	out := make([]*structpb.ListValue, 0, len(rows))
	for _, row := range rows {
		values := make([]*structpb.Value, 0, len(row))
		for _, cell := range row {
			if cell == nil {
				values = append(values, structpb.NewNullValue())
				continue
			}
			values = append(values, structpb.NewStringValue(*cell))
		}
		out = append(out, &structpb.ListValue{Values: values})
	}
	return out
}

// stringRowsFromPB proto 列表转字符串矩阵：null 变 nil，非字符串报错
//
// [EN] Converts proto list values into a cell matrix; null becomes nil and non-strings error.
func stringRowsFromPB(rows []*structpb.ListValue) ([][]*string, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([][]*string, 0, len(rows))
	for _, row := range rows {
		cells := make([]*string, 0, len(row.GetValues()))
		for _, value := range row.GetValues() {
			switch kind := value.GetKind().(type) {
			case *structpb.Value_NullValue:
				cells = append(cells, nil)
			case *structpb.Value_StringValue:
				text := kind.StringValue
				cells = append(cells, &text)
			default:
				return nil, fmt.Errorf("单元格只支持字符串或 null")
			}
		}
		out = append(out, cells)
	}
	return out, nil
}

// schemaToPB 库表结构转协议
//
// [EN] Converts a database schema into proto.
func schemaToPB(schema database.Schema) *consolepb.SqlSchema {
	out := &consolepb.SqlSchema{
		Driver:  sqlDriverToPB(schema.Driver),
		Tables:  tablesToPB(schema.Tables),
		Table:   schema.Table,
		Columns: fieldsToPB(schema.Columns),
	}
	return out
}

// tablesToPB 表清单转协议
//
// [EN] Converts table summaries into proto messages.
func tablesToPB(items []database.Table) []*consolepb.SqlTable {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.SqlTable, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.SqlTable{
			Schema:    item.Schema,
			Name:      item.Name,
			Kind:      tableKindToPB(item.Kind),
			Comment:   item.Comment,
			RowCount:  float64(item.RowCount),
			SizeBytes: float64(item.SizeBytes),
			UpdatedAt: item.UpdatedAt,
		})
	}
	return out
}

// fieldsToPB 字段清单转协议
//
// [EN] Converts table fields into proto messages.
func fieldsToPB(items []database.Field) []*consolepb.SqlField {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.SqlField, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.SqlField{
			Name:     item.Name,
			Type:     item.Type,
			Nullable: item.Nullable,
			Default:  item.Default,
			Key:      fieldKeyToPB(item.Key),
			Extra:    item.Extra,
			Comment:  item.Comment,
		})
	}
	return out
}

// tableInfoToPB 表信息转协议
//
// [EN] Converts table info into proto.
func tableInfoToPB(info database.TableInfo) *consolepb.SqlTableInfo {
	return &consolepb.SqlTableInfo{
		Driver:  sqlDriverToPB(info.Driver),
		Table:   info.Table,
		Comment: info.Comment,
		Columns: fieldsToPB(info.Columns),
		Indexes: indexesToPB(info.Indexes),
		Ddl:     info.DDL,
	}
}

// indexesToPB 索引清单转协议
//
// [EN] Converts table indexes into proto messages.
func indexesToPB(items []database.Index) []*consolepb.SqlIndex {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.SqlIndex, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.SqlIndex{
			Name:    item.Name,
			Columns: append([]string(nil), item.Columns...),
			Unique:  item.Unique,
			Primary: item.Primary,
		})
	}
	return out
}

// erToPB ER 图转协议
//
// [EN] Converts an ER diagram into proto.
func erToPB(diagram database.ERDiagram) *consolepb.ErDiagram {
	out := &consolepb.ErDiagram{
		Driver:    sqlDriverToPB(diagram.Driver),
		Tables:    erTablesToPB(diagram.Tables),
		Relations: erRelationsToPB(diagram.Relations),
		Truncated: diagram.Truncated,
	}
	return out
}

// erTablesToPB ER 表清单转协议
//
// [EN] Converts ER tables into proto messages.
func erTablesToPB(items []database.ERTable) []*consolepb.ErTable {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.ErTable, 0, len(items))
	for _, item := range items {
		columns := make([]*consolepb.ErColumn, 0, len(item.Columns))
		for _, column := range item.Columns {
			columns = append(columns, &consolepb.ErColumn{
				Name:    column.Name,
				Type:    column.Type,
				Primary: column.Primary,
				Foreign: column.Foreign,
			})
		}
		out = append(out, &consolepb.ErTable{Schema: item.Schema, Name: item.Name, Columns: columns})
	}
	return out
}

// erRelationsToPB ER 关系转协议
//
// [EN] Converts ER relations into proto messages.
func erRelationsToPB(items []database.ERRelation) []*consolepb.ErRelation {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.ErRelation, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.ErRelation{
			FromSchema: item.FromSchema,
			FromTable:  item.FromTable,
			FromColumn: item.FromColumn,
			ToSchema:   item.ToSchema,
			ToTable:    item.ToTable,
			ToColumn:   item.ToColumn,
		})
	}
	return out
}

// rowUpdateInputFromPB 行更新请求转领域入参
//
// [EN] Converts a row update request into input.
func rowUpdateInputFromPB(req *consolepb.SqlRowUpdateRequest) (database.RowUpdateInput, error) {
	changes, err := nullableStringMapFromPB(req.GetChanges())
	if err != nil {
		return database.RowUpdateInput{}, err
	}
	return database.RowUpdateInput{
		Table:    req.GetTable(),
		PKColumn: req.GetPkColumn(),
		PKValue:  req.GetPkValue(),
		Changes:  changes,
		DryRun:   req.GetDryRun(),
	}, nil
}

// nullableStringMapFromPB JSON 对象转列值映射：null 变 nil，非字符串报错
//
// [EN] Converts a struct into column values; null becomes nil and non-strings error.
func nullableStringMapFromPB(fields *structpb.Struct) (map[string]*string, error) {
	if fields == nil || len(fields.GetFields()) == 0 {
		return nil, nil
	}
	out := make(map[string]*string, len(fields.GetFields()))
	for column, value := range fields.GetFields() {
		switch kind := value.GetKind().(type) {
		case *structpb.Value_NullValue:
			out[column] = nil
		case *structpb.Value_StringValue:
			text := kind.StringValue
			out[column] = &text
		default:
			return nil, fmt.Errorf("字段 %s 只支持字符串或 null", column)
		}
	}
	return out, nil
}

// rowsInputFromPB 批量插入请求转领域入参
//
// [EN] Converts a batch insert request into input.
func rowsInputFromPB(req *consolepb.SqlRowsInsertRequest) (database.RowsInput, error) {
	rows, err := stringRowsFromPB(req.GetRows())
	if err != nil {
		return database.RowsInput{}, err
	}
	return database.RowsInput{
		Table:   req.GetTable(),
		Columns: append([]string(nil), req.GetColumns()...),
		Rows:    rows,
		DryRun:  req.GetDryRun(),
	}, nil
}

// writeResultToPB 写操作结果转协议
//
// [EN] Converts a SQL write result into proto.
func writeResultToPB(result database.WriteResult) *consolepb.SqlWriteResult {
	return &consolepb.SqlWriteResult{
		Statements:   append([]string(nil), result.Statements...),
		AffectedRows: float64(result.AffectedRows),
		DryRun:       result.DryRun,
	}
}

// redisResultToPB Redis 命令结果转协议
//
// [EN] Converts a Redis command result into proto.
func redisResultToPB(result redis.Result) *consolepb.RedisResult {
	return &consolepb.RedisResult{
		Command:   result.Command,
		Type:      redisValueTypeToPB(result.Type),
		Value:     anyToValue(result.Value),
		ElapsedMs: result.ElapsedMs,
	}
}

// sqlAssistInputFromPB 生成请求转领域入参
//
// [EN] Converts a SQL assist request into input.
func sqlAssistInputFromPB(req *consolepb.SqlAssistRequest) assistant.SQLAssistInput {
	return assistant.SQLAssistInput{
		Question:   req.GetQuestion(),
		Dialect:    req.GetDialect(),
		Tables:     append([]string(nil), req.GetTables()...),
		CurrentSQL: req.GetCurrentSql(),
		Mode:       sqlAssistModeFromPB(req.GetMode()),
		Skill:      req.GetSkill(),
		SessionID:  req.GetSessionId(),
	}
}

// sqlAssistResultToPB 生成结果转协议
//
// [EN] Converts a SQL assist result into proto.
func sqlAssistResultToPB(result assistant.SQLAssistResult) *consolepb.SqlAssistResponse {
	return &consolepb.SqlAssistResponse{
		Sql:         result.SQL,
		Explanation: result.Explanation,
		Mode:        sqlAssistModeToPB(result.Mode),
		SessionId:   result.SessionID,
	}
}

// kafkaTopicsToPB Kafka topic 列表转协议
//
// [EN] Converts Kafka topics into proto messages.
func kafkaTopicsToPB(items []kafka.Topic) []*consolepb.KafkaTopic {
	out := make([]*consolepb.KafkaTopic, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.KafkaTopic{Name: item.Name, Partitions: int32(item.Partitions)})
	}
	return out
}

// kafkaMessagesToPB Kafka 消息列表转协议
//
// [EN] Converts Kafka messages into proto messages.
func kafkaMessagesToPB(items []kafka.Message) []*consolepb.KafkaMessage {
	out := make([]*consolepb.KafkaMessage, 0, len(items))
	for _, item := range items {
		out = append(out, &consolepb.KafkaMessage{
			Topic:     item.Topic,
			Partition: item.Partition,
			Offset:    float64(item.Offset),
			Key:       item.Key,
			Value:     item.Value,
			Timestamp: item.Timestamp,
		})
	}
	return out
}

// dataSourceTypeToPB 数据源类型字面量转枚举
//
// [EN] Maps the data source type literal onto its proto enum.
func dataSourceTypeToPB(itemType string) consolepb.DataSourceType {
	switch itemType {
	case "sql":
		return consolepb.DataSourceType_DATA_SOURCE_TYPE_SQL
	case "redis":
		return consolepb.DataSourceType_DATA_SOURCE_TYPE_REDIS
	case "kafka":
		return consolepb.DataSourceType_DATA_SOURCE_TYPE_KAFKA
	default:
		return consolepb.DataSourceType_DATA_SOURCE_TYPE_UNSPECIFIED
	}
}

// dataSourceTypeFromPB 数据源类型枚举转字面量
//
// [EN] Maps the proto data source type enum back to its literal.
func dataSourceTypeFromPB(itemType consolepb.DataSourceType) string {
	switch itemType {
	case consolepb.DataSourceType_DATA_SOURCE_TYPE_SQL:
		return "sql"
	case consolepb.DataSourceType_DATA_SOURCE_TYPE_REDIS:
		return "redis"
	case consolepb.DataSourceType_DATA_SOURCE_TYPE_KAFKA:
		return "kafka"
	default:
		return ""
	}
}

// sqlDriverToPB SQL 驱动字面量转枚举
//
// [EN] Maps the SQL driver literal onto its proto enum.
func sqlDriverToPB(driver string) consolepb.SqlDriver {
	switch driver {
	case "mysql":
		return consolepb.SqlDriver_SQL_DRIVER_MYSQL
	case "postgres", "postgresql":
		return consolepb.SqlDriver_SQL_DRIVER_POSTGRES
	default:
		return consolepb.SqlDriver_SQL_DRIVER_UNSPECIFIED
	}
}

// sqlDriverFromPB SQL 驱动枚举转字面量
//
// [EN] Maps the proto SQL driver enum back to its literal.
func sqlDriverFromPB(driver consolepb.SqlDriver) string {
	switch driver {
	case consolepb.SqlDriver_SQL_DRIVER_MYSQL:
		return "mysql"
	case consolepb.SqlDriver_SQL_DRIVER_POSTGRES:
		return "postgres"
	default:
		return ""
	}
}

// kafkaSaslMechanismToPB SASL 机制字面量转枚举
//
// [EN] Maps the Kafka SASL literal onto its proto enum.
func kafkaSaslMechanismToPB(mechanism string) consolepb.KafkaSaslMechanism {
	if mechanism == "plain" {
		return consolepb.KafkaSaslMechanism_KAFKA_SASL_MECHANISM_PLAIN
	}
	return consolepb.KafkaSaslMechanism_KAFKA_SASL_MECHANISM_UNSPECIFIED
}

// kafkaSaslMechanismFromPB SASL 机制枚举转字面量
//
// [EN] Maps the proto Kafka SASL enum back to its literal.
func kafkaSaslMechanismFromPB(mechanism consolepb.KafkaSaslMechanism) string {
	if mechanism == consolepb.KafkaSaslMechanism_KAFKA_SASL_MECHANISM_PLAIN {
		return "plain"
	}
	return ""
}

// statementKindToPB 语句类型字面量转枚举
//
// [EN] Maps the statement kind literal onto its proto enum.
func statementKindToPB(kind string) consolepb.SqlStatementKind {
	switch kind {
	case "query":
		return consolepb.SqlStatementKind_SQL_STATEMENT_KIND_QUERY
	case "exec":
		return consolepb.SqlStatementKind_SQL_STATEMENT_KIND_EXEC
	default:
		return consolepb.SqlStatementKind_SQL_STATEMENT_KIND_UNSPECIFIED
	}
}

// tableKindToPB 表类型字面量转枚举
//
// [EN] Maps the table kind literal onto its proto enum.
func tableKindToPB(kind string) consolepb.SqlTableKind {
	switch kind {
	case "table":
		return consolepb.SqlTableKind_SQL_TABLE_KIND_TABLE
	case "view":
		return consolepb.SqlTableKind_SQL_TABLE_KIND_VIEW
	default:
		return consolepb.SqlTableKind_SQL_TABLE_KIND_UNSPECIFIED
	}
}

// fieldKeyToPB 字段键类型字面量转枚举
//
// [EN] Maps the field key literal onto its proto enum.
func fieldKeyToPB(key string) consolepb.SqlFieldKey {
	switch key {
	case "PK", "PRI":
		return consolepb.SqlFieldKey_SQL_FIELD_KEY_PRIMARY
	case "UNI":
		return consolepb.SqlFieldKey_SQL_FIELD_KEY_UNIQUE
	case "MUL":
		return consolepb.SqlFieldKey_SQL_FIELD_KEY_INDEX
	default:
		return consolepb.SqlFieldKey_SQL_FIELD_KEY_UNSPECIFIED
	}
}

// redisValueTypeToPB Redis 值类型字面量转枚举
//
// [EN] Maps the Redis value type literal onto its proto enum.
func redisValueTypeToPB(valueType string) consolepb.RedisValueType {
	switch valueType {
	case "string":
		return consolepb.RedisValueType_REDIS_VALUE_TYPE_STRING
	case "array":
		return consolepb.RedisValueType_REDIS_VALUE_TYPE_ARRAY
	case "map":
		return consolepb.RedisValueType_REDIS_VALUE_TYPE_MAP
	case "number":
		return consolepb.RedisValueType_REDIS_VALUE_TYPE_NUMBER
	case "bool":
		return consolepb.RedisValueType_REDIS_VALUE_TYPE_BOOL
	case "nil":
		return consolepb.RedisValueType_REDIS_VALUE_TYPE_NIL
	default:
		return consolepb.RedisValueType_REDIS_VALUE_TYPE_UNSPECIFIED
	}
}

// sqlAssistModeToPB 助手模式字面量转枚举
//
// [EN] Maps the SQL assist mode literal onto its proto enum.
func sqlAssistModeToPB(mode string) consolepb.SqlAssistMode {
	switch mode {
	case "generate":
		return consolepb.SqlAssistMode_SQL_ASSIST_MODE_GENERATE
	case "explain":
		return consolepb.SqlAssistMode_SQL_ASSIST_MODE_EXPLAIN
	case "optimize":
		return consolepb.SqlAssistMode_SQL_ASSIST_MODE_OPTIMIZE
	default:
		return consolepb.SqlAssistMode_SQL_ASSIST_MODE_UNSPECIFIED
	}
}

// sqlAssistModeFromPB 助手模式枚举转字面量
//
// [EN] Maps the proto SQL assist mode enum back to its literal.
func sqlAssistModeFromPB(mode consolepb.SqlAssistMode) string {
	switch mode {
	case consolepb.SqlAssistMode_SQL_ASSIST_MODE_GENERATE:
		return "generate"
	case consolepb.SqlAssistMode_SQL_ASSIST_MODE_EXPLAIN:
		return "explain"
	case consolepb.SqlAssistMode_SQL_ASSIST_MODE_OPTIMIZE:
		return "optimize"
	default:
		return ""
	}
}

// anyToValue 任意 JSON 值转 proto Value；转换失败退化为字符串
//
// [EN] Converts a JSON-compatible value into a proto Value, falling back to a string.
func anyToValue(value any) *structpb.Value {
	if value == nil {
		return nil
	}
	pbValue, err := structpb.NewValue(value)
	if err != nil {
		return structpb.NewStringValue(fmt.Sprint(value))
	}
	return pbValue
}
