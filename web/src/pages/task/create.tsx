import { Select } from '@/components/select'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconArrowLeft,
  IconArrowRight,
  IconBook,
  IconCheck,
  IconFileImport,
  IconPlus,
  IconRocket,
} from '@tabler/icons-react'
import { useLocation, useNavigate } from 'react-router'
import clsx from 'clsx'
import yaml from 'js-yaml'
import { toast } from 'sonner'
import {
  api,
  errorText,
  type CaseItem,
  type DataSource,
  type StartTaskOptions,
} from '@/lib/api'
import { hasExecutionNode } from '@/lib/scheduling'
import { translate, useI18n } from '@/lib/i18n'
import { ConfigEditor, type ConfigLanguage } from '@/components/code-editor'
import { CronField } from '@/components/cron-field'
import { DataSourcePicker } from '@/components/datasource-picker'
import { Drawer } from '@/components/drawer'
import { FunctionPalette } from '@/components/function-palette'
import type { CustomFunctionDoc } from '@/lib/template-functions'
import { Field, Panel, PanelHead } from '@/components/ui'
import { PlanExecutionFields } from '@/pages/plans/plan-execution-fields'
import { requestBudget } from '@/lib/task-request'
import { StageCard } from '@/pages/plans/plan-dialog'
import {
  emptyStage,
  loadPressurePresets,
  savePressurePresets,
  stagePressure,
  toPlanInput,
  validateDraft,
  type PlanDraft,
  type PressurePreset,
  type StageDraft,
} from '@/pages/plans/plan-shared'
import { PressurePresetDialog } from '@/pages/plans/pressure-preset-dialog'
import {
  Mode,
  VerifyType,
  ExtractorType,
  ProcessorKind,
  ProcessorMode,
  ErrorPolicy,
  FormState,
  HeaderRow,
  VariableRow,
  CustomFunctionRow,
  VerifyRule,
  Extractor,
  ConnectionDraft,
  ProcessorDraft,
  PROCESSOR_KIND_LABEL,
  PROCESSOR_KIND_HINT,
  ScriptEngine,
  ScriptDraft,
  SCRIPT_ENGINES,
  SCRIPT_ENGINE_LABEL,
  DEFAULT_SCRIPT,
  PROTOCOLS,
  METHODS,
  DEFAULT_FORM,
  defaultConfig,
  YAML_DUMP_OPTIONS,
  splitList,
  draftId,
  newConnectionDraft,
  draftFromDataSource,
  newProcessorDraft,
  buildConnections,
  buildProcessors,
  checkProcessors,
  checkVariables,
  checkFunctions,
  buildConfig,
  buildScript,
  parseEnvLines,
  checkScript,
} from './hooks/create-task-config'
import { TaskFormFields, type TaskFormFieldsProps } from './components/task-form-fields'
import { TaskFlowEditor } from './components/task-flow-editor'
import { QuickCaseDialog } from './components/quick-case-dialog'

type PageMode = Mode | 'flow'
type CreateKind = 'single' | 'plan'
type NodeMode = PlanDraft['nodeMode']
type ExecutionMode = PlanDraft['executionMode']
type TriggerMode = PlanDraft['mode']

const WIZARD_STEPS = [
  'task.create.step.basic',
  'task.create.step.scenario',
  'task.create.step.pressure',
  'task.create.step.environment',
  'task.create.step.trigger',
] as const

interface PressureValues {
  concurrency: number
  durationSeconds: number
  requests: number
}

interface ExecutionPatch {
  environment?: string
  executionMode?: ExecutionMode
  nodeMode?: NodeMode
  slaveRegion?: string
  slaveIds?: string[]
}

function parsePressure(
  concurrencyText: string,
  durationText: string,
  requestsText: string,
): { values?: PressureValues; error?: string } {
  const concurrency = Number(concurrencyText)
  if (!Number.isSafeInteger(concurrency) || concurrency < 1) {
    return { error: translate('task.create.error.concurrency') }
  }
  const durationSeconds = durationText.trim() === '' ? 0 : Number(durationText)
  if (!Number.isSafeInteger(durationSeconds) || durationSeconds < 0) {
    return { error: translate('task.create.error.duration') }
  }
  const requests = requestsText.trim() === '' ? 0 : Number(requestsText)
  if (!Number.isSafeInteger(requests) || requests < 0 || (!durationSeconds && requests && !requestBudget(concurrency, requests))) {
    return { error: translate('task.create.error.requests') }
  }
  if (durationSeconds < 1 && requests < 1) {
    return { error: translate('task.create.error.durationOrRequests') }
  }
  return {
    values: {
      concurrency: Math.floor(concurrency),
      durationSeconds: Math.floor(durationSeconds),
      requests: Math.floor(requests),
    },
  }
}

