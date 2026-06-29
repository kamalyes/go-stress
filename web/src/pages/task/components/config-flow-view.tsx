/**
 * 任务配置的积木视图：把任务配置数据还原成流程积木链
 *
 * 任务创建时提交的是编译后的 config（JSON）：apis 段是请求积木，flow 段是控制块与边。
 * 这里做一份纯展示投影，让任务详情页从原始配置文本升级成流程积木视角。
 * 投影按 protocol 还原对应协议节点（HTTP / gRPC / WebSocket / Kafka / Redis / MQTT / Socket），
 * 避免把 gRPC、WebSocket、Kafka、Redis、MQTT、Socket 任务都显示成 HTTP 请求。
 *
 * [EN] Projects a task's executable config back into a flow block chain for the task detail page,
 * restoring protocol-specific nodes instead of rendering everything as HTTP requests.
 */
import { useMemo } from 'react'
import yaml from 'js-yaml'
import type { V1Flow, V1FlowEdge, V1FlowNode, V1FlowNodeType } from '@/lib/api/business'
import { V1FlowNodeType as NodeTypeEnum } from '@/lib/api/business'
import { useI18n } from '@/lib/i18n'
import { FlowChain } from '@/pages/cases/scenario/flow-chain'

function shortToNodeType(raw: unknown): V1FlowNodeType {
  const key = String(raw ?? '').replace(/^FLOW_NODE_TYPE_/, '').toUpperCase()
  const value = `FLOW_NODE_TYPE_${key}`
  const known = Object.values(NodeTypeEnum) as string[]
  return (known.includes(value) ? value : NodeTypeEnum.FLOW_NODE_TYPE_HTTP_REQUEST) as V1FlowNodeType
}

type RawRecord = Record<string, unknown>

function asRecord(value: unknown): RawRecord {
  return value && typeof value === 'object' && !Array.isArray(value) ? (value as RawRecord) : {}
}

/** 把一条 api / 顶层请求还原成通用请求字段（FlowRequestConfig） */
function requestFields(api: RawRecord, cfg: RawRecord, host: string, fallbackMethod: string): RawRecord {
  return {
    host: typeof api.host === 'string' ? api.host : host,
    path: typeof api.path === 'string' ? api.path : undefined,
    url: typeof api.url === 'string' ? api.url : undefined,
    method: typeof api.method === 'string' ? api.method : fallbackMethod,
    headers: (api.headers as Record<string, string> | undefined) ?? {},
    body: typeof api.body === 'string' ? api.body : typeof cfg.body === 'string' ? cfg.body : '',
    repeat: typeof api.repeat === 'number' ? api.repeat : undefined,
    once: Boolean(api.once),
    verify: Array.isArray(api.verify) ? api.verify : [],
    extractors: Array.isArray(api.extractors) ? api.extractors : [],
    pre_processors: Array.isArray(api.pre_processors) ? api.pre_processors : undefined,
    post_processors: Array.isArray(api.post_processors) ? api.post_processors : undefined,
  }
}

