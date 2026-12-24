/**
 * 流程积木链：只读/半交互的积木列表视图
 *
 * 与画布共用同一份 Flow IR 与节点目录：按依赖拓扑排序后以「积木卡片 + 箭头」展示，
 * 供用例接口页、调试页、计划详情与任务详情等旧页面复用，统一成积木/流程风格。
 *
 * [EN] Read-only flow block chain shared by legacy pages, ordered topologically from the same IR.
 */
import type { ReactNode } from 'react'
import clsx from 'clsx'
import { IconArrowRight } from '@tabler/icons-react'
import type { V1Flow, V1FlowEdge, V1FlowNode } from '@/lib/api/business'
import { useI18n, translate } from '@/lib/i18n'
import { metaOf, nodeSummary, requestOf } from './node-catalog'

/** 按依赖拓扑排序节点：先排无依赖的，同层保持原顺序 */
export function orderedFlowNodes(flow?: V1Flow | null): V1FlowNode[] {
  const nodes = (flow?.nodes ?? []).filter((node): node is V1FlowNode & { id: string } => Boolean(node?.id))
  if (nodes.length <= 1) return nodes
  const ids = new Set(nodes.map(node => node.id))
  const nameToId = new Map<string, string>()
  for (const node of nodes) {
    if (node.name) nameToId.set(node.name, node.id)
  }
  const resolve = (ref: string | undefined): string | undefined => {
    if (!ref) return undefined
    if (ids.has(ref)) return ref
    return nameToId.get(ref)
  }
  const incoming = new Map<string, Set<string>>()
  const outgoing = new Map<string, Set<string>>()
  for (const node of nodes) {
    incoming.set(node.id, new Set())
    outgoing.set(node.id, new Set())
  }
  const addEdge = (from: string | undefined, to: string | undefined) => {
    if (!from || !to || from === to || !ids.has(from) || !ids.has(to)) return
    outgoing.get(from)?.add(to)
    incoming.get(to)?.add(from)
  }
  for (const node of nodes) {
    for (const dep of node.depends_on ?? []) {
      addEdge(resolve(dep), node.id)
    }
  }
  for (const edge of flow?.edges ?? []) {
    addEdge(resolve(edge?.from), resolve(edge?.to))
  }

  const rank = new Map<string, number>()
  const indegree = new Map<string, number>()
  for (const node of nodes) {
    rank.set(node.id, 0)
    indegree.set(node.id, incoming.get(node.id)?.size ?? 0)
  }
  const queue = nodes.filter(node => (indegree.get(node.id) ?? 0) === 0).map(node => node.id)
  const visited = new Set<string>()
  while (queue.length > 0) {
    const id = queue.shift() as string
    visited.add(id)
    const nextRank = (rank.get(id) ?? 0) + 1
    for (const target of outgoing.get(id) ?? []) {
      if ((rank.get(target) ?? 0) < nextRank) rank.set(target, nextRank)
      const left = (indegree.get(target) ?? 0) - 1
      indegree.set(target, left)
      if (left === 0) queue.push(target)
    }
  }
  // 有环时剩余节点按原顺序补在后面，避免信息丢失
  const order = new Map(nodes.map((node, index) => [node.id, index]))
  return nodes
    .slice()
    .sort((left, right) => {
      const rankDiff = (rank.get(left.id) ?? 0) - (rank.get(right.id) ?? 0)
      if (rankDiff !== 0) return rankDiff
      return (order.get(left.id) ?? 0) - (order.get(right.id) ?? 0)
    })
}

/** 执行态：与 FlowChain 节点的状态着色对应 */
export type FlowNodeState = 'waiting' | 'running' | 'passed' | 'failed' | 'skipped'

const STATE_CLASS: Record<FlowNodeState, string> = {
  waiting: 'is-state-waiting',
  running: 'is-state-running',
  passed: 'is-state-passed',
  failed: 'is-state-failed',
  skipped: 'is-state-skipped',
}

const STATE_LABEL: Record<FlowNodeState, string> = {
  waiting: 'waiting',
  running: 'running',
  passed: 'passed',
  failed: 'failed',
  skipped: 'skipped',
}

export interface FlowChainProps {
  flow?: V1Flow | null
  selectedId?: string | null
  onSelect?: (node: V1FlowNode) => void
  /** 判断节点是否可选中（缺省全部可选中） */
  selectable?: (node: V1FlowNode) => boolean
  /** 每个积木右侧的操作区 */
  actions?: (node: V1FlowNode) => ReactNode
  /** 执行态着色（运行/报告视图使用） */
  stateOf?: (node: V1FlowNode) => FlowNodeState | undefined
  /** 节点自定义指标区（执行视图使用） */
  renderMetrics?: (node: V1FlowNode) => ReactNode
  emptyHint?: string
  className?: string
  /** 依赖连线数：缺省按 flow.edges 计算 */
  edges?: V1FlowEdge[]
}