export function CreateTaskPage() {
  const { t } = useI18n()
  const navigate = useNavigate()
  const location = useLocation()
  const queryClient = useQueryClient()
  const search = new URLSearchParams(location.search)

  // HAR 向导生成配置后跳到这里：直接进配置模式，少一次手工粘贴
  const importedConfig = (location.state as { configText?: string } | null)?.configText ?? ''

  const [kind, setKind] = useState<CreateKind>(search.get('kind') === 'plan' ? 'plan' : 'single')
  // 单次压测是最常见的用法：直接从「场景配置」开始，不让新手先面对「执行方式」这种概念选择；
  // 想改成计划时点「上一步」即可回到第 1 步切换
  const [step, setStep] = useState(importedConfig || search.get('kind') !== 'plan' ? 1 : 0)
  const [submitting, setSubmitting] = useState(false)

  // 基本信息（单次压测不落库，仅计划模式使用）
  const [planName, setPlanName] = useState('')
  const [planDescription, setPlanDescription] = useState('')
  const [folderId, setFolderId] = useState(search.get('folder_id') ?? '')

  // 场景配置：单次压测复用原来的表单/积木/配置编辑器；计划模式复用阶段卡片
  const [mode, setMode] = useState<PageMode>(importedConfig ? 'config' : 'form')
  const [form, setForm] = useState<FormState>(DEFAULT_FORM)
  const [headers, setHeaders] = useState<HeaderRow[]>([{ key: 'Content-Type', value: 'application/json' }])
  const [variables, setVariables] = useState<VariableRow[]>([])
  const [customFunctions, setCustomFunctions] = useState<CustomFunctionRow[]>([])
  const [verify, setVerify] = useState<VerifyRule[]>([])
  const [extractors, setExtractors] = useState<Extractor[]>([])
  const [connections, setConnections] = useState<ConnectionDraft[]>([])
  const [preProcessors, setPreProcessors] = useState<ProcessorDraft[]>([])
  const [postProcessors, setPostProcessors] = useState<ProcessorDraft[]>([])
  const [script, setScript] = useState<ScriptDraft>(DEFAULT_SCRIPT)
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [pickerOpen, setPickerOpen] = useState(false)

  const [language, setLanguage] = useState<ConfigLanguage>('yaml')
  const [configText, setConfigText] = useState(() => importedConfig || defaultConfig())
  const [configTouched, setConfigTouched] = useState(false)
  const [preview, setPreview] = useState<{ yaml: string; json: string } | null>(null)
  const [previewTab, setPreviewTab] = useState<ConfigLanguage>('yaml')

  const [planStages, setPlanStages] = useState<StageDraft[]>(() => [emptyStage(1)])
  const [expandedStages, setExpandedStages] = useState<string[]>(() => [planStages[0].id])
  const [quickStageId, setQuickStageId] = useState<string | null>(null)
  const quickStage = planStages.find(stage => stage.id === quickStageId)
  const syncedPressure = useRef('')

  // 压力配置：计划默认选轻量试压；单次压测先对齐表单默认值，避免莫名覆盖用户表单
  const [pressurePresets, setPressurePresets] = useState<PressurePreset[]>(() => loadPressurePresets())
  const [presetDialogOpen, setPresetDialogOpen] = useState(false)
  const [pressurePreset, setPressurePreset] = useState(search.get('kind') === 'plan' ? 'smoke' : 'custom')
  const [pressureConcurrency, setPressureConcurrency] = useState(
    search.get('kind') === 'plan' ? '10' : String(DEFAULT_FORM.concurrency),
  )
  const [pressureDuration, setPressureDuration] = useState(
    search.get('kind') === 'plan' ? '60' : DEFAULT_FORM.duration > 0 ? String(DEFAULT_FORM.duration) : '',
  )
  const [pressureRequests, setPressureRequests] = useState('')

  // 环境与节点
  const [environment, setEnvironment] = useState('')
  const [executionMode, setExecutionMode] = useState<ExecutionMode>('sequential')
  const [nodeMode, setNodeMode] = useState<NodeMode>('all')
  const [slaveRegion, setSlaveRegion] = useState('')
  const [slaveIds, setSlaveIds] = useState<string[]>([])

  // 触发与保存后动作
  const [triggerMode, setTriggerMode] = useState<TriggerMode>('manual')
  const [triggerInterval, setTriggerInterval] = useState('600')
  const [triggerCron, setTriggerCron] = useState('0 2 * * *')
  const [planEnabled, setPlanEnabled] = useState(true)
  const [runAfter, setRunAfter] = useState(false)

  const slavesQuery = useQuery({
    queryKey: ['slaves'],
    queryFn: api.listSlaves,
    enabled: step === 4,
    refetchInterval: 5000,
  })
  const nodes = slavesQuery.data?.slaves ?? []
  const canRun = slavesQuery.isSuccess && hasExecutionNode(
    nodes, nodeMode === 'specific' ? slaveIds : [], nodeMode === 'region' ? slaveRegion.trim() : '',
  )
  const startOnSave = runAfter && canRun
  useEffect(() => {
    if (step === 4 && !canRun) setRunAfter(false)
  }, [step, canRun])

  const casesQuery = useQuery({ queryKey: ['cases'], queryFn: api.listCases })
  const cases: CaseItem[] = casesQuery.data?.cases ?? []
  const foldersQuery = useQuery({ queryKey: ['folders'], queryFn: api.listFolders, retry: 1 })
  const folders = foldersQuery.data?.folders ?? []

  useEffect(() => {
    if (!importedConfig) return
    setKind('single')
    setStep(1)
    setMode('config')
    setLanguage('yaml')
    setConfigText(importedConfig)
    setConfigTouched(false)
    toast.success(t('task.create.toast.importedConfig'))
    navigate(location.pathname + location.search, { replace: true, state: null })
  }, [importedConfig, location.pathname, location.search, navigate])

  /** 装配公共数据源：同名覆盖，其余追加 */
  const applyPublicDataSources = (items: DataSource[]) => {
    const drafts = items.map(draftFromDataSource)
    setConnections(prev => [...prev.filter(item => !drafts.some(draft => draft.name === item.name)), ...drafts])
    toast.success(t('task.create.toast.dataSourcesApplied', { count: items.length }))
  }

  /** 补全候选：静态变量 + 提取器与处理器的产出 + 后端内置的响应变量 */
  const variableNames = useMemo(() => {
    const names = new Set<string>()
    for (const row of variables) {
      if (row.key.trim()) names.add(row.key.trim())
    }
    for (const name of ['response_body', 'response_status']) names.add(name)
    for (const item of extractors) {
      if (item.name.trim()) names.add(item.name.trim())
    }
    for (const processor of [...preProcessors, ...postProcessors]) {
      if (processor.output.trim()) names.add(processor.output.trim())
      for (const column of splitList(processor.outputVariables)) names.add(column)
    }
    return [...names]
  }, [variables, extractors, preProcessors, postProcessors])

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

  const formConfig = useMemo(
    () =>
      buildConfig(
        form,
        headers,
        verify,
        extractors,
        connections,
        preProcessors,
        postProcessors,
        script,
        variables,
        customFunctions,
      ),
    [
      form,
      headers,
      verify,
      extractors,
      connections,
      preProcessors,
      postProcessors,
      script,
      variables,
      customFunctions,
    ],
  )

  const importFromForm = () => {
    setConfigText(yaml.dump(formConfig, YAML_DUMP_OPTIONS))
    setLanguage('yaml')
    setConfigTouched(false)
    toast.success(t('task.create.toast.importedFromForm'))
  }

  const switchLanguage = (next: ConfigLanguage) => {
    if (next === language) return
    try {
      if (next === 'json') {
        setConfigText(JSON.stringify(yaml.load(configText) ?? {}, null, 2))
      } else {
        setConfigText(yaml.dump(JSON.parse(configText), YAML_DUMP_OPTIONS))
      }
      setLanguage(next)
    } catch (error) {
      toast.error(t('task.create.toast.convertFailed', { error: errorText(error) }))
    }
  }

  const formatConfigText = () => {
    try {
      if (language === 'json') {
        setConfigText(JSON.stringify(JSON.parse(configText), null, 2))
      } else {
        setConfigText(yaml.dump(yaml.load(configText) ?? {}, YAML_DUMP_OPTIONS))
      }
      toast.success(t('task.create.toast.formatted'))
    } catch (error) {
      toast.error(t('task.create.toast.formatFailed', { error: errorText(error) }))
    }
  }

  const validateConfigText = () => {
    try {
      const parsed = (language === 'yaml' ? yaml.load(configText) : JSON.parse(configText)) as Record<
        string,
        unknown
      > | null
      if (!parsed || typeof parsed !== 'object') throw new Error(t('task.create.error.emptyConfig'))
      if (!parsed.protocol) throw new Error(t('task.create.error.protocolRequired'))
      const protocol = String(parsed.protocol).toLowerCase()
      if (!PROTOCOLS.includes(protocol)) {
        throw new Error(t('task.create.error.protocolUnsupported', { protocols: PROTOCOLS.join(' / ') }))
      }
      // 必填项按协议区分：Kafka / MQTT 看 topic、Redis 看 command，不能一律要求 url
      // [EN] Required fields differ per protocol: Kafka / MQTT use topic, Redis uses command, only HTTP-like protocols need url.
      if (protocol === 'kafka') {
        const kafka = (parsed.kafka ?? {}) as Record<string, unknown>
        const brokers = Array.isArray(kafka.brokers) ? kafka.brokers : []
        if (brokers.length === 0) throw new Error(t('task.create.error.kafkaBrokers'))
        if (!parsed.topic && !kafka.topic) throw new Error(t('task.create.error.kafkaTopic'))
      } else if (protocol === 'redis') {
        const redis = (parsed.redis ?? {}) as Record<string, unknown>
        if (!redis.addr) throw new Error(t('task.create.error.redisAddr'))
        if (!parsed.command) throw new Error(t('task.create.error.redisCommand'))
      } else if (protocol === 'mqtt') {
        const mqtt = (parsed.mqtt ?? {}) as Record<string, unknown>
        if (!mqtt.broker) throw new Error(t('task.create.error.mqttBroker'))
        const apis = Array.isArray(parsed.apis) ? (parsed.apis as Record<string, unknown>[]) : []
        if (!parsed.topic && !mqtt.topic && !apis.some(api => api.topic)) throw new Error(t('task.create.error.mqttTopic'))
      } else if (protocol === 'socket') {
        const apis = Array.isArray(parsed.apis) ? (parsed.apis as Record<string, unknown>[]) : []
        const urls = [parsed.url, ...apis.map(api => api.url)].filter(Boolean).map(String)
        if (urls.length === 0) throw new Error(t('task.create.error.socketAddr'))
        if (urls.some(url => !/^(tcp|tls|udp):\/\/[^/]+:\d+/i.test(url) && !url.includes('{{'))) {
          throw new Error(t('task.create.error.socketScheme'))
        }
      } else if (protocol === 'grpc') {
        if (!parsed.url) throw new Error(t('task.create.error.grpcUrl'))
        const grpc = (parsed.grpc ?? {}) as Record<string, unknown>
        if (!grpc.service || !grpc.method) throw new Error(t('task.create.error.grpcServiceMethod'))
      } else {
        const hasURL = Boolean(parsed.url)
        const hasAPIs = Boolean(parsed.host) && Array.isArray(parsed.apis) && parsed.apis.length > 0
        if (!hasURL && !hasAPIs) throw new Error(t('task.create.error.urlRequired'))
      }
      if (parsed.concurrency && Number(parsed.concurrency) < 1) throw new Error(t('task.create.error.concurrencyPositive'))

      const scriptBlock = parsed.script as Record<string, unknown> | undefined
      if (scriptBlock) {
        const engine = String(scriptBlock.engine ?? 'lua').toLowerCase()
        if (!SCRIPT_ENGINES.includes(engine as ScriptEngine)) {
          throw new Error(
            t('task.create.error.scriptEngineUnsupported', { engine, engines: SCRIPT_ENGINES.join(' / ') }),
          )
        }
        if (!scriptBlock.request && !scriptBlock.response) {
          throw new Error(t('task.create.error.scriptBlock'))
        }
        const timeout = scriptBlock.timeout
        if (timeout && !/^[0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h)$/.test(String(timeout))) {
          throw new Error(t('task.create.error.scriptTimeout', { timeout: String(timeout) }))
        }
        if (engine === 'exec') {
          const execConfig = scriptBlock.exec as Record<string, unknown> | undefined
          const command = execConfig?.command
          if (!Array.isArray(command) || command.length === 0) {
            throw new Error(t('task.create.error.execCommand'))
          }
        }
      }
      toast.success(t('task.create.toast.validated'))
    } catch (error) {
      toast.error(t('task.create.toast.validateFailed', { error: errorText(error) }))
    }
  }

  const openPreview = () => {
    setPreviewTab('yaml')
    setPreview({
      yaml: yaml.dump(formConfig, YAML_DUMP_OPTIONS),
      json: JSON.stringify(formConfig, null, 2),
    })
  }

  const pressure = parsePressure(pressureConcurrency, pressureDuration, pressureRequests)

  /** 组装单次压测配置；applyOverrides 为真时把向导里的环境与压力参数叠加上去 */
  const buildSingleConfig = (
    applyOverrides: boolean,
  ): { config?: Record<string, unknown>; error?: string } => {
    if (mode === 'flow') {
      return { error: t('task.create.error.flowNeedCompile') }
    }
    let raw = ''
    if (mode === 'form') {
      if (form.duration <= 0 && form.requests <= 0) {
        return { error: t('task.create.error.formDurationOrRequests') }
      }
      if (form.protocol === 'grpc') {
        if (!form.url.trim()) return { error: t('task.create.error.grpcAddr') }
        if (!form.grpcService.trim() || !form.grpcMethod.trim()) {
          return { error: t('task.create.error.grpcServiceMethodPick') }
        }
        if (!form.grpcReflection && !form.grpcProtoFile.trim()) {
          return { error: t('task.create.error.grpcProto') }
        }
      }
      if (form.protocol === 'kafka') {
        if (splitList(form.kafkaBrokers).length === 0) return { error: t('task.create.error.kafkaBrokerAddr') }
        if (!form.kafkaTopic.trim()) return { error: t('task.create.error.kafkaTopicRequired') }
        if (form.kafkaCodec === 'protobuf' && (!form.kafkaProtoFile.trim() || !form.kafkaMessageType.trim())) {
          return { error: t('task.create.error.kafkaProto') }
        }
      }
      if (form.protocol === 'redis') {
        if (!form.redisAddr.trim()) return { error: t('task.create.error.redisAddrRequired') }
        if (!form.redisCommand.trim()) return { error: t('task.create.error.redisCommandRequired') }
      }
      if (form.protocol === 'mqtt') {
        if (!/^(tcp|mqtt|ssl|tls|mqtts|wss?):\/\//i.test(form.mqttBroker.trim())) {
          return { error: t('task.create.error.mqttBrokerScheme') }
        }
        if (!form.mqttTopic.trim()) return { error: t('task.create.error.mqttTopic') }
        if (/[+#]/.test(form.mqttTopic)) return { error: t('task.create.error.mqttWildcard') }
      }
      if (form.protocol === 'socket' && !/^(tcp|tls|udp):\/\/[^/]+:\d+/i.test(form.url.trim())) {
        return { error: t('task.create.error.socketScheme') }
      }
      if (form.protocol === 'websocket') {
        const target = form.url.trim()
        if (!target) return { error: t('task.create.error.wsAddr') }
        if (!/^(wss?|https?):\/\//i.test(target)) {
          return { error: t('task.create.error.wsScheme') }
        }
      }
      if (form.protocol === 'http' && !form.url.trim()) {
        return { error: t('task.create.error.targetUrlRequired') }
      }
      if (
        form.chaosEnabled &&
        form.chaosLatency <= 0 &&
        form.chaosJitter <= 0 &&
        form.chaosErrorRate <= 0 &&
        form.chaosDropRate <= 0
      ) {
        return { error: t('task.create.error.chaosZero') }
      }
      const variableProblem = checkVariables(variables)
      if (variableProblem) return { error: variableProblem }
      const functionProblem = checkFunctions(customFunctions)
      if (functionProblem) return { error: functionProblem }
      const problem = checkProcessors(connections, [...preProcessors, ...postProcessors])
      if (problem) return { error: problem }
      const scriptProblem = checkScript(script)
      if (scriptProblem) return { error: scriptProblem }
      raw = JSON.stringify(formConfig)
    } else {
      raw = configText.trim()
      if (!raw) return { error: t('task.create.error.configEmpty') }
    }

    let parsed: unknown
    try {
      parsed = mode === 'form' ? JSON.parse(raw) : language === 'json' ? JSON.parse(raw) : yaml.load(raw)
    } catch (error) {
      return { error: t('task.create.error.configFormat', { error: errorText(error) }) }
    }
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return { error: t('task.create.error.configNotObject') }
    }
    const config: Record<string, unknown> = { ...(parsed as Record<string, unknown>) }
    if (applyOverrides) {
      if (environment) config.environment = environment
      if (pressure.values) {
        config.concurrency = pressure.values.concurrency
        if (pressure.values.durationSeconds > 0) {
          config.duration = `${pressure.values.durationSeconds}s`
          delete config.requests
        } else if (pressure.values.requests > 0) {
          config.requests = pressure.values.requests
          delete config.duration
        }
      }
    }
    return { config }
  }

  /** 计划阶段未单独写压力覆盖时，使用向导里的全局压力配置 */
  const buildPlanDraft = (): { draft?: PlanDraft; error?: string } => {
    if (!pressure.values) return { error: pressure.error }
    const values = pressure.values
    const stages = planStages.map(stage => {
      const hasOverride =
        stage.concurrency.trim() !== '' || stage.duration.trim() !== '' || stage.requests.trim() !== ''
      if (hasOverride) return stage
      return {
        ...stage,
        concurrency: String(values.concurrency),
        duration: values.durationSeconds > 0 ? String(values.durationSeconds) : '',
        requests: values.durationSeconds > 0 ? '' : String(values.requests),
      }
    })
    return {
      draft: {
        name: planName.trim(),
        description: planDescription.trim(),
        folderId,
        enabled: planEnabled,
        environment,
        executionMode,
        nodeMode,
        slaveRegion,
        slaveIds,
        mode: triggerMode,
        interval: triggerInterval,
        cron: triggerCron,
        stages,
        goalDescription: '',
        goalCriteriaText: '',
      },
    }
  }

  const validateStages = (): string | null => {
    if (planStages.length === 0) return t('task.create.error.minStage')
    const emptyIndex = planStages.findIndex(stage => stage.cases.length === 0)
    if (emptyIndex >= 0) {
      return t('task.create.error.stageNoCases', {
        name: planStages[emptyIndex].name.trim() || t('task.create.error.stageName', { index: emptyIndex + 1 }),
      })
    }
    return null
  }

  const validateStep = (index: number): string | null => {
    if (index === 0) {
      if (kind === 'plan' && !planName.trim()) return t('task.create.error.planNameRequired')
      return null
    }
    if (index === 1) {
      if (kind === 'single') {
        const built = buildSingleConfig(false)
        return built.error ?? null
      }
      return validateStages()
    }
    if (index === 2) return pressure.error ?? null
    if (index === 3) {
      if (nodeMode === 'specific' && slaveIds.length === 0) return t('task.create.error.specificNodesRequired')
      if (nodeMode === 'region' && !slaveRegion.trim()) return t('task.create.error.regionRequired')
      return null
    }
    if (kind === 'plan') {
      const built = buildPlanDraft()
      if (!built.draft) return built.error ?? t('task.create.error.planIncomplete')
      return validateDraft(built.draft)
    }
    return null
  }

  const goNext = () => {
    const problem = validateStep(step)
    if (problem) {
      toast.error(problem)
      if (step === 1 && kind === 'plan') {
        const empty = planStages.find(stage => stage.cases.length === 0)
        if (empty) setExpandedStages(prev => prev.includes(empty.id) ? prev : [...prev, empty.id])
      }
      return
    }
    // 单次压测表单模式：进入压力配置前把表单的负载参数同步过去，
    // 否则第 3 步默认的 60 秒会覆盖表单里的每并发请求数
    // [EN] Sync form load params into the pressure step so its defaults do not silently override the form.
    const signature = JSON.stringify([kind, mode, form.concurrency, form.duration, form.requests])
    if (step === 1 && kind === 'single' && mode === 'form' && syncedPressure.current !== signature) {
      syncedPressure.current = signature
      setPressureConcurrency(String(form.concurrency))
      setPressureDuration(form.duration > 0 ? String(form.duration) : '')
      setPressureRequests(form.duration > 0 ? '' : String(form.requests))
      setPressurePreset('custom')
    }
    if (step === 1 && kind === 'plan') syncedPressure.current = ''
    setStep(prev => Math.min(WIZARD_STEPS.length - 1, prev + 1))
  }

  const startOptionsForSingle = (): StartTaskOptions => {
    if (nodeMode === 'specific') return { slave_ids: slaveIds }
    if (nodeMode === 'region') return { slave_region: slaveRegion.trim() }
    return {}
  }

  const handleFinalSubmit = async () => {
    for (let index = 0; index < WIZARD_STEPS.length; index += 1) {
      const problem = validateStep(index)
      if (problem) {
        toast.error(problem)
        setStep(index)
        return
      }
    }
    setSubmitting(true)
    try {
      if (kind === 'single') {
        const built = buildSingleConfig(true)
        if (!built.config) {
          toast.error(built.error ?? t('task.create.error.invalidConfig'))
          return
        }
        const payload =
          mode === 'form' || language === 'json'
            ? JSON.stringify(built.config)
            : yaml.dump(built.config, YAML_DUMP_OPTIONS)
        const created = await api.createTask(payload)
        const taskId = created.task_id ?? ''
        if (!taskId) throw new Error(t('task.create.error.missingTaskId'))
        try {
          if (startOnSave) await api.startTask(taskId, startOptionsForSingle())
          toast.success(t(startOnSave ? 'task.create.toast.taskCreatedStarted' : 'task.create.toast.taskCreated', { id: taskId }), {
            description: t('task.create.toast.enteredTaskDetail'),
          })
        } catch (error) {
          toast.warning(t('quickStart.submit.startFailed'), { description: errorText(error) })
        }
        void queryClient.invalidateQueries({ queryKey: ['tasks'] })
        navigate(`/tasks/${taskId}`)
        return
      }

      const built = buildPlanDraft()
      if (!built.draft) {
        toast.error(built.error ?? t('task.create.error.planIncomplete'))
        return
      }
      const problem = validateDraft(built.draft)
      if (problem) {
        toast.error(problem)
        return
      }
      const created = await api.createPlan(toPlanInput(built.draft))
      const planId = created.plan?.id ?? ''
      if (!planId) throw new Error(t('task.create.error.missingPlanId'))
      try {
        if (startOnSave) await api.runPlan(planId)
        toast.success(t(startOnSave ? 'task.create.toast.planCreatedStarted' : 'task.create.toast.planCreated', {
          name: created.plan?.name ?? '',
        }))
      } catch (error) {
        toast.warning(t('task.create.toast.planStartFailed'), { description: errorText(error) })
      }
      void queryClient.invalidateQueries({ queryKey: ['plans'] })
      navigate(`/plans/${planId}`)
    } catch (error) {
      toast.error(t('task.create.toast.createFailed'), { description: errorText(error) })
    } finally {
      setSubmitting(false)
    }
  }

  const patchExecution = (patch: ExecutionPatch) => {
    if (patch.environment !== undefined) setEnvironment(patch.environment)
    if (patch.executionMode !== undefined) setExecutionMode(patch.executionMode)
    if (patch.nodeMode !== undefined) setNodeMode(patch.nodeMode)
    if (patch.slaveRegion !== undefined) setSlaveRegion(patch.slaveRegion)
    if (patch.slaveIds !== undefined) setSlaveIds(patch.slaveIds)
  }

  const applyPreset = (presetId: string) => {
    if (presetId === 'custom') {
      setPressurePreset('custom')
      return
    }
    const preset = pressurePresets.find(item => item.id === presetId)
    if (!preset) return
    setPressurePreset(presetId)
    setPressureConcurrency(String(preset.concurrency))
    setPressureDuration(preset.durationSeconds > 0 ? String(preset.durationSeconds) : '')
    setPressureRequests(preset.requests > 0 ? String(preset.requests) : '')
  }

  const summaryDraft = kind === 'plan' && step === WIZARD_STEPS.length - 1 ? buildPlanDraft().draft : undefined
  const summaryStages = summaryDraft ? toPlanInput(summaryDraft).stages : []

  const durationQuick = [
    { seconds: 30, label: t('task.create.quick.30s') },
    { seconds: 60, label: t('task.create.quick.1m') },
    { seconds: 300, label: t('task.create.quick.5m') },
    { seconds: 600, label: t('task.create.quick.10m') },
    { seconds: 1800, label: t('task.create.quick.30m') },
  ]

  const addStage = () => {
    const stage = emptyStage(planStages.length + 1)
    setPlanStages(prev => [...prev, stage])
    setExpandedStages(prev => [...prev, stage.id])
  }

  const title = kind === 'plan' ? t('task.create.title.plan') : t('task.create.title.single')

  return (
    <>
      <Panel>
        <PanelHead
          title={title}
          actions={
            <div className="flex flex-wrap items-center gap-2">
              {kind === 'single' && step === 1 ? (
                <>
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    onClick={() => navigate('/cases?tool=har')}
                    title={t('task.create.harTitle')}
                  >
                    <IconFileImport size={15} stroke={1.7} />
                    {t('task.create.fromHar')}
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    onClick={() => navigate('/cases?import=swagger')}
                    title={t('task.create.swaggerTitle')}
                  >
                    <IconFileImport size={15} stroke={1.7} />
                    {t('task.create.fromSwagger')}
                  </button>
                  <div className="segmented">
                    <button
                      type="button"
                      className={mode === 'form' ? 'is-active' : undefined}
                      onClick={() => setMode('form')}
                    >
                      {t('task.create.mode.form')}
                    </button>
                    <button
                      type="button"
                      className={mode === 'flow' ? 'is-active' : undefined}
                      onClick={() => setMode('flow')}
                    >
                      {t('task.create.mode.flow')}
                    </button>
                    <button
                      type="button"
                      className={mode === 'config' ? 'is-active' : undefined}
                      onClick={() => {
                        if (mode === 'form') {
                          if (configTouched) {
                            toast.info(t('task.create.toast.keepManualConfig'))
                          } else {
                            importFromForm()
                          }
                        }
                        setMode('config')
                      }}
                    >
                      {t('task.create.mode.config')}
                    </button>
                  </div>
                </>
              ) : null}
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                onClick={() => setPaletteOpen(true)}
                title={t('task.create.functionPaletteTitle')}
              >
                <IconBook size={15} stroke={1.7} />
                {t('task.create.functionPalette')}
              </button>
            </div>
          }
        />

        {/* 步骤条 */}
        <div className="flex flex-wrap items-center gap-1.5 border-b border-border px-5 py-3">
          {WIZARD_STEPS.map((label, index) => {
            const done = index < step
            const active = index === step
            return (
              <button
                key={label}
                type="button"
                disabled={index > step || submitting}
                aria-current={active ? 'step' : undefined}
                className={clsx(
                  'flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs transition',
                  active
                    ? 'bg-primary font-medium text-primary-fg shadow-sm'
                    : done
                      ? 'text-foreground hover:bg-muted'
                      : 'cursor-default text-subtle',
                )}
                onClick={() => {
                  if (index < step) setStep(index)
                }}
              >
                <span
                  className={clsx(
                    'grid h-4 w-4 place-items-center rounded-full text-[10px]',
                    active ? 'bg-primary-fg/20' : done ? 'bg-primary/15 text-primary' : 'bg-muted',
                  )}
                >
                  {done ? <IconCheck size={10} stroke={2.4} /> : index + 1}
                </span>
                {t(label)}
              </button>
            )
          })}
        </div>

        <form
          onSubmit={event => {
            event.preventDefault()
            if (submitting) return
            if (step < WIZARD_STEPS.length - 1) goNext()
            else void handleFinalSubmit()
          }}
        >
          {/* 第 1 步：基本信息与执行方式 */}
          {step === 0 ? (
            <div className="flex flex-col gap-4 px-5 py-5">
              <div>
                <h3 className="text-sm font-semibold">{t('task.create.step0.title')}</h3>
                <p className="mt-1 text-xs text-subtle">
                  {t('task.create.step0.subtitle')}
                </p>
              </div>
              <div className="grid gap-3 md:grid-cols-2">
                <button
                  type="button"
                  className={clsx(
                    'rounded-[10px] border px-4 py-3 text-left transition',
                    kind === 'single'
                      ? 'border-primary bg-primary/5 shadow-sm'
                      : 'border-border hover:border-primary/40 hover:bg-muted/40',
                  )}
                  onClick={() => setKind('single')}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-semibold">{t('task.create.kind.single')}</span>
                    {kind === 'single' ? <span className="badge badge-info">{t('task.create.kind.current')}</span> : null}
                  </div>
                  <p className="mt-1 text-xs leading-relaxed text-muted-fg">
                    {t('task.create.kind.singleDesc')}
                  </p>
                </button>
                <button
                  type="button"
                  className={clsx(
                    'rounded-[10px] border px-4 py-3 text-left transition',
                    kind === 'plan'
                      ? 'border-primary bg-primary/5 shadow-sm'
                      : 'border-border hover:border-primary/40 hover:bg-muted/40',
                  )}
                  onClick={() => setKind('plan')}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-semibold">{t('task.create.kind.plan')}</span>
                    {kind === 'plan' ? <span className="badge badge-info">{t('task.create.kind.current')}</span> : null}
                  </div>
                  <p className="mt-1 text-xs leading-relaxed text-muted-fg">
                    {t('task.create.kind.planDesc')}
                  </p>
                </button>
              </div>

              {kind === 'plan' ? (
                <div className="grid gap-3 md:grid-cols-2">
                  <Field label={t('task.create.field.planName')} required>
                    <input
                      className="input"
                      value={planName}
                      placeholder={t('task.create.field.planNamePlaceholder')}
                      autoFocus
                      onChange={event => setPlanName(event.target.value)}
                    />
                  </Field>
                  <Field label={t('task.create.field.folder')} hint={t('task.create.field.folderHint')}>
                    <Select
                      className="select"
                      value={folderId}
                      onChange={event => setFolderId(event.target.value)}
                    >
                      <option value="">{t('task.create.field.folderNone')}</option>
                      {folders.map(folder => (
                        <option key={folder.id} value={folder.id}>
                          {folder.name}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Field label={t('task.create.field.description')} hint={t('task.create.field.descriptionHint')}>
                    <input
                      className="input"
                      value={planDescription}
                      placeholder={t('task.create.field.descriptionPlaceholder')}
                      onChange={event => setPlanDescription(event.target.value)}
                    />
                  </Field>
                </div>
              ) : (
                <div className="rounded-[8px] border border-border bg-muted/40 px-3 py-2.5 text-xs leading-relaxed text-muted-fg">
                  {t('task.create.step0.singleHint')}
                </div>
              )}
            </div>
          ) : null}

          {/* 第 2 步：场景配置 */}
          {step === 1 && kind === 'single' ? (
            mode === 'flow' ? (
              <TaskFlowEditor
                onUseConfig={({ yaml: compiledYaml }) => {
                  setConfigText(compiledYaml)
                  setLanguage('yaml')
                  setConfigTouched(true)
                  setMode('config')
                  toast.success(t('task.create.toast.flowCompiled'))
                }}
              />
            ) : mode === 'form' ? (
              <>
                <TaskFormFields
                  form={form}
                  setForm={setForm}
                  headers={headers}
                  setHeaders={setHeaders}
                  variables={variables}
                  setVariables={setVariables}
                  customFunctions={customFunctions}
                  setCustomFunctions={setCustomFunctions}
                  customFunctionDocs={customFunctionDocs}
                  verify={verify}
                  setVerify={setVerify}
                  extractors={extractors}
                  setExtractors={setExtractors}
                  connections={connections}
                  setConnections={setConnections}
                  onPickPublic={() => setPickerOpen(true)}
                  preProcessors={preProcessors}
                  setPreProcessors={setPreProcessors}
                  postProcessors={postProcessors}
                  setPostProcessors={setPostProcessors}
                  script={script}
                  setScript={setScript}
                  variableNames={variableNames}
                />
                <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border bg-muted px-5 py-3.5">
                  <span className="text-xs text-subtle">
                    {t('task.create.form.hint')}
                  </span>
                  <button type="button" className="btn btn-sm" onClick={openPreview}>
                    {t('task.create.form.preview')}
                  </button>
                </div>
              </>
            ) : (
              <div className="border-t border-border first:border-t-0">
                <div className="px-5 py-4">
                  <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                    <h3 className="text-sm font-semibold">{t('task.create.config.title')}</h3>
                    <div className="flex flex-wrap items-center gap-2">
                      <Select
                        className="select"
                        style={{ width: 92, height: 28 }}
                        value={language}
                        onChange={event => switchLanguage(event.target.value as ConfigLanguage)}
                      >
                        <option value="yaml">YAML</option>
                        <option value="json">JSON</option>
                      </Select>
                      <button type="button" className="btn btn-xs" onClick={formatConfigText}>
                        {t('task.create.config.format')}
                      </button>
                      <button type="button" className="btn btn-xs" onClick={validateConfigText}>
                        {t('task.create.config.validate')}
                      </button>
                      <button type="button" className="btn btn-xs" onClick={importFromForm}>
                        {t('task.create.config.importFromForm')}
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs"
                        onClick={() => {
                          setConfigText(defaultConfig())
                          setConfigTouched(true)
                          setLanguage('yaml')
                          toast.success(t('task.create.toast.templateReset'))
                        }}
                      >
                        {t('task.create.config.resetTemplate')}
                      </button>
                    </div>
                  </div>
                  <ConfigEditor
                    value={configText}
                    language={language}
                    onChange={value => {
                      setConfigText(value)
                      setConfigTouched(true)
                    }}
                  />
                </div>
                <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border bg-muted px-5 py-3.5">
                  <span className="text-xs text-subtle">
                    {t('task.create.config.hint')}
                  </span>
                </div>
              </div>
            )
          ) : null}

          {step === 1 && kind === 'plan' ? (
            <div className="flex flex-col gap-3 px-5 py-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h3 className="text-sm font-semibold">{t('task.create.plan.scenarioTitle')}</h3>
                  <p className="mt-0.5 text-xs text-subtle">
                    {t('task.create.plan.scenarioSubtitle')}
                  </p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <button type="button" className="btn btn-sm" onClick={addStage}>
                    <IconPlus size={14} stroke={1.8} /> {t('task.create.plan.addStage')}
                  </button>
                </div>
              </div>
              {casesQuery.isError ? (
                <p className="text-xs text-danger">{t('task.create.plan.casesLoadFailed', { error: errorText(casesQuery.error) })}</p>
              ) : null}
              <div className="flex flex-col gap-2.5">
                {planStages.map((stage, index) => (
                  <StageCard
                    key={stage.id}
                    stage={stage}
                    index={index}
                    total={planStages.length}
                    expanded={expandedStages.includes(stage.id)}
                    onCreateCase={() => setQuickStageId(stage.id)}
                    cases={cases}
                    onToggleExpand={() =>
                      setExpandedStages(prev =>
                        prev.includes(stage.id) ? prev.filter(id => id !== stage.id) : [...prev, stage.id],
                      )
                    }
                    onChange={patch =>
                      setPlanStages(prev =>
                        prev.map(item => (item.id === stage.id ? { ...item, ...patch } : item)),
                      )
                    }
                    onRemove={() =>
                      setPlanStages(prev =>
                        prev.length <= 1 ? prev : prev.filter(item => item.id !== stage.id),
                      )
                    }
                    onMove={offset => {
                      const target = index + offset
                      if (target < 0 || target >= planStages.length) return
                      setPlanStages(prev => {
                        const next = [...prev]
                        const [moved] = next.splice(index, 1)
                        next.splice(target, 0, moved)
                        return next
                      })
                    }}
                  />
                ))}
              </div>
            </div>
          ) : null}

          {/* 第 3 步：压力配置 */}
          {step === 2 ? (
            <div className="flex flex-col gap-4 px-5 py-5">
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div>
                  <h3 className="text-sm font-semibold">{t('task.create.pressure.title')}</h3>
                  <p className="mt-1 text-xs text-subtle">
                    {t('task.create.pressure.subtitle')}
                  </p>
                </div>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  onClick={() => setPresetDialogOpen(true)}
                >
                  {t('task.create.pressure.managePresets')}
                </button>
              </div>
              <div className="grid gap-3 transition-all md:grid-cols-3">
                {pressurePresets.map(preset => {
                  const active = pressurePreset === preset.id
                  const loadLabel =
                    preset.durationSeconds > 0
                      ? t('task.create.pressure.seconds', { count: preset.durationSeconds })
                      : t('task.create.pressure.requestsPerConcurrency', { count: preset.requests })
                  return (
                    <button
                      key={preset.id}
                      type="button"
                      className={clsx(
                        'group rounded-[10px] border px-3.5 py-3 text-left transition-all duration-200',
                        active
                          ? 'border-primary bg-primary/5 shadow-sm'
                          : 'border-border hover:-translate-y-0.5 hover:border-primary/40 hover:bg-muted/40 hover:shadow-sm',
                      )}
                      onClick={() => applyPreset(preset.id)}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-sm font-semibold">{preset.label}</span>
                        {active ? <span className="badge badge-info">{t('task.create.pressure.selected')}</span> : null}
                      </div>
                      <p className="mt-1 text-[11px] leading-relaxed text-muted-fg">
                        {preset.description ||
                          t('task.create.pressure.presetSummary', {
                            concurrency: preset.concurrency,
                            load: loadLabel,
                          })}
                      </p>
                      <div className="mt-2 flex flex-wrap gap-1.5 text-[11px] text-subtle">
                        <span className="rounded bg-muted px-1.5 py-0.5">
                          {t('task.create.pressure.concurrencyBadge', { count: preset.concurrency })}
                        </span>
                        <span className="rounded bg-muted px-1.5 py-0.5">{loadLabel}</span>
                      </div>
                    </button>
                  )
                })}
                <button
                  type="button"
                  className={clsx(
                    'rounded-[10px] border border-dashed px-3.5 py-3 text-left transition-all duration-200',
                    pressurePreset === 'custom'
                      ? 'border-primary bg-primary/5 shadow-sm'
                      : 'border-border hover:border-primary/40 hover:bg-muted/40',
                  )}
                  onClick={() => applyPreset('custom')}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-semibold">{t('task.create.pressure.custom')}</span>
                    {pressurePreset === 'custom' ? <span className="badge badge-info">{t('task.create.pressure.selected')}</span> : null}
                  </div>
                  <p className="mt-1 text-[11px] leading-relaxed text-muted-fg">
                    {t('task.create.pressure.customDesc')}
                  </p>
                  <div className="mt-2 flex flex-wrap gap-1.5 text-[11px] text-subtle">
                    <span className="rounded bg-muted px-1.5 py-0.5">
                      {t('task.create.pressure.concurrencyBadge', { count: pressureConcurrency || 0 })}
                    </span>
                    <span className="rounded bg-muted px-1.5 py-0.5">
                      {Number(pressureDuration) > 0
                        ? t('task.create.pressure.seconds', { count: pressureDuration })
                        : t('task.create.pressure.requestsPerConcurrency', { count: pressureRequests || 0 })}
                    </span>
                  </div>
                </button>
              </div>

              <div className="grid gap-3 md:grid-cols-3">
                <Field
                  label={t('task.create.pressure.concurrency')}
                  required
                  hint={t('task.create.pressure.concurrencyHint', { count: pressureConcurrency || 0 })}
                >
                  <input
                    type="number"
                    min={1}
                    className="input"
                    value={pressureConcurrency}
                    onChange={event => {
                      setPressureConcurrency(event.target.value)
                      setPressurePreset('custom')
                    }}
                  />
                </Field>
                <Field label={t('task.create.pressure.duration')} hint={t('task.create.pressure.durationHint')}>
                  <div className="flex flex-col gap-1.5">
                    <input
                      type="number"
                      min={0}
                      className="input"
                      value={pressureDuration}
                      placeholder={t('task.create.pressure.durationPlaceholder')}
                      onChange={event => {
                        setPressureDuration(event.target.value)
                        setPressurePreset('custom')
                      }}
                    />
                    <div className="flex flex-wrap gap-1">
                      {durationQuick.map(item => (
                        <button
                          key={item.seconds}
                          type="button"
                          className={clsx(
                            'rounded px-1.5 py-0.5 text-[11px] transition',
                            Number(pressureDuration) === item.seconds
                              ? 'bg-primary/10 font-medium text-primary'
                              : 'bg-muted text-muted-fg hover:bg-border',
                          )}
                          onClick={() => {
                            setPressureDuration(String(item.seconds))
                            setPressurePreset('custom')
                          }}
                        >
                          {item.label}
                        </button>
                      ))}
                    </div>
                  </div>
                </Field>
                <Field label={t('task.create.pressure.requests')} hint={t(Number(pressureDuration) > 0 ? 'quickStart.hint.clearDuration' : 'task.create.pressure.requestsHint')}>
                  <input
                    type="number"
                    min={0}
                    className="input"
                    disabled={Number(pressureDuration) > 0}
                    value={Number(pressureDuration) > 0 ? '' : pressureRequests}
                    placeholder={t('task.create.pressure.requestsPlaceholder')}
                    onChange={event => {
                      setPressureRequests(event.target.value)
                      setPressurePreset('custom')
                    }}
                  />
                </Field>
              </div>

              <div className="rounded-[8px] border border-border bg-muted/40 px-3 py-2.5 text-xs leading-relaxed text-muted-fg">
                {kind === 'plan'
                  ? t('task.create.pressure.infoPlan')
                  : t('task.create.pressure.infoSingle')}
              </div>
            </div>
          ) : null}

          {/* 第 4 步：环境与节点 */}
          {step === 3 ? (
            <div className="flex flex-col gap-3 px-5 py-5">
              <div>
                <h3 className="text-sm font-semibold">{t('task.create.env.title')}</h3>
                <p className="mt-1 text-xs text-subtle">
                  {t('task.create.env.subtitle')}
                </p>
              </div>
              <PlanExecutionFields
                draft={{ environment, executionMode, nodeMode, slaveRegion, slaveIds }}
                onChange={patchExecution}
                showExecutionMode={kind === 'plan'}
                environmentLabel={t('task.create.env.environmentLabel')}
              />
              {kind === 'single' ? (
                <div className="rounded-[8px] border border-border bg-muted/40 px-3 py-2.5 text-xs leading-relaxed text-muted-fg">
                  {t('task.create.env.singleHint')}
                </div>
              ) : null}
            </div>
          ) : null}

          {/* 第 5 步：触发与保存后动作 */}
          {step === 4 ? (
            <div className="flex flex-col gap-4 px-5 py-5">
              <div>
                <h3 className="text-sm font-semibold">{t('task.create.trigger.title')}</h3>
                <p className="mt-1 text-xs text-subtle">
                  {t('task.create.trigger.subtitle')}
                </p>
              </div>

              <div className="grid gap-2 rounded-[10px] border border-border bg-muted/30 p-3 text-xs sm:grid-cols-2 lg:grid-cols-3">
                <div>
                  <span className="text-subtle">{t('task.create.summary.mode')}</span>
                  {kind === 'plan' ? t('task.create.kind.plan') : t('task.create.kind.single')}
                  {kind === 'plan' && planStages.length > 0
                    ? t('task.create.summary.stagesSuffix', { count: planStages.length })
                    : ''}
                </div>
                <div>
                  <span className="text-subtle">{t('task.create.summary.environment')}</span>
                  {environment || t('task.create.summary.noEnvironment')}
                </div>
                <div>
                  <span className="text-subtle">{t('task.create.summary.nodes')}</span>
                  {nodeMode === 'all'
                    ? t('task.create.summary.allNodes')
                    : nodeMode === 'region'
                      ? t('task.create.summary.region', { region: slaveRegion || '—' })
                      : t('task.create.summary.specificNodes', { count: slaveIds.length })}
                </div>
                {kind === 'plan' ? (
                  <div className="col-span-full grid gap-1">
                    <span className="text-subtle">{t('task.create.summary.pressure')}</span>
                    {summaryStages.map((stage, index) => (
                      <div key={index} className="flex flex-wrap gap-x-2">
                        <strong className="break-all">{stage.name}</strong>
                        <span>{stagePressure(stage).join(' · ')}</span>
                      </div>
                    ))}
                  </div>
                ) : (
                  <div>
                    <span className="text-subtle">{t('task.create.summary.pressure')}</span>
                    {Number(pressureDuration) > 0
                      ? t('task.create.summary.pressureValue', {
                          concurrency: pressureConcurrency,
                          load: t('task.create.pressure.seconds', { count: pressureDuration }),
                        })
                      : t('quickStart.pressure.byRequests', {
                          concurrency: pressureConcurrency,
                          requests: pressureRequests,
                          total: Number(pressureConcurrency) * Number(pressureRequests),
                        })}
                  </div>
                )}
                {kind === 'plan' ? (
                  <div>
                    <span className="text-subtle">{t('task.create.summary.stageExecution')}</span>
                    {executionMode === 'parallel'
                      ? t('task.create.summary.parallel')
                      : t('task.create.summary.sequential')}
                  </div>
                ) : null}
              </div>

              {kind === 'plan' ? (
                <>
                  <Field label={t('task.create.trigger.mode')} hint={t('task.create.trigger.modeHint')}>
                    <div className="grid grid-cols-3 gap-1 rounded-[10px] border border-border p-1">
                      {(
                        [
                          { value: 'manual', label: t('task.create.trigger.manual') },
                          { value: 'interval', label: t('task.create.trigger.interval') },
                          { value: 'cron', label: t('task.create.trigger.cron') },
                        ] as const
                      ).map(item => (
                        <button
                          key={item.value}
                          type="button"
                          className={clsx(
                            'rounded-md px-2 py-1.5 text-xs transition',
                            triggerMode === item.value
                              ? 'bg-primary font-medium text-primary-fg shadow-sm'
                              : 'text-muted-fg hover:bg-muted',
                          )}
                          onClick={() => setTriggerMode(item.value)}
                        >
                          {item.label}
                        </button>
                      ))}
                    </div>
                  </Field>

                  {triggerMode === 'interval' ? (
                    <Field label={t('task.create.trigger.intervalLabel')} hint={t('task.create.trigger.intervalHint')}>
                      <input
                        type="number"
                        min={10}
                        className="input"
                        value={triggerInterval}
                        onChange={event => setTriggerInterval(event.target.value)}
                      />
                    </Field>
                  ) : null}

                  {triggerMode === 'cron' ? (
                    <CronField value={triggerCron} onChange={setTriggerCron} />
                  ) : null}

                  {triggerMode !== 'manual' ? (
                    <label className="flex items-center gap-2 text-xs">
                      <input
                        type="checkbox"
                        checked={planEnabled}
                        onChange={event => setPlanEnabled(event.target.checked)}
                      />
                      {t('task.create.trigger.enableSchedule')}
                    </label>
                  ) : null}
                </>
              ) : null}

              <label className="flex items-start gap-2 rounded-[8px] border border-border px-3 py-2.5 text-xs">
                <input
                  type="checkbox"
                  className="mt-0.5"
                  disabled={!canRun || submitting}
                  checked={startOnSave}
                  onChange={event => setRunAfter(event.target.checked)}
                />
                <span>
                  {kind === 'plan'
                    ? t('task.create.trigger.runAfterPlan')
                    : t('task.create.trigger.runAfterSingle')}
                  {!canRun ? (
                    <span className="block text-subtle">
                      {t(slavesQuery.isPending ? 'quickStart.summary.checkingNodes' :
                        slavesQuery.isError ? 'quickStart.summary.nodeError' : 'task.create.trigger.saveOnly')}
                    </span>
                  ) : startOnSave ? (
                    <span className="block text-subtle">
                      {t('task.create.trigger.runAfterHint')}
                    </span>
                  ) : null}
                </span>
              </label>
            </div>
          ) : null}

          {/* 底部操作栏 */}
          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border bg-muted px-5 py-3.5">
            <button
              type="button"
              className="btn btn-sm"
              disabled={step === 0 || submitting}
              onClick={() => setStep(prev => Math.max(0, prev - 1))}
            >
              <IconArrowLeft size={14} stroke={1.8} /> {t('task.create.action.prev')}
            </button>
            <div className="flex items-center gap-2">
              <span className="text-xs text-subtle">
                {t('task.create.stepIndicator', {
                  current: step + 1,
                  total: WIZARD_STEPS.length,
                  label: t(WIZARD_STEPS[step]),
                })}
              </span>
              {step < WIZARD_STEPS.length - 1 ? (
                <button key="next" type="button" className="btn btn-sm btn-primary" onClick={goNext}>
                  {t('task.create.action.next')} <IconArrowRight size={14} stroke={1.8} />
                </button>
              ) : (
                <button key="create" type="submit" className="btn btn-sm btn-primary" disabled={submitting}>
                  <IconRocket size={14} stroke={1.8} />
                  {submitting
                    ? t('task.create.action.submitting')
                    : startOnSave
                      ? t('task.create.action.createAndRun')
                      : kind === 'plan'
                        ? t('task.create.action.createPlan')
                        : t('task.create.action.createTask')}
                </button>
              )}
            </div>
          </div>
        </form>
      </Panel>

      <Drawer
        open={Boolean(preview)}
        width={880}
        title={t('task.create.preview.title')}
        subtitle={t('task.create.preview.subtitle')}
        onClose={() => setPreview(null)}
        footer={
          <button type="button" className="btn btn-sm ml-auto" onClick={() => setPreview(null)}>
            {t('task.create.preview.close')}
          </button>
        }
      >
        {preview ? (
          <>
            <div className="segmented mb-2.5">
              <button
                type="button"
                className={previewTab === 'yaml' ? 'is-active' : undefined}
                onClick={() => setPreviewTab('yaml')}
              >
                YAML
              </button>
              <button
                type="button"
                className={previewTab === 'json' ? 'is-active' : undefined}
                onClick={() => setPreviewTab('json')}
              >
                JSON
              </button>
            </div>
            <pre className="modal-pre">{previewTab === 'yaml' ? preview.yaml : preview.json}</pre>
          </>
        ) : null}
      </Drawer>

      <FunctionPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        variables={variableNames}
        customFunctions={customFunctionDocs}
      />
      <PressurePresetDialog
        open={presetDialogOpen}
        presets={pressurePresets}
        onClose={() => setPresetDialogOpen(false)}
        onSave={list => {
          setPressurePresets(list)
          savePressurePresets(list)
          setPressurePreset(prev =>
            prev === 'custom' || list.some(item => item.id === prev) ? prev : 'custom',
          )
          toast.success(t('task.create.toast.presetsSaved', { count: list.length }))
          setPresetDialogOpen(false)
        }}
      />
      <DataSourcePicker
        open={pickerOpen}
        usedNames={connections.map(item => item.name)}
        onClose={() => setPickerOpen(false)}
        onConfirm={applyPublicDataSources}
      />
      <QuickCaseDialog
        open={Boolean(quickStage)}
        stageName={quickStage?.name}
        onClose={() => setQuickStageId(null)}
        onCreated={item => {
          const caseId = item.id ?? ''
          if (!caseId) return
          const targetStageId = quickStageId
          if (!targetStageId) return
          setPlanStages(prev =>
            prev.map(stage =>
              stage.id === targetStageId ? { ...stage, cases: [...stage.cases, caseId] } : stage,
            ),
          )
          setExpandedStages(prev =>
            prev.includes(targetStageId) ? prev : [...prev, targetStageId],
          )
        }}
      />
    </>
  )
}
