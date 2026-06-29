/**
 * 积木目录：分组、默认配置与摘要
 *
 * 与 pb/business.proto 的 FlowNodeType 一一对应（第一版覆盖全部控制块，D6）。
 * 左侧面板、画布节点卡片与检查器都从这里取类型信息，避免多个地方各写一份中文名。
 *
 * [EN] Node catalog: palette groups, default configs and summaries for every FlowNodeType.
 */
import {
  IconBinary,
  IconAccessPoint,
  IconBraces,
  IconBug,
  IconCheck,
  IconChecklist,
  IconClock,
  IconCode,
  IconDatabase,
  IconGitBranch,
  IconLayoutColumns,
  IconPlugConnected,
  IconRepeat,
  IconSend,
  IconServer,
  IconStack2,
  IconVariable,
  IconWorld,
} from '@tabler/icons-react'
import type { TablerIcon } from '@tabler/icons-react'
import { translate } from '@/lib/i18n'
import { V1FlowNodeType } from '@/lib/api/business'
import type { V1FlowNode } from '@/lib/api/business'

export const NODE_TYPE = {
  HTTP_REQUEST: V1FlowNodeType.FLOW_NODE_TYPE_HTTP_REQUEST,
  GRPC_REQUEST: V1FlowNodeType.FLOW_NODE_TYPE_GRPC_REQUEST,
  WS_SESSION: V1FlowNodeType.FLOW_NODE_TYPE_WS_SESSION,
  KAFKA_REQUEST: V1FlowNodeType.FLOW_NODE_TYPE_KAFKA_REQUEST,
  REDIS_COMMAND: V1FlowNodeType.FLOW_NODE_TYPE_REDIS_COMMAND,
  MQTT_PUBLISH: V1FlowNodeType.FLOW_NODE_TYPE_MQTT_PUBLISH,
  SOCKET_REQUEST: V1FlowNodeType.FLOW_NODE_TYPE_SOCKET_REQUEST,
  WAIT: V1FlowNodeType.FLOW_NODE_TYPE_WAIT,
  SCRIPT: V1FlowNodeType.FLOW_NODE_TYPE_SCRIPT,
  EXTRACT: V1FlowNodeType.FLOW_NODE_TYPE_EXTRACT,
  ASSERT: V1FlowNodeType.FLOW_NODE_TYPE_ASSERT,
  SET_VARIABLE: V1FlowNodeType.FLOW_NODE_TYPE_SET_VARIABLE,
  LOOP: V1FlowNodeType.FLOW_NODE_TYPE_LOOP,
  BRANCH: V1FlowNodeType.FLOW_NODE_TYPE_BRANCH,
  PARALLEL: V1FlowNodeType.FLOW_NODE_TYPE_PARALLEL,
  ONCE: V1FlowNodeType.FLOW_NODE_TYPE_ONCE,
  SUBFLOW: V1FlowNodeType.FLOW_NODE_TYPE_SUBFLOW,
  CHAOS_INJECT: V1FlowNodeType.FLOW_NODE_TYPE_CHAOS_INJECT,
} as const

export type PaletteGroup = 'request' | 'control' | 'data' | 'script' | 'chaos' | 'reuse'

export const GROUP_ORDER: PaletteGroup[] = ['request', 'control', 'data', 'script', 'chaos', 'reuse']

export interface NodeTypeMeta {
  type: V1FlowNodeType
  /** 与 YAML flow 段 type 字段一致的短名 */
  short: string
  label: string
  group: PaletteGroup
  description: string
  icon: TablerIcon
  /** 左侧色条与图标底色（Tailwind 工具类） */
  tone: string
  /** 是否为请求类节点（可单步试跑、保存后落 apis） */
  request: boolean
  /** 生成默认节点配置（id/name 由调用方填充） */
  create: () => Omit<V1FlowNode, 'id' | 'name'>
}

