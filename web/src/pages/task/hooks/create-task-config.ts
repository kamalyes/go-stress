import yaml from 'js-yaml'
import type { DataSource, GRPCProbeResult } from '@/lib/api'
import type { V1FlowSocketConfig } from '@/lib/api/business'
import { Field, Panel, PanelHead } from '@/components/ui'
import { translate } from '@/lib/i18n'
import { getFunctionCatalog, templateFunctions } from '@/lib/template-functions'

export type Mode = 'form' | 'config'
export type VerifyType = 'STATUS_CODE' | 'JSONPATH' | 'CONTAINS'
export type ExtractorType = 'jsonpath' | 'regex' | 'header'
export type ProcessorKind = 'sql' | 'redis' | 'kafka'
export type ProcessorMode = 'produce' | 'consume'
export type ErrorPolicy = 'continue' | 'stop'

export interface FormState {
  protocol: string
  method: string
  url: string
  path: string
  concurrency: number
  requests: number
  duration: number
  timeout: number
  rampUp: number
  body: string
  /** gRPC 专属：反射模式下只需 service + method */
  grpcService: string
  grpcMethod: string
  grpcReflection: boolean
  grpcProtoFile: string
  grpcTLS: boolean
  grpcInsecure: boolean
  /** 编解码：json 走 protojson，binary 是 base64 的 protobuf 线格式 */
  grpcCodec: 'json' | 'binary'
  /** 流式方法的消息条数：客户端流为发送数，服务端流为最多保留的响应数 */
  grpcStreamMessages: number
  /** 客户端流相邻消息的发送间隔（毫秒），0 表示连发 */
  grpcStreamInterval: number
  /** Kafka 专属：broker 列表（逗号分隔）、目标 topic、分区键模板 */
  kafkaBrokers: string
  kafkaTopic: string
  kafkaKey: string
  /** raw 原样字节；protobuf 按 protojson 解析请求体后序列化为二进制 */
  kafkaCodec: 'raw' | 'protobuf'
  kafkaProtoFile: string
  kafkaMessageType: string
  kafkaCompression: string
  kafkaAcks: string
  /** 热点倾斜比例（0-1）与热点分区键列表（逗号分隔） */
  kafkaHotKeyRatio: number
  kafkaHotKeys: string
  /** 非空时只允许发往这些 topic（逗号分隔） */
  kafkaAllowedTopics: string
  /** Redis 专属：连接、连接池与命令 */
  redisAddr: string
  redisUsername: string
  redisPassword: string
  redisDB: number
  redisPoolSize: number
  redisCommand: string
  /** 追加参数：每行一个，保留参数内空格 */
  redisArgs: string
  /** MQTT 专属：broker、默认 topic、账号与 QoS；消息内容复用 body */
  mqttBroker: string
  mqttTopic: string
  mqttUsername: string
  mqttPassword: string
  mqttQos: number
  /** 原生 Socket 专属：编码与分帧；目标复用 url，载荷复用 body */
  socket: V1FlowSocketConfig
  /** 混沌注入：概率按百分比填写，生成配置时换算成 0-1 */
  chaosEnabled: boolean
  chaosLatency: number
  chaosJitter: number
  chaosErrorRate: number
  chaosDropRate: number
  chaosMessage: string
}

export interface HeaderRow {
  key: string
  value: string
}

/** 静态变量（常量）草稿：任务加载时求值，可在 URL / Header / Body 里用 {{.变量名}} 引用 */
export interface VariableRow {
  key: string
  value: string
}

/** 自定义函数草稿：支持模板表达式与 js/lua/go/python/exec 脚本，模板里直接 {{函数名 参数...}} 调用 */
export interface CustomFunctionRow {
  key: string
  /** template | js | lua | go | python | exec */
  lang: string
  params: string
  /** lang=template 时使用 */
  template: string
  /** lang 为脚本语言时使用，返回值写入 vars.__result */
  code: string
  /** lang=exec 时的启动命令（逗号分隔） */
  command: string
  description: string
}

export interface VerifyRule {
  type: VerifyType
  expect: string
  jsonpath: string
}

