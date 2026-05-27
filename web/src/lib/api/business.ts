/**
 * business 域生成客户端出口
 *
 * 类型、模型与 API 方法全部来自 pb/business.proto 经 openapi-generator-ts-cli 生成的 generated/business。
 * [EN] Entry for the generated business client: types, models and API classes all come from the
 * [EN] kamalyes openapi-generator-ts-cli output.
 */
import {
  ApiDefServiceApi,
  AuthServiceApi,
  CaseServiceApi,
  DataSourceServiceApi,
  EgressServiceApi,
  FlowServiceApi,
  GraphServiceApi,
  ImportServiceApi,
  PlanServiceApi,
  RecordServiceApi,
  RegressionServiceApi,
  ReportServiceApi,
  RequirementServiceApi,
  ResilienceServiceApi,
  UpdateServiceApi,
} from './generated/business'
import { httpInstance } from './transport'

export * from './generated/business'

export const apiDefService = new ApiDefServiceApi(undefined, httpInstance)
export const authService = new AuthServiceApi(undefined, httpInstance)
export const caseService = new CaseServiceApi(undefined, httpInstance)
export const dataSourceService = new DataSourceServiceApi(undefined, httpInstance)
export const egressService = new EgressServiceApi(undefined, httpInstance)
export const flowService = new FlowServiceApi(undefined, httpInstance)
export const graphService = new GraphServiceApi(undefined, httpInstance)
export const importService = new ImportServiceApi(undefined, httpInstance)
export const planService = new PlanServiceApi(undefined, httpInstance)
export const recordService = new RecordServiceApi(undefined, httpInstance)
export const regressionService = new RegressionServiceApi(undefined, httpInstance)
export const reportService = new ReportServiceApi(undefined, httpInstance)
export const requirementService = new RequirementServiceApi(undefined, httpInstance)
export const resilienceService = new ResilienceServiceApi(undefined, httpInstance)
export const updateService = new UpdateServiceApi(undefined, httpInstance)