function nodeBadges(node: V1FlowNode): Array<{ label: string; tone?: string }> {
  const badges: Array<{ label: string; tone?: string }> = []
  if (node.retry && node.retry > 0) badges.push({ label: translate('cases.chain.badge.retry', { count: node.retry }) })
  if (node.timeout) badges.push({ label: translate('cases.chain.badge.timeout', { value: node.timeout }) })
  if (node.condition?.trim()) badges.push({ label: translate('cases.chain.badge.condition', { value: node.condition.trim() }) })
  if (node.think_time?.delay) badges.push({ label: translate('cases.chain.badge.thinkTime', { value: node.think_time.delay }) })
  const request = requestOf(node)
  if (request?.repeat && request.repeat > 1) badges.push({ label: translate('cases.chain.badge.repeat', { count: request.repeat }) })
  if (request?.once) badges.push({ label: translate('cases.chain.badge.once') })
  if (node.enabled === false) badges.push({ label: translate('cases.chain.badge.disabled'), tone: 'is-muted' })
  return badges
}

/** 取节点目录里的原始 Tailwind 字面量类名（保证被 CSS 构建扫描到） */
function toneToken(tone: string, prefix: 'bg-' | 'text-'): string {
  return tone.split(' ').find(item => item.startsWith(prefix)) ?? ''
}

export function FlowChain({
  flow,
  selectedId,
  onSelect,
  selectable,
  actions,
  stateOf,
  renderMetrics,
  emptyHint = translate('cases.chain.empty'),
  className,
}: FlowChainProps) {
  const { t } = useI18n()
  const nodes = orderedFlowNodes(flow)
  if (nodes.length === 0) {
    return <p className={clsx('flow-chain-empty', className)}>{emptyHint}</p>
  }
  const byId = new Map(nodes.map(node => [node.id, node]))
  const nameToId = new Map(nodes.filter(node => node.name).map(node => [node.name as string, node.id as string]))
  return (
    <div className={clsx('flow-chain', className)}>
      {nodes.map((node, index) => {
        const meta = metaOf(node.type)
        const Icon = meta.icon
        const badges = nodeBadges(node)
        const deps = new Set<string>()
        for (const dep of node.depends_on ?? []) {
          const id = byId.has(dep) ? dep : nameToId.get(dep)
          if (id && id !== node.id) deps.add(id)
        }
        for (const edge of flow?.edges ?? []) {
          if (edge?.to === node.id && edge.from) {
            const id = byId.has(edge.from) ? edge.from : nameToId.get(edge.from)
            if (id && id !== node.id) deps.add(id)
          }
        }
        const depNames = [...deps].map(id => byId.get(id)?.name || id)
        const clickable = Boolean(onSelect) && (!selectable || selectable(node))
        const state = stateOf?.(node)
        return (
          <div key={node.id} className="flow-chain-row">
            {index > 0 ? (
              <div className="flow-chain-connector" aria-hidden="true">
                <span className="flow-chain-line" />
                <IconArrowRight size={13} stroke={1.9} />
              </div>
            ) : null}
            <div
              role={clickable ? 'button' : undefined}
              tabIndex={clickable ? 0 : undefined}
              className={clsx(
                'flow-chain-card',
                selectedId === node.id && 'is-selected',
                node.enabled === false && 'is-disabled',
                clickable && 'is-clickable',
                state && STATE_CLASS[state],
              )}
              onClick={() => onSelect?.(node)}
              onKeyDown={event => {
                if (clickable && (event.key === 'Enter' || event.key === ' ')) {
                  event.preventDefault()
                  onSelect?.(node)
                }
              }}
            >
              <span className={clsx('flow-chain-strip', toneToken(meta.tone, 'bg-'))} />
              <span className={clsx('flow-chain-icon', toneToken(meta.tone, 'text-'))}>
                <Icon size={15} stroke={1.9} />
              </span>
              <div className="min-w-0 flex-1">
                <div className="flow-chain-head">
                  <span className="flow-chain-title" title={node.name || node.id}>
                    {node.name || meta.label}
                  </span>
                  <span className="flow-chain-kind">{meta.label}</span>
                  {state ? (
                    <span className={clsx('flow-chain-state', STATE_CLASS[state])}>
                      <span className="flow-chain-state-dot" />
                      {t(`cases.chain.state.${STATE_LABEL[state]}`)}
                    </span>
                  ) : null}
                  {badges.slice(0, 4).map((badge, badgeIndex) => (
                    <span key={badgeIndex} className={clsx('flow-node-badge', badge.tone)}>
                      {badge.label}
                    </span>
                  ))}
                </div>
                <div className="flow-chain-summary" title={nodeSummary(node)}>
                  {nodeSummary(node)}
                </div>
                {renderMetrics ? renderMetrics(node) : null}
                {depNames.length > 0 ? (
                  <div className="flow-chain-deps">{t('cases.chain.deps', { names: depNames.join(t('cases.common.listSeparator')) })}</div>
                ) : null}
              </div>
              {actions ? (
                <div
                  className="flow-chain-actions"
                  onClick={event => event.stopPropagation()}
                  onKeyDown={event => event.stopPropagation()}
                >
                  {actions(node)}
                </div>
              ) : null}
            </div>
          </div>
        )
      })}
    </div>
  )
}