/** 创建默认节点配置：保持与 internal/core/flow 的必填校验一致，让新节点能直接通过校验 */
function defaultNodeConfig(type: V1FlowNodeType): Omit<V1FlowNode, 'id' | 'name'> {
  switch (type) {
    case NODE_TYPE.HTTP_REQUEST:
      return {
        type,
        http: {
          method: 'GET',
          path: '/',
          headers: {},
          body: '',
          verify: [],
          extractors: [],
        },
      }
    case NODE_TYPE.GRPC_REQUEST:
      return {
        type,
        grpc: {
          request: { method: 'POST', headers: {}, body: '' },
          codec: 'json',
          use_reflection: true,
        },
      }
    case NODE_TYPE.WS_SESSION:
      return {
        type,
        ws: {
          request: { url: '', headers: {}, body: '' },
        },
      }
    case NODE_TYPE.KAFKA_REQUEST:
      return {
        type,
        kafka: {
          topic: '',
          key: '',
          body: '',
          headers: {},
          verify: [],
          extractors: [],
        },
      }
    case NODE_TYPE.REDIS_COMMAND:
      return {
        type,
        redis: {
          command: '',
          args: [],
          verify: [],
          extractors: [],
        },
      }
    case NODE_TYPE.MQTT_PUBLISH:
      return {
        type,
        mqtt: {
          topic: '',
          body: '',
          verify: [],
          extractors: [],
        },
      }
    case NODE_TYPE.SOCKET_REQUEST:
      return {
        type,
        socket: {
          url: '',
          body: '',
          verify: [],
          extractors: [],
        },
      }
    case NODE_TYPE.WAIT:
      return { type, wait: { duration: '1s' } }
    case NODE_TYPE.SCRIPT:
      return {
        type,
        script: { engine: 'go', request: '', response: '' },
      }
    case NODE_TYPE.EXTRACT:
      return {
        type,
        extract: {
          name: 'extracted',
          source: 'response',
          type: 'jsonpath',
          jsonpath: '$.data',
        },
      }
    case NODE_TYPE.ASSERT:
      return {
        type,
        assert: { rules: [{ type: 'STATUS_CODE', operator: 'eq', expect: 200 }] },
      }
    case NODE_TYPE.SET_VARIABLE:
      return {
        type,
        set_variable: { variables: [{ name: 'key', value: 'value' }] },
      }
    case NODE_TYPE.LOOP:
      return { type, loop: { times: 2 } }
    case NODE_TYPE.BRANCH:
      return { type, branch: { condition: '{{.enable}}' } }
    case NODE_TYPE.PARALLEL:
      return { type, parallel: { concurrency: 0 } }
    case NODE_TYPE.ONCE:
      return { type, once: {} }
    case NODE_TYPE.SUBFLOW:
      return { type, subflow: { flow_id: '' } }
    case NODE_TYPE.CHAOS_INJECT:
      return {
        type,
        chaos: {
          enabled: true,
          latency: '100ms',
          jitter: '20ms',
          error_rate: 0,
          drop_rate: 0,
        },
      }
    default:
      return { type }
  }
}

