/**
 * 任务执行视图：把编译后的流程积木与实时/终态步骤指标叠加展示
 *
 * - 节点按状态着色（等待 / 运行中 / 通过 / 失败 / 跳过）；
 * - 请求节点直接匹配 api_stats，展示请求数、成功率、QPS、P50/P95/P99；
 * - 控制/动作节点聚合可达请求节点的状态；
 * - 点击任意节点查看该步骤的详细指标、状态码、错误归类与配置摘要。
 *
 * [EN] Execution view: overlays live/final per-API metrics on the compiled flow blocks.
 */
import { useMemo, useState } from 'react'
import clsx from 'clsx'
import {
  IconActivity,
  IconAlertTriangle,
  IconArrowDownRight,
  IconClock,
  IconGauge,
  IconListDetails,
} from '@tabler/icons-react'
import { TASK_STATE, type RealtimePayload, type TaskState } from '@/lib/api'
import { formatNumber } from '@/lib/format'
import { V1FlowNodeType } from '@/lib/api/business'
import type { V1Flow, V1FlowNode } from '@/lib/api/business'
import { FlowChain, type FlowNodeState } from '@/pages/cases/scenario/flow-chain'
import { metaOf, nodeSummary } from '@/pages/cases/scenario/node-catalog'
import { flowFromTaskConfig } from './config-flow-view'

type ApiStats = NonNullable<RealtimePayload['api_stats']>[number]

const REQUEST_TYPES = new Set<string>([
  V1FlowNodeType.FLOW_NODE_TYPE_HTTP_REQUEST,
  V1FlowNodeType.FLOW_NODE_TYPE_GRPC_REQUEST,
  V1FlowNodeType.FLOW_NODE_TYPE_WS_SESSION,
])

function isRequestNode(node: V1FlowNode): boolean {
  return REQUEST_TYPES.has(String(node.type ?? ''))
}

function num(value: string | number | undefined | null): number {
  const parsed = Number(value ?? 0)
  return Number.isFinite(parsed) ? parsed : 0
}

function nodeLabel(node: V1FlowNode): string {
  return node.name || node.id || metaOf(node.type).label
}

/** 按依赖构建邻接表（id 归一化：兼容节点名与节点 ID） */
function buildAdjacency(flow: V1Flow, nodes: V1FlowNode[]): Map<string, string[]> {
  const ids = new Set(nodes.map(node => node.id as string))
  const nameToId = new Map<string, string>()
  for (const node of nodes) {
    if (node.name) nameToId.set(node.name, node.id as string)
  }
  const resolve = (ref: string | undefined): string | undefined => {
    if (!ref) return undefined
    if (ids.has(ref)) return ref
    return nameToId.get(ref)
  }
  const next = new Map<string, string[]>()
  const add = (from: string | undefined, to: string | undefined) => {
    if (!from || !to || from === to) return
    const list = next.get(from) ?? []
    if (!list.includes(to)) list.push(to)
    next.set(from, list)
  }
  for (const node of nodes) {
    for (const dep of node.depends_on ?? []) {
      const from = resolve(dep)
      if (from) add(from, node.id as string)
    }
  }
  for (const edge of flow.edges ?? []) {
    add(resolve(edge?.from), resolve(edge?.to))
  }
  return next
}

function requestState(
  stats: ApiStats | undefined,
  running: boolean,
  pending: boolean,
): FlowNodeState {
  if (!stats || num(stats.requests) === 0) {
    if (pending) return 'waiting'
    return running ? 'waiting' : 'skipped'
  }
  if (num(stats.failed) > 0) return 'failed'
  if (num(stats.skipped) > 0 && num(stats.success) === 0) return 'skipped'
  return running ? 'running' : 'passed'
}

const STATE_ORDER: Record<FlowNodeState, number> = {
  failed: 4,
  running: 3,
  passed: 2,
  skipped: 1,
  waiting: 0,
}

function mergeStates(states: FlowNodeState[]): FlowNodeState {
  if (states.length === 0) return 'waiting'
  return states.reduce((best, item) => (STATE_ORDER[item] > STATE_ORDER[best] ? item : best), states[0])
}

