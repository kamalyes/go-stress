/**
 * 压测计划的数据形状与展示文案
 *
 * 计划本身就是「阶段 → 用例」的流水线：编辑器里用草稿结构（数字都存字符串，
 * 空值才能表达「沿用用例配置」），提交前再转成后端认识的 PlanInput
 */
import type { Plan, PlanInput, PlanStage } from '@/lib/api'
import { CRON_PRESETS, describeCron, isValidCron } from '@/lib/cron'
import { requestBudget } from '@/lib/task-request'
import { translate } from '@/lib/i18n'

export { CRON_PRESETS, describeCron, isValidCron }

/** 阶段草稿：数字留空表示不覆盖用例自身配置 */
export interface StageDraft {
  /** 仅用于 React key 与上移/下移定位，不提交给后端 */
  id: string
  name: string
  cases: string[]
  concurrency: string
  duration: string
  requests: string
  continueOnError: boolean
  pauseSeconds: string
}

export interface PlanDraft {
  name: string
  description: string
  /** 所属目录：空串表示未分组 */
  folderId: string
  enabled: boolean
  /** 执行时套用的环境名；空串表示沿用用例自身环境 */
  environment: string
  /** 阶段执行方式：sequential 串行 / parallel 并行 */
  executionMode: 'sequential' | 'parallel'
  /** 节点选择方式：全部 / 指定区域 / 指定节点 */
  nodeMode: 'all' | 'region' | 'specific'
  slaveRegion: string
  slaveIds: string[]
  mode: 'manual' | 'interval' | 'cron'
  interval: string
  /** cron 模式的 5 段表达式 */
  cron: string
  stages: StageDraft[]
  /** 目标闸门描述；空表示不启用目标验收 */
  goalDescription: string
  /** 目标闸门验收标准：每行「指标: 表达式列表」，如 http_req_duration: p(95)<300 */
  goalCriteriaText: string
}

/** 压力配置预设：向导与计划编辑共用，减少每次从零填并发/时长 */
export interface PressurePreset {
  id: string
  label: string
  description: string
  concurrency: number
  durationSeconds: number
  requests: number
}

export const DEFAULT_PRESSURE_PRESETS: PressurePreset[] = [
  {
    id: 'smoke',
    label: '轻量试压',
    description: '小流量验证链路与断言，10 并发跑 1 分钟',
    concurrency: 10,
    durationSeconds: 60,
    requests: 0,
  },
  {
    id: 'baseline',
    label: '基线压测',
    description: '常规回归基线，100 并发跑 5 分钟',
    concurrency: 100,
    durationSeconds: 300,
    requests: 0,
  },
  {
    id: 'peak',
    label: '高峰压测',
    description: '峰值容量摸底，500 并发跑 10 分钟',
    concurrency: 500,
    durationSeconds: 600,
    requests: 0,
  },
]

/** 历史引用保留默认预设，运行时优先用 loadPressurePresets 读取用户动态配置 */
export const PRESSURE_PRESETS: PressurePreset[] = DEFAULT_PRESSURE_PRESETS

const PRESET_LABEL_KEY: Record<string, string> = {
  smoke: 'plans.preset.smoke.label',
  baseline: 'plans.preset.baseline.label',
  peak: 'plans.preset.peak.label',
}

const PRESET_DESC_KEY: Record<string, string> = {
  smoke: 'plans.preset.smoke.desc',
  baseline: 'plans.preset.baseline.desc',
  peak: 'plans.preset.peak.desc',
}

/** 内置预设的展示名：渲染期翻译，用户自定义预设直接用自身 label */
export function pressurePresetLabel(preset: PressurePreset): string {
  const key = PRESET_LABEL_KEY[preset.id]
  return key ? translate(key) : preset.label
}

/** 内置预设的展示说明：渲染期翻译，用户自定义预设直接用自身 description */
export function pressurePresetDescription(preset: PressurePreset): string {
  const key = PRESET_DESC_KEY[preset.id]
  return key ? translate(key) : preset.description
}

const PRESSURE_PRESET_KEY = 'go-stress.pressure-presets'

function normalizePreset(raw: unknown): PressurePreset | null {
  if (!raw || typeof raw !== 'object') return null
  const item = raw as Record<string, unknown>
  const label = String(item.label ?? '').trim()
  const concurrency = Number(item.concurrency)
  const durationSeconds = Number(item.durationSeconds ?? item.duration ?? 0)
  const requests = Number(item.requests ?? 0)
  if (!label || !Number.isFinite(concurrency) || concurrency < 1) return null
  if (!Number.isFinite(durationSeconds) || durationSeconds < 0) return null
  if (!Number.isFinite(requests) || requests < 0) return null
  return {
    id: String(item.id ?? `custom-${label}`).trim() || `custom-${label}`,
    label,
    description: String(item.description ?? '').trim(),
    concurrency: Math.floor(concurrency),
    durationSeconds: Math.floor(durationSeconds),
    requests: Math.floor(requests),
  }
}

