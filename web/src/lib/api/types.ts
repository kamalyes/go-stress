import type {
  StressV1RecordEntry,
  StressV1RecordStatus,
  V1ApiDefAuth,
  V1ApiDefKV,
  V1ApiDefReference,
  V1ApiDefVerify,
  V1ApiDefinition,
  V1CaseBatchResult,
  V1CaseDebugAssertion,
  V1CaseDebugExtractor,
  V1CaseDebugResult,
  V1CaseItem,
  V1CasePreview,
  V1CasePreviewAPI,
  V1CasePreviewExtractor,
  V1CasePreviewProcessor,
  V1CasePreviewProcessors,
  V1CasePreviewVerify,
  V1CaseReference,
  V1CaseRevision,
  V1CaseRunRecord,
  V1CaseRunSummary,
  V1CaseScenarioStep,
  V1CaseSnapshot,
  V1CaseSnapshotChange,
  V1CaseSnapshotFile,
  V1CaseStepInput,
  V1CaseValidation,
  V1DataSource,
  V1DataSourceTestResult,
  V1ErColumn,
  V1ErDiagram,
  V1ErRelation,
  V1ErTable,
  V1FunctionCatalogResponse,
  V1FunctionDoc,
  V1GetCaseResponse,
  V1GetPlanResponse,
  V1GrpcMethodInfo,
  V1GrpcProbeResponse,
  V1GrpcServiceInfo,
  V1HarAnalyzeResponse,
  V1HarBuildResponse,
  V1HarOccurrence,
  V1HarOccurrenceChoice,
  V1HarStep,
  V1HarVariableCandidate,
  V1HarVariableChoice,
  V1ExportSpecResponse,
  V1ImportCasesResult,
  V1JmeterDrop,
  V1JmeterImportResponse,
  V1KafkaMessage,
  V1KafkaTopic,
  V1ListCaseSnapshotsResponse,
  V1ListCasesResponse,
  V1ListDataSourcesResponse,
  V1ListPlansResponse,
  V1Plan,
  V1PlanRunBrief,
  V1PostmanAnalysis,
  V1PostmanBuildResponse,
  V1PostmanImportResponse,
  V1PostmanParamInfo,
  V1PostmanRequestInfo,
  V1PlanStage,
  V1PlanTrigger,
  V1RecordEntryView,
  V1RedisResult,
  V1SqlAssistResponse,
  V1SqlColumn,
  V1SqlField,
  V1SqlIndex,
  V1SqlQueryResult,
  V1SqlSchema,
  V1SqlTable,
  V1SqlTableInfo,
  V1SqlWriteResult,
  V1SwaggerAnalysis,
  V1SwaggerBuildResponse,
  V1SwaggerImportResponse,
  V1SwaggerOperation,
  V1SwaggerParamInfo,
  V1SwaggerSchedule,
} from './generated/business'

export type Full<T> = T extends Array<infer U>
  ? Array<Full<U>>
  : T extends object
    ? { [K in keyof T]-?: Full<Exclude<T[K], undefined>> }
    : T

export type CaseItem = Full<V1CaseItem>
export type CaseListResponse = Full<Omit<V1ListCasesResponse, 'cases'>> & { cases: CaseItem[] | null }
export type CaseDetailResponse = Full<Omit<V1GetCaseResponse, 'case'>> & { case: CaseItem }
export type CaseValidation = Full<Omit<V1CaseValidation, 'missing_env' | 'provided_env'>> & {
  missing_env: string[] | null
  provided_env: string[] | null
}
export type CasePreviewVerify = Full<Omit<V1CasePreviewVerify, 'type'> & { type?: string }>
export type CasePreviewExtractor = Full<V1CasePreviewExtractor>
export type CasePreviewProcessor = Full<V1CasePreviewProcessor>
export type CasePreviewProcessors = Full<V1CasePreviewProcessors>
export type CasePreviewAPI = Full<
  Omit<V1CasePreviewAPI, 'headers' | 'depends_on' | 'verify' | 'extractors' | 'processors'> & {
    headers: Record<string, string> | null
    depends_on: string[] | null
    verify: CasePreviewVerify[] | null
    extractors: CasePreviewExtractor[] | null
    processors: CasePreviewProcessors | null
  }