export const NODE_META: Record<string, NodeTypeMeta> = {
  [NODE_TYPE.HTTP_REQUEST]: {
    type: NODE_TYPE.HTTP_REQUEST,
    short: 'HTTP_REQUEST',
    get label() { return translate('cases.node.http.label') },
    group: 'request',
    get description() { return translate('cases.node.http.description') },
    icon: IconWorld,
    tone: 'bg-sky-500 text-sky-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.HTTP_REQUEST),
  },
  [NODE_TYPE.GRPC_REQUEST]: {
    type: NODE_TYPE.GRPC_REQUEST,
    short: 'GRPC_REQUEST',
    get label() { return translate('cases.node.grpc.label') },
    group: 'request',
    get description() { return translate('cases.node.grpc.description') },
    icon: IconServer,
    tone: 'bg-indigo-500 text-indigo-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.GRPC_REQUEST),
  },
  [NODE_TYPE.WS_SESSION]: {
    type: NODE_TYPE.WS_SESSION,
    get label() { return translate('cases.node.ws.label') },
    short: 'WS_SESSION',
    group: 'request',
    get description() { return translate('cases.node.ws.description') },
    icon: IconPlugConnected,
    tone: 'bg-cyan-500 text-cyan-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.WS_SESSION),
  },
  [NODE_TYPE.KAFKA_REQUEST]: {
    type: NODE_TYPE.KAFKA_REQUEST,
    get label() { return translate('cases.node.kafka.label') },
    short: 'KAFKA_REQUEST',
    group: 'request',
    get description() { return translate('cases.node.kafka.description') },
    icon: IconSend,
    tone: 'bg-sky-500 text-sky-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.KAFKA_REQUEST),
  },
  [NODE_TYPE.REDIS_COMMAND]: {
    type: NODE_TYPE.REDIS_COMMAND,
    get label() { return translate('cases.node.redis.label') },
    short: 'REDIS_COMMAND',
    group: 'request',
    get description() { return translate('cases.node.redis.description') },
    icon: IconDatabase,
    tone: 'bg-red-500 text-red-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.REDIS_COMMAND),
  },
  [NODE_TYPE.MQTT_PUBLISH]: {
    type: NODE_TYPE.MQTT_PUBLISH,
    get label() { return translate('cases.node.mqtt.label') },
    short: 'MQTT_PUBLISH',
    group: 'request',
    get description() { return translate('cases.node.mqtt.description') },
    icon: IconAccessPoint,
    tone: 'bg-emerald-500 text-emerald-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.MQTT_PUBLISH),
  },
  [NODE_TYPE.SOCKET_REQUEST]: {
    type: NODE_TYPE.SOCKET_REQUEST,
    get label() { return translate('cases.node.socket.label') },
    short: 'SOCKET_REQUEST',
    group: 'request',
    get description() { return translate('cases.node.socket.description') },
    icon: IconBinary,
    tone: 'bg-slate-500 text-slate-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.SOCKET_REQUEST),
  },
  [NODE_TYPE.LOOP]: {
    type: NODE_TYPE.LOOP,
    short: 'LOOP',
    get label() { return translate('cases.node.loop.label') },
    group: 'control',
    get description() { return translate('cases.node.loop.description') },
    icon: IconRepeat,
    tone: 'bg-amber-500 text-amber-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.LOOP),
  },
  [NODE_TYPE.BRANCH]: {
    type: NODE_TYPE.BRANCH,
    short: 'BRANCH',
    get label() { return translate('cases.node.branch.label') },
    group: 'control',
    get description() { return translate('cases.node.branch.description') },
    icon: IconGitBranch,
    tone: 'bg-orange-500 text-orange-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.BRANCH),
  },
  [NODE_TYPE.PARALLEL]: {
    type: NODE_TYPE.PARALLEL,
    short: 'PARALLEL',
    get label() { return translate('cases.node.parallel.label') },
    group: 'control',
    get description() { return translate('cases.node.parallel.description') },
    icon: IconLayoutColumns,
    tone: 'bg-teal-500 text-teal-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.PARALLEL),
  },
  [NODE_TYPE.ONCE]: {
    type: NODE_TYPE.ONCE,
    short: 'ONCE',
    get label() { return translate('cases.node.once.label') },
    group: 'control',
    get description() { return translate('cases.node.once.description') },
    icon: IconCheck,
    tone: 'bg-emerald-500 text-emerald-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.ONCE),
  },
  [NODE_TYPE.WAIT]: {
    type: NODE_TYPE.WAIT,
    short: 'WAIT',
    get label() { return translate('cases.node.wait.label') },
    group: 'control',
    get description() { return translate('cases.node.wait.description') },
    icon: IconClock,
    tone: 'bg-yellow-500 text-yellow-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.WAIT),
  },
  [NODE_TYPE.EXTRACT]: {
    type: NODE_TYPE.EXTRACT,
    short: 'EXTRACT',
    get label() { return translate('cases.node.extract.label') },
    group: 'data',
    get description() { return translate('cases.node.extract.description') },
    icon: IconVariable,
    tone: 'bg-violet-500 text-violet-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.EXTRACT),
  },
  [NODE_TYPE.ASSERT]: {
    type: NODE_TYPE.ASSERT,
    short: 'ASSERT',
    get label() { return translate('cases.node.assert.label') },
    group: 'data',
    get description() { return translate('cases.node.assert.description') },
    icon: IconChecklist,
    tone: 'bg-fuchsia-500 text-fuchsia-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.ASSERT),
  },
  [NODE_TYPE.SET_VARIABLE]: {
    type: NODE_TYPE.SET_VARIABLE,
    short: 'SET_VARIABLE',
    get label() { return translate('cases.node.setVariable.label') },
    group: 'data',
    get description() { return translate('cases.node.setVariable.description') },
    icon: IconBraces,
    tone: 'bg-purple-500 text-purple-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.SET_VARIABLE),
  },
  [NODE_TYPE.SCRIPT]: {
    type: NODE_TYPE.SCRIPT,
    short: 'SCRIPT',
    get label() { return translate('cases.node.script.label') },
    group: 'script',
    get description() { return translate('cases.node.script.description') },
    icon: IconCode,
    tone: 'bg-rose-500 text-rose-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.SCRIPT),
  },
  [NODE_TYPE.CHAOS_INJECT]: {
    type: NODE_TYPE.CHAOS_INJECT,
    short: 'CHAOS_INJECT',
    get label() { return translate('cases.node.chaos.label') },
    group: 'chaos',
    get description() { return translate('cases.node.chaos.description') },
    icon: IconBug,
    tone: 'bg-red-500 text-red-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.CHAOS_INJECT),
  },
  [NODE_TYPE.SUBFLOW]: {
    type: NODE_TYPE.SUBFLOW,
    short: 'SUBFLOW',
    get label() { return translate('cases.node.subflow.label') },
    group: 'reuse',
    get description() { return translate('cases.node.subflow.description') },
    icon: IconStack2,
    tone: 'bg-slate-500 text-slate-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.SUBFLOW),
  },
}

