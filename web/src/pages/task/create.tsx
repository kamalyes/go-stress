import { Select } from '@/components/select'
import { useEffect, useMemo, useState } from 'react'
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
import { ConfigEditor, type ConfigLanguage } from '@/components/code-editor'
import { CronField } from '@/components/cron-field'
import { DataSourcePicker } from '@/components/datasource-picker'
import { Drawer } from '@/components/drawer'
import { FunctionPalette } from '@/components/function-palette'
import type { CustomFunctionDoc } from '@/lib/template-functions'
import { Field, Panel, PanelHead } from '@/components/ui'
import { PlanExecutionFields } from '@/pages/plans/plan-execution-fields'
import { StageCard } from '@/pages/plans/plan-dialog'
import {
  emptyStage,
  loadPressurePresets,
  savePressurePresets,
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
  DEFAULT_CONFIG,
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

const WIZARD_STEPS = ['基本信息', '场景配置', '压力配置', '环境与节点', '触发与运行'] as const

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
  if (!Number.isFinite(concurrency) || concurrency < 1) {
    return { error: '并发数必须是大于 0 的数字' }
  }
  const durationSeconds = durationText.trim() === '' ? 0 : Number(durationText)
  if (!Number.isFinite(durationSeconds) || durationSeconds < 0) {
    return { error: '持续时长必须是大于等于 0 的秒数' }
  }
  const requests = requestsText.trim() === '' ? 0 : Number(requestsText)
  if (!Number.isFinite(requests) || requests < 0) {
    return { error: '每并发请求数必须是大于等于 0 的整数' }
  }
  if (durationSeconds < 1 && requests < 1) {
    return { error: '持续时长（秒）与请求数至少填一个' }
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
  const navigate = useNavigate()
  const location = useLocation()
  const queryClient = useQueryClient()
  const search = new URLSearchParams(location.search)

  // HAR 向导生成配置后跳到这里：直接进配置模式，少一次手工粘贴
  const importedConfig = (location.state as { configText?: string } | null)?.configText ?? ''

  const [kind, setKind] = useState<CreateKind>(search.get('kind') === 'plan' ? 'plan' : 'single')
  const [step, setStep] = useState(importedConfig ? 1 : 0)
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
  const [configText, setConfigText] = useState(importedConfig || DEFAULT_CONFIG)
  const [configTouched, setConfigTouched] = useState(false)
  const [preview, setPreview] = useState<{ yaml: string; json: string } | null>(null)
  const [previewTab, setPreviewTab] = useState<ConfigLanguage>('yaml')

  const [planStages, setPlanStages] = useState<StageDraft[]>(() => [emptyStage(1)])
  const [expandedStages, setExpandedStages] = useState<string[]>([])
  const [quickCaseOpen, setQuickCaseOpen] = useState(false)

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
    toast.success('已从导入向导生成配置，确认后即可继续')
    navigate(location.pathname + location.search, { replace: true, state: null })
  }, [importedConfig, location.pathname, location.search, navigate])

  /** 装配公共数据源：同名覆盖，其余追加 */
  const applyPublicDataSources = (items: DataSource[]) => {
    const drafts = items.map(draftFromDataSource)
    setConnections(prev => [...prev.filter(item => !drafts.some(draft => draft.name === item.name)), ...drafts])
    toast.success(`已装配 ${items.length} 个公共数据源`)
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
    toast.success('已从表单导入配置')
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
      toast.error(`格式转换失败：${errorText(error)}`)
    }
  }

  const formatConfigText = () => {
    try {
      if (language === 'json') {
        setConfigText(JSON.stringify(JSON.parse(configText), null, 2))
      } else {
        setConfigText(yaml.dump(yaml.load(configText) ?? {}, YAML_DUMP_OPTIONS))
      }
      toast.success('配置已格式化')
    } catch (error) {
      toast.error(`格式化失败：${errorText(error)}`)
    }
  }

  const validateConfigText = () => {
    try {
      const parsed = (language === 'yaml' ? yaml.load(configText) : JSON.parse(configText)) as Record<
        string,
        unknown
      > | null
      if (!parsed || typeof parsed !== 'object') throw new Error('配置内容为空')
      if (!parsed.protocol) throw new Error('缺少必填字段：protocol')
      const protocol = String(parsed.protocol).toLowerCase()
      if (!PROTOCOLS.includes(protocol)) {
        throw new Error(`协议不支持，可选：${PROTOCOLS.join(' / ')}`)
      }
      // 必填项按协议区分：Kafka 看 topic、Redis 看 command，不能一律要求 url
      // [EN] Required fields differ per protocol: Kafka uses topic, Redis uses command, only HTTP-like protocols need url.
      if (protocol === 'kafka') {
        const kafka = (parsed.kafka ?? {}) as Record<string, unknown>
        const brokers = Array.isArray(kafka.brokers) ? kafka.brokers : []
        if (brokers.length === 0) throw new Error('Kafka 协议需要填写 kafka.brokers')
        if (!parsed.topic && !kafka.topic) throw new Error('Kafka 协议需要填写 topic 或 kafka.topic')
      } else if (protocol === 'redis') {
        const redis = (parsed.redis ?? {}) as Record<string, unknown>
        if (!redis.addr) throw new Error('Redis 协议需要填写 redis.addr')
        if (!parsed.command) throw new Error('Redis 协议需要填写 command')
      } else if (protocol === 'grpc') {
        if (!parsed.url) throw new Error('gRPC 协议需要填写 url（host:port）')
        const grpc = (parsed.grpc ?? {}) as Record<string, unknown>
        if (!grpc.service || !grpc.method) throw new Error('gRPC 协议需要填写 grpc.service 与 grpc.method')
      } else {
        const hasURL = Boolean(parsed.url)
        const hasAPIs = Boolean(parsed.host) && Array.isArray(parsed.apis) && parsed.apis.length > 0
        if (!hasURL && !hasAPIs) throw new Error('缺少必填字段：url，或多接口的 host + apis')
      }
      if (parsed.concurrency && Number(parsed.concurrency) < 1) throw new Error('并发数必须大于 0')

      const scriptBlock = parsed.script as Record<string, unknown> | undefined
      if (scriptBlock) {
        const engine = String(scriptBlock.engine ?? 'lua').toLowerCase()
        if (!SCRIPT_ENGINES.includes(engine as ScriptEngine)) {
          throw new Error(`脚本引擎不支持：${engine}，可选 ${SCRIPT_ENGINES.join(' / ')}`)
        }
        if (!scriptBlock.request && !scriptBlock.response) {
          throw new Error('script 段没有 request 或 response')
        }
        const timeout = scriptBlock.timeout
        if (timeout && !/^[0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h)$/.test(String(timeout))) {
          throw new Error(`脚本超时格式不正确：${String(timeout)}`)
        }
        if (engine === 'exec') {
          const execConfig = scriptBlock.exec as Record<string, unknown> | undefined
          const command = execConfig?.command
          if (!Array.isArray(command) || command.length === 0) {
            throw new Error('exec 引擎缺少 exec.command')
          }
        }
      }
      toast.success('配置校验通过')
    } catch (error) {
      toast.error(`配置校验失败：${errorText(error)}`)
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
      return { error: '请先在积木模式点「编译并使用配置」，把积木编译成配置后再进入下一步' }
    }
    let raw = ''
    if (mode === 'form') {
      if (form.duration <= 0 && form.requests <= 0) {
        return { error: '持续时间与每并发请求数至少填一个' }
      }
      if (form.protocol === 'grpc') {
        if (!form.url.trim()) return { error: '请填写 gRPC 地址（host:port）' }
        if (!form.grpcService.trim() || !form.grpcMethod.trim()) {
          return { error: 'gRPC 需要服务名与方法名，可先点「连通性测试」从下拉里选' }
        }
        if (!form.grpcReflection && !form.grpcProtoFile.trim()) {
          return { error: '关闭反射时需要填写 proto 文件（相对路径按配置所在目录解析）' }
        }
      }
      if (form.protocol === 'kafka') {
        if (splitList(form.kafkaBrokers).length === 0) return { error: '请填写 Kafka Broker 地址' }
        if (!form.kafkaTopic.trim()) return { error: '请填写 Kafka Topic' }
        if (form.kafkaCodec === 'protobuf' && (!form.kafkaProtoFile.trim() || !form.kafkaMessageType.trim())) {
          return { error: 'Kafka protobuf 编码需要填写 proto 文件与消息类型' }
        }
      }
      if (form.protocol === 'redis') {
        if (!form.redisAddr.trim()) return { error: '请填写 Redis 地址（host:port）' }
        if (!form.redisCommand.trim()) return { error: '请填写 Redis 命令' }
      }
      if (form.protocol === 'websocket') {
        const target = form.url.trim()
        if (!target) return { error: '请填写 WebSocket 地址' }
        if (!/^(wss?|https?):\/\//i.test(target)) {
          return { error: 'WebSocket 地址需以 ws:// 或 wss:// 开头' }
        }
      }
      if (form.protocol === 'http' && !form.url.trim()) {
        return { error: '请填写目标 URL' }
      }
      if (
        form.chaosEnabled &&
        form.chaosLatency <= 0 &&
        form.chaosJitter <= 0 &&
        form.chaosErrorRate <= 0 &&
        form.chaosDropRate <= 0
      ) {
        return { error: '混沌注入已启用，但延迟、抖动、错误率、断连率全为 0' }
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
      if (!raw) return { error: '请先填写配置内容' }
    }

    let parsed: unknown
    try {
      parsed = mode === 'form' ? JSON.parse(raw) : language === 'json' ? JSON.parse(raw) : yaml.load(raw)
    } catch (error) {
      return { error: `配置格式错误：${errorText(error)}` }
    }
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return { error: '配置内容需为对象' }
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
    if (planStages.length === 0) return '至少需要一个阶段'
    const emptyIndex = planStages.findIndex(stage => stage.cases.length === 0)
    if (emptyIndex >= 0) {
      return `「${planStages[emptyIndex].name.trim() || `阶段 ${emptyIndex + 1}`}」还没有选择用例`
    }
    return null
  }

  const validateStep = (index: number): string | null => {
    if (index === 0) {
      if (kind === 'plan' && !planName.trim()) return '请填写压测计划名称'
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
      if (nodeMode === 'specific' && slaveIds.length === 0) return '已选择指定节点，请至少勾选一个执行节点'
      if (nodeMode === 'region' && !slaveRegion.trim()) return '已选择按区域执行，请填写区域名称'
      return null
    }
    if (kind === 'plan') {
      const built = buildPlanDraft()
      if (!built.draft) return built.error ?? '计划配置不完整'
      return validateDraft(built.draft)
    }
    return null
  }

  const goNext = () => {
    const problem = validateStep(step)
    if (problem) {
      toast.error(problem)
      return
    }
    // 单次压测表单模式：进入压力配置前把表单的负载参数同步过去，
    // 否则第 3 步默认的 60 秒会覆盖表单里的每并发请求数
    // [EN] Sync form load params into the pressure step so its defaults do not silently override the form.
    if (step === 1 && kind === 'single' && mode === 'form') {
      setPressureConcurrency(String(form.concurrency))
      setPressureDuration(form.duration > 0 ? String(form.duration) : '')
      setPressureRequests(form.duration > 0 ? '' : String(form.requests))
      setPressurePreset('custom')
    }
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
          toast.error(built.error ?? '配置无效')
          return
        }
        const payload =
          mode === 'form' || language === 'json'
            ? JSON.stringify(built.config)
            : yaml.dump(built.config, YAML_DUMP_OPTIONS)
        const created = await api.createTask(payload)
        const taskId = created.task_id ?? ''
        if (!taskId) throw new Error('接口未返回任务 ID')
        if (runAfter) await api.startTask(taskId, startOptionsForSingle())
        toast.success(runAfter ? `任务已创建并启动：${taskId}` : `任务已创建：${taskId}`, {
          description: '已进入任务详情',
        })
        void queryClient.invalidateQueries({ queryKey: ['tasks'] })
        navigate(`/tasks/${taskId}`)
        return
      }

      const built = buildPlanDraft()
      if (!built.draft) {
        toast.error(built.error ?? '计划配置不完整')
        return
      }
      const problem = validateDraft(built.draft)
      if (problem) {
        toast.error(problem)
        return
      }
      const created = await api.createPlan(toPlanInput(built.draft))
      const planId = created.plan?.id ?? ''
      if (!planId) throw new Error('接口未返回计划 ID')
      if (runAfter) await api.runPlan(planId)
      toast.success(
        runAfter
          ? `计划已创建并开始执行：${created.plan?.name ?? ''}`
          : `计划已创建：${created.plan?.name ?? ''}`,
      )
      void queryClient.invalidateQueries({ queryKey: ['plans'] })
      navigate(`/plans/${planId}`)
    } catch (error) {
      toast.error('创建失败', { description: errorText(error) })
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

  const durationQuick = [
    { seconds: 30, label: '30秒' },
    { seconds: 60, label: '1分钟' },
    { seconds: 300, label: '5分钟' },
    { seconds: 600, label: '10分钟' },
    { seconds: 1800, label: '30分钟' },
  ]

  const addStage = () => {
    const stage = emptyStage(planStages.length + 1)
    setPlanStages(prev => [...prev, stage])
    setExpandedStages(prev => [...prev, stage.id])
  }

  const title = kind === 'plan' ? '压测计划 · 新建' : '压测计划 · 新建单次压测'
  const subtitle =
    kind === 'plan'
      ? '压测计划包含压测任务：按 MeterSphere 向导配置基本信息 → 场景编排 → 压力配置 → 环境与节点 → 触发与运行'
      : '单次压测是计划的一种执行方式：同样走统一向导，可选择环境、压力预设和节点范围；保存后直达任务详情'

  return (
    <>
      <Panel>
        <PanelHead
          title={title}
          subtitle={subtitle}
          actions={
            <div className="flex flex-wrap items-center gap-2">
              {kind === 'single' && step === 1 ? (
                <>
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    onClick={() => navigate('/har')}
                    title="从浏览器 HAR 录制生成配置：可重排步骤、配置步骤间变量注入"
                  >
                    <IconFileImport size={15} stroke={1.7} />
                    从 HAR 导入
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    onClick={() => navigate('/cases?import=swagger')}
                    title="在用例库统一入口导入 Swagger 2.0 / OpenAPI 3 文档，解析勾选接口后生成用例"
                  >
                    <IconFileImport size={15} stroke={1.7} />
                    从 Swagger / OpenAPI 导入
                  </button>
                  <div className="segmented">
                    <button
                      type="button"
                      className={mode === 'form' ? 'is-active' : undefined}
                      onClick={() => setMode('form')}
                    >
                      表单模式
                    </button>
                    <button
                      type="button"
                      className={mode === 'flow' ? 'is-active' : undefined}
                      onClick={() => setMode('flow')}
                    >
                      积木模式
                    </button>
                    <button
                      type="button"
                      className={mode === 'config' ? 'is-active' : undefined}
                      onClick={() => {
                        if (mode === 'form') {
                          if (configTouched) {
                            toast.info('已保留配置模式的手工修改，需要表单覆盖时请点「从表单导入」')
                          } else {
                            importFromForm()
                          }
                        }
                        setMode('config')
                      }}
                    >
                      配置模式
                    </button>
                  </div>
                </>
              ) : null}
              {kind === 'plan' && step === 1 ? (
                <button type="button" className="btn btn-sm btn-ghost" onClick={() => setQuickCaseOpen(true)}>
                  <IconPlus size={15} stroke={1.7} /> 新建场景
                </button>
              ) : null}
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                onClick={() => setPaletteOpen(true)}
                title="查看可用的模板函数与变量写法"
              >
                <IconBook size={15} stroke={1.7} />
                函数手册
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
                disabled={index > step}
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
                {label}
              </button>
            )
          })}
        </div>

        <form
          onSubmit={event => {
            event.preventDefault()
            if (step < WIZARD_STEPS.length - 1) goNext()
            else void handleFinalSubmit()
          }}
        >
          {/* 第 1 步：基本信息与执行方式 */}
          {step === 0 ? (
            <div className="flex flex-col gap-4 px-5 py-5">
              <div>
                <h3 className="text-sm font-semibold">选择执行方式</h3>
                <p className="mt-1 text-xs text-subtle">
                  单次压测与压测计划共用同一套场景、压力、环境与节点配置；单次压测创建后直接进入任务详情，计划可周期调度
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
                    <span className="text-sm font-semibold">单次压测</span>
                    {kind === 'single' ? <span className="badge badge-info">当前</span> : null}
                  </div>
                  <p className="mt-1 text-xs leading-relaxed text-muted-fg">
                    一次性执行一份配置，不占计划列表；可选保存后立即启动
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
                    <span className="text-sm font-semibold">压测计划</span>
                    {kind === 'plan' ? <span className="badge badge-info">当前</span> : null}
                  </div>
                  <p className="mt-1 text-xs leading-relaxed text-muted-fg">
                    多个阶段串行/并行编排，支持手动、间隔或 Cron 定时触发
                  </p>
                </button>
              </div>

              {kind === 'plan' ? (
                <div className="grid gap-3 md:grid-cols-2">
                  <Field label="计划名称" required>
                    <input
                      className="input"
                      value={planName}
                      placeholder="如 核心链路夜间基线"
                      autoFocus
                      onChange={event => setPlanName(event.target.value)}
                    />
                  </Field>
                  <Field label="所属目录" hint="可选：按目录归类压测计划">
                    <Select
                      className="select"
                      value={folderId}
                      onChange={event => setFolderId(event.target.value)}
                    >
                      <option value="">未分组</option>
                      {folders.map(folder => (
                        <option key={folder.id} value={folder.id}>
                          {folder.name}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Field label="说明" hint="可选：写清楚这份计划压什么、什么时候跑">
                    <input
                      className="input"
                      value={planDescription}
                      placeholder="例如 每晚 2 点对核心接口做基线回归"
                      onChange={event => setPlanDescription(event.target.value)}
                    />
                  </Field>
                </div>
              ) : (
                <div className="rounded-[8px] border border-border bg-muted/40 px-3 py-2.5 text-xs leading-relaxed text-muted-fg">
                  单次压测不占用计划列表，也不保存名称；如需长期保留或周期执行，请切换到「压测计划」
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
                  toast.success('积木已编译为配置，可继续下一步')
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
                    表单模式会实时生成等价配置，可切到配置模式查看与微调
                  </span>
                  <button type="button" className="btn btn-sm" onClick={openPreview}>
                    预览配置
                  </button>
                </div>
              </>
            ) : (
              <div className="border-t border-border first:border-t-0">
                <div className="px-5 py-4">
                  <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                    <h3 className="text-sm font-semibold">配置内容</h3>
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
                        格式化
                      </button>
                      <button type="button" className="btn btn-xs" onClick={validateConfigText}>
                        校验
                      </button>
                      <button type="button" className="btn btn-xs" onClick={importFromForm}>
                        从表单导入
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs"
                        onClick={() => {
                          setConfigText(DEFAULT_CONFIG)
                          setConfigTouched(true)
                          setLanguage('yaml')
                          toast.success('已重置为默认模板')
                        }}
                      >
                        重置模板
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
                    支持完整 YAML / JSON 配置，创建前可用「校验」做本地字段检查
                  </span>
                </div>
              </div>
            )
          ) : null}

          {step === 1 && kind === 'plan' ? (
            <div className="flex flex-col gap-3 px-5 py-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h3 className="text-sm font-semibold">场景编排</h3>
                  <p className="mt-0.5 text-xs text-subtle">
                    从用例库选用例组成阶段，阶段内按顺序执行；选不到现成用例可直接新建场景
                  </p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <button type="button" className="btn btn-sm" onClick={() => setQuickCaseOpen(true)}>
                    <IconPlus size={14} stroke={1.8} /> 新建场景
                  </button>
                  <button type="button" className="btn btn-sm" onClick={addStage}>
                    <IconPlus size={14} stroke={1.8} /> 添加阶段
                  </button>
                </div>
              </div>
              {casesQuery.isError ? (
                <p className="text-xs text-danger">用例加载失败：{errorText(casesQuery.error)}</p>
              ) : null}
              <div className="flex flex-col gap-2.5">
                {planStages.map((stage, index) => (
                  <StageCard
                    key={stage.id}
                    stage={stage}
                    index={index}
                    total={planStages.length}
                    expanded={expandedStages.includes(stage.id)}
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
                  <h3 className="text-sm font-semibold">压力配置</h3>
                  <p className="mt-1 text-xs text-subtle">
                    选一个常用预设快速填充，或直接改下面三个数字；预设可动态配置，时长与请求数二选一，优先按时长
                  </p>
                </div>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  onClick={() => setPresetDialogOpen(true)}
                >
                  管理预设
                </button>
              </div>
              <div className="grid gap-3 transition-all md:grid-cols-3">
                {pressurePresets.map(preset => {
                  const active = pressurePreset === preset.id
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
                        {active ? <span className="badge badge-info">已选</span> : null}
                      </div>
                      <p className="mt-1 text-[11px] leading-relaxed text-muted-fg">
                        {preset.description ||
                          `${preset.concurrency} 并发 · ${
                            preset.durationSeconds > 0
                              ? `${preset.durationSeconds} 秒`
                              : `${preset.requests} 请求/并发`
                          }`}
                      </p>
                      <div className="mt-2 flex flex-wrap gap-1.5 text-[11px] text-subtle">
                        <span className="rounded bg-muted px-1.5 py-0.5">{preset.concurrency} 并发</span>
                        <span className="rounded bg-muted px-1.5 py-0.5">
                          {preset.durationSeconds > 0
                            ? `${preset.durationSeconds} 秒`
                            : `${preset.requests} 请求/并发`}
                        </span>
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
                    <span className="text-sm font-semibold">自定义</span>
                    {pressurePreset === 'custom' ? <span className="badge badge-info">已选</span> : null}
                  </div>
                  <p className="mt-1 text-[11px] leading-relaxed text-muted-fg">
                    按下方填写的并发 / 时长 / 请求数执行
                  </p>
                  <div className="mt-2 flex flex-wrap gap-1.5 text-[11px] text-subtle">
                    <span className="rounded bg-muted px-1.5 py-0.5">
                      {pressureConcurrency || 0} 并发
                    </span>
                    <span className="rounded bg-muted px-1.5 py-0.5">
                      {Number(pressureDuration) > 0
                        ? `${pressureDuration} 秒`
                        : `${pressureRequests || 0} 请求/并发`}
                    </span>
                  </div>
                </button>
              </div>

              <div className="grid gap-3 md:grid-cols-3">
                <Field label="并发数" required hint={`当前 ${pressureConcurrency || 0} 并发`}>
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
                <Field label="持续时长（秒）" hint="填了时长就按时长压测">
                  <div className="flex flex-col gap-1.5">
                    <input
                      type="number"
                      min={0}
                      className="input"
                      value={pressureDuration}
                      placeholder="如 60"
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
                <Field label="每并发请求数" hint="不按时长时按每并发请求数压测（总请求数 = 并发 × 该值）">
                  <input
                    type="number"
                    min={0}
                    className="input"
                    value={pressureRequests}
                    placeholder="如 10000"
                    onChange={event => {
                      setPressureRequests(event.target.value)
                      setPressurePreset('custom')
                    }}
                  />
                </Field>
              </div>

              <div className="rounded-[8px] border border-border bg-muted/40 px-3 py-2.5 text-xs leading-relaxed text-muted-fg">
                {kind === 'plan'
                  ? '这里配置的压力参数会套用到没有单独写覆盖值的阶段；单个阶段可在「压测计划」里继续微调'
                  : '下一步会把并发 / 时长（或请求数）叠加到当前压测配置里，配置模式手写的其他字段保持不变'}
              </div>
            </div>
          ) : null}

          {/* 第 4 步：环境与节点 */}
          {step === 3 ? (
            <div className="flex flex-col gap-3 px-5 py-5">
              <div>
                <h3 className="text-sm font-semibold">环境与节点</h3>
                <p className="mt-1 text-xs text-subtle">
                  对应 MeterSphere 的环境与资源池选择：环境决定地址/请求头/变量，节点决定由哪些执行器跑
                </p>
              </div>
              <PlanExecutionFields
                draft={{ environment, executionMode, nodeMode, slaveRegion, slaveIds }}
                onChange={patchExecution}
                showExecutionMode={kind === 'plan'}
                environmentLabel="执行环境"
              />
              {kind === 'single' ? (
                <div className="rounded-[8px] border border-border bg-muted/40 px-3 py-2.5 text-xs leading-relaxed text-muted-fg">
                  节点范围会在「保存后立即运行」时用于启动任务；如果只保存任务，可稍后在任务详情里再选节点启动
                </div>
              ) : null}
            </div>
          ) : null}

          {/* 第 5 步：触发与保存后动作 */}
          {step === 4 ? (
            <div className="flex flex-col gap-4 px-5 py-5">
              <div>
                <h3 className="text-sm font-semibold">触发与运行</h3>
                <p className="mt-1 text-xs text-subtle">
                  确认执行摘要，并选择保存后是否立即运行一次
                </p>
              </div>

              <div className="grid gap-2 rounded-[10px] border border-border bg-muted/30 p-3 text-xs sm:grid-cols-2 lg:grid-cols-3">
                <div>
                  <span className="text-subtle">执行方式：</span>
                  {kind === 'plan' ? '压测计划' : '单次压测'}
                  {kind === 'plan' && planStages.length > 0 ? ` · ${planStages.length} 个阶段` : ''}
                </div>
                <div>
                  <span className="text-subtle">环境：</span>
                  {environment || '不使用环境'}
                </div>
                <div>
                  <span className="text-subtle">节点：</span>
                  {nodeMode === 'all'
                    ? '全部可用节点'
                    : nodeMode === 'region'
                      ? `区域 ${slaveRegion || '—'}`
                      : `${slaveIds.length} 个指定节点`}
                </div>
                <div>
                  <span className="text-subtle">压力：</span>
                  {pressureConcurrency} 并发 ·{' '}
                  {Number(pressureDuration) > 0
                    ? `${pressureDuration} 秒`
                    : `${pressureRequests || 0} 请求`}
                </div>
                {kind === 'plan' ? (
                  <div>
                    <span className="text-subtle">阶段执行：</span>
                    {executionMode === 'parallel' ? '并行执行' : '串行执行'}
                  </div>
                ) : null}
              </div>

              {kind === 'plan' ? (
                <>
                  <Field label="触发方式" hint="手动：只在列表点执行；间隔/Cron：保存并启用后按计划触发">
                    <div className="grid grid-cols-3 gap-1 rounded-[10px] border border-border p-1">
                      {(
                        [
                          { value: 'manual', label: '手动触发' },
                          { value: 'interval', label: '间隔触发' },
                          { value: 'cron', label: 'Cron 表达式' },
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
                    <Field label="间隔秒数" hint="最小 10 秒">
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
                      保存后启用定时调度
                    </label>
                  ) : null}
                </>
              ) : null}

              <label className="flex items-start gap-2 rounded-[8px] border border-border px-3 py-2.5 text-xs">
                <input
                  type="checkbox"
                  className="mt-0.5"
                  checked={runAfter}
                  onChange={event => setRunAfter(event.target.checked)}
                />
                <span>
                  {kind === 'plan'
                    ? '保存计划后立即执行一次（使用上面的环境、节点与执行方式）'
                    : '创建任务后立即启动压测（按上面选择的节点范围调度）'}
                  {runAfter ? (
                    <span className="block text-subtle">
                      如果节点范围不可用，页面会提示启动失败，但任务本身仍会保留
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
              <IconArrowLeft size={14} stroke={1.8} /> 上一步
            </button>
            <div className="flex items-center gap-2">
              <span className="text-xs text-subtle">
                第 {step + 1} / {WIZARD_STEPS.length} 步 · {WIZARD_STEPS[step]}
              </span>
              {step < WIZARD_STEPS.length - 1 ? (
                <button type="button" className="btn btn-sm btn-primary" onClick={goNext}>
                  下一步 <IconArrowRight size={14} stroke={1.8} />
                </button>
              ) : (
                <button type="submit" className="btn btn-sm btn-primary" disabled={submitting}>
                  <IconRocket size={14} stroke={1.8} />
                  {submitting ? '提交中…' : runAfter ? '创建并运行' : kind === 'plan' ? '创建计划' : '创建任务'}
                </button>
              )}
            </div>
          </div>
        </form>
      </Panel>

      <Drawer
        open={Boolean(preview)}
        width={880}
        title="配置预览"
        subtitle="提交前核对最终生成的 YAML / JSON"
        onClose={() => setPreview(null)}
        footer={
          <button type="button" className="btn btn-sm ml-auto" onClick={() => setPreview(null)}>
            关闭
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
          toast.success(`已保存 ${list.length} 个压力预设`)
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
        open={quickCaseOpen}
        onClose={() => setQuickCaseOpen(false)}
        onCreated={item => {
          const caseId = item.id ?? ''
          if (!caseId) return
          const targetStageId = expandedStages[0] ?? planStages[0]?.id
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
