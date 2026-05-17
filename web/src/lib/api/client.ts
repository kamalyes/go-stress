/**
 * control 边缘的类型化客户端：类型全部来自 pb/control.proto 经 openapi-generator-ts-cli 生成
 *
 * 链路只有一条：proto --buf--> control.swagger.yaml --generate:api--> generated/control
 * 后端改字段 → 重新生成 → 前端当场编译报错，不需要手写一份 interface 再靠人肉对齐。
 *
 * [EN] Typed client for the control edge; every type comes from pb/control.proto via the kamalyes
 * [EN] openapi-generator-ts-cli pipeline. Change a field on the backend, regenerate, and the frontend
 * [EN] fails to compile instead of drifting.
 */
import {
  ControlServiceApi,
  V1AgentState,
  V1TaskState,
  type V1APIStatsData,
  type V1BlockedSlave,
  type V1CreateFolderRequest,
  type V1Folder,
  type V1GetHealthResponse,
  type V1SecretMeta,
  type V1GetNotifyResponse,
  type V1GetRealtimeStatsResponse,
  type V1GetRunResponse,
  type V1GetSlaveHistoryResponse,
  type V1GetSlaveResponse,
  type V1GetTaskReportResponse,
  type V1GetTaskResponse,
  type V1ListFoldersResponse,
  type V1ListRunsResponse,
  type V1ListSecretsResponse,
  type V1ListSlavesResponse,
  type V1ListTasksResponse,
  type V1RealtimePayload,
  type V1ResourceUsage,
  type V1RunRecord,
  type V1RunSummary,
  type V1SlaveInfo,
  type V1SlaveStats,
  type V1Task,
  type V1TaskEvent,
  type V1TimeSeriesData,
  type V1WatchConsoleResponse,
} from './generated/control'
import { httpInstance } from './transport'

/** 把生成响应里的若干字段换成收窄后的类型，其余字段原样保留 */
export type Narrowed<T, R extends Partial<Record<keyof T, unknown>>> = Omit<T, keyof R> & R

/**
 * 结构体别名：与 proto 消息一一对应，页面里不用记 V1 前缀
 *
 * proto3 没有必填，生成的类型把字段都标成可选；主键是唯一可以确定必有的字段，
 * 在这里收窄一次，页面就不用到处判空。
 *
 * [EN] Message aliases so pages never spell the V1 prefix. proto3 marks fields optional; the primary
 * [EN] key is always present, so it is narrowed once here instead of on every page.
 */
export type ConsoleSlave = V1SlaveInfo & { id: string }
export type BlockedSlave = V1BlockedSlave & { id: string }
export type Task = V1Task & { id: string }
export type RunRecord = V1RunRecord & { task_id: string }
export type RunSummary = V1RunSummary
export type TaskEvent = V1TaskEvent
export type RealtimePayload = V1RealtimePayload
export type SlaveStats = V1SlaveStats
export type APIStat = V1APIStatsData
export type TimeSeriesData = V1TimeSeriesData
export type ResourceUsage = V1ResourceUsage

export type WatchConsoleResponse = Narrowed<
  V1WatchConsoleResponse,
  {
    slave?: ConsoleSlave
    task?: Task
    slaves?: ConsoleSlave[]
    blocked?: BlockedSlave[]
    tasks?: Task[]
    runs?: RunRecord[]
  }
>

/** 页面继续使用的旧名称，字段来自生成模型 */
export type HealthResponse = V1GetHealthResponse
export type SlaveListResponse = Narrowed<
  V1ListSlavesResponse,
  { slaves?: ConsoleSlave[]; blocked?: BlockedSlave[] }
