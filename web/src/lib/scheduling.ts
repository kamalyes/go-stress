import { SLAVE_STATE, type Slave } from './api'

// 自动调度允许复用负载中的节点。手动指定节点或区域时 Master 只接受空闲节点。
export function canSchedule(slave: Slave) {
  return !slave.draining && slave.state !== SLAVE_STATE.OFFLINE &&
    slave.state !== SLAVE_STATE.ERROR && slave.state !== SLAVE_STATE.UNREACHABLE
}

export function canAssign(slave: Slave) {
  return !slave.draining && slave.state === SLAVE_STATE.IDLE
}

// 与 Master 的筛选一致，指定多个节点时至少有一个空闲节点即可执行。
export function hasExecutionNode(nodes: Slave[], ids: string[] = [], region = '') {
  if (ids.length) return nodes.some(node => canAssign(node) && ids.includes(node.id))
  if (region) return nodes.some(node => canAssign(node) && node.region === region)
  return nodes.some(canSchedule)
}