/** 读取压力预设：未配置或内容损坏时回退默认预设 */
export function loadPressurePresets(): PressurePreset[] {
  try {
    const raw = window.localStorage.getItem(PRESSURE_PRESET_KEY)
    if (!raw) return DEFAULT_PRESSURE_PRESETS.map(item => ({ ...item }))
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return DEFAULT_PRESSURE_PRESETS.map(item => ({ ...item }))
    return parsed.map(normalizePreset).filter((item): item is PressurePreset => Boolean(item))
  } catch {
    return DEFAULT_PRESSURE_PRESETS.map(item => ({ ...item }))
  }
}

/** 保存压力预设到本地，刷新后仍生效 */
export function savePressurePresets(presets: PressurePreset[]): void {
  try {
    window.localStorage.setItem(PRESSURE_PRESET_KEY, JSON.stringify(presets))
  } catch {
    // 隐私模式下写不了本地存储，本次会话内仍生效
  }
}

let stageSeq = 0

/** 新建一个空阶段：用例为空由后端校验拦下，前端也会提前提示 */
export function emptyStage(index: number): StageDraft {
  stageSeq += 1
  return {
    id: `stage-${stageSeq}`,
    name: translate('plans.stage.index', { index }),
    cases: [],
    concurrency: '',
    duration: '',
    requests: '',
    continueOnError: false,
    pauseSeconds: '',
  }
}

const EMPTY_DRAFT: PlanDraft = {
  name: '',
  description: '',
  folderId: '',
  enabled: true,
  environment: '',
  executionMode: 'sequential',
  nodeMode: 'all',
  slaveRegion: '',
  slaveIds: [],
  mode: 'manual',
  interval: '600',
  cron: '0 2 * * *',
  stages: [emptyStage(1)],
  goalDescription: '',
  goalCriteriaText: '',
}

/** 目标验收标准草稿 → 提交结构：每行「指标: 表达式1, 表达式2」 */
export function goalCriteriaFromText(text: string): Record<string, { values: string[] }> | undefined {
  const criteria: Record<string, { values: string[] }> = {}
  for (const line of text.split('\n')) {
    const trimmed = line.trim()
    if (!trimmed) continue
    const separator = trimmed.search(/[:：]/)
    if (separator <= 0) continue
    const metric = trimmed.slice(0, separator).trim()
    const values = trimmed
      .slice(separator + 1)
      .split(/[,，]/)
      .map(item => item.trim())
      .filter(Boolean)
    if (metric && values.length > 0) criteria[metric] = { values }
  }
  return Object.keys(criteria).length > 0 ? criteria : undefined
}

/** 提交结构 → 编辑草稿文本 */
export function goalCriteriaToText(criteria?: Record<string, { values?: string[] }>): string {
  if (!criteria) return ''
  return Object.entries(criteria)
    .map(([metric, list]) => `${metric}: ${(list.values ?? []).join(', ')}`)
    .join('\n')
}

function numberText(value?: number): string {
  return typeof value === 'number' && value > 0 ? String(value) : ''
}

/** 已有计划 → 草稿；新建时给一个空阶段，避免打开是空白面板 */
export function draftFromPlan(plan: Plan | null): PlanDraft {
  if (!plan) return { ...EMPTY_DRAFT, stages: [emptyStage(1)] }
  const stages = (plan.stages ?? []).map((stage, index) => {
    stageSeq += 1
    return {
      id: `stage-${stageSeq}`,
      name: stage.name || translate('plans.stage.index', { index: index + 1 }),
      cases: [...(stage.cases ?? [])],
      concurrency: numberText(stage.concurrency),
      duration: numberText(stage.duration_seconds),
      requests: numberText(stage.requests),
      continueOnError: Boolean(stage.continue_on_error),
      pauseSeconds: numberText(stage.pause_seconds),
    }
  })
  return {
    name: plan.name,
    description: plan.description ?? '',
    folderId: plan.folder_id ?? '',
    enabled: plan.enabled,
    environment: plan.environment ?? '',
    executionMode: plan.execution_mode === 'parallel' ? 'parallel' : 'sequential',
    nodeMode: (plan.slave_ids?.length ?? 0) > 0 ? 'specific' : plan.slave_region ? 'region' : 'all',
    slaveRegion: plan.slave_region ?? '',
    slaveIds: [...(plan.slave_ids ?? [])],
    mode:
      plan.trigger?.mode === 'cron'
        ? 'cron'
        : plan.trigger?.mode === 'interval'
          ? 'interval'
          : 'manual',
    interval: numberText(plan.trigger?.interval_seconds) || '600',
    cron: plan.trigger?.cron || '0 2 * * *',
    stages: stages.length > 0 ? stages : [emptyStage(1)],
    goalDescription: plan.goal?.description ?? '',
    goalCriteriaText: goalCriteriaToText(plan.goal?.criteria),
  }
}

function toNumber(value: string): number | undefined {
  const trimmed = value.trim()
  if (!trimmed) return undefined
  const parsed = Number(trimmed)
  if (!Number.isFinite(parsed) || parsed <= 0) return undefined
  return Math.round(parsed)
}