>
export type CasePreview = Full<
  Omit<
    V1CasePreview,
    'validation' | 'apis' | 'thresholds' | 'variables' | 'connections' | 'environments'
  > & {
    validation: CaseValidation
    apis: CasePreviewAPI[] | null
    thresholds: Record<string, string[]> | null
    variables: string[] | null
    connections: string[] | null
    environments: string[] | null
  }
>
export type CaseStepInput = Omit<V1CaseStepInput, 'kind'> & { kind: 'def' | 'case' | 'manual' }
export type ScenarioStepInput = Full<V1CaseScenarioStep>
export type CaseRevision = Full<V1CaseRevision>
export type CaseBatchResult = Full<
  Omit<V1CaseBatchResult, 'deleted' | 'moved' | 'failed'> & {
    deleted: string[] | null
    moved: string[] | null
    failed: Record<string, string> | null
  }
>
export type CaseImportResult = Full<
  Omit<V1ImportCasesResult, 'cases' | 'skipped'> & {
    cases: CaseItem[] | null
    skipped: Array<{ file: string; reason: string }> | null
  }
>
export type CaseRunSummary = Full<V1CaseRunSummary>
export type CaseRunRecord = Full<Omit<V1CaseRunRecord, 'summary'> & { summary: CaseRunSummary | null }>
export type CaseReference = Full<V1CaseReference>
export type CaseSnapshotFile = Full<V1CaseSnapshotFile>
export type CaseSnapshot = Full<Omit<V1CaseSnapshot, 'files'> & { files: CaseSnapshotFile[] | null }>
export type CaseSnapshotChange = Full<V1CaseSnapshotChange>
export type CaseSnapshotListResponse = Full<
  Omit<V1ListCaseSnapshotsResponse, 'snapshots'> & { snapshots: CaseSnapshot[] | null }
>
export type CaseAssertionResult = Full<V1CaseDebugAssertion>
export type CaseExtractorResult = Full<V1CaseDebugExtractor>
export type CaseDebugResult = Full<
  Omit<
    V1CaseDebugResult,
    'headers' | 'request_headers' | 'assertions' | 'extractors' | 'variables'
  > & {
    headers: Record<string, string> | null
    request_headers: Record<string, string> | null
    assertions: CaseAssertionResult[] | null
    extractors: CaseExtractorResult[] | null
    variables: Record<string, string> | null
  }
>
export type SwaggerSchedule = Full<V1SwaggerSchedule>
export type SwaggerImportResult = Full<
  Omit<V1SwaggerImportResponse, 'skipped' | 'schedule'> & {
    skipped: string[] | null
    schedule: SwaggerSchedule | null
  }
>

export type APIDefKV = Full<V1ApiDefKV>
export type APIDefAuth = V1ApiDefAuth
export type APIDefVerify = Full<Omit<V1ApiDefVerify, 'type'> & { type?: string }>
export type APIDefinition = Full<
  Omit<
    V1ApiDefinition,
    'status' | 'body_type' | 'auth_type' | 'protocol' | 'verify' | 'extractors' | 'auth'
  > & {
    status?: string
    body_type?: string
    auth_type?: string
    protocol?: string
    auth?: APIDefAuth | null
    verify?: APIDefVerify[] | null
    extractors?: unknown[] | null
  }
>
export type DefReference = Full<V1ApiDefReference>
export type VerifyRule = Omit<V1ApiDefVerify, 'type' | 'expect'> & {
  type: string
  expect?: unknown
}

export type PlanTrigger = Omit<V1PlanTrigger, 'mode'> & { mode?: 'manual' | 'interval' | 'cron' | string }
export type PlanStage = Omit<V1PlanStage, 'name' | 'cases'> & { name: string; cases: string[] }
export type Plan = Full<Omit<V1Plan, 'trigger' | 'stages' | 'last_run_ids'> & {
  trigger: PlanTrigger
  stages: PlanStage[] | null
  last_run_ids: string[] | null
}>
export type PlanRunBrief = Full<Omit<V1PlanRunBrief, 'state'> & { state?: import('./client').TaskState }>
export type PlanListResponse = Full<Omit<V1ListPlansResponse, 'plans'> & { plans: Plan[] | null }>
export type PlanDetailResponse = Full<Omit<V1GetPlanResponse, 'plan' | 'runs'> & {
  plan: Plan
  runs: PlanRunBrief[] | null
}>

