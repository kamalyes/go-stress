/**
 * 控制台业务扩展接口：需求评审、用例资产、资产图、回归库、出口治理、长稳断点与计划趋势
 *
 * 全部走 pb/business.proto 生成的 typed client，页面继续使用旧字面量；
 * 枚举与 64 位整数在这里显式转换，避免页面感知 wire 格式。
 *
 * [EN] Console business extensions: requirement review, case assets, asset graph, regression specs,
 * [EN] egress governance, resilience checkpoints and plan trends. Every call goes through the typed
 * [EN] client generated from pb/business.proto; enum and int64 wire conversions live here.
 */
import {
  caseService,
  egressService,
  graphService,
  planService,
  regressionService,
  reportService,
  requirementService,
  resilienceService,
  updateService,
  type V1ApplyUpdateResponse,
  type V1CaseAsset,
  type V1CaseTestType,
  type V1CompareReportsResponse,
  type V1ConvertedRequirementCase,
  type V1EgressConfig,
  type V1EgressMode,
  type V1EgressReceipt,
  type V1EgressStrategy,
  type V1GetPlanTrendResponse,
  type V1GraphEdge,
  type V1GraphNode,
  type V1PlanTrendPoint,
  type V1ReportComparison,
  type V1PriorityLevel,
  type V1RegressionReplayResult,
  type V1RegressionSpec,
  type V1RequirementCaseDraft,
  type V1RequirementDimension,
  type V1RequirementReview,
  type V1RequirementTestPoint,
  type V1ResilienceCheckpoint,
  type V1ReviewStatus,
  type V1UpdateCheckResult,
  type V1UpdateDownloadStatus,
  type V1UpdateRecord,
} from './business'
import { request } from './transport'
import {
  WIRE_CASE_TEST_TYPE,
  WIRE_EGRESS_MODE,
  WIRE_EGRESS_STRATEGY,
  WIRE_EVIDENCE_LEVEL,
  WIRE_GOAL_STATUS,
  WIRE_GRAPH_EDGE_KIND,
  WIRE_GRAPH_NODE_KIND,
  WIRE_PRIORITY_LEVEL,
  WIRE_REQUIREMENT_DIMENSION_KEY,
  WIRE_REQUIREMENT_GRADE,
  WIRE_REQUIREMENT_STATUS,
  WIRE_REQUIREMENT_TEST_POINT_TYPE,
  WIRE_RESILIENCE_PHASE,
  WIRE_REVIEW_STATUS,
  fromWire,
  toWire,
} from './wire'

export type RequirementDimension = Omit<V1RequirementDimension, 'key'> & { key?: string }

export type RequirementTestPoint = Omit<V1RequirementTestPoint, 'type' | 'priority'> & {
  type?: string
  priority?: string
}

export type RequirementCaseDraft = Omit<
  V1RequirementCaseDraft,
  'test_type' | 'priority' | 'review_status'
> & {
  test_type?: string
  priority?: string
  review_status?: string
}

export type RequirementReview = Omit<
  V1RequirementReview,
  'id' | 'grade' | 'status' | 'dimensions' | 'test_points' | 'drafts'
> & {
  id: string
  grade?: string
  status?: string
  dimensions?: RequirementDimension[]
  test_points?: RequirementTestPoint[]
  drafts?: RequirementCaseDraft[]
}

export type RequirementRecord = RequirementReview

export interface RequirementListResponse {
  reviews: RequirementRecord[]
}

export type ConvertedRequirementCase = Omit<V1ConvertedRequirementCase, 'priority'> & {
  priority?: string
}

export interface RequirementConvertResponse {
  requirement: RequirementRecord
  created: ConvertedRequirementCase[]
}

export type CaseAsset = Omit<V1CaseAsset, 'id' | 'test_type' | 'priority' | 'review_status'> & {
  id: string
  test_type?: string
  priority?: string
  review_status?: string
}

export interface CaseAssetListResponse {
  assets: CaseAsset[]
}

export type AssetGraphNode = Omit<V1GraphNode, 'id' | 'kind'> & { id: string; kind?: string }

export type AssetGraphEdge = Omit<V1GraphEdge, 'from' | 'to' | 'kind'> & {
  from: string
  to: string
  kind?: string
}