/** 按协议把一条请求投影成对应节点 */
function buildNode(
  protocol: string,
  id: string,
  name: string,
  api: RawRecord,
  cfg: RawRecord,
  host: string,
  deps: string[],
): V1FlowNode {
  const base = {
    id,
    name: name || id,
    depends_on: deps,
    condition: typeof api.condition === 'string' ? api.condition : undefined,
    think_time: api.think_time as V1FlowNode['think_time'],
  }
  const request = requestFields(api, cfg, host, protocol === 'grpc' ? 'POST' : 'GET')

  if (protocol === 'grpc') {
    const grpc = asRecord(cfg.grpc)
    return {
      ...base,
      type: NodeTypeEnum.FLOW_NODE_TYPE_GRPC_REQUEST,
      grpc: {
        request,
        service: typeof grpc.service === 'string' ? grpc.service : undefined,
        method: typeof grpc.method === 'string' ? grpc.method : undefined,
        proto_file: typeof grpc.proto_file === 'string' ? grpc.proto_file : undefined,
        use_reflection: Boolean(grpc.use_reflection),
        metadata: asRecord(grpc.metadata) as Record<string, string>,
        codec: typeof grpc.codec === 'string' ? grpc.codec : undefined,
        tls: grpc.tls,
        stream: grpc.stream,
      } as unknown as V1FlowNode['grpc'],
    } as V1FlowNode
  }

  if (protocol === 'websocket') {
    const ws = asRecord(cfg.websocket)
    return {
      ...base,
      type: NodeTypeEnum.FLOW_NODE_TYPE_WS_SESSION,
      ws: {
        request,
        ping_interval: ws.ping_interval,
        ping_timeout: ws.ping_timeout,
      } as unknown as V1FlowNode['ws'],
    } as V1FlowNode
  }

  if (protocol === 'kafka') {
    const kafka = asRecord(cfg.kafka)
    const topic =
      (typeof api.topic === 'string' && api.topic) ||
      (typeof cfg.topic === 'string' && cfg.topic) ||
      (typeof kafka.topic === 'string' && kafka.topic) ||
      ''
    const key =
      (typeof api.key === 'string' && api.key) ||
      (typeof cfg.key === 'string' && cfg.key) ||
      (typeof kafka.key === 'string' && kafka.key) ||
      ''
    return {
      ...base,
      type: NodeTypeEnum.FLOW_NODE_TYPE_KAFKA_REQUEST,
      kafka: {
        ...request,
        topic,
        key,
      } as V1FlowNode['kafka'],
    } as V1FlowNode
  }

  if (protocol === 'redis') {
    const command =
      (typeof api.command === 'string' && api.command) ||
      (typeof cfg.command === 'string' && cfg.command) ||
      ''
    const args = Array.isArray(api.args)
      ? (api.args as string[])
      : Array.isArray(cfg.args)
        ? (cfg.args as string[])
        : []
    return {
      ...base,
      type: NodeTypeEnum.FLOW_NODE_TYPE_REDIS_COMMAND,
      redis: {
        ...request,
        command,
        args,
      } as V1FlowNode['redis'],
    } as V1FlowNode
  }

  if (protocol === 'mqtt') {
    const topic =
      (typeof api.topic === 'string' && api.topic) ||
      (typeof cfg.topic === 'string' && cfg.topic) ||
      (typeof asRecord(cfg.mqtt).topic === 'string' && (asRecord(cfg.mqtt).topic as string)) ||
      ''
    return {
      ...base,
      type: NodeTypeEnum.FLOW_NODE_TYPE_MQTT_PUBLISH,
      mqtt: { ...request, topic } as V1FlowNode['mqtt'],
    } as V1FlowNode
  }

  if (protocol === 'socket') {
    return {
      ...base,
      type: NodeTypeEnum.FLOW_NODE_TYPE_SOCKET_REQUEST,
      socket: request as V1FlowNode['socket'],
    } as V1FlowNode
  }

  return {
    ...base,
    type: NodeTypeEnum.FLOW_NODE_TYPE_HTTP_REQUEST,
    http: request as V1FlowNode['http'],
  } as V1FlowNode
}

/** 从任务配置 JSON 构造展示用 Flow IR；解析不出结构时返回 null */
export function flowFromTaskConfig(config: unknown): V1Flow | null {
  if (!config || typeof config !== 'object' || Array.isArray(config)) return null
  const cfg = config as RawRecord
  const rawApis = Array.isArray(cfg.apis) ? (cfg.apis as RawRecord[]) : []
  const nodes: V1FlowNode[] = []
  const host = typeof cfg.host === 'string' ? cfg.host : ''
  const rawProtocol = String(cfg.protocol ?? 'http').toLowerCase()
  // 旧配置可能残留 https 协议值，按 http 处理（HTTPS 由 URL scheme 决定）
  const protocol = rawProtocol === 'https' ? 'http' : rawProtocol

  rawApis.forEach((api, index) => {
    const name = typeof api.name === 'string' ? api.name : ''
    const id = name || `api_${index + 1}`
    const deps = Array.isArray(api.depends_on) ? (api.depends_on as string[]) : []
    nodes.push(buildNode(protocol, id, name, api, cfg, host, deps))
  })

  if (nodes.length === 0) {
    const hasTopLevel =
      Boolean(cfg.url || cfg.host || cfg.topic || cfg.command) ||
      Boolean(asRecord(cfg.kafka).topic) ||
      Boolean(asRecord(cfg.redis).addr) ||
      Boolean(asRecord(cfg.mqtt).topic)
    if (hasTopLevel) {
      nodes.push(buildNode(protocol, 'default', '', {}, cfg, host, []))
    }
  }

  const flowSection = (cfg.flow && typeof cfg.flow === 'object' ? cfg.flow : {}) as RawRecord
  const extraNodes = Array.isArray(flowSection.nodes) ? (flowSection.nodes as RawRecord[]) : []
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
  const rawEdges = Array.isArray(flowSection.edges) ? (flowSection.edges as RawRecord[]) : []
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
  const { t } = useI18n()
  const flow = useMemo(() => {
    // 任务配置可能是 JSON，也可能是 YAML（YAML 是 JSON 超集，先按 JSON 解析失败再按 YAML）
    // [EN] Task config may be JSON or YAML; try JSON first and fall back to YAML.
    let parsed: unknown
    try {
      parsed = JSON.parse(configText)
    } catch {
      try {
        parsed = yaml.load(configText)
      } catch {
        return null
      }
    }
    return flowFromTaskConfig(parsed)
  }, [configText])

  if (!flow) {
    return (
      <p className="text-xs text-subtle">
        {t('task.flowView.unparsable')}
      </p>
    )
  }
  return <FlowChain flow={flow} />
}