export const NODE_META_LIST: NodeTypeMeta[] = Object.values(NODE_META)

export function metaOf(type: string | undefined): NodeTypeMeta {
  return NODE_META[type ?? ''] ?? {
    type: type ?? NODE_TYPE.HTTP_REQUEST,
    short: shortType(type),
    get label() { return translate('cases.node.unknown.label') },
    group: 'control',
    get description() { return translate('cases.node.unknown.description') },
    icon: IconBraces,
    tone: 'bg-slate-400 text-slate-500',
    request: false,
    create: () => ({ type: type ?? NODE_TYPE.HTTP_REQUEST }),
  }
}

export function shortType(type: string | undefined): string {
  return (type ?? '').replace('FLOW_NODE_TYPE_', '') || 'UNKNOWN'
}

/** 取请求类节点的请求配置（不同协议挂在各自字段下） */
export function requestOf(node: V1FlowNode): V1FlowNode['http'] | undefined {
  switch (node.type) {
    case NODE_TYPE.HTTP_REQUEST:
      return node.http
    case NODE_TYPE.GRPC_REQUEST:
      return node.grpc?.request
    case NODE_TYPE.WS_SESSION:
      return node.ws?.request
    case NODE_TYPE.KAFKA_REQUEST:
      return node.kafka
    case NODE_TYPE.REDIS_COMMAND:
      return node.redis
    case NODE_TYPE.MQTT_PUBLISH:
      return node.mqtt
    case NODE_TYPE.SOCKET_REQUEST:
      return node.socket
    default:
      return undefined
  }
}

/** 左侧面板分组结果 */
export function groupedCatalog(): Array<{ group: PaletteGroup; items: NodeTypeMeta[] }> {
  return GROUP_ORDER.map(group => ({
    group,
    items: NODE_META_LIST.filter(item => item.group === group),
  })).filter(section => section.items.length > 0)
}

const ID_PREFIX: Record<string, string> = {
  [NODE_TYPE.HTTP_REQUEST]: 'api',
  [NODE_TYPE.GRPC_REQUEST]: 'grpc',
  [NODE_TYPE.WS_SESSION]: 'ws',
  [NODE_TYPE.KAFKA_REQUEST]: 'kafka',
  [NODE_TYPE.REDIS_COMMAND]: 'redis',
  [NODE_TYPE.MQTT_PUBLISH]: 'mqtt',
  [NODE_TYPE.SOCKET_REQUEST]: 'socket',
  [NODE_TYPE.WAIT]: 'wait',
  [NODE_TYPE.SCRIPT]: 'script',
  [NODE_TYPE.EXTRACT]: 'extract',
  [NODE_TYPE.ASSERT]: 'assert',
  [NODE_TYPE.SET_VARIABLE]: 'setvar',
  [NODE_TYPE.LOOP]: 'loop',
  [NODE_TYPE.BRANCH]: 'branch',
  [NODE_TYPE.PARALLEL]: 'parallel',
  [NODE_TYPE.ONCE]: 'once',
  [NODE_TYPE.SUBFLOW]: 'subflow',
  [NODE_TYPE.CHAOS_INJECT]: 'chaos',
}