export interface AssetGraphResponse {
  nodes: AssetGraphNode[]
  edges: AssetGraphEdge[]
  summary: {
    apis: number
    cases: number
    plans: number
    edges: number
    orphans: number
    dangling_edges: number
  }
}

export type RegressionSpec = Omit<
  V1RegressionSpec,
  'id' | 'name' | 'evidence_level' | 'method' | 'url' | 'expected_status'
> & {
  id: string
  name: string
  evidence_level: string
  method: string
  url: string
  expected_status: number
}

export type RegressionReplayResult = Omit<
  V1RegressionReplayResult,
  'spec_id' | 'passed' | 'status_code' | 'expected_status' | 'elapsed_ms' | 'replayed_at'
> & {
  spec_id: string
  passed: boolean
  status_code: number
  expected_status: number
  elapsed_ms: number
  replayed_at: string
}

export type EgressReceipt = Omit<V1EgressReceipt, 'id' | 'target' | 'mode' | 'at' | 'success'> & {
  id: string
  target: string
  mode: string
  at: string
  success: boolean
}

export type ResilienceCheckpoint = Omit<
  V1ResilienceCheckpoint,
  'task_id' | 'total_requests' | 'completed_requests' | 'elapsed_ms' | 'phase' | 'attempts'
> & {
  task_id: string
  total_requests: number
  completed_requests: number
  elapsed_ms: number
  phase: string
  attempts: number
}

export interface RemoteMCPServer {
  name: string
  url: string
  transport?: string
  token?: string
  has_token?: boolean
  timeout_seconds?: number
  enabled: boolean
  tools?: string[]
  last_error?: string
  last_sync_at?: string
}

export interface RemoteMCPListResponse {
  servers: RemoteMCPServer[]
}

export type PlanTrendPoint = Omit<
  V1PlanTrendPoint,
  'task_id' | 'run_id' | 'failed_requests' | 'total_requests' | 'goal_status'
> & {
  run_id: string
  failed_requests: number
  total_requests: number
  goal_status?: string
}

export interface PlanTrendResponse {
  points: PlanTrendPoint[]
  summary: {
    runs: number
    avg_success_rate?: number
    avg_qps?: number
    avg_p95_ms?: number
    failed_runs?: number
    top_errors?: string[]
  }
}

function requirementReviewFromWire(review: V1RequirementReview): RequirementRecord {
  return {
    ...review,
    id: review.id ?? '',
    grade: fromWire(WIRE_REQUIREMENT_GRADE, review.grade),
    status: fromWire(WIRE_REQUIREMENT_STATUS, review.status),
    dimensions: (review.dimensions ?? []).map(item => ({
      ...item,
      key: fromWire(WIRE_REQUIREMENT_DIMENSION_KEY, item.key),
    })),
    test_points: (review.test_points ?? []).map(item => ({
      ...item,
      type: fromWire(WIRE_REQUIREMENT_TEST_POINT_TYPE, item.type),
      priority: fromWire(WIRE_PRIORITY_LEVEL, item.priority),
    })),
    drafts: (review.drafts ?? []).map(item => ({
      ...item,
      test_type: fromWire(WIRE_CASE_TEST_TYPE, item.test_type),
      priority: fromWire(WIRE_PRIORITY_LEVEL, item.priority),
      review_status: fromWire(WIRE_REVIEW_STATUS, item.review_status),
    })),
  }
}

function caseAssetFromWire(asset: V1CaseAsset): CaseAsset {
  return {
    ...asset,
    id: asset.id ?? '',
    test_type: fromWire(WIRE_CASE_TEST_TYPE, asset.test_type),
    priority: fromWire(WIRE_PRIORITY_LEVEL, asset.priority),
    review_status: fromWire(WIRE_REVIEW_STATUS, asset.review_status),
  }
}

function regressionSpecFromWire(spec: V1RegressionSpec): RegressionSpec {
  return {
    ...spec,
    id: spec.id ?? '',
    name: spec.name ?? '',
    method: spec.method ?? '',
    url: spec.url ?? '',
    evidence_level: fromWire(WIRE_EVIDENCE_LEVEL, spec.evidence_level) ?? '',
    expected_status: spec.expected_status ?? 0,
  }
}