export interface Extractor {
  name: string
  type: ExtractorType
  value: string
}

/** 数据源连接草稿：字段按类型取用，切换类型时不丢已填内容 */
export interface ConnectionDraft {
  id: string
  name: string
  kind: ProcessorKind
  driver: string
  dsn: string
  addr: string
  password: string
  db: string
  brokers: string
}

/** 前置/后置处理器草稿，字段含义见 config/processor.go */
export interface ProcessorDraft {
  id: string
  kind: ProcessorKind
  name: string
  connection: string
  query: string
  command: string
  args: string
  output: string
  outputVariables: string
  timeout: number
  onError: ErrorPolicy
  enabled: boolean
  mode: ProcessorMode
  topic: string
  key: string
  value: string
  readCount: number
}

export const PROCESSOR_KIND_LABEL: Record<ProcessorKind, string> = {
  sql: 'task.processor.kind.sql',
  redis: 'task.processor.kind.redis',
  kafka: 'task.processor.kind.kafka',
}

export const PROCESSOR_KIND_HINT: Record<ProcessorKind, string> = {
  sql: 'task.processor.hint.sql',
  redis: 'task.processor.hint.redis',
  kafka: 'task.processor.hint.kafka',
}

export type ScriptEngine = 'lua' | 'js' | 'go' | 'exec'

/** 脚本钩子草稿：字段与 config/script.go 的 ScriptConfig 对齐 */
export interface ScriptDraft {
  enabled: boolean
  engine: ScriptEngine
  timeout: string
  request: string
  response: string
  /** exec 专用：每行一个启动参数 */
  command: string
  /** exec 专用：每行一个 KEY=VALUE */
  env: string
}

export const SCRIPT_ENGINES: ScriptEngine[] = ['lua', 'js', 'go', 'exec']

export const SCRIPT_ENGINE_LABEL: Record<ScriptEngine, string> = {
  lua: 'task.script.engine.lua',
  js: 'task.script.engine.js',
  go: 'task.script.engine.go',
  exec: 'task.script.engine.exec',
}

export const DEFAULT_SCRIPT: ScriptDraft = {
  enabled: false,
  engine: 'lua',
  timeout: '50ms',
  request: '',
  response: '',
  command: '',
  env: '',
}

// 后端只有 http 协议：https 由 URL scheme 决定，不单独作为协议类型（否则执行器会报不支持的协议）
// [EN] The backend only knows "http"; HTTPS is selected by URL scheme, not a separate protocol value.
export const PROTOCOLS = ['http', 'grpc', 'websocket', 'kafka', 'redis', 'mqtt', 'socket']
export const METHODS = ['GET', 'POST', 'PUT', 'DELETE', 'PATCH']

export const DEFAULT_FORM: FormState = {
  protocol: 'http',
  method: 'GET',
  url: 'https://api.example.com',
  path: '',
  concurrency: 2,
  requests: 10,
  duration: 0,
  timeout: 30,
  rampUp: 0,
  body: '',
  grpcService: '',
  grpcMethod: '',
  grpcReflection: true,
  grpcProtoFile: '',
  grpcTLS: false,
  grpcInsecure: false,
  grpcCodec: 'json',
  grpcStreamMessages: 1,
  grpcStreamInterval: 0,
  kafkaBrokers: '127.0.0.1:9092',
  kafkaTopic: '',
  kafkaKey: '',
  kafkaCodec: 'raw',
  kafkaProtoFile: '',
  kafkaMessageType: '',
  kafkaCompression: 'none',
  kafkaAcks: 'all',
  kafkaHotKeyRatio: 0,
  kafkaHotKeys: '',
  kafkaAllowedTopics: '',
  redisAddr: '127.0.0.1:6379',
  redisUsername: '',
  redisPassword: '',
  redisDB: 0,
  redisPoolSize: 200,
  redisCommand: '',
  redisArgs: '',
  mqttBroker: 'tcp://127.0.0.1:1883',
  mqttTopic: '',
  mqttUsername: '',
  mqttPassword: '',
  mqttQos: 1,
  socket: {},
  chaosEnabled: false,
  chaosLatency: 0,
  chaosJitter: 0,
  chaosErrorRate: 0,
  chaosDropRate: 0,
  chaosMessage: '',
}