export function FlowExecutionView({
  configText,
  realtime,
  taskState,
}: {
  configText: string
  realtime?: RealtimePayload | null
  taskState?: TaskState
}) {
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const flow = useMemo<V1Flow | null>(() => {
    try {
      return flowFromTaskConfig(JSON.parse(configText))
    } catch {
      return null
    }
  }, [configText])

  const nodes = useMemo(() => flow?.nodes ?? [], [flow])
  const apiStats = useMemo<ApiStats[]>(
    () => (realtime?.api_stats ?? []).filter(Boolean) as ApiStats[],
    [realtime],
  )
  const requestNodes = useMemo(() => nodes.filter(isRequestNode), [nodes])
  const statsByName = useMemo(() => {
    const map = new Map<string, ApiStats>()
    for (const stat of apiStats) {
      if (stat.name) map.set(stat.name, stat)
      if (stat.url) map.set(`url:${stat.url}`, stat)
    }
    return map
  }, [apiStats])

  const statsFor = useMemo(() => {
    const singleOnly = requestNodes.length === 1 && apiStats.length === 1 ? apiStats[0] : undefined
    return (node: V1FlowNode): ApiStats | undefined => {
      const byName = node.name ? statsByName.get(node.name) : undefined
      if (byName) return byName
      const http = node.http
      if (http?.url && statsByName.get(`url:${http.url}`)) {
        return statsByName.get(`url:${http.url}`)
      }
      return singleOnly
    }
  }, [apiStats, requestNodes.length, statsByName])

  const adjacency = useMemo(() => (flow ? buildAdjacency(flow, nodes) : new Map<string, string[]>()), [flow, nodes])
  const running = taskState === TASK_STATE.RUNNING
  const pending = taskState === TASK_STATE.PENDING

  const stateOf = useMemo(() => {
    const requestSets = new Map<string, FlowNodeState>()
    const stateForRequest = (node: V1FlowNode): FlowNodeState =>
      requestState(statsFor(node), running, pending)
    for (const node of requestNodes) requestSets.set(node.id as string, stateForRequest(node))

    const resolveControlState = (node: V1FlowNode, visited = new Set<string>()): FlowNodeState => {
      const id = node.id as string
      if (visited.has(id)) return 'waiting'
      visited.add(id)
      const targets = (adjacency.get(id) ?? []).filter(nextId => nodes.some(item => item.id === nextId))
      if (targets.length === 0 && !isRequestNode(node)) {
        // 末端控制块：退回全局请求状态汇总
        return mergeStates([...requestSets.values()])
      }
      const states: FlowNodeState[] = []
      for (const targetId of targets) {
        const target = nodes.find(item => item.id === targetId)
        if (!target) continue
        if (isRequestNode(target)) states.push(requestSets.get(targetId) ?? stateForRequest(target))
        else states.push(resolveControlState(target, visited))
      }
      return states.length > 0 ? mergeStates(states) : 'waiting'
    }

    return (node: V1FlowNode): FlowNodeState => {
      if (isRequestNode(node)) return requestSets.get(node.id as string) ?? stateForRequest(node)
      return resolveControlState(node)
    }
  }, [adjacency, nodes, pending, requestNodes, running, statsFor])

  const selectedNode = useMemo(
    () =>
      nodes.find(node => node.id === selectedId) ??
      nodes.find(isRequestNode) ??
      nodes[0] ??
      null,
    [nodes, selectedId],
  )
  const selectedStats = selectedNode ? statsFor(selectedNode) : undefined
  const selectedState = selectedNode ? stateOf(selectedNode) : undefined

  const totalRequests = num(realtime?.total_requests)
  const hasMetrics = Boolean(realtime && (totalRequests > 0 || apiStats.length > 0 || realtime.success_rate))

  if (!flow) {
    return (
      <p className="text-xs text-subtle">
        当前任务配置无法解析为流程积木（可能是 YAML 或非标准 JSON），可在下方「任务配置」查看原文
      </p>
    )
  }

  const summaryCards = [
    { label: '总请求', value: formatNumber(totalRequests) },
    {
      label: '成功率',
      value: `${formatNumber(num(realtime?.success_rate), 2)}%`,
      tone: num(realtime?.failed_requests) > 0 ? 'danger' : 'good',
    },
    { label: 'QPS', value: formatNumber(num(realtime?.qps), 1) },
    { label: 'P95', value: `${formatNumber(num(realtime?.p95_latency), 1)} ms` },
    {
      label: '失败',
      value: formatNumber(num(realtime?.failed_requests)),
      tone: num(realtime?.failed_requests) > 0 ? 'danger' : undefined,
    },
    { label: '已用时', value: `${formatNumber(num(realtime?.elapsed_seconds), 0)} s` },
  ]

  const renderMetrics = (node: V1FlowNode) => {
    if (!isRequestNode(node)) return null
    const stats = statsFor(node)
    if (!stats) return null
    const failed = num(stats.failed)
    return (
      <div className="flow-exec-inline">
        <span>请求 {formatNumber(num(stats.requests))}</span>
        <span className={clsx(failed > 0 && 'text-danger')}>失败 {formatNumber(failed)}</span>
        <span>成功率 {formatNumber(num(stats.success_rate), 2)}%</span>
        <span>P95 {formatNumber(num(stats.p95_ms), 1)} ms</span>
      </div>
    )
  }

  return (
    <div className="flow-exec">
      {hasMetrics ? (
        <div className="flow-exec-summary">
          {summaryCards.map(card => (
            <div key={card.label} className="flow-exec-summary-item">
              <span className="flow-exec-summary-label">{card.label}</span>
              <span
                className={clsx(
                  'flow-exec-summary-value',
                  card.tone === 'danger' && 'text-danger',
                  card.tone === 'good' && 'text-good',
                )}
              >
                {card.value}
              </span>
            </div>
          ))}
        </div>
      ) : (
        <p className="flow-exec-hint">
          <IconActivity size={14} stroke={1.8} />
          {pending
            ? '任务尚未启动，启动后这里实时显示每个步骤的请求数、成功率与耗时'
            : '暂无步骤指标上报（任务结束后数据可能已归档，可生成终态报告查看汇总）'}
        </p>
      )}

      <div className="flow-exec-body">
        <div className="flow-exec-chain">
          <FlowChain
            flow={flow}
            selectedId={selectedNode?.id ?? null}
            onSelect={node => setSelectedId(node.id ?? null)}
            stateOf={stateOf}
            renderMetrics={renderMetrics}
          />
          <div className="flow-exec-legend">
            {(['waiting', 'running', 'passed', 'failed', 'skipped'] as FlowNodeState[]).map(state => (
              <span key={state} className={clsx('flow-exec-legend-item', `is-${state}`)}>
                <span className="flow-chain-state-dot" />
                {state === 'waiting'
                  ? '等待'
                  : state === 'running'
                    ? '运行中'
                    : state === 'passed'
                      ? '通过'
                      : state === 'failed'
                        ? '失败'
                        : '跳过'}
              </span>
            ))}
          </div>
        </div>

        <aside className="flow-exec-detail">
          {selectedNode ? (
            <>
              <div className="flow-exec-detail-head">
                <div className="min-w-0">
                  <div className="flow-exec-detail-title" title={nodeLabel(selectedNode)}>
                    {nodeLabel(selectedNode)}
                  </div>
                  <div className="flow-exec-detail-sub">
                    {metaOf(selectedNode.type).label} · {nodeSummary(selectedNode)}
                  </div>
                </div>
                {selectedState ? (
                  <span className={clsx('flow-chain-state', `is-${selectedState}`)}>
                    <span className="flow-chain-state-dot" />
                    {selectedState === 'waiting'
                      ? '等待'
                      : selectedState === 'running'
                        ? '运行中'
                        : selectedState === 'passed'
                          ? '通过'
                          : selectedState === 'failed'
                            ? '失败'
                            : '跳过'}
                  </span>
                ) : null}
              </div>

              {isRequestNode(selectedNode) ? (
                selectedStats ? (
                  <>
                    <div className="flow-exec-kv-grid">
                      <MetricCell label="请求数" value={formatNumber(num(selectedStats.requests))} />
                      <MetricCell
                        label="成功率"
                        value={`${formatNumber(num(selectedStats.success_rate), 2)}%`}
                        tone={num(selectedStats.failed) > 0 ? 'danger' : 'good'}
                      />
                      <MetricCell label="QPS" value={formatNumber(num(selectedStats.qps), 1)} />
                      <MetricCell label="平均耗时" value={`${formatNumber(num(selectedStats.avg_ms), 1)} ms`} />
                      <MetricCell label="P50" value={`${formatNumber(num(selectedStats.p50_ms), 1)} ms`} />
                      <MetricCell label="P90" value={`${formatNumber(num(selectedStats.p90_ms), 1)} ms`} />
                      <MetricCell label="P95" value={`${formatNumber(num(selectedStats.p95_ms), 1)} ms`} />
                      <MetricCell label="P99" value={`${formatNumber(num(selectedStats.p99_ms), 1)} ms`} />
                      <MetricCell label="最小耗时" value={`${formatNumber(num(selectedStats.min_ms), 1)} ms`} />
                      <MetricCell label="最大耗时" value={`${formatNumber(num(selectedStats.max_ms), 1)} ms`} />
                      <MetricCell label="成功" value={formatNumber(num(selectedStats.success))} />
                      <MetricCell label="失败" value={formatNumber(num(selectedStats.failed))} tone={num(selectedStats.failed) > 0 ? 'danger' : undefined} />
                      <MetricCell label="跳过" value={formatNumber(num(selectedStats.skipped))} />
                      <MetricCell label="方法" value={selectedStats.method || selectedNode.http?.method || '—'} />
                    </div>
                    <div className="flow-exec-section">
                      <span className="flow-exec-section-title">状态码分布</span>
                      {Object.entries(selectedStats.status_codes ?? {}).length > 0 ? (
                        <div className="flow-exec-tags">
                          {Object.entries(selectedStats.status_codes ?? {})
                            .sort((left, right) => num(right[1]) - num(left[1]))
                            .slice(0, 8)
                            .map(([code, count]) => (
                              <span
                                key={code}
                                className={clsx('badge', code.startsWith('2') ? 'badge-good' : 'badge-bad')}
                              >
                                {code} × {formatNumber(num(count))}
                              </span>
                            ))}
                        </div>
                      ) : (
                        <span className="text-xs text-subtle">暂无状态码数据</span>
                      )}
                    </div>
                    <div className="flow-exec-section">
                      <span className="flow-exec-section-title">错误归类</span>
                      {Object.entries(selectedStats.errors ?? {}).length > 0 ? (
                        <ul className="flow-exec-error-list">
                          {Object.entries(selectedStats.errors ?? {})
                            .sort((left, right) => num(right[1]) - num(left[1]))
                            .slice(0, 5)
                            .map(([message, count]) => (
                              <li key={message}>
                                <IconAlertTriangle size={12} stroke={1.8} className="shrink-0 text-danger" />
                                <span className="min-w-0 flex-1 truncate" title={message}>
                                  {message}
                                </span>
                                <span className="mono text-[11px] text-subtle">× {formatNumber(num(count))}</span>
                              </li>
                            ))}
                        </ul>
                      ) : (
                        <span className="text-xs text-subtle">该步骤暂无错误</span>
                      )}
                    </div>
                    <div className="flow-exec-section">
                      <span className="flow-exec-section-title">请求配置</span>
                      <div className="flow-exec-config">
                        <span className="badge badge-muted">{selectedStats.method || selectedNode.http?.method || 'GET'}</span>
                        <span className="mono truncate text-[11px]" title={selectedStats.url || selectedNode.http?.url || selectedNode.http?.path}>
                          {selectedStats.url || selectedNode.http?.url || selectedNode.http?.path || '—'}
                        </span>
                      </div>
                      <div className="flow-exec-tags">
                        {(selectedNode.http?.verify?.length ?? 0) > 0 ? (
                          <span className="badge badge-muted">
                            <IconListDetails size={12} stroke={1.8} /> 断言 {selectedNode.http?.verify?.length} 条
                          </span>
                        ) : null}
                        {(selectedNode.http?.extractors?.length ?? 0) > 0 ? (
                          <span className="badge badge-muted">
                            提取器 {selectedNode.http?.extractors?.length} 个
                          </span>
                        ) : null}
                        {selectedNode.http?.repeat && selectedNode.http.repeat > 1 ? (
                          <span className="badge badge-muted">重复 {selectedNode.http.repeat} 次</span>
                        ) : null}
                        {selectedNode.http?.once ? <span className="badge badge-muted">仅执行一次</span> : null}
                        {selectedNode.condition ? (
                          <span className="badge badge-muted">条件 {selectedNode.condition}</span>
                        ) : null}
                      </div>
                    </div>
                  </>
                ) : (
                  <p className="flow-exec-detail-empty">
                    <IconClock size={14} stroke={1.8} /> 该步骤尚未产生指标数据
                  </p>
                )
              ) : (
                <div className="flow-exec-section">
                  <span className="flow-exec-section-title">`{metaOf(selectedNode.type).label}` 控制/动作说明</span>
                  <p className="text-xs text-subtle">{nodeSummary(selectedNode)}</p>
                  <div className="flow-exec-section">
                    <span className="flow-exec-section-title">下游可达请求节点</span>
                    <ReachableRequests
                      flow={flow}
                      nodes={nodes}
                      adjacency={adjacency}
                      startId={selectedNode.id as string}
                    />
                  </div>
                  <div className="flow-exec-section">
                    <span className="flow-exec-section-title">状态来源</span>
                    <p className="flex items-center gap-1.5 text-xs text-subtle">
                      <IconArrowDownRight size={14} stroke={1.8} />
                      取下游请求节点的聚合状态：任一失败即失败，否则任一运行中即运行中，否则通过
                    </p>
                  </div>
                </div>
              )}
            </>
          ) : (
            <p className="flow-exec-detail-empty">
              <IconGauge size={14} stroke={1.8} /> 点击左侧积木查看步骤详情
            </p>
          )}
        </aside>
      </div>
    </div>
  )
}

