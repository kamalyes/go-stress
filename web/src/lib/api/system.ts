import { SLAVE_STATE, TASK_STATE, controlApi, type ConsoleSlave, type Task } from './client'
import type { ControlServiceStartTaskBody } from './generated/control'
import { request, required } from './transport'

export { SLAVE_STATE, TASK_STATE }
export type { BlockedSlave, ConsoleSlave, RealtimePayload, ResourceUsage, RunRecord, RunSummary, SlaveState, Task, TaskState, TimeSeriesData } from './client'
export type { WatchConsoleResponse } from './client'
export type StartTaskOptions = ControlServiceStartTaskBody

/** 延迟直方图：P50 / P95 由后端按 histogram_quantile 插值算好，Buckets 保留原始累计桶 */
export interface RuntimeHistogram {
  Count: number
  Sum: number
  Buckets: number[] | null
  P50: number
  P95: number
}

/** MCP 服务健康概况，与后端 metrics.MCPStats 字段一致 */
export interface RuntimeMCPStats {
  Enabled: boolean
  Healthy: boolean
  Tools: number
  LastError: string
  LastCallAt: string
}

export interface RuntimeMCPToolStats {
  Tool: string
  Calls: number
  Errors: number
  Latency: RuntimeHistogram
}

export interface RuntimeModelStats {
  Provider: string
  Model: string
  Role: string
  Calls: number
  Errors: number
  PromptTokens: number
  CompletionTokens: number
  Latency: RuntimeHistogram
}

export interface RuntimeToolStats {
  Tool: string
  Calls: number
  Errors: number
  Latency: RuntimeHistogram
}

export interface RuntimeApprovalStats {
  Decision: string
  Count: number
}

export interface RuntimeKnowledgeStats {
  Operation: string
  Calls: number
  Errors: number
  Hits: number
  Latency: RuntimeHistogram
}

export interface RuntimeHTTPStats {
  Method: string
  Route: string
  Status: string
  Calls: number
  Latency: RuntimeHistogram
}

/** 趋势分区元数据：Key 对应 RuntimeTrendPoint.Values 的键 */
export interface RuntimeTrendArea {
  Key: string
  Label: string
}

/** 分区 P95 采样点：分区内直方图先合并再求分位，与 PromQL sum by (le) 口径一致 */
export interface RuntimeTrendPoint {
  At: string
  Values: Record<string, number>
}

/** 进程内运行时指标快照：没有数据时后端返回 null，页面统一按空数组处理 */
export interface RuntimeStats {
  MCP: RuntimeMCPStats
  MCPTools: RuntimeMCPToolStats[] | null
  Models: RuntimeModelStats[] | null
  Tools: RuntimeToolStats[] | null
  Approvals: RuntimeApprovalStats[] | null
  Knowledge: RuntimeKnowledgeStats[] | null
  HTTP: RuntimeHTTPStats[] | null
  Trend: RuntimeTrendPoint[] | null
  TrendAreas: RuntimeTrendArea[] | null
  TrendWindowOptions: number[] | null
  TrendWindowSeconds: number
  TrendIntervalSeconds: number
}

export const systemApi = {
  healthz: () => controlApi.getHealth(),
  runtimeMetrics: (windowSeconds?: number) =>
    request<RuntimeStats>(
      `/api/v1/observability/runtime${windowSeconds ? `?window=${windowSeconds}s` : ''}`,
    ),
  listSlaves: () => controlApi.listSlaves().then(res => res as import('./client').SlaveListResponse),
  realtimeStats: () => controlApi.getRealtimeStats({}).then(res => required(res.realtime, 'api.entity.realtime')),
  taskRealtimeStats: (taskId: string) =>
    controlApi.getRealtimeStats({ taskId }).then(res => required(res.realtime, 'api.entity.taskRealtime')),
  getSlave: (slaveId: string) =>
    controlApi.getSlave({ slaveId }).then(res => required(res.slave, 'api.entity.slave') as ConsoleSlave),
  getSlaveHistory: (slaveId: string, limit = 120) =>
    controlApi.getSlaveHistory({ slaveId, limit }),
  drainSlave: (slaveId: string) => controlApi.drainSlave({ slaveId }),
  undrainSlave: (slaveId: string) => controlApi.undrainSlave({ slaveId }),
  removeSlave: (slaveId: string, force = false) => controlApi.evictSlave({ slaveId, force }),
  restoreSlave: (slaveId: string) => controlApi.restoreSlave({ slaveId }),
  listTasks: () => controlApi.listTasks().then(res => res as import('./client').TaskListResponse),
  getTask: (taskId: string) =>
    controlApi.getTask({ taskId }).then(res => required(res.task, 'api.entity.task') as Task),
  createTask: (configFile: string) => controlApi.createTask({ body: { config_file: configFile } }),
  startTask: (taskId: string, options: StartTaskOptions = {}) =>
    controlApi.startTask({ taskId, body: options }),
  stopTask: (taskId: string) => controlApi.stopTask({ taskId }),
  retryTask: (taskId: string) => controlApi.retryTask({ taskId }),
  taskReport: (taskId: string) =>
    controlApi.getTaskReport({ taskId }).then(res => required(res, 'api.entity.taskReport')),
  listRuns: () => controlApi.listRuns().then(res => res as import('./client').RunListResponse),
}
