import { useEffect, useMemo, useState } from 'react'
import {
  IconAlertTriangle,
  IconArchive,
  IconBrain,
  IconCheck,
  IconChevronRight,
  IconLoader2,
  IconRefresh,
  IconRobot,
  IconSparkles,
  IconTool,
  IconX,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { api, errorText, type AssistantHeal } from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'
import type { ChatMessage } from './types'

type PhaseState = 'active' | 'done' | 'error' | 'waiting'

interface PhaseItem {
  key: 'thinking' | 'tools' | 'agent' | 'context' | 'heal' | 'output' | 'waiting'
  label: string
  detail?: string
  state: PhaseState
}

const PHASE_ICON: Record<PhaseItem['key'], typeof IconBrain> = {
  thinking: IconBrain,
  tools: IconTool,
  agent: IconRobot,
  context: IconArchive,
  heal: IconSparkles,
  output: IconSparkles,
  waiting: IconLoader2,
}

const HEAL_STATUS_LABEL: Record<string, string> = {
  pending: 'assistant.phase.heal.status.pending',
  applied: 'assistant.phase.heal.status.applied',
  rolled_back: 'assistant.phase.heal.status.rolled_back',
}

/** 从一条助手消息推导统一阶段：思考 / 工具 / 子 Agent / 压缩 / 自愈 / 输出 */
export function phasesOf(message: ChatMessage): PhaseItem[] {
  const phases: PhaseItem[] = []
  const streaming = message.state === 'streaming'
  const tools = message.tools ?? []
  const runningTools = tools.filter(tool => tool.status === 'running')
  const failedTools = tools.filter(tool => tool.status === 'error')
  const agentTools = tools.filter(tool => tool.agent)
  const runningAgents = agentTools.filter(tool => tool.agent?.state === 'running')
  const failedAgents = agentTools.filter(tool => tool.agent?.state === 'error')

  if (message.reasoning) {
    const active = streaming && !message.text && runningTools.length === 0 && runningAgents.length === 0
    phases.push({
      key: 'thinking',
      label: active ? translate('assistant.phase.thinking.active') : translate('assistant.phase.thinking.done'),
      detail: translate('assistant.phase.thinking.chars', { count: message.reasoning.length }),
      state: active ? 'active' : 'done',
    })
  }

  if (tools.length > 0) {
    const state: PhaseState = runningTools.length
      ? 'active'
      : failedTools.length
        ? 'error'
        : 'done'
    phases.push({
      key: 'tools',
      label: runningTools.length
        ? translate('assistant.phase.tools.running', { count: runningTools.length })
        : translate('assistant.phase.tools.done', { count: tools.length }),
      detail: runningTools[0]?.name,
      state,
    })
  }

  if (agentTools.length > 0) {
    const state: PhaseState = runningAgents.length
      ? 'active'
      : failedAgents.length
        ? 'error'
        : 'done'
    phases.push({
      key: 'agent',
      label: runningAgents.length
        ? translate('assistant.phase.agent.running')
        : translate('assistant.phase.agent.done', { count: agentTools.length }),
      detail: runningAgents[0]?.agent?.role,
      state,
    })
  }

  if (message.context && message.context.compacted_turns > 0) {
    phases.push({
      key: 'context',
      label: translate('assistant.phase.context.label'),
      detail: translate('assistant.phase.context.detail', {
        raw: message.context.raw_turns,
        compacted: message.context.compacted_turns,
        total: message.context.total_turns,
      }),
      state: 'done',
    })
  }

  if (message.heal) {
    const status = message.heal.status
    phases.push({
      key: 'heal',
      label: translate('assistant.phase.heal.label', {
        status: HEAL_STATUS_LABEL[status] ? translate(HEAL_STATUS_LABEL[status]) : status,
      }),
      detail: message.heal.summary,
      state: status === 'applied' ? 'done' : status === 'rolled_back' ? 'waiting' : 'active',
    })
  }

  if (message.text) {
    phases.push({
      key: 'output',
      label: streaming
        ? translate('assistant.phase.output.streaming')
        : translate('assistant.phase.output.done'),
      state: streaming ? 'active' : 'done',
    })
  }

  if (streaming && !phases.some(item => item.state === 'active')) {
    phases.push({
      key: 'waiting',
      label:
        tools.length > 0
          ? translate('assistant.phase.waiting.tools')
          : translate('assistant.phase.thinking.active'),
      state: 'active',
    })
  }

  // 回答结束后只保留值得长期展示的上下文压缩/自愈阶段；
  // 工具次数与输出状态已经由消息底部统计和工具卡片展示，避免同一信息出现两遍
  if (message.state !== 'streaming') {
    return phases.filter(item => item.key === 'context' || item.key === 'heal')
  }
  return phases
}

/** 助手统一阶段状态条：流式动效 + 阶段标签，覆盖思考、工具、子 Agent、压缩与自愈 */
export function PhaseBar({ message }: { message: ChatMessage }) {
  const { t } = useI18n()
  const phases = useMemo(() => phasesOf(message), [message])
  if (phases.length === 0) return null
  const streaming = message.state === 'streaming'
  const current = phases.find(item => item.state === 'active')
  return (
    <div className={clsx('phase-bar', streaming && 'is-streaming')} aria-live="polite">
      {streaming ? <span className="phase-shimmer" aria-hidden /> : null}
      <div className="phase-chips">
        {phases.map(phase => {
          const Icon = PHASE_ICON[phase.key]
          return (
            <span
              key={phase.key}
              className={clsx('phase-chip', `is-${phase.state}`)}
              title={phase.detail || phase.label}
            >
              {phase.state === 'active' ? (
                <IconLoader2 size={12} stroke={2} className="phase-spin" />
              ) : phase.state === 'done' ? (
                <IconCheck size={12} stroke={2.2} />
              ) : phase.state === 'error' ? (
                <IconX size={12} stroke={2.2} />
              ) : (
                <Icon size={12} stroke={1.8} />
              )}
              <span className="phase-label">{phase.label}</span>
              {phase.detail ? <span className="phase-detail">{phase.detail}</span> : null}
            </span>
          )
        })}
      </div>
      {current ? (
        <span className="phase-current" title={t('assistant.phase.currentTitle')}>
          {current.label}
        </span>
      ) : null}
    </div>
  )
}

/** 自愈卡片：展示诊断依据与补丁，支持应用复跑与回滚 */
export function HealCard({ heal: initial }: { heal: AssistantHeal }) {
  const { t } = useI18n()
  const [heal, setHeal] = useState(initial)
  const [busy, setBusy] = useState(false)
  const [open, setOpen] = useState(false)

  useEffect(() => {
    setHeal(initial)
  }, [initial])

  const status = heal.status
  const tone =
    status === 'applied'
      ? 'border-success/40 bg-success/10'
      : status === 'rolled_back'
        ? 'border-border bg-surface'
        : 'border-warning/40 bg-warning/10'
  const diff = heal.diff || heal.patched_config || ''

  const apply = async () => {
    setBusy(true)
    try {
      const result = await api.applyAssistantHeal(heal.id)
      if (result.heal) setHeal(result.heal)
      toast.success(t('assistant.phase.heal.toast.applied'))
    } catch (error) {
      toast.error(t('assistant.phase.heal.toast.applyFailed', { error: errorText(error) }))
    } finally {
      setBusy(false)
    }
  }

  const rollback = async () => {
    setBusy(true)
    try {
      const result = await api.rollbackAssistantHeal(heal.id)
      if (result.heal) setHeal(result.heal)
      toast.success(t('assistant.phase.heal.toast.rolledBack'))
    } catch (error) {
      toast.error(t('assistant.phase.heal.toast.rollbackFailed', { error: errorText(error) }))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className={clsx('heal-card rounded-[8px] border px-2.5 py-2 text-[11.5px]', tone)}>
      <div className="flex flex-wrap items-center gap-2">
        <IconAlertTriangle size={13} stroke={2} className="shrink-0 text-warning" />
        <span className="font-semibold">
          {t('assistant.phase.heal.title', {
            status: HEAL_STATUS_LABEL[status] ? t(HEAL_STATUS_LABEL[status]) : status,
          })}
        </span>
        <span className="min-w-0 flex-1 truncate text-muted-fg">{heal.summary}</span>
        {status === 'pending' && heal.auto_fixable ? (
          <button type="button" className="btn btn-xs btn-primary" disabled={busy} onClick={() => void apply()}>
            <IconRefresh size={11} stroke={2} /> {t('assistant.phase.heal.action.apply')}
          </button>
        ) : null}
        {status === 'applied' ? (
          <button type="button" className="btn btn-xs" disabled={busy} onClick={() => void rollback()}>
            <IconRefresh size={11} stroke={2} /> {t('assistant.phase.heal.action.rollback')}
          </button>
        ) : null}
        {diff ? (
          <button type="button" className="btn btn-xs btn-ghost" onClick={() => setOpen(value => !value)}>
            <IconChevronRight
              size={11}
              stroke={2}
              className={clsx('transition-transform', open && 'rotate-90')}
            />
            {t('assistant.phase.heal.action.diff')}
          </button>
        ) : null}
      </div>
      {heal.evidence && heal.evidence.length > 0 ? (
        <ul className="mt-1.5 flex flex-col gap-0.5 pl-4 text-[11px] text-muted-fg">
          {heal.evidence.map((item, index) => (
            <li key={`${heal.id}-evidence-${index}`} className="list-disc">
              {item}
            </li>
          ))}
        </ul>
      ) : null}
      {heal.result ? <div className="mt-1.5 text-[11px] text-muted-fg">{heal.result}</div> : null}
      {open && diff ? (
        <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-[6px] border border-border bg-card p-2 font-mono text-[11px] text-muted-fg">
          {diff}
        </pre>
      ) : null}
    </div>
  )
}