/** 新建任务的初始 YAML：注释按当前语言生成 */
export function defaultConfig(): string {
  return `protocol: http
url: https://api.example.com
method: GET
concurrency: 2
requests: 10
duration: 60s
timeout: 30s
headers:
  Content-Type: application/json

# ${translate('task.template.variables')}
# variables:
#   tenant: demo

# ${translate('task.template.functions')}
# functions:
#   sign:
#     params: [secret, data]
#     template: '{{hmacSHA256Base64 .secret .data}}'
#     description: ${translate('task.template.signDescription')}
#   requestId:
#     template: '{{randomUUID}}'

# ${translate('task.template.connections')}
# connections:
#   cache:
#     type: redis
#     addr: 127.0.0.1:6379
#     password: "\${REDIS_PASSWORD}"

# ${translate('task.template.preProcessors')}
# pre_processors:
#   - type: sql
#     connection: main_db
#     query: "SELECT id FROM users WHERE id = {{randomInt 1 100}} LIMIT 1"
#     output_variables: [id]

# ${translate('task.template.postProcessors')}
# post_processors:
#   - type: redis
#     connection: cache
#     command: SETEX
#     args: ["user:{{.id}}", "60", "{{.response_body}}"]

# ${translate('task.template.script')}
# script:
#   engine: lua
#   timeout: 50ms
#   request: |
#     req.headers["X-Sign"] = hmacSHA256(vars.app_secret, req.body)
#   response: |
#     vars.code = tostring(resp.status)
`
}

export const YAML_DUMP_OPTIONS: yaml.DumpOptions = { indent: 2, lineWidth: 120, noRefs: true }

/** 逗号/顿号/换行分隔的列表，空项丢弃 */
export function splitList(value: string): string[] {
  return value
    .split(/[,，\n]/)
    .map(item => item.trim())
    .filter(Boolean)
}

let draftSeq = 0

/** 草稿 id 只用于 React 列表 key，不进配置 */
export function draftId(prefix: string): string {
  draftSeq += 1
  return `${prefix}-${draftSeq}`
}

export function newConnectionDraft(kind: ProcessorKind, existing: ConnectionDraft[]): ConnectionDraft {
  const defaults: Record<ProcessorKind, string> = {
    sql: 'main_db',
    redis: 'main_cache',
    kafka: 'main_mq',
  }
  const base = defaults[kind]
  let name = base
  let index = 2
  while (existing.some(item => item.name === name)) {
    name = `${base}_${index}`
    index += 1
  }
  return {
    id: draftId('conn'),
    name,
    kind,
    driver: 'mysql',
    dsn: '',
    addr: '127.0.0.1:6379',
    password: '',
    db: '0',
    brokers: '127.0.0.1:9092',
  }
}

/** 公共数据源 → 本任务的连接草稿（装配即拷贝，任务与数据源库不再耦合） */
export function draftFromDataSource(item: DataSource): ConnectionDraft {
  return {
    id: draftId('conn'),
    name: item.name,
    kind: item.type,
    driver: item.driver || 'mysql',
    dsn: item.dsn || '',
    addr: item.addr || '',
    password: item.password || '',
    db: String(item.db ?? 0),
    brokers: (item.brokers ?? []).join(','),
  }
}

export function newProcessorDraft(kind: ProcessorKind, connections: ConnectionDraft[]): ProcessorDraft {
  const connection = connections.find(item => item.kind === kind)?.name ?? ''
  return {
    id: draftId('proc'),
    kind,
    name: '',
    connection,
    query: kind === 'sql' ? 'SELECT 1 AS one' : '',
    command: kind === 'redis' ? 'GET' : '',
    args: '',
    output: '',
    outputVariables: '',
    timeout: 3,
    onError: 'continue',
    enabled: true,
    mode: 'produce',
    topic: '',
    key: '',
    value: '',
    readCount: 1,
  }
}

