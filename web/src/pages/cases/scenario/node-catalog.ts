/**
 * 积木目录：分组、默认配置与摘要
 *
 * 与 pb/business.proto 的 FlowNodeType 一一对应（第一版覆盖全部控制块，D6）。
 * 左侧面板、画布节点卡片与检查器都从这里取类型信息，避免多个地方各写一份中文名。
 *
 * [EN] Node catalog: palette groups, default configs and summaries for every FlowNodeType.
 */
import {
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
import { V1FlowNodeType } from '@/lib/api/business'
import type { V1FlowNode } from '@/lib/api/business'

export const NODE_TYPE = {
  HTTP_REQUEST: V1FlowNodeType.FLOW_NODE_TYPE_HTTP_REQUEST,
  GRPC_REQUEST: V1FlowNodeType.FLOW_NODE_TYPE_GRPC_REQUEST,
  WS_SESSION: V1FlowNodeType.FLOW_NODE_TYPE_WS_SESSION,
  KAFKA_REQUEST: V1FlowNodeType.FLOW_NODE_TYPE_KAFKA_REQUEST,
  REDIS_COMMAND: V1FlowNodeType.FLOW_NODE_TYPE_REDIS_COMMAND,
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

export type PaletteGroup = '请求' | '控制流' | '数据' | '脚本' | '故障' | '复用'

export const GROUP_ORDER: PaletteGroup[] = ['请求', '控制流', '数据', '脚本', '故障', '复用']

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
    label: 'HTTP 请求',
    group: '请求',
    description: '发送一次 HTTP 请求，可带断言、提取器、处理器与脚本钩子',
    icon: IconWorld,
    tone: 'bg-sky-500 text-sky-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.HTTP_REQUEST),
  },
  [NODE_TYPE.GRPC_REQUEST]: {
    type: NODE_TYPE.GRPC_REQUEST,
    short: 'GRPC_REQUEST',
    label: 'gRPC 请求',
    group: '请求',
    description: 'gRPC 一元或流式调用，支持反射与 proto 文件',
    icon: IconServer,
    tone: 'bg-indigo-500 text-indigo-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.GRPC_REQUEST),
  },
  [NODE_TYPE.WS_SESSION]: {
    type: NODE_TYPE.WS_SESSION,
    label: 'WebSocket 会话',
    short: 'WS_SESSION',
    group: '请求',
    description: '建立 WebSocket 连接并按顺序发送消息',
    icon: IconPlugConnected,
    tone: 'bg-cyan-500 text-cyan-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.WS_SESSION),
  },
  [NODE_TYPE.KAFKA_REQUEST]: {
    type: NODE_TYPE.KAFKA_REQUEST,
    label: 'Kafka 消息',
    short: 'KAFKA_REQUEST',
    group: '请求',
    description: '按 Kafka 协议发送消息到 topic，支持分区键模板与消息体渲染',
    icon: IconSend,
    tone: 'bg-sky-500 text-sky-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.KAFKA_REQUEST),
  },
  [NODE_TYPE.REDIS_COMMAND]: {
    type: NODE_TYPE.REDIS_COMMAND,
    label: 'Redis 命令',
    short: 'REDIS_COMMAND',
    group: '请求',
    description: '按 Redis 协议执行命令，支持追加参数与变量渲染',
    icon: IconDatabase,
    tone: 'bg-red-500 text-red-600',
    request: true,
    create: () => defaultNodeConfig(NODE_TYPE.REDIS_COMMAND),
  },
  [NODE_TYPE.LOOP]: {
    type: NODE_TYPE.LOOP,
    short: 'LOOP',
    label: '循环块',
    group: '控制流',
    description: '下游请求重复执行 times 次（与节点自身 repeat 相乘）',
    icon: IconRepeat,
    tone: 'bg-amber-500 text-amber-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.LOOP),
  },
  [NODE_TYPE.BRANCH]: {
    type: NODE_TYPE.BRANCH,
    short: 'BRANCH',
    label: '分支块',
    group: '控制流',
    description: '条件为真时下游才执行；条件沿图向下继承',
    icon: IconGitBranch,
    tone: 'bg-orange-500 text-orange-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.BRANCH),
  },
  [NODE_TYPE.PARALLEL]: {
    type: NODE_TYPE.PARALLEL,
    short: 'PARALLEL',
    label: '并行块',
    group: '控制流',
    description: '下游分支互不依赖时并行执行，concurrency 为 0 表示不限',
    icon: IconLayoutColumns,
    tone: 'bg-teal-500 text-teal-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.PARALLEL),
  },
  [NODE_TYPE.ONCE]: {
    type: NODE_TYPE.ONCE,
    short: 'ONCE',
    label: '仅一次块',
    group: '控制流',
    description: '下游请求每个虚拟用户整个生命周期只执行一次',
    icon: IconCheck,
    tone: 'bg-emerald-500 text-emerald-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.ONCE),
  },
  [NODE_TYPE.WAIT]: {
    type: NODE_TYPE.WAIT,
    short: 'WAIT',
    label: '等待',
    group: '控制流',
    description: '给上游请求追加思考时间；无上游时落到全局 think_time',
    icon: IconClock,
    tone: 'bg-yellow-500 text-yellow-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.WAIT),
  },
  [NODE_TYPE.EXTRACT]: {
    type: NODE_TYPE.EXTRACT,
    short: 'EXTRACT',
    label: '变量提取',
    group: '数据',
    description: '从上游请求的响应中提取变量，供后续节点引用',
    icon: IconVariable,
    tone: 'bg-violet-500 text-violet-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.EXTRACT),
  },
  [NODE_TYPE.ASSERT]: {
    type: NODE_TYPE.ASSERT,
    short: 'ASSERT',
    label: '断言',
    group: '数据',
    description: '给上游请求追加断言规则：状态码、响应体、响应头、耗时等',
    icon: IconChecklist,
    tone: 'bg-fuchsia-500 text-fuchsia-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.ASSERT),
  },
  [NODE_TYPE.SET_VARIABLE]: {
    type: NODE_TYPE.SET_VARIABLE,
    short: 'SET_VARIABLE',
    label: '设置变量',
    group: '数据',
    description: '写入或覆盖流程变量，值支持任意 JSON 类型',
    icon: IconBraces,
    tone: 'bg-purple-500 text-purple-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.SET_VARIABLE),
  },
  [NODE_TYPE.SCRIPT]: {
    type: NODE_TYPE.SCRIPT,
    short: 'SCRIPT',
    label: '脚本钩子',
    group: '脚本',
    description: '挂到上游请求的请求/响应钩子，或作为全局脚本与定时脚本',
    icon: IconCode,
    tone: 'bg-rose-500 text-rose-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.SCRIPT),
  },
  [NODE_TYPE.CHAOS_INJECT]: {
    type: NODE_TYPE.CHAOS_INJECT,
    short: 'CHAOS_INJECT',
    label: '混沌注入',
    group: '故障',
    description: '注入延迟、错误与连接中断；整个流程只允许一个混沌来源',
    icon: IconBug,
    tone: 'bg-red-500 text-red-600',
    request: false,
    create: () => defaultNodeConfig(NODE_TYPE.CHAOS_INJECT),
  },
  [NODE_TYPE.SUBFLOW]: {
    type: NODE_TYPE.SUBFLOW,
    short: 'SUBFLOW',
    label: '子流程',
    group: '复用',
    description: '引用或内嵌另一段流程，编译时展开并重连上下游',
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
    label: '未知节点',
    group: '控制流',
    description: '未识别的节点类型',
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
      if (!http) return '未配置请求'
      const method = http.method || 'GET'
      const target = http.url || http.path || http.host || '/'
      return `${method} ${target}`
    }
    case NODE_TYPE.GRPC_REQUEST: {
      const grpc = node.grpc
      if (!grpc) return '未配置 gRPC'
      const service = grpc.service || ''
      const method = grpc.method || ''
      if (!service && !method) return grpc.proto_file || '未配置服务与方法'
      return `${service}${service && method ? '/' : ''}${method}`
    }
    case NODE_TYPE.WS_SESSION: {
      const ws = node.ws
      if (!ws) return '未配置 WebSocket'
      const request = ws.request ?? {}
      const url = request.url || request.path || request.host || '未配置地址'
      return request.body ? `${url} · ${request.body.slice(0, 24)}` : url
    }
    case NODE_TYPE.KAFKA_REQUEST: {
      const kafka = node.kafka
      if (!kafka) return '未配置 Kafka 消息'
      const topic = kafka.topic || '未配置 Topic'
      const key = kafka.key ? ` · key ${kafka.key}` : ''
      return `KAFKA ${topic}${key}`
    }
    case NODE_TYPE.REDIS_COMMAND: {
      const redis = node.redis
      if (!redis) return '未配置 Redis 命令'
      const parts = [redis.command ?? '', ...(redis.args ?? [])].filter(Boolean)
      return parts.length > 0 ? `REDIS ${parts.join(' ')}` : '未配置 Redis 命令'
    }
    case NODE_TYPE.WAIT:
      return node.wait?.duration ? `等待 ${node.wait.duration}` : '等待时长未设置'
    case NODE_TYPE.SCRIPT: {
      const script = node.script
      if (!script) return '未配置脚本'
      const hooks = [
        script.request || script.file ? '请求钩子' : '',
        script.response || script.response_file ? '响应钩子' : '',
        script.on_tick || script.on_tick_file ? '定时脚本' : '',
        script.exec?.command?.length ? '外部命令' : '',
      ].filter(Boolean)
      return `${script.engine || '脚本'} · ${hooks.length > 0 ? hooks.join(' / ') : '未填写钩子'}`
    }
    case NODE_TYPE.EXTRACT: {
      const ex = node.extract
      if (!ex) return '未配置提取器'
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
                : ex.jsonpath
      return `${ex.name || '变量'} ← ${kind.toUpperCase()} ${expr || ''}`.trim()
    }
    case NODE_TYPE.ASSERT: {
      const count = node.assert?.rules?.length ?? 0
      return count > 0 ? `${count} 条断言规则` : '还没有断言规则'
    }
    case NODE_TYPE.SET_VARIABLE: {
      const vars = node.set_variable?.variables ?? []
      if (vars.length === 0) return '还没有变量'
      const first = vars[0]
      const valueText =
        typeof first.value === 'string' ? first.value : JSON.stringify(first.value ?? '')
      const suffix = vars.length > 1 ? ` 等 ${vars.length} 个` : ''
      return `${first.name || '变量'} = ${valueText}${suffix}`
    }
    case NODE_TYPE.LOOP:
      return `循环 ${node.loop?.times ?? 0} 次`
    case NODE_TYPE.BRANCH:
      return node.branch?.condition ? `条件：${node.branch.condition}` : '条件未设置'
    case NODE_TYPE.PARALLEL: {
      const concurrency = node.parallel?.concurrency ?? 0
      return concurrency > 0 ? `并行度 ${concurrency}` : '并行（不限并发）'
    }
    case NODE_TYPE.ONCE:
      return '每个虚拟用户仅执行一次'
    case NODE_TYPE.SUBFLOW:
      return node.subflow?.flow_id
        ? `引用 ${node.subflow.flow_id}`
        : node.subflow?.flow
          ? `内嵌子流程（${node.subflow.flow.nodes?.length ?? 0} 节点）`
          : '未设置子流程引用'
    case NODE_TYPE.CHAOS_INJECT: {
      const chaos = node.chaos
      if (!chaos) return '未配置混沌'
      const parts = [
        chaos.latency ? `延迟 ${chaos.latency}` : '',
        chaos.error_rate ? `错误率 ${Math.round(chaos.error_rate * 100)}%` : '',
        chaos.drop_rate ? `断连率 ${Math.round(chaos.drop_rate * 100)}%` : '',
      ].filter(Boolean)
      return parts.length > 0 ? parts.join(' · ') : chaos.enabled ? '混沌已启用' : '混沌未启用'
    }
    default:
      return '未识别的节点'
  }
}
