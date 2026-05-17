/**
 * 任务配置的积木视图：把任务配置数据还原成流程积木链
 *
 * 任务创建时提交的是编译后的 config（JSON）：apis 段是请求积木，flow 段是控制块与边。
 * 这里做一份纯展示投影，让任务详情页从原始配置文本升级成流程积木视角。
 *
 * [EN] Projects a task's executable config back into a flow block chain for the task detail page.
 */
import { useMemo } from 'react'
import type { V1Flow, V1FlowEdge, V1FlowNode, V1FlowNodeType } from '@/lib/api/business'
import { V1FlowNodeType as NodeTypeEnum } from '@/lib/api/business'
import { FlowChain } from '@/pages/cases/scenario/flow-chain'

function shortToNodeType(raw: unknown): V1FlowNodeType {
  const key = String(raw ?? '').replace(/^FLOW_NODE_TYPE_/, '').toUpperCase()
  const value = `FLOW_NODE_TYPE_${key}`
  const known = Object.values(NodeTypeEnum) as string[]
  return (known.includes(value) ? value : NodeTypeEnum.FLOW_NODE_TYPE_HTTP_REQUEST) as V1FlowNodeType
}

/** 从任务配置 JSON 构造展示用 Flow IR；解析不出结构时返回 null */
export function flowFromTaskConfig(config: unknown): V1Flow | null {
  if (!config || typeof config !== 'object' || Array.isArray(config)) return null
  const cfg = config as Record<string, unknown>
  const rawApis = Array.isArray(cfg.apis) ? (cfg.apis as Array<Record<string, unknown>>) : []
  const nodes: V1FlowNode[] = []
  const host = typeof cfg.host === 'string' ? cfg.host : ''
  const protocol = String(cfg.protocol ?? 'http').toLowerCase()

  rawApis.forEach((api, index) => {
    const name = typeof api.name === 'string' ? api.name : ''
    const id = name || `api_${index + 1}`
    const requestType =
      protocol === 'grpc'
        ? NodeTypeEnum.FLOW_NODE_TYPE_GRPC_REQUEST
        : protocol === 'websocket' || protocol === 'ws'
          ? NodeTypeEnum.FLOW_NODE_TYPE_WS_SESSION
          : NodeTypeEnum.FLOW_NODE_TYPE_HTTP_REQUEST
    const deps = Array.isArray(api.depends_on) ? (api.depends_on as string[]) : []
    nodes.push({
      id,
      type: requestType,
      name: name || id,
      depends_on: deps,
      condition: typeof api.condition === 'string' ? api.condition : undefined,
      http: {
        host: typeof api.host === 'string' ? api.host : host,
        path: typeof api.path === 'string' ? api.path : undefined,
        url: typeof api.url === 'string' ? api.url : undefined,
        method: typeof api.method === 'string' ? api.method : 'GET',
        headers: (api.headers as Record<string, string> | undefined) ?? {},
        body: typeof api.body === 'string' ? api.body : '',
        repeat: typeof api.repeat === 'number' ? api.repeat : undefined,
        once: Boolean(api.once),
        verify: Array.isArray(api.verify) ? api.verify : [],
        extractors: Array.isArray(api.extractors) ? api.extractors : [],
      } as V1FlowNode['http'],
      think_time: api.think_time as V1FlowNode['think_time'],
    } as V1FlowNode)
  })

  if (nodes.length === 0 && (cfg.url || cfg.host)) {
    nodes.push({
      id: 'default',
      type: NodeTypeEnum.FLOW_NODE_TYPE_HTTP_REQUEST,
      name: '顶层请求',
      http: {
        host,
        url: typeof cfg.url === 'string' ? cfg.url : undefined,
        method: typeof cfg.method === 'string' ? cfg.method : 'GET',
        headers: (cfg.headers as Record<string, string> | undefined) ?? {},
        body: typeof cfg.body === 'string' ? cfg.body : '',
      } as V1FlowNode['http'],
    } as V1FlowNode)
  }

  const flowSection = (cfg.flow && typeof cfg.flow === 'object' ? cfg.flow : {}) as Record<string, unknown>
  const extraNodes = Array.isArray(flowSection.nodes)
    ? (flowSection.nodes as Array<Record<string, unknown>>)
    : []
  for (const raw of extraNodes) {
    const id = String(raw.id ?? '')
    if (!id) continue
    const deps = Array.isArray(raw.depends_on) ? (raw.depends_on as string[]) : []
    const node: Record<string, unknown> = {
      id,
      type: shortToNodeType(raw.type),
      name: typeof raw.name === 'string' ? raw.name : undefined,
      depends_on: deps,
      condition: typeof raw.condition === 'string' ? raw.condition : undefined,
      retry: typeof raw.retry === 'number' ? raw.retry : undefined,
      timeout: raw.timeout,
      enabled: raw.enabled,
      think_time: raw.think_time,
      wait: raw.wait,
      script: raw.script,
      extract: raw.extract,
      assert: raw.assert,
      set_variable: raw.set_variable,
      loop: raw.loop,
      branch: raw.branch,
      parallel: raw.parallel,
      once: raw.once,
      subflow: raw.subflow,
      chaos: raw.chaos,
    }
    nodes.push(node as unknown as V1FlowNode)
  }

  if (nodes.length === 0) return null
  const rawEdges = Array.isArray(flowSection.edges)
    ? (flowSection.edges as Array<Record<string, unknown>>)
    : []
  const edges: V1FlowEdge[] = rawEdges
    .filter(item => item?.from && item?.to)
    .map(item => ({
      from: String(item.from),
      to: String(item.to),
      condition: typeof item.condition === 'string' ? item.condition : undefined,
    }))

  return {
    layout: typeof flowSection.layout === 'string' ? flowSection.layout : 'apis',
    nodes,
    edges,
    variables: [],
  }
}

export function ConfigFlowView({ configText }: { configText: string }) {
  const flow = useMemo(() => {
    try {
      return flowFromTaskConfig(JSON.parse(configText))
    } catch {
      return null
    }
  }, [configText])

  if (!flow) {
    return (
      <p className="text-xs text-subtle">
        当前任务配置无法解析为流程积木（可能是 YAML 或非标准 JSON），可在下方「任务配置」查看原文
      </p>
    )
  }
  return <FlowChain flow={flow} />
}
