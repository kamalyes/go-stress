export { ApiError, errorText } from './transport'

export * from './assistant'
export { assistantApi, streamAssistant, resumeAssistantStream } from './assistant'
export * from './extensions'
export { extensionsApi } from './extensions'

export * from './system'
export { folderApi } from './folders'
export { secretApi } from './secrets'
export { environmentApi } from './environments'
export type { EnvironmentSetting, EnvironmentListResponse, EnvironmentInput } from './environments'
export { notifyApi } from './notify'
export { planApi } from './plans'
export { apiDefApi } from './api-defs'
export { caseApi } from './cases'
export { flowApi } from './flows'
export type {
  Flow,
  FlowCompileRequest,
  FlowCompileResponse,
  FlowDebugNodeRequest,
  FlowDebugNodeResponse,
  FlowGetResponse,
  FlowSaveResponse,
  FlowValidateRequest,
  FlowValidateResponse,
} from './flows'
export { dataSourceApi } from './datasources'
export { importApi } from './imports'
export type { FunctionDebugInput, FunctionDebugResult } from './imports'
export { recordApi } from './records'

export type { Folder, FolderListResponse, FolderInput, SecretMeta, SecretListResponse, Slave, ConsoleSlave } from './client'
export type { NotifyChannel, NotifyDelivery, NotifyKind, NotifyOn, NotifySettings } from './notify'
export type { Plan, PlanInput, PlanStage, PlanTrigger, PlanRunBrief, PlanListResponse, PlanDetailResponse } from './plans'
export type {
  APIDefInput,
  APIDefinition,
  DefReference,
  VerifyRule,
  APIDefAuth,
  APIDefKV,
  APIDefListResponse,
} from './api-defs'
export type {
  CaseItem,
  CaseListResponse,
  CaseDetailResponse,
  CaseValidation,
  CasePreview,
  CasePreviewAPI,
  CasePreviewVerify,
  CasePreviewExtractor,
  CasePreviewProcessors,
  CasePreviewProcessor,
  CaseStepInput,
  ScenarioStepInput,
  CaseRevision,
  CaseBatchResult,
  CaseImportResult,
  CaseRunRecord,
  CaseRunSummary,
  CaseReference,
  CaseSnapshot,
  CaseSnapshotChange,
  CaseSnapshotFile,
  CaseSnapshotListResponse,
  CaseDebugInput,
  CaseDebugResult,
  CaseDebugSaveInput,
  CaseCommitInput,
  CaseAssertionResult,
  CaseExtractorResult,
  SwaggerSchedule,
  SwaggerImportResult,
  DataSource,
  DataSourceType,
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
  SQLAssistInput,
  SQLAssistResult,
  SQLRowUpdateInput,
  SQLRowsInput,
  RedisCommandResult,
  KafkaTopic,
  KafkaMessage,
  ERColumn,
  ERTable,
  ERRelation,
  ERDiagram,
  FunctionDoc,
  FunctionCatalogResponse,
  HARStep,
  HAROccurrence,
  HAROccurrenceChoice,
  HARVariableCandidate,
  HARVariableChoice,
  HARValueSource,
  HARAnalysis,
  HARBuildResult,
  JMXDrop,
  JMXImportResult,
  GRPCProbeInput,
  GRPCProbeResult,
  GRPCProbeService,
  GRPCProbeMethod,
  SwaggerAnalysis,
  SwaggerOperationInfo,
  SwaggerParamInfo,
  SwaggerBuildInput,
  SwaggerBuildResult,
  PostmanAnalysis,
  PostmanRequestInfo,
  PostmanParamInfo,
  PostmanBodyMode,
  PostmanBuildInput,
  PostmanBuildResult,
  PostmanImportResult,
  ExportSpecInput,
  ExportSpecResult,
  RecordEntryView,
  RecordEntryDetail,
  RecordStatus,
} from './types'

import { assistantApi } from './assistant'
import { extensionsApi } from './extensions'
import { systemApi } from './system'
import { folderApi } from './folders'
import { secretApi } from './secrets'
import { environmentApi } from './environments'
import { notifyApi } from './notify'
import { planApi } from './plans'
import { apiDefApi } from './api-defs'
import { caseApi } from './cases'
import { flowApi } from './flows'
import { dataSourceApi } from './datasources'
import { importApi } from './imports'
import { recordApi } from './records'

export const api = {
  ...systemApi,
  ...folderApi,
  ...secretApi,
  ...environmentApi,
  ...notifyApi,
  ...planApi,
  ...apiDefApi,
  ...caseApi,
  ...flowApi,
  ...dataSourceApi,
  ...importApi,
  ...recordApi,
  ...assistantApi,
  ...extensionsApi,
}