>
export type TaskListResponse = Narrowed<V1ListTasksResponse, { tasks?: Task[] }>
export type RunListResponse = Narrowed<V1ListRunsResponse, { runs?: RunRecord[] }>
export type SlaveHistoryResponse = V1GetSlaveHistoryResponse
export type TaskReportResponse = V1GetTaskReportResponse
export type GetSlaveResponse = V1GetSlaveResponse
export type GetTaskResponse = V1GetTaskResponse
export type GetRunResponse = V1GetRunResponse
export type GetRealtimeStatsResponse = V1GetRealtimeStatsResponse
export type ListFoldersResponse = V1ListFoldersResponse
export type ListSecretsResponse = V1ListSecretsResponse
export type GetNotifyResponse = V1GetNotifyResponse
export type Slave = ConsoleSlave
export type Folder = import('./types').Full<V1Folder>
export type FolderListResponse = import('./types').Full<Omit<V1ListFoldersResponse, 'folders'>> & {
  folders: Folder[] | null
}
export type FolderInput = Omit<V1CreateFolderRequest, 'name' | 'parent_id'> & { name: string; parent_id: string }
export type SecretMeta = import('./types').Full<V1SecretMeta>
export type SecretListResponse = import('./types').Full<Omit<V1ListSecretsResponse, 'secrets'>> & {
  secrets: SecretMeta[] | null
}

/** 状态联合类型：从生成枚举上取，页面里的判断由编译器兜底 */
export type TaskState = V1TaskState
export type SlaveState = V1AgentState
export type NodeRole = NonNullable<ConsoleSlave['role']>

/**
 * 任务状态常量
 *
 * 直接引用生成枚举，拼错时是编译错误而不是永远不成立的比较。
 * [EN] Task state constants referencing the generated enum so a typo becomes a compile error.
 */
export const TASK_STATE = {
  UNSPECIFIED: V1TaskState.TASK_STATE_UNSPECIFIED,
  PENDING: V1TaskState.TASK_STATE_PENDING,
  RUNNING: V1TaskState.TASK_STATE_RUNNING,
  COMPLETED: V1TaskState.TASK_STATE_COMPLETED,
  FAILED: V1TaskState.TASK_STATE_FAILED,
  STOPPED: V1TaskState.TASK_STATE_STOPPED,
} as const

/** 节点状态常量，用法同 TASK_STATE */
export const SLAVE_STATE = {
  UNSPECIFIED: V1AgentState.AGENT_STATE_UNSPECIFIED,
  IDLE: V1AgentState.AGENT_STATE_IDLE,
  RUNNING: V1AgentState.AGENT_STATE_RUNNING,
  STOPPING: V1AgentState.AGENT_STATE_STOPPING,
  ERROR: V1AgentState.AGENT_STATE_ERROR,
  OFFLINE: V1AgentState.AGENT_STATE_OFFLINE,
  BUSY: V1AgentState.AGENT_STATE_BUSY,
  OVERLOADED: V1AgentState.AGENT_STATE_OVERLOADED,
  UNREACHABLE: V1AgentState.AGENT_STATE_UNREACHABLE,
} as const

/**
 * control 边缘客户端实例
 *
 * basePath 留空走同源：开发期由 vite 代理到 control（VITE_PROXY_TARGET），
 * 生产由 control 自己托管静态页。
 *
 * [EN] Control edge client. Empty basePath means same-origin: vite proxies in development and control
 * [EN] serves the console in production.
 */
export const controlApi = new ControlServiceApi(undefined, httpInstance)

/**
 * 实时通道地址：SSE 不在 OpenAPI 的类型体系里，只暴露拼参数的工具
 *
 * 帧结构仍是 WatchConsoleResponse / RealtimePayload，与 REST 共用同一份类型。
 *
 * [EN] Address of the live channel: SSE lives outside the OpenAPI type system, so only the query
 * [EN] assembly is exposed. Frames keep the same WatchConsoleResponse / RealtimePayload types as REST.
 */
export function consoleStreamURL(params: { slaveId?: string; taskId?: string; scope?: string } = {}): string {
  const query = new URLSearchParams()
  if (params.slaveId) query.set('slave_id', params.slaveId)
  if (params.taskId) query.set('task_id', params.taskId)
  if (params.scope) query.set('scope', params.scope)
  const suffix = query.toString()
  return suffix ? `/api/v1/stream?${suffix}` : '/api/v1/stream'
}