function regressionReplayFromWire(result: V1RegressionReplayResult): RegressionReplayResult {
  return {
    ...result,
    spec_id: result.spec_id ?? '',
    passed: Boolean(result.passed),
    status_code: result.status_code ?? 0,
    expected_status: result.expected_status ?? 0,
    elapsed_ms: Number(result.elapsed_ms ?? 0),
    replayed_at: result.replayed_at ?? '',
  }
}

function egressReceiptFromWire(receipt: V1EgressReceipt): EgressReceipt {
  return {
    ...receipt,
    id: receipt.id ?? '',
    target: receipt.target ?? '',
    mode: fromWire(WIRE_EGRESS_MODE, receipt.mode) ?? '',
    at: receipt.at ?? '',
    success: Boolean(receipt.success),
  }
}

function checkpointFromWire(checkpoint: V1ResilienceCheckpoint): ResilienceCheckpoint {
  return {
    ...checkpoint,
    task_id: checkpoint.task_id ?? '',
    total_requests: Number(checkpoint.total_requests ?? 0),
    completed_requests: Number(checkpoint.completed_requests ?? 0),
    elapsed_ms: Number(checkpoint.elapsed_ms ?? 0),
    phase: fromWire(WIRE_RESILIENCE_PHASE, checkpoint.phase) ?? '',
    attempts: checkpoint.attempts ?? 0,
  }
}

function planTrendPointFromWire(point: V1PlanTrendPoint): PlanTrendPoint {
  return {
    ...point,
    run_id: point.task_id ?? '',
    failed_requests: Number(point.failed_requests ?? 0),
    total_requests: Number(point.total_requests ?? 0),
    goal_status: fromWire(WIRE_GOAL_STATUS, point.goal_status),
  }
}

/** 单个工具的调用统计与路由权重 */
export interface ToolRouterStat {
  name: string
  calls: number
  success: number
  failures: number
  total_ms: number
  last_used_at?: string
}

export interface ToolRouterWeight {
  name: string
  weight: number
  success_rate: number
  avg_ms: number
  calls: number
}

export interface ToolRouterView {
  stats: ToolRouterStat[]
  weights: ToolRouterWeight[]
}

/** 多轮报告对比结果 */
export interface ReportCompareView {
  comparison?: V1ReportComparison
  markdown?: string
}

/** 参与对比的一轮运行：run_id 必填，版本与环境用于多版本、多环境对比 */
export interface ReportRunRefInput {
  run_id: string
  label?: string
  version?: string
  environment?: string
}

export type UpdateCheckView = V1UpdateCheckResult
export type UpdateDownloadView = V1UpdateDownloadStatus
export type UpdateRecordView = V1UpdateRecord