function MetricCell({
  label,
  value,
  tone,
}: {
  label: string
  value: string
  tone?: 'danger' | 'good'
}) {
  return (
    <div className="flow-exec-metric">
      <span className="flow-exec-metric-label">{label}</span>
      <span
        className={clsx(
          'flow-exec-metric-value',
          tone === 'danger' && 'text-danger',
          tone === 'good' && 'text-good',
        )}
      >
        {value}
      </span>
    </div>
  )
}

function ReachableRequests({
  flow,
  nodes,
  adjacency,
  startId,
}: {
  flow: V1Flow
  nodes: V1FlowNode[]
  adjacency: Map<string, string[]>
  startId: string
}) {
  const names: string[] = []
  const visited = new Set<string>()
  const queue = [...(adjacency.get(startId) ?? [])]
  while (queue.length > 0) {
    const id = queue.shift() as string
    if (visited.has(id)) continue
    visited.add(id)
    const node = nodes.find(item => item.id === id)
    if (!node) continue
    if (isRequestNode(node)) {
      names.push(nodeLabel(node))
      continue
    }
    for (const nextId of adjacency.get(id) ?? []) queue.push(nextId)
  }
  if (names.length === 0) {
    return <span className="text-xs text-subtle">{flow.nodes?.length ? '没有下游请求节点' : '—'}</span>
  }
  return (
    <div className="flow-exec-tags">
      {names.map(name => (
        <span key={name} className="badge badge-muted">
          {name}
        </span>
      ))}
    </div>
  )
}
