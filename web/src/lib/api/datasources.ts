import {
  dataSourceService,
  type DataSourceServiceSqlAssistBody,
  type DataSourceServiceSqlQueryBody,
  type DataSourceServiceSqlRowsInsertBody,
  type DataSourceServiceSqlRowUpdateBody,
  type V1DataSource,
  type V1ErDiagram,
  type V1ListDataSourcesResponse,
  type V1RedisResult,
  type V1SqlAssistResponse,
  type V1SqlQueryResult,
  type V1SqlSchema,
  type V1SqlTableInfo,
} from './business'
import type * as T from './types'
import {
  fromWire,
  toWire,
  WIRE_DATA_SOURCE_TYPE,
  WIRE_KAFKA_SASL_MECHANISM,
  WIRE_REDIS_VALUE_TYPE,
  WIRE_SQL_ASSIST_MODE,
  WIRE_SQL_DRIVER,
  WIRE_SQL_FIELD_KEY,
  WIRE_SQL_STATEMENT_KIND,
  WIRE_SQL_TABLE_KIND,
} from './wire'

function dataSourceToWire(item: T.DataSource): V1DataSource {
  return {
    ...item,
    type: toWire(WIRE_DATA_SOURCE_TYPE, item.type) as V1DataSource['type'],
    driver: toWire(WIRE_SQL_DRIVER, item.driver) as V1DataSource['driver'],
    sasl_mechanism: toWire(WIRE_KAFKA_SASL_MECHANISM, item.sasl_mechanism) as V1DataSource['sasl_mechanism'],
  }
}

function dataSourceFromWire(item: V1DataSource): T.DataSource {
  return {
    ...item,
    type: fromWire(WIRE_DATA_SOURCE_TYPE, item.type) ?? item.type,
    driver: fromWire(WIRE_SQL_DRIVER, item.driver),
    sasl_mechanism: fromWire(WIRE_KAFKA_SASL_MECHANISM, item.sasl_mechanism),
  } as T.DataSource
}

function mapSqlSchema(schema: V1SqlSchema): T.SQLSchema {
  return {
    ...schema,
    driver: fromWire(WIRE_SQL_DRIVER, schema.driver) ?? schema.driver,
    tables: schema.tables?.map(t => ({
      ...t,
      kind: fromWire(WIRE_SQL_TABLE_KIND, t.kind) ?? t.kind,
    })),
    columns: schema.columns?.map(c => ({ ...c, key: fromWire(WIRE_SQL_FIELD_KEY, c.key) })),
  } as T.SQLSchema
}

function mapSqlTable(info: V1SqlTableInfo): T.SQLTableInfo {
  return {
    ...info,
    driver: fromWire(WIRE_SQL_DRIVER, info.driver) ?? info.driver,
    columns: info.columns?.map(c => ({ ...c, key: fromWire(WIRE_SQL_FIELD_KEY, c.key) })),
  } as T.SQLTableInfo
}

export const dataSourceApi = {
  listDataSources: () =>
    dataSourceService.listDataSources().then(
      (res: V1ListDataSourcesResponse) =>
        ({ ...res, items: res.items?.map(dataSourceFromWire) }) as T.DataSourceListResponse,
    ),

  saveDataSource: (item: T.DataSource) =>
    dataSourceService.upsertDataSource({ body: dataSourceToWire(item) }).then(dataSourceFromWire),

  deleteDataSource: (name: string) => dataSourceService.deleteDataSource({ name }),

  testDataSource: (item: T.DataSource) =>
    dataSourceService.testDataSource({ body: dataSourceToWire(item) }) as Promise<T.DataSourceTestResult>,

  sqlQuery: (name: string, sql: string, limit = 200) =>
    dataSourceService
      .sqlQuery({ name, body: { sql, limit } as DataSourceServiceSqlQueryBody })
      .then((res: V1SqlQueryResult) => ({
        ...res,
        rows: res.rows as (string | null)[][] | null,
        statement: fromWire(WIRE_SQL_STATEMENT_KIND, res.statement) ?? res.statement,
      })) as Promise<T.SQLQueryResult>,

  sqlSchema: (name: string, table = '') =>
    dataSourceService.getSqlSchema({ name, table: table || undefined }).then(mapSqlSchema),

  sqlAssist: (name: string, input: Omit<DataSourceServiceSqlAssistBody, 'mode'> & { mode?: string }) =>
    dataSourceService
      .sqlAssist({
        name,
        body: { ...input, mode: toWire(WIRE_SQL_ASSIST_MODE, input.mode) } as DataSourceServiceSqlAssistBody,
      })
      .then((res: V1SqlAssistResponse) => ({
        ...res,
        mode: fromWire(WIRE_SQL_ASSIST_MODE, res.mode) ?? res.mode,
      })) as Promise<T.SQLAssistResult>,

  sqlTable: (name: string, table: string) =>
    dataSourceService.getSqlTable({ name, table }).then(mapSqlTable),

  sqlER: (name: string) =>
    dataSourceService.sqlEr({ name }).then((res: V1ErDiagram) => ({
      ...res,
      driver: fromWire(WIRE_SQL_DRIVER, res.driver) ?? res.driver,
      relations: res.relations?.map(relation => ({
        ...relation,
        from_table: relation.from_table ?? '',
        from_column: relation.from_column ?? '',
        to_table: relation.to_table ?? '',
        to_column: relation.to_column ?? '',
      })),
    })) as Promise<T.ERDiagram>,

  sqlUpdateRow: (name: string, input: Omit<DataSourceServiceSqlRowUpdateBody, 'changes'> & { changes: Record<string, string | null> }) =>
    dataSourceService.sqlRowUpdate({
      name,
      body: input as unknown as DataSourceServiceSqlRowUpdateBody,
    }) as Promise<T.SQLWriteResult>,

  sqlInsertRows: (name: string, input: Omit<DataSourceServiceSqlRowsInsertBody, 'rows'> & { rows: (string | null)[][] }) =>
    dataSourceService.sqlRowsInsert({
      name,
      body: input as unknown as DataSourceServiceSqlRowsInsertBody,
    }) as Promise<T.SQLWriteResult>,

  redisCommand: (name: string, command: string) =>
    dataSourceService.redisCommand({ name, body: { command } }).then((res: V1RedisResult) => ({
      ...res,
      type: fromWire(WIRE_REDIS_VALUE_TYPE, res.type) ?? res.type,
    })) as Promise<T.RedisCommandResult>,

  kafkaTopics: (name: string) =>
    dataSourceService.kafkaTopics({ name }) as unknown as Promise<{ topics: T.KafkaTopic[] | null }>,
  kafkaMessages: (name: string, topic: string, limit = 20) =>
    dataSourceService.kafkaMessages({
      name,
      body: { topic, limit },
    }) as unknown as Promise<{ messages: T.KafkaMessage[] | null }>,
}

export type {
  DataSource,
  DataSourceListResponse,
  DataSourceTestResult,
  SQLColumn,
  SQLQueryResult,
  SQLTable,
  SQLField,
  SQLIndex,
  SQLTableInfo,
  SQLWriteResult,
  SQLSchema,
  SQLAssistResult,
  RedisCommandResult,
  KafkaTopic,
  KafkaMessage,
  ERColumn,
  ERTable,
  ERRelation,
  ERDiagram,
} from './types'