export type DataSourceType = 'sql' | 'redis' | 'kafka'
export type DataSource = Omit<V1DataSource, 'type' | 'driver' | 'sasl_mechanism' | 'brokers' | 'name'> & {
  name: string
  type: DataSourceType
  driver?: string
  sasl_mechanism?: string
  brokers?: string[]
}
export type DataSourceListResponse = Full<
  Omit<V1ListDataSourcesResponse, 'items'> & { items: DataSource[] | null }
>
export type DataSourceTestResult = Full<V1DataSourceTestResult>
export type SQLColumn = Full<V1SqlColumn>
export type SQLQueryResult = Full<Omit<V1SqlQueryResult, 'columns' | 'rows' | 'statement'> & {
  columns: SQLColumn[] | null
  rows: (string | null)[][] | null
  statement: string
}>
export type SQLTable = Full<Omit<V1SqlTable, 'kind'> & { kind?: string }>
export type SQLField = Full<Omit<V1SqlField, 'key'> & { key?: string }>
export type SQLIndex = Full<V1SqlIndex>
export type SQLTableInfo = Full<Omit<V1SqlTableInfo, 'columns' | 'indexes' | 'driver'> & {
  driver: string
  columns: SQLField[] | null
  indexes: SQLIndex[] | null
}>
export type SQLWriteResult = Full<Omit<V1SqlWriteResult, 'statements'> & { statements: string[] | null }>
export type SQLSchema = Full<Omit<V1SqlSchema, 'tables' | 'columns' | 'driver'> & {
  driver: string
  tables: SQLTable[] | null
  columns: SQLField[] | null
}>
export type SQLAssistResult = Full<Omit<V1SqlAssistResponse, 'mode'> & { mode?: string }>
export type RedisCommandResult = Full<Omit<V1RedisResult, 'type'> & { type?: string }>
export type KafkaTopic = Full<V1KafkaTopic>
export type KafkaMessage = Full<V1KafkaMessage>
export type ERColumn = Full<V1ErColumn>
export type ERTable = Full<Omit<V1ErTable, 'columns'> & { columns: ERColumn[] | null }>
export type ERRelation = Full<V1ErRelation>
export type ERDiagram = Full<
  Omit<V1ErDiagram, 'tables' | 'relations' | 'driver'> & {
    driver: string
    tables: ERTable[] | null
    relations: ERRelation[] | null
  }
>

export type FunctionDoc = Full<Omit<V1FunctionDoc, 'scope'> & { scope?: string }>
export type FunctionCatalogResponse = Full<
  Omit<V1FunctionCatalogResponse, 'functions' | 'groups'> & {
    functions: FunctionDoc[] | null
    groups: string[] | null
  }
>
export type HARStep = Full<V1HarStep>
export type HAROccurrenceLocation = 'url' | 'header' | 'body'
export type HAROccurrence = Full<Omit<V1HarOccurrence, 'location'> & { location?: HAROccurrenceLocation }>
export type HAROccurrenceChoice = Omit<V1HarOccurrenceChoice, 'location'> & { location?: HAROccurrenceLocation }
export type HARValueSource = 'jsonpath' | 'header' | 'boundary'
export type HARVariableCandidate = Full<
  Omit<V1HarVariableCandidate, 'source' | 'occurrences'> & {
    source?: HARValueSource
    occurrences: HAROccurrence[]
  }
>
export type HARVariableChoice = Omit<V1HarVariableChoice, 'source' | 'occurrences'> & {
  source?: HARValueSource
  occurrences?: HAROccurrenceChoice[]
}
export type HARAnalysis = Full<
  Omit<V1HarAnalyzeResponse, 'steps' | 'variables'> & {
    steps: HARStep[]
    variables: HARVariableCandidate[]
  }
>
export type HARBuildResult = Full<V1HarBuildResponse>
export type JMXDrop = Full<Omit<V1JmeterDrop, 'severity'> & { severity?: 'INFO' | 'WARN' | 'FATAL' }>
export type JMXImportResult = Full<
  Omit<V1JmeterImportResponse, 'mapped' | 'drops'> & { mapped: string[] | null; drops: JMXDrop[] | null }
>
export type GRPCProbeMethod = Full<V1GrpcMethodInfo>
export type GRPCProbeService = Full<Omit<V1GrpcServiceInfo, 'methods'> & { methods: GRPCProbeMethod[] }>
export type GRPCProbeResult = Full<
  Omit<V1GrpcProbeResponse, 'services'> & { services: GRPCProbeService[] }
