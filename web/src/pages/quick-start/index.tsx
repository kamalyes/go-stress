/**
 * 快速压测：面向新手的极简入口
 *
 * 把最常用的「选模板 → 填目标 → 选压力 → 开始压测」压缩在一屏里完成；
 * 请求头、超时、环境等高级项默认收起，需要多阶段编排或定时任务时再进入压测计划向导。
 */
import { Select } from '@/components/select'
import { useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconApi,
  IconArrowRight,
  IconBolt,
  IconBook,
  IconChevronDown,
  IconChevronUp,
  IconInfoCircle,
  IconMessage2,
  IconPlayerPlay,
  IconRocket,
  IconSend,
  IconTerminal2,
  IconWifi,
  IconWorldWww,
} from '@tabler/icons-react'
import { Link, useNavigate } from 'react-router'
import clsx from 'clsx'
import yaml from 'js-yaml'
import { toast } from 'sonner'
import { api, errorText, SLAVE_STATE, TASK_STATE, type GRPCProbeResult, type Task } from '@/lib/api'
import { formatTimeAgo, truncate } from '@/lib/format'
import { taskStateLabel, taskStateTone } from '@/lib/labels'
import { EmptyState, Field, Panel, PanelHead, StatusBadge } from '@/components/ui'
import { FunctionPalette } from '@/components/function-palette'
import { CustomFunctionEditor } from '@/components/custom-function-editor'
import { TemplateInput, TemplateTextarea } from '@/components/template-input'
import {
  DEFAULT_FORM,
  DEFAULT_SCRIPT,
  METHODS,
  YAML_DUMP_OPTIONS,
  buildConfig,
  checkFunctions,
  checkVariables,
  splitList,
  type CustomFunctionRow,
  type FormState,
  type HeaderRow,
  type VariableRow,
} from '@/pages/task/hooks/create-task-config'
import type { CustomFunctionDoc } from '@/lib/template-functions'

type TemplateId = 'http-get' | 'http-post' | 'websocket' | 'grpc' | 'kafka' | 'redis'

interface QuickTemplate {
  id: TemplateId
  label: string
  description: string
  icon: typeof IconWorldWww
  defaults: Partial<FormState>
  headers?: string
}

interface PressurePreset {
  id: string
  label: string
  description: string
  concurrency: number
  duration: number
  requests: number
}

const PRESSURE_PRESETS: PressurePreset[] = [
  { id: 'smoke', label: '冒烟验证', description: '1 并发 × 10 次请求，先确认接口通不通', concurrency: 1, duration: 0, requests: 10 },
  { id: 'light', label: '轻量压测', description: '10 并发 × 30 秒，看看日常负载表现', concurrency: 10, duration: 30, requests: 0 },
  { id: 'standard', label: '标准压测', description: '50 并发 × 1 分钟，常规容量评估', concurrency: 50, duration: 60, requests: 0 },
  { id: 'heavy', label: '高并发', description: '200 并发 × 5 分钟，压极限前先确认节点资源', concurrency: 200, duration: 300, requests: 0 },
]