/** 连接草稿转成后端的 connections 段 */
export function buildConnections(connections: ConnectionDraft[]): Record<string, unknown> {
  const result: Record<string, unknown> = {}
  for (const conn of connections) {
    const name = conn.name.trim()
    if (!name) continue
    if (conn.kind === 'sql') {
      const item: Record<string, unknown> = { type: 'sql', dsn: conn.dsn.trim() }
      if (conn.driver.trim() && conn.driver !== 'auto') item.driver = conn.driver.trim()
      result[name] = item
      continue
    }
    if (conn.kind === 'redis') {
      const item: Record<string, unknown> = { type: 'redis', addr: conn.addr.trim() }
      if (conn.password.trim()) item.password = conn.password.trim()
      if (conn.db.trim()) item.db = Number(conn.db)
      result[name] = item
      continue
    }
    result[name] = { type: 'kafka', brokers: splitList(conn.brokers) }
  }
  return result
}

/** 处理器草稿转成后端认识的结构（字段与 config/processor.go 一一对应） */
export function buildProcessors(processors: ProcessorDraft[]): Array<Record<string, unknown>> {
  return processors.map(processor => {
    const item: Record<string, unknown> = {
      type: processor.kind,
      connection: processor.connection.trim(),
      enabled: processor.enabled,
      on_error: processor.onError,
      timeout: `${processor.timeout}s`,
    }
    if (processor.name.trim()) item.name = processor.name.trim()
    if (processor.output.trim()) item.output = processor.output.trim()

    if (processor.kind === 'sql') {
      item.query = processor.query.trim()
      const columns = splitList(processor.outputVariables)
      if (columns.length > 0) item.output_variables = columns
      return item
    }

    if (processor.kind === 'redis') {
      item.command = processor.command.trim()
      const args = processor.args
        .split('\n')
        .map(line => line.trim())
        .filter(Boolean)
      if (args.length > 0) item.args = args
      return item
    }

    item.mode = processor.mode
    item.topic = processor.topic.trim()
    if (processor.mode === 'produce') {
      if (processor.key.trim()) item.key = processor.key.trim()
      item.value = processor.value
    } else {
      item.read_count = processor.readCount
    }
    return item
  })
}

/** 静态变量名校验：空行忽略，重名与非法标识符直接报出 */
export function checkVariables(variables: VariableRow[]): string | null {
  const seen = new Set<string>()
  for (const row of variables) {
    const name = row.key.trim()
    if (!name) continue
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(name)) {
      return translate('task.config.error.variableInvalid', { name })
    }
    if (seen.has(name)) return translate('task.config.error.variableDuplicate', { name })
    seen.add(name)
  }
  return null
}

/** 自定义函数支持的语言 */
export const CUSTOM_FUNCTION_LANGS = [
  { value: 'template', labelKey: 'task.lang.template' },
  { value: 'js', labelKey: 'task.lang.js' },
  { value: 'lua', labelKey: 'task.lang.lua' },
  { value: 'go', labelKey: 'task.lang.go' },
  { value: 'python', labelKey: 'task.lang.python' },
  { value: 'exec', labelKey: 'task.lang.exec' },
] as const

const CUSTOM_FUNCTION_LANG_VALUES = new Set<string>(CUSTOM_FUNCTION_LANGS.map(item => item.value))