>
export type SwaggerParamInfo = Full<Omit<V1SwaggerParamInfo, 'in'> & { in?: string }>
export type SwaggerOperationInfo = Full<
  Omit<V1SwaggerOperation, 'parameters' | 'tags'> & {
    parameters: SwaggerParamInfo[] | null
    tags: string[] | null
  }
>
export type SwaggerAnalysis = Full<
  Omit<V1SwaggerAnalysis, 'operations' | 'variables'> & {
    operations: SwaggerOperationInfo[] | null
    variables: Record<string, unknown> | null
  }
>
export type SwaggerBuildResult = Full<V1SwaggerBuildResponse>
export type SwaggerBuildInput = {
  source: string
  base_url?: string
  order: number[]
  variables?: Record<string, unknown>
}
export type PostmanBodyMode = 'none' | 'raw' | 'urlencoded' | 'formdata' | 'graphql' | 'file' | ''
export type PostmanParamInfo = Full<Omit<V1PostmanParamInfo, 'in'> & { in?: string }>
export type PostmanRequestInfo = Full<
  Omit<V1PostmanRequestInfo, 'body_mode' | 'headers' | 'query'> & {
    body_mode?: PostmanBodyMode
    headers?: PostmanParamInfo[] | null
    query?: PostmanParamInfo[] | null
  }
>
export type PostmanAnalysis = Full<
  Omit<V1PostmanAnalysis, 'requests' | 'variables'> & {
    requests?: PostmanRequestInfo[] | null
    variables?: Record<string, unknown> | null
  }
>
export type PostmanBuildResult = Full<V1PostmanBuildResponse>
export type PostmanBuildInput = {
  source: string
  base_url?: string
  order: number[]
  variables?: Record<string, unknown>
  filter?: string
}
export type PostmanImportResult = Full<V1PostmanImportResponse>
export type ExportSpecInput = {
  case_id?: string
  definition_ids?: string[]
  title?: string
  version?: string
  base_url?: string
  format?: string
}
export type ExportSpecResult = Full<V1ExportSpecResponse>

export type RecordEntryView = Full<V1RecordEntryView>
export type RecordStatus = Full<
  Omit<StressV1RecordStatus, 'recent'> & { recent: RecordEntryView[] | null }
>
export type RecordEntryDetail = Full<
  Omit<StressV1RecordEntry, 'request_headers' | 'response_headers'> & {
    request_headers: Record<string, string> | null
    response_headers: Record<string, string> | null
  }
>
export type GRPCProbeInput = Omit<import('./generated/business').V1GrpcProbeRequest, 'target'> & { target: string }
export type CaseDebugInput = import('./generated/business').CaseServiceDebugCaseBody
export type CaseDebugSaveInput = Omit<import('./generated/business').CaseServiceSaveCaseFromDebugBody, 'name' | 'url'> & {
  name: string
  url: string
}
export type CaseCommitInput = Omit<import('./generated/business').CaseServiceCommitCaseBody, 'message'> & { message: string }
export type SQLAssistInput = Omit<import('./generated/business').DataSourceServiceSqlAssistBody, 'question' | 'mode'> & {
  question: string
  mode?: 'generate' | 'explain' | 'optimize' | string
}
export type SQLRowUpdateInput = Omit<import('./generated/business').DataSourceServiceSqlRowUpdateBody, 'changes'> & {
  changes: Record<string, string | null>
}
export type SQLRowsInput = Omit<import('./generated/business').DataSourceServiceSqlRowsInsertBody, 'rows'> & {
  rows: (string | null)[][]
}
export type APIDefInput = Omit<
  import('./generated/business').V1CreateApiDefRequest,
  'status' | 'body_type' | 'auth_type' | 'verify' | 'extractors' | 'name' | 'method' | 'path' | 'headers' | 'query' | 'rest' | 'auth'
> & {
  name: string
  method: string
  path: string
  status?: string
  body_type?: string
  auth_type?: string
  headers?: APIDefKV[]
  query?: APIDefKV[]
  rest?: APIDefKV[]
  auth?: APIDefAuth
  verify?: VerifyRule[]
  extractors?: unknown[]
}
export type PlanInput = Omit<
  import('./generated/business').V1CreatePlanRequest,
  'name' | 'enabled' | 'stages' | 'trigger'
> & {
  name: string
  enabled: boolean
  stages: PlanStage[]
  trigger: PlanTrigger
}