/** 生成不冲突的节点 ID 与显示名 */
export function createNode(type: V1FlowNodeType, nodes: V1FlowNode[]): V1FlowNode {
  const meta = metaOf(type)
  const prefix = ID_PREFIX[type] ?? 'node'
  const taken = new Set<string>()
  for (const node of nodes) {
    if (node.id) taken.add(node.id)
    if (node.name) taken.add(node.name)
  }
  let index = 1
  for (const node of nodes) {
    if (!node.id) continue
    const match = new RegExp(`^${prefix}_(\\d+)$`).exec(node.id)
    if (match) index = Math.max(index, Number(match[1]) + 1)
  }
  let id = `${prefix}_${index}`
  while (taken.has(id)) {
    index += 1
    id = `${prefix}_${index}`
  }
  const base = { ...meta.create(), id }
  if (meta.request) {
    return { ...base, name: id }
  }
  return { ...base, name: `${meta.label} ${index}` }
}

/** 节点卡片与面板用的一行摘要 */
export function nodeSummary(node: V1FlowNode): string {
  switch (node.type) {
    case NODE_TYPE.HTTP_REQUEST: {
      const http = node.http
      if (!http) return translate('cases.node.summary.httpUnconfigured')
      const method = http.method || 'GET'
      const target = http.url || http.path || http.host || '/'
      return `${method} ${target}`
    }
    case NODE_TYPE.GRPC_REQUEST: {
      const grpc = node.grpc
      if (!grpc) return translate('cases.node.summary.grpcUnconfigured')
      const service = grpc.service || ''
      const method = grpc.method || ''
      if (!service && !method) return grpc.proto_file || translate('cases.node.summary.grpcNoService')
      return `${service}${service && method ? '/' : ''}${method}`
    }
    case NODE_TYPE.WS_SESSION: {
      const ws = node.ws
      if (!ws) return translate('cases.node.summary.wsUnconfigured')
      const request = ws.request ?? {}
      const url = request.url || request.path || request.host || translate('cases.node.summary.wsNoUrl')
      return request.body ? `${url} · ${request.body.slice(0, 24)}` : url
    }
    case NODE_TYPE.KAFKA_REQUEST: {
      const kafka = node.kafka
      if (!kafka) return translate('cases.node.summary.kafkaUnconfigured')
      const topic = kafka.topic || translate('cases.node.summary.kafkaNoTopic')
      const key = kafka.key ? ` · key ${kafka.key}` : ''
      return `KAFKA ${topic}${key}`
    }
    case NODE_TYPE.REDIS_COMMAND: {
      const redis = node.redis
      if (!redis) return translate('cases.node.summary.redisUnconfigured')
      const parts = [redis.command ?? '', ...(redis.args ?? [])].filter(Boolean)
      return parts.length > 0 ? `REDIS ${parts.join(' ')}` : translate('cases.node.summary.redisUnconfigured')
    }
    case NODE_TYPE.MQTT_PUBLISH: {
      const mqtt = node.mqtt
      if (!mqtt) return translate('cases.node.summary.mqttUnconfigured')
      return `PUBLISH ${mqtt.topic || translate('cases.node.summary.mqttNoTopic')}`
    }
    case NODE_TYPE.SOCKET_REQUEST: {
      const socket = node.socket
      const target = socket?.url || translate('cases.node.summary.socketNoUrl')
      return socket?.body ? `${target} · ${socket.body.slice(0, 24)}` : target
    }
    case NODE_TYPE.WAIT:
      return node.wait?.duration
        ? translate('cases.node.summary.waitDuration', { duration: node.wait.duration })
        : translate('cases.node.summary.waitUnset')
    case NODE_TYPE.SCRIPT: {
      const script = node.script
      if (!script) return translate('cases.node.summary.scriptUnconfigured')
      const hooks = [
        script.request || script.file ? translate('cases.node.summary.hookRequest') : '',
        script.response || script.response_file ? translate('cases.node.summary.hookResponse') : '',
        script.on_tick || script.on_tick_file ? translate('cases.node.summary.hookTick') : '',
        script.exec?.command?.length ? translate('cases.node.summary.hookCommand') : '',
      ].filter(Boolean)
      return `${script.engine || translate('cases.node.summary.scriptEngineFallback')} · ${hooks.length > 0 ? hooks.join(' / ') : translate('cases.node.summary.noHooks')}`
    }
    case NODE_TYPE.EXTRACT: {
      const ex = node.extract
      if (!ex) return translate('cases.node.summary.extractUnconfigured')
      const kind = (ex.type || 'jsonpath').toLowerCase()
      const expr =
        kind === 'regex'
          ? ex.regex
          : kind === 'header'
            ? ex.header
            : kind === 'expression'
              ? ex.expression
              : kind === 'boundary'
                ? `${ex.left_boundary ?? ''}…${ex.right_boundary ?? ''}`
                : kind === 'css'
                  ? `${ex.selector ?? ''}${ex.attribute ? ` @${ex.attribute}` : ''}`
                  : ex.jsonpath
      return `${ex.name || translate('cases.node.summary.variable')} ← ${kind.toUpperCase()} ${expr || ''}`.trim()
    }
    case NODE_TYPE.ASSERT: {
      const count = node.assert?.rules?.length ?? 0
      return count > 0
        ? translate('cases.node.summary.assertRules', { count })
        : translate('cases.node.summary.noAssertRules')
    }
    case NODE_TYPE.SET_VARIABLE: {
      const vars = node.set_variable?.variables ?? []
      if (vars.length === 0) return translate('cases.node.summary.noVariables')
      const first = vars[0]
      const valueText =
        typeof first.value === 'string' ? first.value : JSON.stringify(first.value ?? '')
      const suffix = vars.length > 1 ? translate('cases.node.summary.moreVariables', { count: vars.length }) : ''
      return `${first.name || translate('cases.node.summary.variable')} = ${valueText}${suffix}`
    }
    case NODE_TYPE.LOOP:
      return translate('cases.node.summary.loopTimes', { times: node.loop?.times ?? 0 })
    case NODE_TYPE.BRANCH:
      return node.branch?.condition
        ? translate('cases.node.summary.condition', { condition: node.branch.condition })
        : translate('cases.node.summary.conditionUnset')
    case NODE_TYPE.PARALLEL: {
      const concurrency = node.parallel?.concurrency ?? 0
      return concurrency > 0
        ? translate('cases.node.summary.parallelism', { count: concurrency })
        : translate('cases.node.summary.parallelUnlimited')
    }
    case NODE_TYPE.ONCE:
      return translate('cases.node.summary.oncePerVU')
    case NODE_TYPE.SUBFLOW:
      return node.subflow?.flow_id
        ? translate('cases.node.summary.subflowRef', { id: node.subflow.flow_id })
        : node.subflow?.flow
          ? translate('cases.node.summary.subflowInline', { count: node.subflow.flow.nodes?.length ?? 0 })
          : translate('cases.node.summary.subflowUnset')
    case NODE_TYPE.CHAOS_INJECT: {
      const chaos = node.chaos
      if (!chaos) return translate('cases.node.summary.chaosUnconfigured')
      const parts = [
        chaos.latency ? translate('cases.node.summary.chaosLatency', { value: chaos.latency }) : '',
        chaos.error_rate
          ? translate('cases.node.summary.chaosErrorRate', { value: Math.round(chaos.error_rate * 100) })
          : '',
        chaos.drop_rate
          ? translate('cases.node.summary.chaosDropRate', { value: Math.round(chaos.drop_rate * 100) })
          : '',
      ].filter(Boolean)
      return parts.length > 0
        ? parts.join(' · ')
        : chaos.enabled
          ? translate('cases.node.summary.chaosEnabled')
          : translate('cases.node.summary.chaosDisabled')
    }
    default:
      return translate('cases.node.summary.unknown')
  }
}