/** 自定义函数校验：名字合法、不与内置函数重名、参数合法且不重复、函数体非空 */
export function checkFunctions(functions: CustomFunctionRow[]): string | null {
  const builtin = new Set(templateFunctions(getFunctionCatalog()).map(item => item.name))
  const seen = new Set<string>()
  const reservedParams = new Set(['Env', 'Variables', 'Seq', 'Time', '__result'])
  for (const row of functions) {
    const name = row.key.trim()
    if (!name) continue
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(name)) {
      return translate('task.config.error.functionInvalid', { name })
    }
    if (builtin.has(name)) return translate('task.config.error.functionBuiltin', { name })
    if (seen.has(name)) return translate('task.config.error.functionDuplicate', { name })
    seen.add(name)
    const lang = (row.lang || 'template').trim()
    if (!CUSTOM_FUNCTION_LANG_VALUES.has(lang)) {
      return translate('task.config.error.functionLangUnsupported', { name, lang })
    }
    if (lang === 'template') {
      if (!row.template.trim()) return translate('task.config.error.functionMissingTemplate', { name })
    } else {
      if (!row.code.trim()) return translate('task.config.error.functionMissingCode', { name })
      if (lang === 'exec' && splitList(row.command).length === 0) {
        return translate('task.config.error.functionExecCommand', { name })
      }
    }
    const params = splitList(row.params)
    const seenParams = new Set<string>()
    for (const param of params) {
      if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(param)) {
        return translate('task.config.error.functionParamInvalid', { name, param })
      }
      if (reservedParams.has(param)) {
        return translate('task.config.error.functionParamReserved', { name, param })
      }
      if (seenParams.has(param)) return translate('task.config.error.functionParamDuplicate', { name, param })
      seenParams.add(param)
    }
  }
  return null
}

/** 自定义函数草稿转成后端 functions 段 */
export function buildFunctions(functions: CustomFunctionRow[]): Record<string, unknown> {
  const result: Record<string, unknown> = {}
  for (const row of functions) {
    const name = row.key.trim()
    if (!name) continue
    const lang = (row.lang || 'template').trim()
    const item: Record<string, unknown> = {}
    if (lang !== 'template') item.lang = lang
    if (lang === 'template') {
      item.template = row.template
    } else {
      item.code = row.code
      if (lang === 'exec') {
        const command = splitList(row.command)
        if (command.length > 0) item.command = command
      }
    }
    const params = splitList(row.params)
    if (params.length > 0) item.params = params
    if (row.description.trim()) item.description = row.description.trim()
    result[name] = item
  }
  return result
}

/** 提交前做一遍与后端同口径的检查，避免来回一趟才发现少填 */
export function checkProcessors(connections: ConnectionDraft[], processors: ProcessorDraft[]): string | null {
  const names = new Set(connections.map(item => item.name.trim()).filter(Boolean))

  for (const processor of processors) {
    const label = translate('task.config.error.processorLabel', {
      kind: translate(PROCESSOR_KIND_LABEL[processor.kind]),
      name: processor.name.trim() ? `「${processor.name.trim()}」` : '',
    })
    if (!processor.connection.trim()) return translate('task.config.error.processorNoConnection', { label })
    if (!names.has(processor.connection.trim())) {
      return translate('task.config.error.processorConnectionMissing', {
        label,
        connection: processor.connection.trim(),
      })
    }
    if (processor.kind === 'sql') {
      if (!processor.query.trim()) return translate('task.config.error.processorMissingSql', { label })
      if (!processor.output.trim() && splitList(processor.outputVariables).length === 0) {
        return translate('task.config.error.processorMissingOutput', { label })
      }
    }
    if (processor.kind === 'redis' && !processor.command.trim()) {
      return translate('task.config.error.processorMissingRedisCommand', { label })
    }
    if (processor.kind === 'kafka') {
      if (!processor.topic.trim()) return translate('task.config.error.processorMissingTopic', { label })
      if (processor.mode === 'produce' && !processor.value.trim()) {
        return translate('task.config.error.processorMissingValue', { label })
      }
      if (processor.mode === 'consume' && !processor.output.trim()) {
        return translate('task.config.error.processorMissingResultVar', { label })
      }
    }
  }

  for (const conn of connections) {
    const name = conn.name.trim()
    if (!name) continue
    if (conn.kind === 'sql' && !conn.dsn.trim()) return translate('task.config.error.connectionMissingDsn', { name })
    if (conn.kind === 'redis' && !conn.addr.trim()) return translate('task.config.error.connectionMissingAddr', { name })
    if (conn.kind === 'kafka' && splitList(conn.brokers).length === 0) {
      return translate('task.config.error.connectionMissingBroker', { name })
    }
  }
  return null
}