/** 内网 / 本机地址自动用 http 或 ws，其余默认 https / wss */
const LOCAL_HOST = /^(localhost|127\.|0\.0\.0\.0|\[::1\]|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/i

function buildTemplates(origin: string): QuickTemplate[] {
  return [
    {
      id: 'http-get',
      label: 'HTTP GET',
      description: '接口探测 / 健康检查',
      icon: IconWorldWww,
      defaults: { protocol: 'http', method: 'GET', url: `${origin}/healthz`, body: '' },
    },
    {
      id: 'http-post',
      label: 'HTTP POST',
      description: '提交 JSON 数据',
      icon: IconSend,
      defaults: {
        protocol: 'http',
        method: 'POST',
        url: 'https://api.example.com/api/orders',
        body: '{\n  "name": "demo",\n  "count": 1\n}',
      },
      headers: 'Content-Type: application/json',
    },
    {
      id: 'websocket',
      label: 'WebSocket',
      description: '长连接消息收发',
      icon: IconWifi,
      defaults: { protocol: 'websocket', url: 'wss://api.example.com/ws', body: 'hello' },
    },
    {
      id: 'grpc',
      label: 'gRPC',
      description: '反射探测服务与方法',
      icon: IconApi,
      defaults: {
        protocol: 'grpc',
        url: '127.0.0.1:50051',
        grpcReflection: true,
        grpcService: '',
        grpcMethod: '',
      },
    },
    {
      id: 'kafka',
      label: 'Kafka',
      description: '消息生产压测',
      icon: IconMessage2,
      defaults: {
        protocol: 'kafka',
        kafkaBrokers: '127.0.0.1:9092',
        kafkaTopic: 'stress-test',
        body: '{"event":"demo"}',
      },
    },
    {
      id: 'redis',
      label: 'Redis',
      description: '读写命令压测',
      icon: IconTerminal2,
      defaults: {
        protocol: 'redis',
        redisAddr: '127.0.0.1:6379',
        redisCommand: 'SET',
        redisArgs: 'stress:key\nhello',
      },
    },
  ]
}

function normalizeHttpUrl(raw: string): { url?: string; error?: string } {
  let value = raw.trim()
  if (!value) return { error: '请填写目标地址' }
  if (value.startsWith('//')) value = `https:${value}`
  if (!/^https?:\/\//i.test(value)) {
    const host = value.split(/[/?#]/)[0]
    value = `${LOCAL_HOST.test(host) ? 'http' : 'https'}://${value}`
  }
  try {
    const parsed = new URL(value)
    if (!parsed.hostname) return { error: '目标地址缺少主机名' }
  } catch {
    return { error: '目标地址格式不正确，例如 https://api.example.com/orders' }
  }
  return { url: value }
}

function normalizeWebSocketUrl(raw: string): { url?: string; error?: string } {
  let value = raw.trim()
  if (!value) return { error: '请填写 WebSocket 地址' }
  if (/^http:\/\//i.test(value)) value = value.replace(/^http:/i, 'ws:')
  else if (/^https:\/\//i.test(value)) value = value.replace(/^https:/i, 'wss:')
  else if (!/^wss?:\/\//i.test(value)) {
    const host = value.split(/[/?#]/)[0]
    value = `${LOCAL_HOST.test(host) ? 'ws' : 'wss'}://${value}`
  }
  try {
    const parsed = new URL(value)
    if (!parsed.hostname) return { error: 'WebSocket 地址缺少主机名' }
  } catch {
    return { error: 'WebSocket 地址格式不正确，例如 ws://127.0.0.1:8080/ws' }
  }
  return { url: value }
}

/** 解析「Key: Value」每行一个的请求头文本 */
function parseHeaders(text: string): { headers: HeaderRow[]; error?: string } {
  const headers: HeaderRow[] = []
  const lines = text.split('\n')
  for (let index = 0; index < lines.length; index += 1) {
    const trimmed = lines[index].trim()
    if (!trimmed) continue
    const sep = trimmed.indexOf(':')
    if (sep <= 0) {
      return { headers, error: `自定义请求头第 ${index + 1} 行格式应为 Key: Value` }
    }
    headers.push({ key: trimmed.slice(0, sep).trim(), value: trimmed.slice(sep + 1).trim() })
  }
  return { headers }
}

function StepTitle({ index, title, hint }: { index: number; title: string; hint?: string }) {
  return (
    <div className="flex items-center gap-2">
      <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full bg-primary text-[11px] font-semibold text-primary-fg">
        {index}
      </span>
      <span className="text-sm font-semibold">{title}</span>
      {hint ? <span className="truncate text-xs text-subtle">{hint}</span> : null}
    </div>
  )
}

function QuickLink({ to, title, desc }: { to: string; title: string; desc: string }) {
  return (
    <Link
      to={to}
      className="group flex items-center justify-between gap-2 rounded-[10px] border border-border px-3 py-2.5 transition hover:border-primary/40 hover:bg-muted/40"
    >
      <span className="flex min-w-0 flex-col gap-0.5">
        <span className="text-xs font-medium text-foreground">{title}</span>
        <span className="truncate text-[11px] text-subtle">{desc}</span>
      </span>
      <IconArrowRight
        size={14}
        stroke={1.8}
        className="shrink-0 text-subtle transition group-hover:translate-x-0.5 group-hover:text-primary"
      />
    </Link>
  )
}

/** 按创建时间倒序取最近任务，时间缺失或非法时排到最后 */
function sortRecentTasks(tasks: Task[]): Task[] {
  const timestamp = (task: Task) => {
    const value = task.created_at || task.started_at || task.completed_at || ''
    const time = new Date(value).getTime()
    return Number.isNaN(time) ? 0 : time
  }
  return [...tasks].sort((a, b) => timestamp(b) - timestamp(a)).slice(0, 5)
}

export function QuickStartPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const templates = useMemo(() => buildTemplates(window.location.origin), [])
  const [templateId, setTemplateId] = useState<TemplateId>('http-get')
  const template = templates.find(item => item.id === templateId) ?? templates[0]
  const [form, setForm] = useState<FormState>(() => ({ ...DEFAULT_FORM, ...templates[0].defaults }))
  const [headersText, setHeadersText] = useState(templates[0].headers ?? '')
  const [variables, setVariables] = useState<VariableRow[]>([])
  const [customFunctions, setCustomFunctions] = useState<CustomFunctionRow[]>([])
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [pressureId, setPressureId] = useState('smoke')
  const [concurrency, setConcurrency] = useState('1')
  const [durationText, setDurationText] = useState('')
  const [requestsText, setRequestsText] = useState('10')
  const [environment, setEnvironment] = useState('')
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [probing, setProbing] = useState(false)
  const [probe, setProbe] = useState<GRPCProbeResult | null>(null)

  const slavesQuery = useQuery({ queryKey: ['slaves'], queryFn: api.listSlaves, refetchInterval: 10000 })
  const tasksQuery = useQuery({ queryKey: ['tasks'], queryFn: api.listTasks, refetchInterval: 5000 })
  const envsQuery = useQuery({ queryKey: ['environments'], queryFn: api.listEnvironments })

  const slaves = slavesQuery.data?.slaves ?? []
  const onlineSlaves = slaves.filter(slave => slave.state !== SLAVE_STATE.OFFLINE && slave.state !== SLAVE_STATE.UNREACHABLE).length
  const tasks = tasksQuery.data?.tasks ?? []
  const recentTasks = useMemo(() => sortRecentTasks(tasks), [tasks])
  const runningTasks = tasks.filter(task => task.state === TASK_STATE.RUNNING).length
  const environments = envsQuery.data?.environments ?? []

  const isHttp = form.protocol === 'http'
  const isGrpc = form.protocol === 'grpc'
  const isKafka = form.protocol === 'kafka'
  const isRedis = form.protocol === 'redis'
  const isWebSocket = form.protocol === 'websocket'
  const showBody = isHttp ? form.method !== 'GET' && form.method !== 'DELETE' : !isRedis

  const grpcServices = probe?.services ?? []
  const grpcMethods = grpcServices.find(item => item.name === form.grpcService)?.methods ?? []
  const variableNames = useMemo(
    () => [
      ...variables.map(row => row.key.trim()).filter(Boolean),
      'response_body',
      'response_status',
    ],
    [variables],
  )
  const customFunctionDocs = useMemo<CustomFunctionDoc[]>(
    () =>
      customFunctions
        .filter(row => row.key.trim())
        .map(row => ({
          name: row.key.trim(),
          params: splitList(row.params),
          template: row.template,
          description: row.description.trim(),
        })),
    [customFunctions],
  )

  const updateForm = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm(prev => ({ ...prev, [key]: value }))
  }

  const applyTemplate = (next: QuickTemplate) => {
    setTemplateId(next.id)
    setForm({ ...DEFAULT_FORM, ...next.defaults })
    setHeadersText(next.headers ?? '')
    setProbe(null)
    setError('')
    setAdvancedOpen(false)
  }

  const applyPressure = (preset: PressurePreset) => {
    setPressureId(preset.id)
    setConcurrency(String(preset.concurrency))
    setDurationText(preset.duration > 0 ? String(preset.duration) : '')
    setRequestsText(preset.duration > 0 ? '' : String(preset.requests))
  }

  const editPressure = (setter: (value: string) => void) => (value: string) => {
    setter(value)
    setPressureId('custom')
  }

  const probeGrpc = async () => {
    const target = form.url.trim().replace(/^(https?|grpc):\/\//i, '').split(/[/?#]/)[0]
    if (!target) {
      toast.error('请先填写 gRPC 地址')
      return
    }
    setProbing(true)
    try {
      const result = await api.grpcProbe({
        target,
        tls: false,
        insecure_skip_verify: false,
        metadata: {},
        timeout: 5,
      })
      setProbe(result)
      if (!result.reachable) {
        toast.error(result.error || '目标不可达')
        return
      }
      if (!result.reflection) {
        toast.warning('端口可达，但服务未开启反射，请手动填写服务与方法')
        return
      }
      const service = result.services[0]
      const method = service?.methods[0]
      if (service && method) {
        setForm(prev => ({ ...prev, grpcService: service.name, grpcMethod: method.name }))
        toast.success(`已识别服务：${service.name} / ${method.name}`)
      } else {
        toast.warning('端口可达，但没有可用的服务列表，请手动填写')
      }
    } catch (err) {
      toast.error(`探测失败：${errorText(err)}`)
    } finally {
      setProbing(false)
    }
  }

  const pressureSummary = useMemo(() => {
    const c = concurrency.trim() === '' ? 0 : Number(concurrency)
    const d = durationText.trim() === '' ? 0 : Number(durationText)
    const r = requestsText.trim() === '' ? 0 : Number(requestsText)
    if (!Number.isFinite(c) || c < 1) return '并发数待填写'
    if (d > 0) return `${c} 并发 · 持续 ${d} 秒`
    if (r > 0) return `${c} 并发 · 每并发 ${r} 次（共 ${c * r} 次请求）`
    return `${c} 并发 · 未设置时长或请求数`
  }, [concurrency, durationText, requestsText])

  /** 校验并组装后端认识的配置对象；错误文案尽量直白，告诉用户改哪里 */
  const buildQuickConfig = (): { config?: Record<string, unknown>; error?: string; summary?: string } => {
    const concurrencyValue = Number(concurrency)
    if (!Number.isFinite(concurrencyValue) || concurrencyValue < 1) return { error: '并发数需为大于 0 的整数' }
    const durationSeconds = durationText.trim() === '' ? 0 : Number(durationText)
    if (!Number.isFinite(durationSeconds) || durationSeconds < 0) return { error: '持续时长需为大于等于 0 的秒数' }
    const requestsValue = requestsText.trim() === '' ? 0 : Number(requestsText)
    if (!Number.isFinite(requestsValue) || requestsValue < 0) return { error: '每并发请求数需为大于等于 0 的整数' }
    if (durationSeconds < 1 && requestsValue < 1) return { error: '持续时长与每并发请求数至少填一个' }
    const timeoutValue = Number(form.timeout)
    if (!Number.isFinite(timeoutValue) || timeoutValue < 1) return { error: '超时时间需为大于 0 的秒数' }
    const variableProblem = checkVariables(variables)
    if (variableProblem) return { error: variableProblem }
    const functionProblem = checkFunctions(customFunctions)
    if (functionProblem) return { error: functionProblem }

    const next: FormState = {
      ...form,
      concurrency: Math.floor(concurrencyValue),
      duration: Math.floor(durationSeconds),
      requests: Math.floor(requestsValue),
      timeout: Math.floor(timeoutValue),
    }
    let summary = ''

    if (next.protocol === 'http') {
      const normalized = normalizeHttpUrl(next.url)
      if (!normalized.url) return { error: normalized.error }
      next.url = normalized.url
      next.method = next.method.toUpperCase()
      const body = next.body.trim()
      if (body && next.method !== 'GET' && next.method !== 'DELETE' && !body.includes('{{')) {
        const jsonHeader = headersText.toLowerCase().includes('application/json')
        if (jsonHeader) {
          try {
            JSON.parse(body)
          } catch (err) {
            return { error: `请求体不是合法 JSON：${err instanceof Error ? err.message : String(err)}` }
          }
        }
      }
      summary = `${next.method} ${next.url}`
    } else if (next.protocol === 'websocket') {
      const normalized = normalizeWebSocketUrl(next.url)
      if (!normalized.url) return { error: normalized.error }
      next.url = normalized.url
      summary = next.url
    } else if (next.protocol === 'grpc') {
      const target = next.url.trim().replace(/^(https?|grpc):\/\//i, '').split(/[/?#]/)[0]
      if (!target) return { error: '请填写 gRPC 地址（host:port），例如 127.0.0.1:50051' }
      if (!/^[^:\s]+:\d+$/.test(target)) return { error: 'gRPC 地址需为 host:port 格式，例如 127.0.0.1:50051' }
      if (!next.grpcService.trim() || !next.grpcMethod.trim()) {
        return { error: 'gRPC 需要服务名与方法名，可先点「探测服务」自动识别' }
      }
      next.url = target
      next.grpcService = next.grpcService.trim()
      next.grpcMethod = next.grpcMethod.trim()
      summary = `gRPC ${target} · ${next.grpcService}/${next.grpcMethod}`
    } else if (next.protocol === 'kafka') {
      const brokers = splitList(next.kafkaBrokers)
      if (brokers.length === 0) return { error: '请填写 Kafka Broker 地址，例如 127.0.0.1:9092' }
      if (!next.kafkaTopic.trim()) return { error: '请填写 Kafka Topic' }
      next.kafkaBrokers = brokers.join(',')
      next.kafkaTopic = next.kafkaTopic.trim()
      summary = `Kafka ${next.kafkaTopic} · ${brokers.join(', ')}`
    } else if (next.protocol === 'redis') {
      const addr = next.redisAddr.trim()
      if (!addr) return { error: '请填写 Redis 地址（host:port），例如 127.0.0.1:6379' }
      if (!next.redisCommand.trim()) return { error: '请填写 Redis 命令，例如 GET / SET / PING' }
      next.redisAddr = addr
      next.redisCommand = next.redisCommand.trim()
      summary = `Redis ${next.redisCommand} @ ${addr}`
    }

    let headers: HeaderRow[] = []
    if (next.protocol !== 'redis') {
      const parsedHeaders = parseHeaders(headersText)
      if (parsedHeaders.error) return { error: parsedHeaders.error }
      headers = parsedHeaders.headers
    }

    const config = buildConfig(
      next,
      headers,
      [],
      [],
      [],
      [],
      [],
      DEFAULT_SCRIPT,
      variables,
      customFunctions,
    )
    if (environment) config.environment = environment
    return { config, summary }
  }

  const handleSubmit = async (runAfter: boolean) => {
    const built = buildQuickConfig()
    if (!built.config) {
      setError(built.error ?? '配置不完整')
      toast.error(built.error ?? '配置不完整')
      return
    }
    setError('')
    setSubmitting(true)
    try {
      const payload = yaml.dump(built.config, YAML_DUMP_OPTIONS)
      const created = await api.createTask(payload)
      const taskId = created.task_id ?? ''
      if (!taskId) throw new Error('接口未返回任务 ID')
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
      void queryClient.invalidateQueries({ queryKey: ['runs'] })

      if (!runAfter) {
        toast.success('任务已保存', { description: '可在任务详情页随时启动' })
        navigate(`/tasks/${taskId}`)
        return
      }
      if (slavesQuery.isSuccess && onlineSlaves === 0) {
        toast.warning('任务已保存，但当前没有在线执行节点', {
          description: '请先到「执行节点」确认节点在线，再在任务详情页启动',
        })
        navigate(`/tasks/${taskId}`)
        return
      }
      try {
        await api.startTask(taskId)
        toast.success('压测已启动', { description: `任务 ${taskId} · ${built.summary ?? ''}` })
      } catch (startError) {
        toast.warning('任务已创建，但启动失败', { description: errorText(startError) })
      }
      navigate(`/tasks/${taskId}`)
    } catch (err) {
      const message = errorText(err)
      setError(message)
      toast.error('创建失败', { description: message })
    } finally {
      setSubmitting(false)
    }
  }

  const targetHint = isHttp
    ? '支持 https://、http://，不写协议会自动补全'
    : isWebSocket
      ? '支持 ws://、wss://，也接受 http(s) 地址自动转换'
      : isGrpc
        ? '填写 host:port，可先点「探测服务」自动识别服务与方法'
        : isKafka
          ? '填写 Broker 地址与 Topic，消息体默认按原文发送'
          : '填写 Redis 地址与命令，参数每行一个'

  const bodyLabel = isHttp
    ? '请求体（Body）'
    : isWebSocket
      ? '发送的消息内容'
      : isKafka
        ? '消息体（Value）'
        : '请求体（JSON / protojson）'

  const bodyHint = isHttp
    ? 'Content-Type 为 application/json 时会检查 JSON 格式'
    : isKafka
      ? '直接作为 Kafka 消息值发送，支持 {{变量}} 与模板函数'
      : '每并发每次请求都会发送这段内容'

  return (
    <div className="grid gap-5 xl:grid-cols-[minmax(0,1.6fr)_minmax(300px,1fr)]">
      <Panel>
        <PanelHead
          title="快速压测"
          subtitle="选模板、填地址、选压力，三步开始压测；不确定的项保持默认即可"
          actions={
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                onClick={() => setPaletteOpen(true)}
              >
                <IconBook size={14} stroke={1.7} />
                函数助手
              </button>
              <Link to="/plans/new" className="btn btn-sm btn-ghost">
                高级向导 <IconArrowRight size={14} stroke={1.8} />
              </Link>
            </div>
          }
        />
        <form
          className="flex flex-col gap-5 px-5 py-5"
          onSubmit={event => {
            event.preventDefault()
            void handleSubmit(true)
          }}
        >
          {/* 1. 场景模板 */}
          <section className="flex flex-col gap-3">
            <StepTitle index={1} title="选择压测场景" hint="选中后会自动带出该协议最常用的默认值" />
            <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
              {templates.map(item => {
                const active = item.id === templateId
                const Icon = item.icon
                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => applyTemplate(item)}
                    className={clsx(
                      'flex items-center gap-2.5 rounded-[10px] border px-3 py-2.5 text-left transition',
                      active
                        ? 'border-primary bg-primary/5 shadow-sm'
                        : 'border-border hover:border-primary/40 hover:bg-muted/40',
                    )}
                  >
                    <span
                      className={clsx(
                        'grid h-8 w-8 shrink-0 place-items-center rounded-lg',
                        active ? 'bg-primary/10 text-primary' : 'bg-muted text-muted-fg',
                      )}
                    >
                      <Icon size={16} stroke={1.7} />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center gap-1.5 text-sm font-medium">
                        {item.label}
                        {active ? <span className="badge badge-info">已选</span> : null}
                      </span>
                      <span className="block truncate text-[11px] text-subtle">{item.description}</span>
                    </span>
                  </button>
                )
              })}
            </div>
          </section>

          {/* 2. 目标地址 */}
          <section className="flex flex-col gap-3">
            <StepTitle index={2} title="填写目标地址" hint={targetHint} />

            {isHttp ? (
              <div className="flex flex-col gap-2">
                <div className="flex flex-col gap-2 sm:flex-row">
                  <Select
                    className="select sm:w-28"
                    value={form.method}
                    onChange={event => updateForm('method', event.target.value)}
                  >
                    {METHODS.map(method => (
                      <option key={method} value={method}>
                        {method}
                      </option>
                    ))}
                  </Select>
                  <div className="min-w-0 flex-1">
                    <TemplateInput
                      className="input w-full font-mono text-xs"
                      value={form.url}
                      variables={variableNames} customFunctions={customFunctionDocs}
                      placeholder="https://api.example.com/orders"
                      autoFocus
                      onChange={value => updateForm('url', value)}
                    />
                  </div>
                </div>
                {templateId === 'http-get' ? (
                  <p className="text-[11px] text-subtle">
                    默认地址是当前控制台的健康检查接口，可直接点「开始压测」体验；改成你自己的接口地址即可
                  </p>
                ) : null}
              </div>
            ) : null}

            {isWebSocket ? (
              <TemplateInput
                className="input w-full font-mono text-xs"
                value={form.url}
                variables={variableNames} customFunctions={customFunctionDocs}
                placeholder="wss://api.example.com/ws"
                autoFocus
                onChange={value => updateForm('url', value)}
              />
            ) : null}

            {isGrpc ? (
              <div className="flex flex-col gap-2">
                <div className="flex flex-col gap-2 sm:flex-row">
                  <div className="min-w-0 flex-1">
                    <TemplateInput
                      className="input w-full font-mono text-xs"
                      value={form.url}
                      variables={variableNames} customFunctions={customFunctionDocs}
                      placeholder="127.0.0.1:50051"
                      autoFocus
                      onChange={value => updateForm('url', value)}
                    />
                  </div>
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={probing}
                    onClick={() => void probeGrpc()}
                  >
                    <IconBolt size={14} stroke={1.8} />
                    {probing ? '探测中…' : '探测服务'}
                  </button>
                </div>
                <div className="grid gap-2 sm:grid-cols-2">
                  {grpcServices.length > 0 ? (
                    <Select
                      className="select"
                      value={form.grpcService}
                      onChange={event => {
                        const service = grpcServices.find(item => item.name === event.target.value)
                        setForm(prev => ({
                          ...prev,
                          grpcService: event.target.value,
                          grpcMethod: service?.methods[0]?.name ?? '',
                        }))
                      }}
                    >
                      <option value="">选择服务</option>
                      {grpcServices.map(service => (
                        <option key={service.name} value={service.name}>
                          {service.name}
                        </option>
                      ))}
                    </Select>
                  ) : (
                    <input
                      className="input font-mono text-xs"
                      value={form.grpcService}
                      placeholder="服务名，如 stress.v1.ControlService"
                      spellCheck={false}
                      onChange={event => updateForm('grpcService', event.target.value)}
                    />
                  )}
                  {grpcMethods.length > 0 ? (
                    <Select
                      className="select"
                      value={form.grpcMethod}
                      onChange={event => updateForm('grpcMethod', event.target.value)}
                    >
                      <option value="">选择方法</option>
                      {grpcMethods.map(method => (
                        <option key={method.name} value={method.name}>
                          {method.name}
                        </option>
                      ))}
                    </Select>
                  ) : (
                    <input
                      className="input font-mono text-xs"
                      value={form.grpcMethod}
                      placeholder="方法名，如 GetHealth"
                      spellCheck={false}
                      onChange={event => updateForm('grpcMethod', event.target.value)}
                    />
                  )}
                </div>
              </div>
            ) : null}

            {isKafka ? (
              <div className="grid gap-2 sm:grid-cols-2">
                <Field label="Broker 地址" required hint="多个用逗号分隔">
                  <input
                    className="input font-mono text-xs"
                    value={form.kafkaBrokers}
                    placeholder="127.0.0.1:9092"
                    spellCheck={false}
                    onChange={event => updateForm('kafkaBrokers', event.target.value)}
                  />
                </Field>
                <Field label="Topic" required>
                  <input
                    className="input font-mono text-xs"
                    value={form.kafkaTopic}
                    placeholder="stress-test"
                    spellCheck={false}
                    onChange={event => updateForm('kafkaTopic', event.target.value)}
                  />
                </Field>
              </div>
            ) : null}

            {isRedis ? (
              <div className="flex flex-col gap-2">
                <div className="grid gap-2 sm:grid-cols-2">
                  <Field label="Redis 地址" required hint="host:port">
                    <input
                      className="input font-mono text-xs"
                      value={form.redisAddr}
                      placeholder="127.0.0.1:6379"
                      spellCheck={false}
                      onChange={event => updateForm('redisAddr', event.target.value)}
                    />
                  </Field>
                  <Field label="命令" required hint="如 GET / SET / INCR / PING">
                    <input
                      className="input font-mono text-xs"
                      value={form.redisCommand}
                      placeholder="GET"
                      spellCheck={false}
                      onChange={event => updateForm('redisCommand', event.target.value)}
                    />
                  </Field>
                </div>
                <Field label="命令参数" hint="每行一个参数，支持 {{变量}} 与模板函数">
                  <TemplateTextarea
                    className="input min-h-20 w-full font-mono text-xs"
                    rows={3}
                    value={form.redisArgs}
                    variables={variableNames} customFunctions={customFunctionDocs}
                    quickInsert
                    placeholder={'key\nvalue'}
                    onChange={value => updateForm('redisArgs', value)}
                  />
                </Field>
              </div>
            ) : null}

            {showBody ? (
              <Field label={bodyLabel} hint={bodyHint}>
                <TemplateTextarea
                  className="input min-h-24 w-full font-mono text-xs"
                  rows={4}
                  value={form.body}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  quickInsert
                  placeholder='{"name":"demo"}'
                  onChange={value => updateForm('body', value)}
                />
              </Field>
            ) : null}
          </section>

          {/* 3. 压力档位 */}
          <section className="flex flex-col gap-3">
            <StepTitle index={3} title="选择压力档位" hint="先用「冒烟验证」确认接口能通，再逐步加压" />
            <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
              {PRESSURE_PRESETS.map(preset => {
                const active = pressureId === preset.id
                return (
                  <button
                    key={preset.id}
                    type="button"
                    onClick={() => applyPressure(preset)}
                    className={clsx(
                      'rounded-[10px] border px-3 py-2.5 text-left transition',
                      active
                        ? 'border-primary bg-primary/5 shadow-sm'
                        : 'border-border hover:border-primary/40 hover:bg-muted/40',
                    )}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-sm font-medium">{preset.label}</span>
                      {active ? <span className="badge badge-info">已选</span> : null}
                    </div>
                    <p className="mt-1 text-[11px] leading-relaxed text-muted-fg">{preset.description}</p>
                  </button>
                )
              })}
            </div>
            <div className="grid gap-3 sm:grid-cols-3">
              <Field label="并发数" required>
                <input
                  type="number"
                  min={1}
                  className="input"
                  value={concurrency}
                  onChange={event => editPressure(setConcurrency)(event.target.value)}
                />
              </Field>
              <Field label="持续时长（秒）" hint="填了时长就按时长压测，优先于请求数">
                <input
                  type="number"
                  min={0}
                  className="input"
                  value={durationText}
                  placeholder="如 60"
                  onChange={event => editPressure(setDurationText)(event.target.value)}
                />
              </Field>
              <Field label="每并发请求数" hint="总请求数 = 并发 × 该值">
                <input
                  type="number"
                  min={0}
                  className="input"
                  value={requestsText}
                  placeholder="如 10"
                  onChange={event => editPressure(setRequestsText)(event.target.value)}
                />
              </Field>
            </div>
            {pressureId === 'custom' ? (
              <span className="text-[11px] text-subtle">已切换为自定义压力，直接改上面三个数字即可</span>
            ) : null}
          </section>

          {/* 高级选项：默认收起 */}
          <section className="flex flex-col gap-3 rounded-[10px] border border-border">
            <button
              type="button"
              className="flex items-center justify-between gap-2 px-3.5 py-2.5 text-left"
              onClick={() => setAdvancedOpen(prev => !prev)}
            >
              <span className="flex items-center gap-2 text-xs font-medium">
                <IconRocket size={14} stroke={1.7} className="text-subtle" />
                更多选项
                <span className="text-[11px] font-normal text-subtle">
                  {isRedis ? '变量、函数、超时、执行环境' : '变量、函数、请求头、超时、执行环境'}
                </span>
              </span>
              {advancedOpen ? (
                <IconChevronUp size={15} stroke={1.8} className="text-subtle" />
              ) : (
                <IconChevronDown size={15} stroke={1.8} className="text-subtle" />
              )}
            </button>
            {advancedOpen ? (
              <div className="grid gap-3 border-t border-border px-3.5 py-3 md:grid-cols-2">
                <Field
                  label="静态变量（常量）"
                  hint="在任意输入框写 {{.变量名}} 引用；值支持 {{randomInt 1 100}} 等函数"
                  className="md:col-span-2"
                >
                  <div className="flex flex-col gap-2">
                    {variables.map((row, index) => (
                      <div className="key-value-item" key={index}>
                        <input
                          className="input mono"
                          placeholder="变量名，如 token"
                          value={row.key}
                          onChange={event =>
                            setVariables(prev =>
                              prev.map((item, itemIndex) =>
                                itemIndex === index ? { ...item, key: event.target.value } : item,
                              ),
                            )
                          }
                        />
                        <TemplateInput
                          className="input mono w-full"
                          value={row.value}
                          variables={variableNames} customFunctions={customFunctionDocs}
                          placeholder="值，如 {{randomUUID}} 或固定值"
                          onChange={value =>
                            setVariables(prev =>
                              prev.map((item, itemIndex) =>
                                itemIndex === index ? { ...item, value } : item,
                              ),
                            )
                          }
                        />
                        <button
                          type="button"
                          className="btn-remove"
                          onClick={() =>
                            setVariables(prev => prev.filter((_, itemIndex) => itemIndex !== index))
                          }
                        >
                          ×
                        </button>
                      </div>
                    ))}
                    <div className="flex flex-wrap gap-2">
                      <button
                        type="button"
                        className="btn btn-xs"
                        onClick={() => setVariables(prev => [...prev, { key: '', value: '' }])}
                      >
                        + 添加变量
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs"
                        onClick={() => {
                          const presets: VariableRow[] = [
                            { key: 'phone', value: '{{randomPhone}}' },
                            { key: 'email', value: '{{randomEmail}}' },
                            { key: 'name', value: '{{randomName}}' },
                            { key: 'idCard', value: '{{randomIDCard}}' },
                            { key: 'userAgent', value: '{{randomUserAgent}}' },
                          ]
                          setVariables(prev => {
                            const existing = new Set(prev.map(row => row.key.trim()))
                            return [...prev, ...presets.filter(item => !existing.has(item.key))]
                          })
                          toast.success('已添加常用测试数据变量')
                        }}
                      >
                        一键生成测试数据
                      </button>
                    </div>
                  </div>
                </Field>
                <Field
                  label="自定义函数"
                  hint="支持模板表达式与 JS / Lua / Go / Python 脚本；写好后像内置函数一样直接调用 {{函数名 参数}}，并可在线调试"
                  className="md:col-span-2"
                >
                  <CustomFunctionEditor
                    functions={customFunctions}
                    setFunctions={setCustomFunctions}
                    variables={variableNames}
                    customFunctionDocs={customFunctionDocs}
                    debugVariables={Object.fromEntries(
                      variables.filter(row => row.key.trim()).map(row => [row.key.trim(), row.value]),
                    )}
                  />
                </Field>
                {!isRedis ? (
                  <Field
                    label={isGrpc ? 'Metadata（Key: Value）' : '自定义请求头（Key: Value）'}
                    hint="每行一个，留空使用默认值；输入 {{ 或函数名可联想，Tab 补全"
                    className="md:col-span-2"
                  >
                    <TemplateTextarea
                      className="input min-h-20 w-full font-mono text-xs"
                      rows={3}
                      value={headersText}
                      variables={variableNames} customFunctions={customFunctionDocs}
                      quickInsert
                      placeholder={'Authorization: Bearer {{env "TOKEN"}}\nX-Trace-Id: {{uuid}}'}
                      onChange={setHeadersText}
                    />
                  </Field>
                ) : null}
                <Field label="超时时间（秒）" hint="单次请求等待响应的最长时间">
                  <input
                    type="number"
                    min={1}
                    className="input"
                    value={form.timeout}
                    onChange={event => updateForm('timeout', Number(event.target.value))}
                  />
                </Field>
                <Field label="执行环境" hint="选择后会用环境里的 host、公共请求头与变量">
                  <Select
                    className="select"
                    value={environment}
                    onChange={event => setEnvironment(event.target.value)}
                  >
                    <option value="">不使用环境</option>
                    {environments.map(item => (
                      <option key={item.name} value={item.name}>
                        {item.name}
                      </option>
                    ))}
                  </Select>
                </Field>
              </div>
            ) : null}
          </section>

          {/* 4. 启动 */}
          <section className="flex flex-col gap-3 rounded-[10px] border border-border bg-muted/30 p-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex min-w-0 flex-col gap-1">
                <span className="text-xs text-subtle">即将执行</span>
                <span className="truncate text-sm font-medium">
                  {template.label} · {pressureSummary}
                </span>
                <span className="text-[11px] text-subtle">
                  {onlineSlaves > 0
                    ? `可用节点 ${onlineSlaves} 个，将自动调度`
                    : slavesQuery.isSuccess
                      ? '当前没有在线执行节点'
                      : '正在检查执行节点…'}
                </span>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={submitting}
                  onClick={() => void handleSubmit(false)}
                >
                  仅保存
                </button>
                <button type="submit" className="btn btn-primary" disabled={submitting}>
                  <IconPlayerPlay size={15} stroke={1.8} />
                  {submitting ? '提交中…' : '开始压测'}
                </button>
              </div>
            </div>
            {slavesQuery.isSuccess && onlineSlaves === 0 ? (
              <div className="flex items-start gap-2 rounded-[8px] border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
                <IconInfoCircle size={14} className="mt-0.5 shrink-0" />
                <span>
                  当前没有在线执行节点：任务仍会保存为待执行，等节点上线后可在任务详情页启动。
                  <Link to="/nodes" className="ml-1 underline">
                    去执行节点查看
                  </Link>
                </span>
              </div>
            ) : null}
            {error ? (
              <div className="flex items-start gap-2 rounded-[8px] border border-danger/40 bg-danger/10 px-3 py-2 text-xs text-danger">
                <IconInfoCircle size={14} className="mt-0.5 shrink-0" />
                <span>{error}</span>
              </div>
            ) : null}
          </section>
        </form>
      </Panel>

      <div className="flex flex-col gap-5">
        <Panel>
          <PanelHead
            title="最近压测"
            subtitle={runningTasks > 0 ? `${runningTasks} 个任务运行中` : '最近创建的 5 个任务'}
            actions={
              <Link to="/plans?tab=tasks" className="text-xs text-primary hover:underline">
                全部任务
              </Link>
            }
          />
          {tasksQuery.isPending ? (
            <div className="p-4 text-xs text-subtle">加载中…</div>
          ) : recentTasks.length === 0 ? (
            <EmptyState icon="▤" title="还没有压测记录" hint="在左侧点「开始压测」，任务会出现在这里" />
          ) : (
            <div className="flex flex-col">
              {recentTasks.map(task => (
                <Link
                  key={task.id}
                  to={`/tasks/${task.id}`}
                  className="flex items-center justify-between gap-2 border-b border-border px-4 py-2.5 last:border-b-0 hover:bg-muted/40"
                >
                  <div className="flex min-w-0 flex-col gap-1">
                    <span className="flex items-center gap-1.5">
                      <StatusBadge tone={taskStateTone(task.state)}>{taskStateLabel(task.state)}</StatusBadge>
                      <span className="truncate text-xs text-foreground">
                        {truncate(task.target || task.protocol || task.id, 26)}
                      </span>
                    </span>
                    <span className="mono truncate text-[10px] text-subtle">{task.id}</span>
                  </div>
                  <span className="shrink-0 text-[11px] text-subtle">
                    {formatTimeAgo(task.created_at || task.started_at || task.completed_at)}
                  </span>
                </Link>
              ))}
            </div>
          )}
        </Panel>

        <Panel>
          <PanelHead title="更多入口" subtitle="需要更复杂的场景时再进来" />
          <div className="grid gap-2 p-4">
            <QuickLink to="/plans/new" title="新建压测计划" desc="多阶段编排、定时触发、环境与节点选择" />
            <QuickLink to="/cases" title="用例库" desc="沉淀接口用例，压测计划里直接复用" />
            <QuickLink to="/har" title="从 HAR 导入" desc="浏览器录制请求，一键生成配置" />
            <QuickLink
              to="/cases?import=swagger"
              title="从 Swagger / OpenAPI 导入"
              desc="解析接口清单、勾选排序后生成用例"
            />
            <QuickLink
              to="/nodes"
              title="执行节点"
              desc={
                slavesQuery.isSuccess
                  ? `${onlineSlaves} 个节点在线，共 ${slaves.length} 个`
                  : '查看执行节点状态'
              }
            />
          </div>
        </Panel>
      </div>

      <FunctionPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        variables={variableNames} customFunctions={customFunctionDocs}
      />
    </div>
  )
}
