/**
 * 流程 IR 的纯函数工具：清洗、依赖同步、自动布局与变量值转换
 *
 * 画布只在 UI 层维护节点坐标（localStorage），保存时仍写入统一 IR：
 * edges 与 depends_on 双向同步，后端 Render/Compile 拿到的始终是自洽的图。
 *
 * [EN] Pure flow IR helpers: normalize, dependency sync, auto layout and value conversion.
 */
import type { V1Flow, V1FlowEdge, V1FlowNode, V1FlowVariable } from '@/lib/api/business'

export interface Point {
  x: number
  y: number
}

export const NODE_WIDTH = 236
export const NODE_HEIGHT = 104
const GAP_X = 76
const GAP_Y = 30
/** 独立节点网格最多几列，再多就往下排 */
const ISOLATED_MAX_COLUMNS = 4

export function cloneFlow<T>(value: T): T {
  return JSON.parse(JSON.stringify(value ?? null)) as T
}

function nodeIdSet(flow: V1Flow): Set<string> {
  const ids = new Set<string>()
  for (const node of flow.nodes ?? []) {
    if (node?.id) ids.add(node.id)
  }
  return ids
}

/**
 * 保存前的规范化：
 * 1. 丢弃空节点与非法边，边端点统一成节点 ID；
 * 2. 节点 depends_on 由入边推导，避免删边后旧 depends_on 仍生效；
 * 3. 补齐数组字段，保证后端解析/校验拿到稳定结构。
 */
export function normalizeFlow(flow: V1Flow): V1Flow {
  const next = cloneFlow(flow)
  const nodes = (next.nodes ?? []).filter((node): node is V1FlowNode => Boolean(node && node.id))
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

  const seen = new Set<string>()
  const edges: V1FlowEdge[] = []
  for (const edge of next.edges ?? []) {
    const from = resolve(edge?.from)
    const to = resolve(edge?.to)
    if (!from || !to || from === to) continue
    const key = `${from}->${to}`
    if (seen.has(key)) continue
    seen.add(key)
    edges.push({ from, to, condition: edge.condition ?? '' })
  }

  const depsByTarget = new Map<string, string[]>()
  for (const edge of edges) {
    const list = depsByTarget.get(edge.to as string) ?? []
    if (!list.includes(edge.from as string)) list.push(edge.from as string)
    depsByTarget.set(edge.to as string, list)
  }
  for (const node of nodes) {
    node.depends_on = depsByTarget.get(node.id as string) ?? []
  }

  next.nodes = nodes
  next.edges = edges
  next.variables = next.variables ?? []
  next.layout = next.layout || 'apis'
  return next
}

/** 只保留边相关的依赖同步（增删连线后立即调用） */
export function withSyncedDeps(flow: V1Flow): V1Flow {
  return normalizeFlow(flow)
}

/** 分层自动布局：按拓扑层级从左到右排布 */
export function autoLayout(flow: V1Flow): Record<string, Point> {
  const nodes = flow.nodes ?? []
  const ids = nodeIdSet(flow)
  const rank = new Map<string, number>()
  const incoming = new Map<string, string[]>()
  const outgoing = new Map<string, string[]>()
  for (const node of nodes) {
    if (!node?.id) continue
    rank.set(node.id, 0)
    incoming.set(node.id, [])
    outgoing.set(node.id, [])
  }
  const addEdge = (from: string, to: string) => {
    if (!ids.has(from) || !ids.has(to) || from === to) return
    outgoing.get(from)?.push(to)
    incoming.get(to)?.push(from)
  }
  for (const node of nodes) {
    for (const dep of node?.depends_on ?? []) {
      addEdge(dep, node.id as string)
    }
  }
  for (const edge of flow.edges ?? []) {
    if (edge?.from && edge?.to) addEdge(edge.from, edge.to)
  }

  const indegree = new Map<string, number>()
  for (const [id, list] of incoming) indegree.set(id, list.length)
  const queue = nodes
    .map(node => node?.id)
    .filter((id): id is string => Boolean(id) && (indegree.get(id as string) ?? 0) === 0)
  while (queue.length > 0) {
    const id = queue.shift() as string
    const nextRank = (rank.get(id) ?? 0) + 1
    for (const target of outgoing.get(id) ?? []) {
      if ((rank.get(target) ?? 0) < nextRank) rank.set(target, nextRank)
      const left = (indegree.get(target) ?? 0) - 1
      indegree.set(target, left)
      if (left === 0) queue.push(target)
    }
  }

  // 没有任何连线的独立节点排成网格，避免几十个接口竖成一长列
  const isolated: string[] = []
  const layers = new Map<number, string[]>()
  for (const node of nodes) {
    if (!node?.id) continue
    if ((incoming.get(node.id)?.length ?? 0) === 0 && (outgoing.get(node.id)?.length ?? 0) === 0) {
      isolated.push(node.id)
      continue
    }
    const layer = rank.get(node.id) ?? 0
    const list = layers.get(layer) ?? []
    list.push(node.id)
    layers.set(layer, list)
  }
  const positions: Record<string, Point> = {}
  for (const [layer, list] of layers) {
    list.forEach((id, index) => {
      positions[id] = {
        x: layer * (NODE_WIDTH + GAP_X),
        y: index * (NODE_HEIGHT + GAP_Y),
      }
    })
  }
  const gridX = layers.size === 0 ? 0 : (Math.max(...layers.keys()) + 1) * (NODE_WIDTH + GAP_X)
  const columns = Math.min(ISOLATED_MAX_COLUMNS, Math.max(1, Math.ceil(Math.sqrt(isolated.length))))
  isolated.forEach((id, index) => {
    positions[id] = {
      x: gridX + (index % columns) * (NODE_WIDTH + GAP_X),
      y: Math.floor(index / columns) * (NODE_HEIGHT + GAP_Y),
    }
  })
  return positions
}