/** 表单态转成后端 Loader 认识的配置对象 */
export function buildConfig(
  form: FormState,
  headers: HeaderRow[],
  verify: VerifyRule[],
  extractors: Extractor[],
  connections: ConnectionDraft[],
  preProcessors: ProcessorDraft[],
  postProcessors: ProcessorDraft[],
  script: ScriptDraft,
  variables: VariableRow[] = [],
  functions: CustomFunctionRow[] = [],
): Record<string, unknown> {
  const isGRPC = form.protocol === 'grpc'
  const isKafka = form.protocol === 'kafka'
  const isRedis = form.protocol === 'redis'
  const isMQTT = form.protocol === 'mqtt'
  const isWebSocket = form.protocol === 'websocket'
  const isSocket = form.protocol === 'socket'
  const config: Record<string, unknown> = {
    protocol: form.protocol,
    concurrency: form.concurrency,
    timeout: `${form.timeout}s`,
  }
  // 后端 duration > 0 时会清空 requests：两个都写会让请求数静默失效，这里只写真正生效的那个
  // [EN] Backend clears requests when duration > 0; only emit the effective load setting.
  if (form.duration > 0) {
    config.duration = `${form.duration}s`
  } else {
    config.requests = form.requests
  }

  const headerMap: Record<string, string> = {}
  for (const row of headers) {
    if (row.key.trim()) headerMap[row.key.trim()] = row.value.trim()
  }

  if (isGRPC) {
    // gRPC 的目标是 host:port：用户常按 HTTP 习惯带 scheme，这里统一剥掉
    config.url = form.url.trim().replace(/^(https?|grpc):\/\//i, '').split(/[/?#]/)[0]

    const grpc: Record<string, unknown> = {
      use_reflection: form.grpcReflection,
      service: form.grpcService.trim(),
      method: form.grpcMethod.trim(),
    }
    if (form.grpcProtoFile.trim()) grpc.proto_file = form.grpcProtoFile.trim()
    if (Object.keys(headerMap).length > 0) grpc.metadata = headerMap
    if (form.grpcTLS) grpc.tls = { enabled: true, insecure_skip_verify: form.grpcInsecure }
    // 默认就是 json，只有切到 binary 才写进配置，YAML 保持干净
    if (form.grpcCodec === 'binary') grpc.codec = 'binary'
    // 流式参数只对流式方法生效；一元方法写了也会被忽略，这里按填没填决定要不要写
    const stream: Record<string, unknown> = {}
    if (form.grpcStreamMessages > 0) stream.messages = form.grpcStreamMessages
    if (form.grpcStreamInterval > 0) stream.interval = `${form.grpcStreamInterval}ms`
    if (Object.keys(stream).length > 0) grpc.stream = stream
    config.grpc = grpc
  } else if (isKafka) {
    const topic = form.kafkaTopic.trim()
    if (topic) config.topic = topic
    const key = form.kafkaKey.trim()
    if (key) config.key = key
    if (Object.keys(headerMap).length > 0) config.headers = headerMap

    const kafka: Record<string, unknown> = { brokers: splitList(form.kafkaBrokers) }
    if (form.kafkaCodec === 'protobuf') {
      kafka.codec = 'protobuf'
      if (form.kafkaProtoFile.trim()) kafka.proto_file = form.kafkaProtoFile.trim()
      if (form.kafkaMessageType.trim()) kafka.message_type = form.kafkaMessageType.trim()
    }
    if (form.kafkaCompression !== 'none') kafka.compression = form.kafkaCompression
    if (form.kafkaAcks !== 'all') {
      kafka.acks = form.kafkaAcks
      // 幂等生产者要求 acks=all，调低确认级别时同步关闭，避免后端校验冲突
      kafka.idempotent = false
    }
    if (form.kafkaHotKeyRatio > 0) kafka.hot_key_ratio = form.kafkaHotKeyRatio
    const hotKeys = splitList(form.kafkaHotKeys)
    if (hotKeys.length > 0) kafka.hot_keys = hotKeys
    const allowedTopics = splitList(form.kafkaAllowedTopics)
    if (allowedTopics.length > 0) kafka.allowed_topics = allowedTopics
    config.kafka = kafka
  } else if (isRedis) {
    const command = form.redisCommand.trim()
    if (command) config.command = command
    const args = form.redisArgs
      .split('\n')
      .map(item => item.trim())
      .filter(Boolean)
    if (args.length > 0) config.args = args
    const redis: Record<string, unknown> = { addr: form.redisAddr.trim() }
    if (form.redisUsername.trim()) redis.username = form.redisUsername.trim()
    if (form.redisPassword.trim()) redis.password = form.redisPassword.trim()
    if (form.redisDB > 0) redis.db = form.redisDB
    if (form.redisPoolSize > 0) redis.pool_size = form.redisPoolSize
    config.redis = redis
  } else if (isMQTT) {
    const topic = form.mqttTopic.trim()
    if (topic) config.topic = topic
    const mqtt: Record<string, unknown> = { broker: form.mqttBroker.trim() }
    if (form.mqttUsername.trim()) mqtt.username = form.mqttUsername.trim()
    if (form.mqttPassword.trim()) mqtt.password = form.mqttPassword.trim()
    if (form.mqttQos > 0) mqtt.qos = form.mqttQos
    config.mqtt = mqtt
  } else if (isSocket) {
    config.url = form.url.trim()
    const socket = Object.fromEntries(Object.entries(form.socket).filter(([, value]) => value !== undefined && value !== ''))
    if (Object.keys(socket).length > 0) config.socket = socket
  } else if (isWebSocket) {
    // WebSocket 没有 HTTP 方法/路径语义：URL 直接拨号，body 作为一帧文本消息发送
    // [EN] WebSocket has no HTTP method/path; url is dialed directly and body is sent as one text frame.
    config.url = form.url.trim()
    if (Object.keys(headerMap).length > 0) {
      config.headers = headerMap
    }
  } else {
    config.method = form.method
    config.url = form.url

    // Config 顶层没有 path 字段，且 Loader 拒绝未知字段，因此拼进完整 URL
    const path = form.path.trim()
    if (path) {
      config.url = String(form.url).replace(/\/+$/, '') + (path.startsWith('/') ? path : `/${path}`)
    }

    if (Object.keys(headerMap).length > 0) {
      config.headers = headerMap
    }
  }

  if (form.rampUp > 0) {
    config.advanced = { ramp_up: `${form.rampUp}s` }
  }

  // 混沌注入：启用但全为 0 时也照实写入，由后端校验报出更明确的原因
  if (form.chaosEnabled) {
    const chaos: Record<string, unknown> = { enabled: true }
    if (form.chaosLatency > 0) chaos.latency = `${form.chaosLatency}ms`
    if (form.chaosJitter > 0) chaos.jitter = `${form.chaosJitter}ms`
    if (form.chaosErrorRate > 0) chaos.error_rate = form.chaosErrorRate / 100
    if (form.chaosDropRate > 0) chaos.drop_rate = form.chaosDropRate / 100
    if (form.chaosMessage.trim()) chaos.error_message = form.chaosMessage.trim()
    config.chaos = chaos
  }

  // 后端 Config.Body 是字符串：把 JSON 解析成对象会让 Loader 报 cannot unmarshal !!map into string
  // [EN] Backend Config.Body is a string; parsing JSON into an object breaks the loader.
  // Socket 载荷不裁剪：按行分帧的协议依赖结尾的换行
  const body = isSocket ? form.body : form.body.trim()
  if (body && !isRedis) {
    config.body = body
  }

  // 断言与提取器必须挂在 API 上：顶层 verify 只支持单条，也没有 extractors 字段
  // gRPC 响应没有 HTTP 状态码，状态码断言恒失败，构造配置时直接丢弃
  const verifyRules = verify
    .filter(rule => !(isGRPC && rule.type === 'STATUS_CODE'))
    .map(rule => {
      const item: Record<string, unknown> = { type: rule.type }
      if (rule.expect.trim()) {
        item.expect = rule.type === 'STATUS_CODE' ? Number(rule.expect) : rule.expect.trim()
      }
      if (rule.type === 'JSONPATH' && rule.jsonpath.trim()) {
        item.jsonpath = rule.jsonpath.trim()
      }
      return item
    })

  const extractorRules = extractors
    .filter(item => item.name.trim())
    .map(item => {
      const rule: Record<string, unknown> = { name: item.name.trim(), type: item.type }
      const value = item.value.trim()
      if (value) {
        if (item.type === 'jsonpath') rule.jsonpath = value
        if (item.type === 'regex') rule.regex = value
        if (item.type === 'header') rule.header = value
      }
      return rule
    })

  if (verifyRules.length > 0 || extractorRules.length > 0) {
    const apiConfig: Record<string, unknown> = { name: 'main' }
    if (verifyRules.length > 0) apiConfig.verify = verifyRules
    if (extractorRules.length > 0) apiConfig.extractors = extractorRules
    config.apis = [apiConfig]
  }

  // 连接与处理器挂在顶层：表单模式只有一个请求，效果等价于挂在 API 上
  const connectionConfig = buildConnections(connections)
  if (Object.keys(connectionConfig).length > 0) config.connections = connectionConfig

  // 静态变量（常量）：值里的模板函数由后端在加载配置时求值
  const variableConfig: Record<string, string> = {}
  for (const row of variables) {
    const name = row.key.trim()
    if (!name) continue
    variableConfig[name] = row.value
  }
  if (Object.keys(variableConfig).length > 0) config.variables = variableConfig

  // 自定义函数：模板里可直接 {{函数名 参数...}} 调用
  const functionConfig = buildFunctions(functions)
  if (Object.keys(functionConfig).length > 0) config.functions = functionConfig

  const pre = buildProcessors(preProcessors)
  if (pre.length > 0) config.pre_processors = pre

  const post = buildProcessors(postProcessors)
  if (post.length > 0) config.post_processors = post

  const scriptConfig = buildScript(script)
  if (scriptConfig) config.script = scriptConfig

  return config
}

/** 把脚本草稿转成 script 段；未启用时不写，避免生成空配置 */
export function buildScript(draft: ScriptDraft): Record<string, unknown> | null {
  if (!draft.enabled) return null

  const script: Record<string, unknown> = { engine: draft.engine }
  const timeout = draft.timeout.trim()
  if (timeout) script.timeout = timeout
  if (draft.request.trim()) script.request = draft.request
  if (draft.response.trim()) script.response = draft.response

  if (draft.engine === 'exec') {
    const command = draft.command
      .split('\n')
      .map(item => item.trim())
      .filter(Boolean)
    if (command.length > 0) {
      const execConfig: Record<string, unknown> = { command }
      const env = parseEnvLines(draft.env)
      if (Object.keys(env).length > 0) execConfig.env = env
      script.exec = execConfig
    }
  }
  return script
}

/** 解析每行一个 KEY=VALUE 的环境变量 */
export function parseEnvLines(text: string): Record<string, string> {
  const result: Record<string, string> = {}
  for (const line of text.split('\n')) {
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith('#')) continue
    const index = trimmed.indexOf('=')
    if (index <= 0) continue
    result[trimmed.slice(0, index).trim()] = trimmed.slice(index + 1).trim()
  }
  return result
}

/** 脚本草稿的前置校验：返回错误文案，通过时返回 null */
export function checkScript(draft: ScriptDraft): string | null {
  if (!draft.enabled) return null

  const timeout = draft.timeout.trim()
  if (timeout && !/^[0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h)$/.test(timeout)) {
    return translate('task.config.error.scriptTimeoutFormat', { timeout })
  }

  if (!draft.request.trim() && !draft.response.trim()) {
    return translate('task.config.error.scriptHooksEmpty')
  }

  if (draft.engine === 'exec') {
    const command = draft.command.split('\n').map(item => item.trim()).filter(Boolean)
    if (command.length === 0) {
      return translate('task.config.error.scriptExecCommand')
    }
  }
  return null
}