export const extensionsApi = {
  // 需求评审与用例草稿
  listRequirements: async (): Promise<RequirementListResponse> => {
    const res = await requirementService.listRequirements({})
    return { reviews: (res.reviews ?? []).map(requirementReviewFromWire) }
  },
  reviewRequirement: async (input: { title: string; text: string }): Promise<RequirementRecord> => {
    const res = await requirementService.createRequirement({
      body: { title: input.title, requirement: input.text },
    })
    return requirementReviewFromWire(res.review ?? {})
  },
  deleteRequirement: async (id: string): Promise<{ ok: boolean }> => {
    const res = await requirementService.deleteRequirement({ id })
    return { ok: Boolean(res.ok) }
  },
  convertRequirement: async (
    id: string,
    input: { draft_ids?: string[]; folder_id?: string } = {},
  ): Promise<RequirementConvertResponse> => {
    const res = await requirementService.convertRequirement({
      id,
      body: { draft_ids: input.draft_ids, folder_id: input.folder_id },
    })
    return {
      created: (res.created ?? []).map(item => ({
        ...item,
        priority: fromWire(WIRE_PRIORITY_LEVEL, item.priority),
      })),
      requirement: requirementReviewFromWire(res.review ?? {}),
    }
  },

  // 用例资产台账
  listCaseAssets: async (
    filter: { suite?: string; test_type?: string; priority?: string } = {},
  ): Promise<CaseAssetListResponse> => {
    const res = await caseService.listCaseAssets({
      suite: filter.suite,
      testType: toWire(WIRE_CASE_TEST_TYPE, filter.test_type) as V1CaseTestType | undefined,
      priority: toWire(WIRE_PRIORITY_LEVEL, filter.priority) as V1PriorityLevel | undefined,
    })
    return { assets: (res.cases ?? []).map(caseAssetFromWire) }
  },
  updateCaseAsset: async (
    id: string,
    asset: Partial<CaseAsset>,
  ): Promise<{ ok: boolean; asset: CaseAsset }> => {
    const res = await caseService.updateCaseAsset({
      body: {
        case_id: id,
        test_type: toWire(WIRE_CASE_TEST_TYPE, asset.test_type) as V1CaseTestType | undefined,
        priority: toWire(WIRE_PRIORITY_LEVEL, asset.priority) as V1PriorityLevel | undefined,
        suite: asset.suite,
        review_status: toWire(WIRE_REVIEW_STATUS, asset.review_status) as V1ReviewStatus | undefined,
        owner: asset.owner,
        tags: asset.tags,
      },
    })
    return { ok: Boolean(res.ok), asset: caseAssetFromWire(res.case ?? {}) }
  },
  exportCaseAssets: async (): Promise<string> => {
    const data = (await caseService.exportCaseAssets({})) as unknown
    return typeof data === 'string' ? data : ''
  },
  importCaseAssets: async (
    csv: string,
    folderId = '',
  ): Promise<{ imported: string[]; errors: string[] }> => {
    const res = await caseService.importCaseAssets({ body: { csv, folder_id: folderId } })
    return { imported: res.imported ?? [], errors: res.errors ?? [] }
  },

  // 资产图与执行链路图
  assetGraph: async (): Promise<AssetGraphResponse> => {
    const graph = await graphService.getAssetGraph()
    return {
      nodes: (graph.nodes ?? []).map(node => ({
        ...node,
        id: node.id ?? '',
        kind: fromWire(WIRE_GRAPH_NODE_KIND, node.kind),
      })),
      edges: (graph.edges ?? []).map(edge => ({
        ...edge,
        from: edge.from ?? '',
        to: edge.to ?? '',
        kind: fromWire(WIRE_GRAPH_EDGE_KIND, edge.kind),
      })),
      summary: {
        apis: graph.summary?.apis ?? 0,
        cases: graph.summary?.cases ?? 0,
        plans: graph.summary?.plans ?? 0,
        edges: graph.summary?.edges ?? 0,
        orphans: graph.summary?.orphans ?? 0,
        dangling_edges: graph.summary?.dangling_edges ?? 0,
      },
    }
  },

  // 证据回归库
  listRegressions: async (): Promise<{ specs: RegressionSpec[] }> => {
    const res = await regressionService.listRegressions()
    return { specs: (res.specs ?? []).map(regressionSpecFromWire) }
  },
  buildRegressions: async (
    runId: string,
    save = true,
  ): Promise<{
    ok: boolean
    specs: RegressionSpec[]
    levels: { l1: number; l2: number; l3: number; l4: number }
    saved: boolean
  }> => {
    const res = await regressionService.createRegressions({ body: { run_id: runId, save } })
    return {
      ok: Boolean(res.ok),
      specs: (res.specs ?? []).map(regressionSpecFromWire),
      levels: {
        l1: res.levels?.l1 ?? 0,
        l2: res.levels?.l2 ?? 0,
        l3: res.levels?.l3 ?? 0,
        l4: res.levels?.l4 ?? 0,
      },
      saved: Boolean(res.saved),
    }
  },
  replayRegression: async (
    id: string,
  ): Promise<{ ok: boolean; result: RegressionReplayResult }> => {
    const res = await regressionService.replayRegression({ id })
    return { ok: Boolean(res.ok), result: regressionReplayFromWire(res.result ?? {}) }
  },
  deleteRegression: async (id: string): Promise<{ ok: boolean }> => {
    const res = await regressionService.deleteRegression({ id })
    return { ok: Boolean(res.ok) }
  },

  // 出口治理
  egressReceipts: async (limit = 100): Promise<{ receipts: EgressReceipt[] }> => {
    const res = await egressService.listEgressReceipts({ limit })
    return { receipts: (res.receipts ?? []).map(egressReceiptFromWire) }
  },
  validateEgress: async (input: Record<string, unknown>): Promise<{ ok: boolean; error?: string }> => {
    const body: V1EgressConfig = {
      ...(input as V1EgressConfig),
      mode: toWire(WIRE_EGRESS_MODE, input.mode as string | undefined) as V1EgressMode | undefined,
      strategy: toWire(WIRE_EGRESS_STRATEGY, input.strategy as string | undefined) as
        | V1EgressStrategy
        | undefined,
    }
    const res = await egressService.validateEgressPolicy({ body })
    return { ok: Boolean(res.ok), error: res.error }
  },
  testEgressProxy: async (proxy: string, probeUrl = ''): Promise<{ ok: boolean; error?: string }> => {
    const res = await egressService.testEgressProxy({ body: { proxy, probe_url: probeUrl } })
    return { ok: Boolean(res.ok), error: res.error }
  },

  // 长稳韧性
  listCheckpoints: async (): Promise<{ checkpoints: ResilienceCheckpoint[] }> => {
    const res = await resilienceService.listResilienceCheckpoints()
    return { checkpoints: (res.checkpoints ?? []).map(checkpointFromWire) }
  },
  deleteCheckpoint: async (taskId: string): Promise<{ ok: boolean }> => {
    const res = await resilienceService.deleteResilienceCheckpoint({ taskId })
    return { ok: Boolean(res.ok) }
  },

  // 远程 MCP：助手域边缘接口，仍走原始请求
  listRemoteMCP: (): Promise<RemoteMCPListResponse> => request('/api/v1/mcp/remote'),
  saveRemoteMCP: (server: Partial<RemoteMCPServer> & { name: string; url: string }): Promise<{ ok: boolean }> =>
    request('/api/v1/mcp/remote', { method: 'POST', body: JSON.stringify(server) }),
  deleteRemoteMCP: (name: string): Promise<{ ok: boolean }> =>
    request(`/api/v1/mcp/remote?name=${encodeURIComponent(name)}`, { method: 'DELETE' }),
  testRemoteMCP: (input: { name?: string; url?: string; token?: string }): Promise<{ ok: boolean; tools?: string[]; error?: string }> =>
    request('/api/v1/mcp/remote/test', { method: 'POST', body: JSON.stringify(input) }),

  // 计划运行趋势
  planTrend: async (planId: string, limit = 20): Promise<PlanTrendResponse> => {
    const res: V1GetPlanTrendResponse = await planService.getPlanTrend({ planId, limit })
    return {
      points: (res.points ?? []).map(planTrendPointFromWire),
      summary: {
        runs: res.summary?.points ?? 0,
        avg_success_rate: res.summary?.avg_success_rate,
        avg_qps: res.summary?.avg_qps,
        avg_p95_ms: res.summary?.avg_p95_ms,
        failed_runs: res.summary?.failed_runs,
        top_errors: res.summary?.top_errors ?? [],
      },
    }
  },

  // 工具路由统计与权重（A9）
  toolRouter: (): Promise<ToolRouterView> => request('/api/v1/assistant/tool-router'),
  resetToolRouter: (): Promise<{ ok: boolean }> =>
    request('/api/v1/assistant/tool-router', { method: 'DELETE' }),

  // 报告多轮对比（D5）
  compareReports: async (runs: Array<string | ReportRunRefInput>): Promise<ReportCompareView> => {
    const refs = runs.map(item => (typeof item === 'string' ? { run_id: item } : item))
    const res: V1CompareReportsResponse = await reportService.compareReports({
      body: { runs: refs },
    })
    return { comparison: res.comparison, markdown: res.markdown }
  },

  // 控制台一键更新（E5）
  checkUpdate: (version?: string, repo?: string): Promise<UpdateCheckView> =>
    updateService.checkUpdate({ version, repo }),
  listUpdateRecords: async (): Promise<{ records: UpdateRecordView[] }> => {
    const res = await updateService.listUpdateRecords()
    return { records: res.records ?? [] }
  },
  applyUpdate: (input: { url?: string; sha256?: string; useDownloaded?: boolean }): Promise<V1ApplyUpdateResponse> =>
    updateService.applyUpdate({ body: input }),
  startUpdateDownload: (input: { url: string; sha256?: string; version?: string }): Promise<UpdateDownloadView> =>
    updateService.startUpdateDownload({ body: input }),
  getUpdateDownload: (): Promise<UpdateDownloadView> => updateService.getUpdateDownload(),
  cancelUpdateDownload: (): Promise<UpdateDownloadView> =>
    updateService.cancelUpdateDownload({ body: {} }),

}
