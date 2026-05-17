/** 任务与节点状态的展示文案、徽标配色 */
import { SLAVE_STATE, TASK_STATE, type SlaveState, type TaskState } from './api'

export type BadgeTone = 'good' | 'info' | 'warn' | 'bad' | 'muted'

const TONE_CLASS: Record<BadgeTone, string> = {
  good: 'badge badge-good',
  info: 'badge badge-info',
  warn: 'badge badge-warn',
  bad: 'badge badge-bad',
  muted: 'badge badge-muted',
}

export function badgeClass(tone: BadgeTone): string {
  return TONE_CLASS[tone]
}

const TASK_STATE_LABEL: Record<TaskState, string> = {
  [TASK_STATE.UNSPECIFIED]: '未知',
  [TASK_STATE.PENDING]: '待执行',
  [TASK_STATE.RUNNING]: '运行中',
  [TASK_STATE.COMPLETED]: '已完成',
  [TASK_STATE.FAILED]: '失败',
  [TASK_STATE.STOPPED]: '已停止',
}

const TASK_STATE_TONE: Record<TaskState, BadgeTone> = {
  [TASK_STATE.UNSPECIFIED]: 'muted',
  [TASK_STATE.PENDING]: 'warn',
  [TASK_STATE.RUNNING]: 'info',
  [TASK_STATE.COMPLETED]: 'good',
  [TASK_STATE.FAILED]: 'bad',
  [TASK_STATE.STOPPED]: 'muted',
}

const SLAVE_STATE_LABEL: Record<SlaveState, string> = {
  [SLAVE_STATE.UNSPECIFIED]: '未知',
  [SLAVE_STATE.IDLE]: '空闲',
  [SLAVE_STATE.RUNNING]: '运行中',
  [SLAVE_STATE.BUSY]: '繁忙',
  [SLAVE_STATE.OVERLOADED]: '过载',
  [SLAVE_STATE.STOPPING]: '停止中',
  [SLAVE_STATE.OFFLINE]: '离线',
  [SLAVE_STATE.ERROR]: '错误',
  [SLAVE_STATE.UNREACHABLE]: '不可达',
}

const SLAVE_STATE_TONE: Record<SlaveState, BadgeTone> = {
  [SLAVE_STATE.UNSPECIFIED]: 'muted',
  [SLAVE_STATE.IDLE]: 'good',
  [SLAVE_STATE.RUNNING]: 'info',
  [SLAVE_STATE.BUSY]: 'warn',
  [SLAVE_STATE.OVERLOADED]: 'warn',
  [SLAVE_STATE.STOPPING]: 'muted',
  [SLAVE_STATE.OFFLINE]: 'muted',
  [SLAVE_STATE.ERROR]: 'bad',
  [SLAVE_STATE.UNREACHABLE]: 'bad',
}

export function taskStateLabel(state?: TaskState | null): string {
  if (!state) return '未知'
  return TASK_STATE_LABEL[state] ?? state
}

export function taskStateTone(state?: TaskState | null): BadgeTone {
  if (!state) return 'muted'
  return TASK_STATE_TONE[state] ?? 'muted'
}

export function slaveStateLabel(state?: SlaveState | null): string {
  if (!state) return '未知'
  return SLAVE_STATE_LABEL[state] ?? state
}

export function slaveStateTone(state?: SlaveState | null): BadgeTone {
  if (!state) return 'muted'
  return SLAVE_STATE_TONE[state] ?? 'muted'
}

/** 终态：任务已经结束，重试只对这几种状态开放 */
export const TERMINAL_TASK_STATES: TaskState[] = [
  TASK_STATE.COMPLETED,
  TASK_STATE.FAILED,
  TASK_STATE.STOPPED,
]

/** 不在线的节点：这些状态下不该被分配任务 */
export const OFFLINE_SLAVE_STATES: SlaveState[] = [
  SLAVE_STATE.OFFLINE,
  SLAVE_STATE.ERROR,
  SLAVE_STATE.UNREACHABLE,
]

/** 仍在跑任务、可分到更多工作的节点 */
export const RUNNING_SLAVE_STATES: SlaveState[] = [
  SLAVE_STATE.RUNNING,
  SLAVE_STATE.BUSY,
  SLAVE_STATE.OVERLOADED,
]