/** 草稿 → 提交入参；空串转成 undefined，避免把「没填」写成 0 覆盖用例配置 */
export function toPlanInput(draft: PlanDraft): PlanInput {
  const stages: PlanStage[] = draft.stages.map((stage, index) => ({
    name: stage.name.trim() || translate('plans.stage.index', { index: index + 1 }),
    cases: stage.cases,
    concurrency: toNumber(stage.concurrency),
    duration_seconds: toNumber(stage.duration),
    requests: toNumber(stage.requests),
    continue_on_error: stage.continueOnError,
    pause_seconds: toNumber(stage.pauseSeconds),
  }))
  return {
    name: draft.name.trim(),
    description: draft.description.trim(),
    folder_id: draft.folderId || undefined,
    enabled: draft.enabled,
    environment: draft.environment.trim() || undefined,
    execution_mode: draft.executionMode,
    slave_ids: draft.nodeMode === 'specific' ? draft.slaveIds : [],
    slave_region: draft.nodeMode === 'region' ? draft.slaveRegion.trim() : '',
    stages,
    goal: (() => {
      const criteria = goalCriteriaFromText(draft.goalCriteriaText)
      if (!criteria && !draft.goalDescription.trim()) return undefined
      return {
        description: draft.goalDescription.trim() || undefined,
        criteria,
      }
    })(),
    trigger:
      draft.mode === 'cron'
        ? { mode: 'cron', cron: draft.cron.trim() }
        : draft.mode === 'interval'
          ? { mode: 'interval', interval_seconds: toNumber(draft.interval) ?? 0 }
          : { mode: 'manual' },
  }
}

/** 提交前的本地校验：错误信息直接给到弹窗底部，不必等服务端往返 */
export function validateDraft(draft: PlanDraft): string | null {
  if (!draft.name.trim()) return translate('plans.validation.nameRequired')
  if (draft.stages.length === 0) return translate('plans.validation.stageRequired')
  const emptyIndex = draft.stages.findIndex(stage => stage.cases.length === 0)
  if (emptyIndex >= 0) {
    return translate('plans.validation.stageNoCases', {
      name: draft.stages[emptyIndex].name.trim() || translate('plans.stage.index', { index: emptyIndex + 1 }),
    })
  }
  if (draft.nodeMode === 'specific' && draft.slaveIds.length === 0) {
    return translate('plans.validation.nodesRequired')
  }
  if (draft.nodeMode === 'region' && !draft.slaveRegion.trim()) {
    return translate('plans.validation.regionRequired')
  }
  if (draft.mode === 'interval') {
    const interval = toNumber(draft.interval)
    if (!interval) return translate('plans.validation.intervalRequired')
    if (interval < 10) return translate('plans.validation.intervalMin', { min: 10 })
  }
  if (draft.mode === 'cron' && !isValidCron(draft.cron)) {
    return translate('plans.validation.cronInvalid')
  }
  return null
}

/** 触发方式文案：秒数换算成更好读的单位 */
export function intervalText(seconds?: number): string {
  const value = seconds ?? 0
  if (value <= 0) return '—'
  if (value < 60) return translate('plans.interval.seconds', { value })
  if (value < 3600) {
    const minutes = value / 60
    return translate('plans.interval.minutes', {
      value: Number.isInteger(minutes) ? minutes : minutes.toFixed(1),
    })
  }
  const hours = value / 3600
  return translate('plans.interval.hours', {
    value: Number.isInteger(hours) ? hours : hours.toFixed(1),
  })
}

export function triggerLabel(plan: Plan): string {
  if (plan.trigger?.mode === 'cron') {
    return describeCron(plan.trigger.cron ?? '')
  }
  if (plan.trigger?.mode === 'interval') {
    return translate('plans.trigger.everyInterval', { interval: intervalText(plan.trigger.interval_seconds) })
  }
  return translate('plans.trigger.manual')
}

/** 计划覆盖的用例总数：阶段之间可能复用同一个用例，这里按阶段累加 */
export function planCaseCount(plan: Plan): number {
  return (plan.stages ?? []).reduce((total, stage) => total + (stage.cases?.length ?? 0), 0)
}

/** 计划里的执行步骤摘要，列表里一行说清「几个阶段、几个用例」 */
export function planSummary(plan: Plan): string {
  const stages = plan.stages?.length ?? 0
  return translate('plans.summary', { stages, cases: planCaseCount(plan) })
}

/** 每个用例独立执行。缺少覆盖值时沿用用例配置，无法推算统一总数。 */
export function stagePressure(stage: PlanStage): string[] {
  const items: string[] = []
  if (stage.concurrency) items.push(translate('plans.override.concurrency', { value: stage.concurrency }))
  if (stage.requests) {
    items.push(translate('plans.override.requests', { value: stage.requests }))
    const budget = requestBudget(stage.concurrency ?? 0, stage.requests)
    if (budget) items.push(translate('plans.override.perCase', { value: budget.total }))
  } else if (stage.duration_seconds) {
    items.push(translate('plans.override.duration', { value: stage.duration_seconds }))
  }
  if (!stage.concurrency || (!stage.duration_seconds && !stage.requests)) {
    items.push(translate('plans.override.inherit'))
  }
  return items
}