/** 合并已保存坐标与自动布局：老节点保留用户拖拽位置，新节点走自动布局 */
export function resolvePositions(
  flow: V1Flow,
  stored: Record<string, Point>,
): Record<string, Point> {
  const auto = autoLayout(flow)
  const result: Record<string, Point> = {}
  for (const node of flow.nodes ?? []) {
    if (!node?.id) continue
    const saved = stored[node.id]
    const position = saved ?? auto[node.id] ?? { x: 0, y: 0 }
    result[node.id] = { x: position.x, y: position.y }
  }
  return result
}

function storageKey(caseId: string): string {
  return `go-stress:flow-positions:${caseId}`
}

export function loadPositions(caseId: string): Record<string, Point> {
  if (!caseId) return {}
  try {
    const raw = localStorage.getItem(storageKey(caseId))
    if (!raw) return {}
    const parsed = JSON.parse(raw) as Record<string, Point>
    const result: Record<string, Point> = {}
    for (const [id, point] of Object.entries(parsed ?? {})) {
      if (point && Number.isFinite(point.x) && Number.isFinite(point.y)) {
        result[id] = { x: point.x, y: point.y }
      }
    }
    return result
  } catch {
    return {}
  }
}

export function savePositions(caseId: string, positions: Record<string, Point>): void {
  if (!caseId) return
  try {
    localStorage.setItem(storageKey(caseId), JSON.stringify(positions))
  } catch {
    // 隐私模式或配额满时放弃记忆坐标，不影响编辑与保存
  }
}

export function clearPositions(caseId: string): void {
  if (!caseId) return
  try {
    localStorage.removeItem(storageKey(caseId))
  } catch {
    // 同上
  }
}

export interface FlowDraft {
  flow: V1Flow
  savedAt: number
}

const DRAFT_TTL_MS = 7 * 24 * 60 * 60 * 1000

function draftKey(caseId: string): string {
  return `go-stress:flow-draft:${caseId}`
}

/** 读取本机未保存草稿，过期或损坏时自动清理 */
export function loadFlowDraft(caseId: string): FlowDraft | null {
  if (!caseId) return null
  try {
    const raw = localStorage.getItem(draftKey(caseId))
    if (!raw) return null
    const parsed = JSON.parse(raw) as FlowDraft
    if (!parsed?.flow || !Number.isFinite(parsed.savedAt)) {
      localStorage.removeItem(draftKey(caseId))
      return null
    }
    if (Date.now() - parsed.savedAt > DRAFT_TTL_MS) {
      localStorage.removeItem(draftKey(caseId))
      return null
    }
    return parsed
  } catch {
    return null
  }
}

export function saveFlowDraft(caseId: string, flow: V1Flow): void {
  if (!caseId) return
  try {
    localStorage.setItem(
      draftKey(caseId),
      JSON.stringify({ flow: normalizeFlow(flow), savedAt: Date.now() } satisfies FlowDraft),
    )
  } catch {
    // 隐私模式或配额满时放弃草稿，不影响正常编辑
  }
}

export function clearFlowDraft(caseId: string): void {
  if (!caseId) return
  try {
    localStorage.removeItem(draftKey(caseId))
  } catch {
    // 同上
  }
}

/** 变量值 → 输入框文本：字符串原样，其余序列化成 JSON */
export function valueToText(value: unknown): string {
  if (value === undefined || value === null) return ''
  if (typeof value === 'string') return value
  return JSON.stringify(value)
}

/** 输入框文本 → 变量值：合法 JSON 按 JSON 类型存，其余按字符串 */
export function textToValue(text: string): unknown {
  const trimmed = text.trim()
  if (trimmed === '') return ''
  try {
    return JSON.parse(trimmed) as unknown
  } catch {
    return text
  }
}

/** 变量值 → 字符串（单步试跑入参只接受 map<string,string>） */
export function valueToString(value: unknown): string {
  if (value === undefined || value === null) return ''
  if (typeof value === 'string') return value
  return JSON.stringify(value)
}

export function variablesToRecord(variables: V1FlowVariable[] | undefined): Record<string, string> {
  const record: Record<string, string> = {}
  for (const item of variables ?? []) {
    if (item?.name) record[item.name] = valueToString(item.value)
  }
  return record
}

/** 把回填变量写回流程变量：已有同名更新，没有则追加 */
export function mergeVariables(
  variables: V1FlowVariable[] | undefined,
  record: Record<string, string>,
): V1FlowVariable[] {
  const list = cloneFlow(variables ?? [])
  const index = new Map<string, number>()
  list.forEach((item, i) => {
    if (item?.name) index.set(item.name, i)
  })
  for (const [name, value] of Object.entries(record)) {
    if (!name) continue
    const at = index.get(name)
    if (at !== undefined) {
      list[at] = { ...list[at], value }
    } else {
      index.set(name, list.length)
      list.push({ name, value })
    }
  }
  return list
}
