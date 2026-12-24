/** 任务与节点状态的展示文案、徽标配色 */
import { SLAVE_STATE, TASK_STATE, type SlaveState, type TaskState } from './api'
import { translate } from './i18n'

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
  [TASK_STATE.UNSPECIFIED]: 'lib.labels.unknown',
  [TASK_STATE.PENDING]: 'lib.labels.taskState.pending',
  [TASK_STATE.RUNNING]: 'lib.labels.taskState.running',
  [TASK_STATE.COMPLETED]: 'lib.labels.taskState.completed',
  [TASK_STATE.FAILED]: 'lib.labels.taskState.failed',
  [TASK_STATE.STOPPED]: 'lib.labels.taskState.stopped',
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
  [SLAVE_STATE.UNSPECIFIED]: 'lib.labels.unknown',
  [SLAVE_STATE.IDLE]: 'lib.labels.slaveState.idle',
  [SLAVE_STATE.RUNNING]: 'lib.labels.slaveState.running',
  [SLAVE_STATE.BUSY]: 'lib.labels.slaveState.busy',
  [SLAVE_STATE.OVERLOADED]: 'lib.labels.slaveState.overloaded',
  [SLAVE_STATE.STOPPING]: 'lib.labels.slaveState.stopping',
  [SLAVE_STATE.OFFLINE]: 'lib.labels.slaveState.offline',
  [SLAVE_STATE.ERROR]: 'lib.labels.slaveState.error',
  [SLAVE_STATE.UNREACHABLE]: 'lib.labels.slaveState.unreachable',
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
  if (!state) return translate('lib.labels.unknown')
  const key = TASK_STATE_LABEL[state]
  return key ? translate(key) : state
}

export function taskStateTone(state?: TaskState | null): BadgeTone {
  if (!state) return 'muted'
  return TASK_STATE_TONE[state] ?? 'muted'
}

export function slaveStateLabel(state?: SlaveState | null): string {
  if (!state) return translate('lib.labels.unknown')
  const key = SLAVE_STATE_LABEL[state]
  return key ? translate(key) : state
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
