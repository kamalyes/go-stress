import { SLAVE_STATE, TASK_STATE, controlApi, type ConsoleSlave, type Task } from './client'
import type { ControlServiceStartTaskBody } from './generated/control'
import { required } from './transport'

export { SLAVE_STATE, TASK_STATE }
export type { BlockedSlave, ConsoleSlave, RealtimePayload, ResourceUsage, RunRecord, RunSummary, SlaveState, Task, TaskState, TimeSeriesData } from './client'
export type { WatchConsoleResponse } from './client'
export type StartTaskOptions = ControlServiceStartTaskBody

export const systemApi = {
  healthz: () => controlApi.getHealth(),
  listSlaves: () => controlApi.listSlaves().then(res => res as import('./client').SlaveListResponse),
  realtimeStats: () => controlApi.getRealtimeStats({}).then(res => required(res.realtime, '实时统计')),
  taskRealtimeStats: (taskId: string) =>
    controlApi.getRealtimeStats({ taskId }).then(res => required(res.realtime, '任务实时统计')),
  getSlave: (slaveId: string) =>
    controlApi.getSlave({ slaveId }).then(res => required(res.slave, '节点') as ConsoleSlave),
  getSlaveHistory: (slaveId: string, limit = 120) =>
    controlApi.getSlaveHistory({ slaveId, limit }),
  drainSlave: (slaveId: string) => controlApi.drainSlave({ slaveId }),
  undrainSlave: (slaveId: string) => controlApi.undrainSlave({ slaveId }),
  removeSlave: (slaveId: string, force = false) => controlApi.evictSlave({ slaveId, force }),
  restoreSlave: (slaveId: string) => controlApi.restoreSlave({ slaveId }),
  listTasks: () => controlApi.listTasks().then(res => res as import('./client').TaskListResponse),
  getTask: (taskId: string) =>
    controlApi.getTask({ taskId }).then(res => required(res.task, '任务') as Task),
  createTask: (configFile: string) => controlApi.createTask({ body: { config_file: configFile } }),
  startTask: (taskId: string, options: StartTaskOptions = {}) =>
    controlApi.startTask({ taskId, body: options }),
  stopTask: (taskId: string) => controlApi.stopTask({ taskId }),
  retryTask: (taskId: string) => controlApi.retryTask({ taskId }),
  taskReport: (taskId: string) =>
    controlApi.getTaskReport({ taskId }).then(res => required(res, '任务报告')),
  listRuns: () => controlApi.listRuns().then(res => res as import('./client').RunListResponse),
}
