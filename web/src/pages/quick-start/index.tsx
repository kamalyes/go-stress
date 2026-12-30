/**
 * 快速压测：面向新手的极简入口
 *
 * 把最常用的「选模板 → 填目标 → 选压力 → 开始压测」压缩在一屏里完成；
 * 请求头、超时、环境等高级项默认收起，需要多阶段编排或定时任务时再进入压测计划向导。
 */
import { Select } from '@/components/select'
import { SocketFields } from '@/components/socket-fields'
import { useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconAccessPoint,
  IconApi,
  IconArrowRight,
  IconBinary,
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
import { showRequestBody } from '@/lib/task-request'
import { canSchedule } from '@/lib/scheduling'
import { api, errorText, type GRPCProbeResult } from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'
import { Field, Panel, PanelHead } from '@/components/ui'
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
import { LOAD_SHAPES, planLoadShape, shapeMaxConcurrency, type LoadShape } from './load-shapes'

type TemplateId = 'http-get' | 'http-post' | 'websocket' | 'grpc' | 'kafka' | 'redis' | 'mqtt' | 'socket'

interface QuickTemplate {
  id: TemplateId
  label: string
  descKey: string
  icon: typeof IconWorldWww
  defaults: Partial<FormState>
  headers?: string
}

interface PressurePreset {
  id: string
  labelKey: string
  descKey: string
  concurrency: number
  duration: number
  requests: number
}

const PRESSURE_PRESETS: PressurePreset[] = [
  { id: 'smoke', labelKey: 'quickStart.preset.smoke.label', descKey: 'quickStart.preset.smoke.desc', concurrency: 1, duration: 0, requests: 10 },
  { id: 'light', labelKey: 'quickStart.preset.light.label', descKey: 'quickStart.preset.light.desc', concurrency: 10, duration: 30, requests: 0 },
  { id: 'standard', labelKey: 'quickStart.preset.standard.label', descKey: 'quickStart.preset.standard.desc', concurrency: 50, duration: 60, requests: 0 },
  { id: 'heavy', labelKey: 'quickStart.preset.heavy.label', descKey: 'quickStart.preset.heavy.desc', concurrency: 200, duration: 300, requests: 0 },
]

/** 负载曲线的默认峰值 QPS */
const DEFAULT_SHAPE_PEAK = 200

/** 内网 / 本机地址自动用 http 或 ws，其余默认 https / wss */
const LOCAL_HOST = /^(localhost|127\.|0\.0\.0\.0|\[::1\]|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/i

function buildTemplates(origin: string): QuickTemplate[] {
  return [
    {
      id: 'http-get',
      label: 'HTTP GET',
      descKey: 'quickStart.template.httpGet',
      icon: IconWorldWww,
      defaults: { protocol: 'http', method: 'GET', url: `${origin}/healthz`, body: '' },
    },
    {
      id: 'http-post',
      label: 'HTTP POST',
      descKey: 'quickStart.template.httpPost',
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
      descKey: 'quickStart.template.websocket',
      icon: IconWifi,
      defaults: { protocol: 'websocket', url: 'wss://api.example.com/ws', body: 'hello' },
    },
    {
      id: 'grpc',
      label: 'gRPC',
      descKey: 'quickStart.template.grpc',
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
      descKey: 'quickStart.template.kafka',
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
      descKey: 'quickStart.template.redis',
      icon: IconTerminal2,
      defaults: {
        protocol: 'redis',
        redisAddr: '127.0.0.1:6379',
        redisCommand: 'SET',
        redisArgs: 'stress:key\nhello',
      },
    },
    {
      id: 'mqtt',
      label: 'MQTT',
      descKey: 'quickStart.template.mqtt',
      icon: IconAccessPoint,
      defaults: {
        protocol: 'mqtt',
        mqttBroker: 'tcp://127.0.0.1:1883',
        mqttTopic: 'devices/{{randomInt 1 1000}}/telemetry',
        mqttQos: 1,
        body: '{"temp":{{randomInt 18 30}}}',
      },
    },
    {
      id: 'socket',
      label: 'TCP / UDP',
      descKey: 'quickStart.template.socket',
      icon: IconBinary,
      defaults: {
        protocol: 'socket',
        url: 'tcp://127.0.0.1:9000',
        body: 'PING {{randomInt 1 1000}}\n',
        socket: { delimiter: '\n' },
      },
    },
  ]
}

function normalizeHttpUrl(raw: string): { url?: string; error?: string } {
  let value = raw.trim()
  if (!value) return { error: translate('quickStart.error.urlRequired') }
  if (value.startsWith('//')) value = `https:${value}`
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(value) && !/^https?:\/\//i.test(value)) {
    return { error: translate('quickStart.error.urlInvalid') }
  }
  if (!/^https?:\/\//i.test(value)) {
    const host = value.split(/[/?#]/)[0]
    value = `${LOCAL_HOST.test(host) ? 'http' : 'https'}://${value}`
  }
  try {
    const parsed = new URL(value)
    if (!parsed.hostname) return { error: translate('quickStart.error.urlNoHost') }
  } catch {
    return { error: translate('quickStart.error.urlInvalid') }
  }
  return { url: value }
}

function normalizeWebSocketUrl(raw: string): { url?: string; error?: string } {
  let value = raw.trim()
  if (!value) return { error: translate('quickStart.error.wsRequired') }
  if (/^http:\/\//i.test(value)) value = value.replace(/^http:/i, 'ws:')
  else if (/^https:\/\//i.test(value)) value = value.replace(/^https:/i, 'wss:')
  else if (!/^wss?:\/\//i.test(value)) {
    if (/^[a-z][a-z0-9+.-]*:\/\//i.test(value)) return { error: translate('quickStart.error.wsInvalid') }
    const host = value.split(/[/?#]/)[0]
    value = `${LOCAL_HOST.test(host) ? 'ws' : 'wss'}://${value}`
  }
  try {
    const parsed = new URL(value)
    if (!parsed.hostname) return { error: translate('quickStart.error.wsNoHost') }
  } catch {
    return { error: translate('quickStart.error.wsInvalid') }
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
      return { headers, error: translate('quickStart.error.headerLine', { line: index + 1 }) }
    }
    headers.push({ key: trimmed.slice(0, sep).trim(), value: trimmed.slice(sep + 1).trim() })
  }
  return { headers }
}

function StepTitle({ index, title, hint }: { index: number; title: string; hint?: string }) {
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full bg-primary text-[11px] font-semibold text-primary-fg">
        {index}
      </span>
      <span className="text-sm font-semibold">{title}</span>
      {hint ? <span className="text-xs text-subtle max-sm:w-full">{hint}</span> : null}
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

export function QuickStartPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { t } = useI18n()
  const templates = useMemo(() => buildTemplates(window.location.origin), [])
  const [templateId, setTemplateId] = useState<TemplateId>('http-get')
  const template = templates.find(item => item.id === templateId) ?? templates[0]
  const [form, setForm] = useState<FormState>(() => ({ ...DEFAULT_FORM, ...templates[0].defaults }))
  const drafts = useRef<Partial<Record<TemplateId, { form: FormState; headers: string; expanded: boolean }>>>({})
  const [headersText, setHeadersText] = useState(templates[0].headers ?? '')
  const [variables, setVariables] = useState<VariableRow[]>([])
  const [customFunctions, setCustomFunctions] = useState<CustomFunctionRow[]>([])
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [pressureId, setPressureId] = useState('smoke')
  const [concurrency, setConcurrency] = useState('1')
  const [durationText, setDurationText] = useState('')
  const [requestsText, setRequestsText] = useState('10')
  const [shape, setShape] = useState<LoadShape | null>(null)
  const [peakText, setPeakText] = useState(String(DEFAULT_SHAPE_PEAK))
  const [environment, setEnvironment] = useState('')
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const probeVersion = useRef(0)
  const [probing, setProbing] = useState(false)
  const [probe, setProbe] = useState<GRPCProbeResult | null>(null)

  const slavesQuery = useQuery({ queryKey: ['slaves'], queryFn: api.listSlaves, refetchInterval: 10000 })
  const envsQuery = useQuery({ queryKey: ['environments'], queryFn: api.listEnvironments })

  const slaves = slavesQuery.data?.slaves ?? []
  const onlineSlaves = slaves.filter(canSchedule).length
  const canStart = slavesQuery.isSuccess && onlineSlaves > 0
  const environments = envsQuery.data?.environments ?? []

  const isHttp = form.protocol === 'http'
  const isGrpc = form.protocol === 'grpc'
  const isKafka = form.protocol === 'kafka'
  const isRedis = form.protocol === 'redis'
  const isMQTT = form.protocol === 'mqtt'
  const isWebSocket = form.protocol === 'websocket'
  const isSocket = form.protocol === 'socket'
  const showBody = showRequestBody(form.protocol, form.method)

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
    setError('')
    if (key === 'url') {
      probeVersion.current++
      setProbe(null)
      setProbing(false)
    }
    setForm(prev => ({ ...prev, [key]: value }))
  }

  const applyTemplate = (next: QuickTemplate) => {
    if (next.id === templateId) {
      if (next.defaults.method && form.method !== next.defaults.method) updateForm('method', next.defaults.method)
      return
    }
    drafts.current[templateId] = { form, headers: headersText, expanded: advancedOpen }
    const saved = drafts.current[next.id]
    probeVersion.current++
    setProbing(false)
    setTemplateId(next.id)
    const restored = saved?.form ?? { ...DEFAULT_FORM, ...next.defaults }
    setForm(next.defaults.method ? { ...restored, method: next.defaults.method } : restored)
    setHeadersText(saved?.headers ?? next.headers ?? '')
    setProbe(null)
    setError('')
    setAdvancedOpen(saved?.expanded ?? false)
  }

  const applyPressure = (preset: PressurePreset) => {
    setError('')
    setShape(null)
    setPressureId(preset.id)
    setConcurrency(String(preset.concurrency))
    setDurationText(preset.duration > 0 ? String(preset.duration) : '')
    setRequestsText(preset.duration > 0 ? '' : String(preset.requests))
  }

  const applyShape = (next: LoadShape) => {
    setError('')
    setShape(next)
    setPressureId(`shape-${next}`)
    if (Number(concurrency) < 10) setConcurrency('10')
    const peak = Number(peakText) || DEFAULT_SHAPE_PEAK
    setDurationText(String(planLoadShape(next, peak, 10).durationSeconds))
    setRequestsText('')
  }

  const editPressure = (setter: (value: string) => void) => (value: string) => {
    setter(value)
    if (!shape) setPressureId('custom')
  }

  const probeGrpc = async () => {
    const target = form.url.trim().replace(/^(https?|grpc):\/\//i, '').split(/[/?#]/)[0]
    if (!target) {
      toast.error(t('quickStart.probe.grpcRequired'))
      return
    }
    const version = ++probeVersion.current
    setProbing(true)
    try {
      const result = await api.grpcProbe({
        target,
        tls: false,
        insecure_skip_verify: false,
        metadata: {},
        timeout: 5,
      })
      if (version !== probeVersion.current) return
      setProbe(result)
      if (!result.reachable) {
        toast.error(result.error || t('quickStart.probe.unreachable'))
        return
      }
      if (!result.reflection) {
        toast.warning(t('quickStart.probe.noReflection'))
        return
      }
      const service = result.services[0]
      const method = service?.methods[0]
      if (service && method) {
        setForm(prev => ({ ...prev, grpcService: service.name, grpcMethod: method.name }))
        toast.success(t('quickStart.probe.found', { service: service.name, method: method.name }))
      } else {
        toast.warning(t('quickStart.probe.noServices'))
      }
    } catch (err) {
      if (version !== probeVersion.current) return
      toast.error(t('quickStart.probe.failed', { error: errorText(err) }))
    } finally {
      if (version === probeVersion.current) setProbing(false)
    }
  }

  const pressureSummary = useMemo(() => {
    const c = concurrency.trim() === '' ? 0 : Number(concurrency)
    const d = durationText.trim() === '' ? 0 : Number(durationText)
    const r = d > 0 ? 0 : Number(requestsText)
    if (!Number.isSafeInteger(c) || c < 1) return t('quickStart.pressure.pending')
    if (shape) {
      const peak = Number(peakText)
      if (!Number.isSafeInteger(peak) || peak < 1) return t('quickStart.pressure.pending')
      return t('quickStart.pressure.byShape', {
        shape: t(`quickStart.shape.${shape}.label`),
        peak,
        concurrency: c,
        max: shapeMaxConcurrency(peak, c),
      })
    }
    if (![d, r].every(n => Number.isSafeInteger(n) && n >= 0)) return t('quickStart.pressure.pending')
    if (d > 0) return t('quickStart.pressure.byDuration', { concurrency: c, duration: d })
    if (r > 0) {
      return t('quickStart.pressure.byRequests', {
        concurrency: c,
        requests: r,
        total: c * r,
      })
    }
    return t('quickStart.pressure.byNone', { concurrency: c })
  }, [concurrency, durationText, requestsText, shape, peakText, t])

  /** 校验并组装后端认识的配置对象；错误文案尽量直白，告诉用户改哪里 */
  const buildQuickConfig = (): { config?: Record<string, unknown>; error?: string; summary?: string } => {
    const concurrencyValue = Number(concurrency)
    if (!Number.isSafeInteger(concurrencyValue) || concurrencyValue < 1) {
      return { error: t('quickStart.error.concurrency') }
    }
    const durationSeconds = durationText.trim() === '' ? 0 : Number(durationText)
    if (!Number.isSafeInteger(durationSeconds) || durationSeconds < 0) {
      return { error: t('quickStart.error.duration') }
    }
    const requestsValue = durationSeconds > 0 ? 0 : Number(requestsText)
    if (!Number.isSafeInteger(requestsValue) || requestsValue < 0) {
      return { error: t('quickStart.error.requests') }
    }
    const peakValue = Number(peakText)
    if (shape && (!Number.isSafeInteger(peakValue) || peakValue < 1)) {
      return { error: t('quickStart.error.peak') }
    }
    if (durationSeconds < 1 && requestsValue < 1) {
      return { error: t('quickStart.error.durationOrRequests') }
    }
    const timeoutValue = Number(form.timeout)
    if (!Number.isSafeInteger(timeoutValue) || timeoutValue < 1) {
      return { error: t('quickStart.error.timeout') }
    }
    const variableProblem = checkVariables(variables)
    if (variableProblem) return { error: variableProblem }
    const functionProblem = checkFunctions(customFunctions)
    if (functionProblem) return { error: functionProblem }

    const next: FormState = {
      ...form,
      body: showBody ? form.body : '',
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
      if (body && !body.includes('{{')) {
        const jsonHeader = headersText.toLowerCase().includes('application/json')
        if (jsonHeader) {
          try {
            JSON.parse(body)
          } catch (err) {
            return {
              error: t('quickStart.error.bodyJson', {
                message: err instanceof Error ? err.message : String(err),
              }),
            }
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
      if (!target) return { error: t('quickStart.error.grpcRequired') }
      if (!/^[^:\s]+:\d+$/.test(target)) return { error: t('quickStart.error.grpcFormat') }
      if (!next.grpcService.trim() || !next.grpcMethod.trim()) {
        return { error: t('quickStart.error.grpcMethod') }
      }
      next.url = target
      next.grpcService = next.grpcService.trim()
      next.grpcMethod = next.grpcMethod.trim()
      summary = `gRPC ${target} · ${next.grpcService}/${next.grpcMethod}`
    } else if (next.protocol === 'kafka') {
      const brokers = splitList(next.kafkaBrokers)
      if (brokers.length === 0) return { error: t('quickStart.error.kafkaBrokers') }
      if (!next.kafkaTopic.trim()) return { error: t('quickStart.error.kafkaTopic') }
      next.kafkaBrokers = brokers.join(',')
      next.kafkaTopic = next.kafkaTopic.trim()
      summary = `Kafka ${next.kafkaTopic} · ${brokers.join(', ')}`
    } else if (next.protocol === 'redis') {
      const addr = next.redisAddr.trim()
      if (!addr) return { error: t('quickStart.error.redisAddr') }
      if (!next.redisCommand.trim()) return { error: t('quickStart.error.redisCommand') }
      next.redisAddr = addr
      next.redisCommand = next.redisCommand.trim()
      summary = `Redis ${next.redisCommand} @ ${addr}`
    } else if (next.protocol === 'mqtt') {
      const broker = next.mqttBroker.trim()
      if (!/^(tcp|mqtt|ssl|tls|mqtts|wss?):\/\//i.test(broker)) return { error: t('task.create.error.mqttBrokerScheme') }
      if (!next.mqttTopic.trim()) return { error: t('task.create.error.mqttTopic') }
      if (/[+#]/.test(next.mqttTopic)) return { error: t('task.create.error.mqttWildcard') }
      next.mqttBroker = broker
      next.mqttTopic = next.mqttTopic.trim()
      summary = `MQTT ${next.mqttTopic} @ ${broker}`
    } else if (next.protocol === 'socket') {
      next.url = next.url.trim()
      if (!/^(tcp|tls|udp):\/\/[^/]+:\d+/i.test(next.url)) return { error: t('task.create.error.socketScheme') }
      summary = next.url
    }

    let headers: HeaderRow[] = []
    if (next.protocol !== 'redis' && next.protocol !== 'mqtt' && next.protocol !== 'socket') {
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
    if (shape) {
      const plan = planLoadShape(shape, Math.floor(peakValue), next.concurrency)
      config.duration = `${plan.durationSeconds}s`
      delete config.requests
      config.advanced = { ...(config.advanced ?? {}), ...plan.advanced }
      if (plan.thresholds) config.thresholds = { ...(config.thresholds ?? {}), ...plan.thresholds }
      if (plan.abortOnFail) config.abort_on_fail = plan.abortOnFail
    }
    return { config, summary }
  }

  const handleSubmit = async (runAfter: boolean) => {
    const built = buildQuickConfig()
    if (!built.config) {
      const incomplete = built.error ?? t('quickStart.error.incomplete')
      setError(incomplete)
      if (isHttp && !normalizeHttpUrl(form.url).url) {
        const target = document.querySelector<HTMLInputElement>('#quick-target input[type="text"]')
        target?.focus()
        target?.select()
      }
      toast.error(incomplete)
      return
    }
    setError('')
    setSubmitting(true)
    try {
      const payload = yaml.dump(built.config, YAML_DUMP_OPTIONS)
      const created = await api.createTask(payload)
      const taskId = created.task_id ?? ''
      if (!taskId) throw new Error(t('quickStart.submit.noTaskId'))
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
      void queryClient.invalidateQueries({ queryKey: ['runs'] })

      if (!runAfter) {
        toast.success(t('quickStart.submit.savedTitle'), { description: t(canStart ? 'quickStart.submit.savedDesc' : 'quickStart.banner.noNodes') })
        navigate(`/tasks/${taskId}`)
        return
      }
      try {
        await api.startTask(taskId)
        toast.success(t('quickStart.submit.startedTitle'), {
          description: t('quickStart.submit.startedDesc', { id: taskId, summary: built.summary ?? '' }),
        })
      } catch (startError) {
        toast.warning(t('quickStart.submit.startFailed'), { description: errorText(startError) })
      }
      navigate(`/tasks/${taskId}`)
    } catch (err) {
      const message = errorText(err)
      setError(message)
      toast.error(t('quickStart.submit.createFailed'), { description: message })
    } finally {
      setSubmitting(false)
    }
  }

  const targetHint = isHttp
    ? t('quickStart.hint.http')
    : isWebSocket
      ? t('quickStart.hint.ws')
      : isGrpc
        ? t('quickStart.hint.grpc')
        : isKafka
          ? t('quickStart.hint.kafka')
          : isMQTT
            ? t('quickStart.hint.mqtt')
            : isSocket
              ? t('quickStart.hint.socket')
              : t('quickStart.hint.redis')

  const bodyLabel = isHttp
    ? t('quickStart.body.http')
    : isWebSocket
      ? t('quickStart.body.ws')
      : isKafka || isMQTT
        ? t('quickStart.body.kafka')
        : isSocket
          ? t('cases.inspector.socketPayload')
          : t('quickStart.body.default')

  const bodyHint = isHttp
    ? t('quickStart.bodyHint.http')
    : isKafka
      ? t('quickStart.bodyHint.kafka')
      : isSocket
        ? t('cases.inspector.socketPayloadHint')
        : t('quickStart.bodyHint.default')

  return (
    <div data-pet-avoid className="grid items-start gap-5 xl:grid-cols-[minmax(0,1fr)_clamp(300px,26vw,400px)]">
      <Panel>
        <form
          id="quick-start-form"
          className="flex flex-col gap-5 p-5 max-sm:p-3"
          onChange={() => setError('')}
          onSubmit={event => {
            event.preventDefault()
            void handleSubmit(canStart)
          }}
        >
          {/* 1. 场景模板 */}
          <section className="flex flex-col gap-3">
            <StepTitle index={1} title={t('quickStart.step.template')} hint={t('quickStart.step.templateHint')} />
            <div className="grid grid-cols-2 gap-2 lg:grid-cols-3 2xl:grid-cols-4">
              {templates.map(item => {
                const active = item.id === templateId && (!isHttp || item.defaults.method === form.method)
                const Icon = item.icon
                return (
                  <button
                    key={item.id}
                    type="button"
                    aria-pressed={active}
                    onClick={() => applyTemplate(item)}
                    className={clsx(
                      'flex items-center gap-2.5 rounded-[10px] border px-3 py-2.5 max-sm:gap-1 max-sm:px-2 text-left transition',
                      active
                        ? 'border-primary bg-primary/5 shadow-sm'
                        : 'border-border hover:border-primary/40 hover:bg-muted/40',
                    )}
                  >
                    <span
                      className={clsx(
                        'grid h-8 w-8 shrink-0 place-items-center max-sm:h-6 max-sm:w-6 rounded-lg',
                        active ? 'bg-primary/10 text-primary' : 'bg-muted text-muted-fg',
                      )}
                    >
                      <Icon size={16} stroke={1.7} />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center gap-1.5 text-sm font-medium">
                        {item.label}
                        {active ? <span className="badge badge-info max-sm:hidden!">{t('quickStart.selected')}</span> : null}
                      </span>
                      <span className="block truncate text-[11px] text-subtle">{t(item.descKey)}</span>
                    </span>
                  </button>
                )
              })}
            </div>
          </section>

          {/* 2. 目标地址 */}
          <section id="quick-target" className="flex flex-col gap-3">
            <StepTitle index={2} title={t('quickStart.step.target')} hint={targetHint} />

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
                      onChange={value => updateForm('url', value)}
                    />
                  </div>
                </div>
                {form.url === templates[0].defaults.url && form.method === 'GET' ? (
                  <p className="text-[11px] text-subtle">{t('quickStart.hint.healthz')}</p>
                ) : null}
              </div>
            ) : null}

            {isWebSocket ? (
              <TemplateInput
                className="input w-full font-mono text-xs"
                value={form.url}
                variables={variableNames} customFunctions={customFunctionDocs}
                placeholder="wss://api.example.com/ws"
                onChange={value => updateForm('url', value)}
              />
            ) : null}

            {isSocket ? (
              <div className="flex flex-col gap-2">
                <TemplateInput
                  className="input w-full font-mono text-xs"
                  value={form.url}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="tcp://127.0.0.1:9000"
                  onChange={value => updateForm('url', value)}
                />
                <SocketFields value={form.socket} onChange={socket => updateForm('socket', socket)} />
              </div>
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
                    {probing ? t('quickStart.probe.busy') : t('quickStart.probe.button')}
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
                      <option value="">{t('quickStart.grpc.pickService')}</option>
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
                      placeholder={t('quickStart.grpc.servicePlaceholder')}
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
                      <option value="">{t('quickStart.grpc.pickMethod')}</option>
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
                      placeholder={t('quickStart.grpc.methodPlaceholder')}
                      spellCheck={false}
                      onChange={event => updateForm('grpcMethod', event.target.value)}
                    />
                  )}
                </div>
              </div>
            ) : null}

            {isKafka ? (
              <div className="grid gap-2 sm:grid-cols-2">
                <Field label={t('quickStart.field.kafkaBrokers')} required hint={t('quickStart.hint.kafkaBrokers')}>
                  <input
                    className="input font-mono text-xs"
                    value={form.kafkaBrokers}
                    placeholder="127.0.0.1:9092"
                    spellCheck={false}
                    onChange={event => updateForm('kafkaBrokers', event.target.value)}
                  />
                </Field>
                <Field label={t('quickStart.field.kafkaTopic')} required>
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

            {isMQTT ? (
              <div className="grid gap-2 sm:grid-cols-2">
                <Field label={t('task.form.field.mqttBroker')} required hint={t('task.form.field.mqttBrokerHint')}>
                  <input
                    className="input font-mono text-xs"
                    value={form.mqttBroker}
                    placeholder="tcp://127.0.0.1:1883"
                    spellCheck={false}
                    onChange={event => updateForm('mqttBroker', event.target.value)}
                  />
                </Field>
                <Field label={t('task.form.field.mqttTopic')} required>
                  <TemplateInput
                    value={form.mqttTopic}
                    variables={variableNames} customFunctions={customFunctionDocs}
                    placeholder="devices/{{randomInt 1 1000}}/telemetry"
                    onChange={value => updateForm('mqttTopic', value)}
                  />
                </Field>
              </div>
            ) : null}

            {isRedis ? (
              <div className="flex flex-col gap-2">
                <div className="grid gap-2 sm:grid-cols-2">
                  <Field label={t('quickStart.field.redisAddr')} required hint="host:port">
                    <input
                      className="input font-mono text-xs"
                      value={form.redisAddr}
                      placeholder="127.0.0.1:6379"
                      spellCheck={false}
                      onChange={event => updateForm('redisAddr', event.target.value)}
                    />
                  </Field>
                  <Field label={t('quickStart.field.redisCommand')} required hint={t('quickStart.hint.redisCommand')}>
                    <input
                      className="input font-mono text-xs"
                      value={form.redisCommand}
                      placeholder="GET"
                      spellCheck={false}
                      onChange={event => updateForm('redisCommand', event.target.value)}
                    />
                  </Field>
                </div>
                <Field label={t('quickStart.field.redisArgs')} hint={t('quickStart.hint.redisArgs')}>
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
            <StepTitle index={3} title={t('quickStart.step.pressure')} hint={t('quickStart.step.pressureHint')} />
            <div className="grid grid-cols-2 gap-2 lg:grid-cols-4">
              {PRESSURE_PRESETS.map(preset => {
                const active = pressureId === preset.id
                return (
                  <button
                    key={preset.id}
                    type="button"
                    aria-pressed={active}
                    onClick={() => applyPressure(preset)}
                    className={clsx(
                      'rounded-[10px] border px-3 py-2.5 text-left transition',
                      active
                        ? 'border-primary bg-primary/5 shadow-sm'
                        : 'border-border hover:border-primary/40 hover:bg-muted/40',
                    )}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-sm font-medium">{t(preset.labelKey)}</span>
                      {active ? <span className="badge badge-info max-sm:hidden!">{t('quickStart.selected')}</span> : null}
                    </div>
                    <p className="mt-1 text-[11px] leading-relaxed text-muted-fg">{t(preset.descKey)}</p>
                  </button>
                )
              })}
            </div>
            <div className="flex flex-col gap-1.5">
              <span className="text-[11px] font-medium text-muted-fg">{t('quickStart.shape.title')}</span>
              <div className="grid grid-cols-2 gap-2 lg:grid-cols-4">
                {LOAD_SHAPES.map(item => {
                  const active = shape === item.id
                  return (
                    <button
                      key={item.id}
                      type="button"
                      aria-pressed={active}
                      onClick={() => applyShape(item.id)}
                      className={clsx(
                        'rounded-[10px] border px-3 py-2 text-left transition',
                        active
                          ? 'border-primary bg-primary/5 shadow-sm'
                          : 'border-dashed border-border hover:border-primary/40 hover:bg-muted/40',
                      )}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[13px] font-medium">{t(item.labelKey)}</span>
                        {active ? <span className="badge badge-info max-sm:hidden!">{t('quickStart.selected')}</span> : null}
                      </div>
                      <p className="mt-0.5 text-[11px] leading-relaxed text-muted-fg">{t(item.descKey)}</p>
                    </button>
                  )
                })}
              </div>
            </div>
            <div className="grid gap-3 sm:grid-cols-3">
              {shape ? (
                <Field label={t('quickStart.field.peak')} hint={t('quickStart.hint.peak')} required>
                  <input
                    type="number"
                    min={1}
                    className="input"
                    value={peakText}
                    onChange={event => {
                      setPeakText(event.target.value)
                      const peak = Number(event.target.value) || DEFAULT_SHAPE_PEAK
                      setDurationText(String(planLoadShape(shape, peak, Number(concurrency) || 1).durationSeconds))
                    }}
                  />
                </Field>
              ) : null}
              <Field label={t('quickStart.field.concurrency')} hint={shape ? t('quickStart.hint.shapeConcurrency') : undefined} required>
                <input
                  type="number"
                  min={1}
                  className="input"
                  value={concurrency}
                  onChange={event => editPressure(setConcurrency)(event.target.value)}
                />
              </Field>
              <Field label={t('quickStart.field.duration')} hint={shape ? undefined : t('quickStart.hint.duration')}>
                <input
                  type="number"
                  min={0}
                  className="input"
                  value={durationText}
                  disabled={!!shape}
                  placeholder={t('quickStart.placeholder.duration')}
                  onChange={event => editPressure(setDurationText)(event.target.value)}
                />
              </Field>
              {shape ? null : (
                <Field label={t('quickStart.field.requests')} hint={Number(durationText) > 0 ? t('quickStart.hint.clearDuration') : t('quickStart.hint.requests')}>
                <input
                  type="number"
                  min={0}
                  className="input"
                  disabled={Number(durationText) > 0}
                  value={Number(durationText) > 0 ? '' : requestsText}
                  placeholder={t('quickStart.placeholder.requests')}
                  onChange={event => editPressure(setRequestsText)(event.target.value)}
                />
              </Field>
              )}
            </div>
            {pressureId === 'custom' ? (
              <span className="text-[11px] text-subtle">{t('quickStart.pressure.customHint')}</span>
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
                {t('quickStart.advanced.title')}
                <span className="text-[11px] font-normal text-subtle">
                  {isRedis || isMQTT ? t('quickStart.advanced.subtitleRedis') : t('quickStart.advanced.subtitle')}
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
                  label={t('quickStart.field.variables')}
                  hint={t('quickStart.hint.variables')}
                  className="md:col-span-2"
                >
                  <div className="flex flex-col gap-2">
                    {variables.map((row, index) => (
                      <div className="key-value-item" key={index}>
                        <input
                          className="input mono"
                          placeholder={t('quickStart.placeholder.varKey')}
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
                          placeholder={t('quickStart.placeholder.varValue')}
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
                        {t('quickStart.variables.add')}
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
                          toast.success(t('quickStart.variables.generated'))
                        }}
                      >
                        {t('quickStart.variables.generate')}
                      </button>
                    </div>
                  </div>
                </Field>
                <Field
                  label={t('quickStart.field.customFunctions')}
                  hint={t('quickStart.hint.customFunctions')}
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
                {!isRedis && !isMQTT ? (
                  <Field
                    label={isGrpc ? t('quickStart.field.metadata') : t('quickStart.field.headers')}
                    hint={t('quickStart.hint.headers')}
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
                <Field label={t('quickStart.field.timeout')} hint={t('quickStart.hint.timeout')}>
                  <input
                    type="number"
                    min={1}
                    className="input"
                    value={form.timeout}
                    onChange={event => updateForm('timeout', Number(event.target.value))}
                  />
                </Field>
                <Field label={t('quickStart.field.environment')} hint={t('quickStart.hint.environment')}>
                  <Select
                    className="select"
                    value={environment}
                    onChange={event => setEnvironment(event.target.value)}
                  >
                    <option value="">{t('quickStart.env.none')}</option>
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
        </form>
      </Panel>
      <div className="flex min-w-0 flex-col gap-4 xl:sticky xl:top-4">
        {/* 4. 启动 */}
        <section className="panel flex flex-col gap-3 p-4">
          <div className="flex flex-col gap-3">
            <div className="flex min-w-0 flex-col gap-1" aria-live="polite">
              <span className="text-xs text-subtle">{t('quickStart.summary.title')}</span>
              <span className="text-sm font-medium">
                {isHttp ? `HTTP ${form.method}` : template.label} · {pressureSummary}
              </span>
              <span className="text-[11px] text-subtle">
                {slavesQuery.isError ? t('quickStart.summary.nodeError') : onlineSlaves > 0
                  ? t('quickStart.summary.nodesOnline', { count: onlineSlaves })
                  : slavesQuery.isSuccess
                    ? t('quickStart.summary.noNodes')
                    : t('quickStart.summary.checkingNodes')}
              </span>
            </div>
            <div className="flex w-full flex-wrap gap-2">
              {canStart ? (
                <button type="button" className="btn btn-sm" disabled={submitting} onClick={() => void handleSubmit(false)}>
                  {t('quickStart.actions.saveOnly')}
                </button>
              ) : null}
              <button type="submit" form="quick-start-form" className="btn btn-primary flex-1" disabled={submitting}>
                {canStart ? <IconPlayerPlay size={15} stroke={1.8} /> : null}
                {submitting ? t('quickStart.actions.submitting') : t(canStart ? 'quickStart.actions.start' : 'quickStart.actions.saveOnly')}
              </button>
            </div>
          </div>
          {slavesQuery.isSuccess && onlineSlaves === 0 ? (
            <div className="flex items-start gap-2 rounded-[8px] border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
              <IconInfoCircle size={14} className="mt-0.5 shrink-0" />
              <span>
                {t('quickStart.banner.noNodes')}
                <Link to="/nodes" className="ml-1 underline">
                  {t('quickStart.banner.goNodes')}
                </Link>
              </span>
            </div>
          ) : null}
          {error ? (
            <div role="alert" className="flex items-start gap-2 rounded-[8px] border border-danger/40 bg-danger/10 px-3 py-2 text-xs text-danger">
              <IconInfoCircle size={14} className="mt-0.5 shrink-0" />
              <span>{error}</span>
            </div>
          ) : null}
        </section>
        <div className="flex flex-wrap items-center justify-between gap-1">
          <button type="button" className="btn btn-sm btn-ghost" onClick={() => setPaletteOpen(true)}>
            <IconBook size={14} stroke={1.7} /> {t('quickStart.actions.functionPalette')}
          </button>
          <Link to="/plans/new" className="btn btn-sm btn-ghost">
            {t('quickStart.actions.advanced')} <IconArrowRight size={14} stroke={1.8} />
          </Link>
        </div>
        <Panel>
          <PanelHead title={t('quickStart.links.title')} />
          <div className="grid gap-2 p-4">
            <QuickLink
              to="/plans/new?kind=plan"
              title={t('quickStart.link.newPlan.title')}
              desc={t('quickStart.link.newPlan.desc')}
            />
            <QuickLink
              to="/cases"
              title={t('quickStart.link.cases.title')}
              desc={t('quickStart.link.cases.desc')}
            />
            <QuickLink
              to="/cases?tool=har"
              title={t('quickStart.link.har.title')}
              desc={t('quickStart.link.har.desc')}
            />
            <QuickLink
              to="/cases?import=swagger"
              title={t('quickStart.link.swagger.title')}
              desc={t('quickStart.link.swagger.desc')}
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
