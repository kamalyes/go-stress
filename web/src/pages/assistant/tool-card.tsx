import { memo, useEffect, useMemo, useState } from 'react'
import {
  IconChevronDown,
  IconChevronRight,
  IconCopy,
  IconLoader2,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { copyText } from '@/lib/clipboard'
import { translate, useI18n } from '@/lib/i18n'
import { RoleAvatar } from './avatars'
import type { AgentTrace, ToolRun, ToolStatus } from './types'

/** 工具调用卡片：跑的时候展开，出结果自动收起 */
export const ToolCard = memo(function ToolCard(props: {
  tool: ToolRun
  onUseConfig: (yaml: string) => void
  /** 停止这一条工具调用；只有运行中的卡片会显示入口 */
  onCancel?: (id: string) => void
}) {
  // 子 agent 的信息结构不一样（角色 + 时间线 + 结论），走独立卡片
  if (props.tool.agent) return <AgentCard tool={props.tool} onCancel={props.onCancel} />
  return <PlainToolCard {...props} />
})

function PlainToolCard({
  tool,
  onUseConfig,
  onCancel,
}: {
  tool: ToolRun
  onUseConfig: (yaml: string) => void
  onCancel?: (id: string) => void
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(tool.status === 'running')

  useEffect(() => {
    // 既能看到过程，又不把一屏日志堆满
    setOpen(tool.status === 'running')
  }, [tool.status])

  const yaml = useMemo(() => extractYaml(tool.content), [tool.content])
  const tone =
    tool.status === 'running'
      ? 'text-warning'
      : tool.status === 'ok'
        ? 'text-success'
        : 'text-danger'
  const mark = tool.status === 'running' ? '◌' : tool.status === 'ok' ? '✓' : '✕'

  return (
    <div className="overflow-hidden rounded-[8px] border border-border bg-surface">
      <button
        type="button"
        onClick={() => setOpen(value => !value)}
        className="flex w-full items-center gap-2 px-2.5 py-1.5 text-left font-mono text-[12px] transition hover:bg-muted"
      >
        <span className={clsx('shrink-0', tone, tool.status === 'running' && 'animate-pulse')}>
          {mark}
        </span>
        <span className="shrink-0 text-foreground">{tool.name}</span>
        <span className="min-w-0 flex-1 truncate text-subtle">{summarizeArgs(tool.args)}</span>
        {typeof tool.elapsed === 'number' ? (
          <span className="shrink-0 text-[11px] text-subtle">{formatElapsed(tool.elapsed)}</span>
        ) : null}
        {tool.status === 'running' && onCancel ? (
          <span
            role="button"
            tabIndex={0}
            aria-label={t('assistant.tool.action.cancelAria')}
            title={t('assistant.tool.action.cancelTip')}
            className="shrink-0 rounded px-1 py-0.5 text-[11px] text-subtle transition hover:bg-muted hover:text-danger"
            onClick={event => {
              // 卡片本身是可折叠按钮，停止不能顺带把卡片收起
              event.stopPropagation()
              onCancel(tool.id)
            }}
            onKeyDown={event => {
              if (event.key !== 'Enter' && event.key !== ' ') return
              event.preventDefault()
              event.stopPropagation()
              onCancel(tool.id)
            }}
          >
            {t('assistant.tool.action.stop')}
          </span>
        ) : null}
        {open ? (
          <IconChevronDown size={12} className="shrink-0 text-subtle" />
        ) : (
          <IconChevronRight size={12} className="shrink-0 text-subtle" />
        )}
      </button>

      {open ? (
        <div className="space-y-2 border-t border-border px-2.5 py-2">
          <div>
            <div className="mb-1 text-[10.5px] uppercase tracking-wider text-subtle">
              {t('assistant.tool.section.args')}
            </div>
            <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-all font-mono text-[11.5px] text-muted-fg">
              {prettyJSON(tool.args)}
            </pre>
          </div>

          {tool.content ? (
            <div>
              <div className="mb-1 flex items-center justify-between">
                <span className="text-[10.5px] uppercase tracking-wider text-subtle">
                  {t('assistant.tool.section.result')}
                </span>
                <button
                  type="button"
                  className="flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] text-subtle transition hover:bg-muted hover:text-foreground"
                  onClick={() => void copyText(tool.content ?? '')}
                >
                  <IconCopy size={11} stroke={1.8} />
                  {t('components.common.copy')}
                </button>
              </div>
              <pre className="max-h-72 overflow-auto whitespace-pre-wrap break-all font-mono text-[11.5px] text-foreground">
                {tool.content}
              </pre>
              {tool.truncated ? (
                <p className="mt-1 text-[11px] text-warning/80">{t('assistant.tool.truncated')}</p>
              ) : null}
            </div>
          ) : null}

          {yaml ? (
            <button
              type="button"
              onClick={() => onUseConfig(yaml)}
              className="flex items-center gap-1.5 rounded-[6px] border border-primary/40 bg-primary/10 px-2 py-1 text-[11.5px] text-primary transition hover:bg-primary/20"
            >
              {t('assistant.tool.action.useConfig')}
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

/** 角色徽章配色：只用主题语义色，跟随明暗主题 */
const ROLE_TONE: Record<string, string> = {
  explore: 'border-primary/40 bg-primary/10 text-primary',
  coder: 'border-success/40 bg-success/10 text-success',
  reviewer: 'border-warning/40 bg-warning/10 text-warning',
  ops: 'border-danger/40 bg-danger/10 text-danger',
}

/** 子 agent 卡片：角色徽章 + 可折叠过程时间线 + 结论 */
function AgentCard({ tool, onCancel }: { tool: ToolRun; onCancel?: (id: string) => void }) {
  const { t } = useI18n()
  const agent = tool.agent
  const running = agent?.state === 'running'
  const [open, setOpen] = useState(running)

  useEffect(() => {
    // 跑的时候摊开过程，一结束就收起，结论留在头部
    setOpen(running)
  }, [running])

  if (!agent) return null

  const tone =
    agent.state === 'running'
      ? 'text-warning'
      : agent.state === 'done'
        ? 'text-success'
        : 'text-danger'
  const mark = agent.state === 'running' ? '◌' : agent.state === 'done' ? '✓' : '✕'

  return (
    <div className="overflow-hidden rounded-[8px] border border-border bg-surface">
      <button
        type="button"
        onClick={() => setOpen(value => !value)}
        className="flex w-full items-center gap-2 px-2.5 py-1.5 text-left font-mono text-[12px] transition hover:bg-muted"
      >
        <span className={clsx('shrink-0', tone, running && 'animate-pulse')}>{mark}</span>
        <RoleAvatar role={agent.role} />
        <span
          className={clsx(
            'shrink-0 rounded-[5px] border px-1.5 py-0.5 text-[11px]',
            ROLE_TONE[agent.role] ?? 'border-border bg-muted text-muted-fg',
          )}
        >
          {agent.role}
        </span>
        <span className="min-w-0 flex-1 truncate text-subtle">
          {agent.task || t('assistant.tool.agent.fallbackName')}
        </span>
        <span className="shrink-0 text-[11px] text-subtle">{agentMeta(agent)}</span>
        {running && onCancel ? (
          <span
            role="button"
            tabIndex={0}
            aria-label={t('assistant.tool.agent.cancelAria')}
            title={t('assistant.tool.agent.cancelTip')}
            className="shrink-0 rounded px-1 py-0.5 text-[11px] text-subtle transition hover:bg-muted hover:text-danger"
            onClick={event => {
              event.stopPropagation()
              onCancel(tool.id)
            }}
            onKeyDown={event => {
              if (event.key !== 'Enter' && event.key !== ' ') return
              event.preventDefault()
              event.stopPropagation()
              onCancel(tool.id)
            }}
          >
            {t('assistant.tool.action.stop')}
          </span>
        ) : null}
        {open ? (
          <IconChevronDown size={12} className="shrink-0 text-subtle" />
        ) : (
          <IconChevronRight size={12} className="shrink-0 text-subtle" />
        )}
      </button>

      {open ? (
        <div className="space-y-2 border-t border-border px-2.5 py-2">
          {agent.task ? (
            <div>
              <div className="mb-1 text-[10.5px] uppercase tracking-wider text-subtle">
                {t('assistant.tool.section.task')}
              </div>
              <p className="whitespace-pre-wrap break-words font-mono text-[11.5px] text-muted-fg">
                {agent.task}
              </p>
            </div>
          ) : null}

          <div>
            <div className="mb-1 flex items-center justify-between">
              <span className="text-[10.5px] uppercase tracking-wider text-subtle">
                {t('assistant.tool.section.process', { count: agent.steps.length })}
              </span>
              {running ? <IconLoader2 size={11} className="animate-spin text-subtle" /> : null}
            </div>
            {agent.steps.length === 0 ? (
              <p className="font-mono text-[11.5px] text-subtle">{t('assistant.tool.agent.waiting')}</p>
            ) : (
              <ol className="space-y-1">
                {agent.steps.map(step => (
                  <li key={step.seq} className="flex items-start gap-2 font-mono text-[11.5px]">
                    <span className={clsx('w-3 shrink-0 text-center', stepTone(step.status))}>
                      {stepMark(step.status)}
                    </span>
                    <span className="max-w-[45%] shrink-0 truncate text-foreground">{step.label}</span>
                    <span className="min-w-0 flex-1 truncate text-subtle">
                      {step.detail || step.error || ''}
                    </span>
                    {typeof step.elapsed === 'number' ? (
                      <span className="shrink-0 text-subtle">{formatElapsed(step.elapsed)}</span>
                    ) : null}
                  </li>
                ))}
              </ol>
            )}
          </div>

          {agent.answer ? (
            <div>
              <div className="mb-1 flex items-center justify-between">
                <span className="text-[10.5px] uppercase tracking-wider text-subtle">
                  {t('assistant.tool.section.answer')}
                </span>
                <button
                  type="button"
                  className="flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] text-subtle transition hover:bg-muted hover:text-foreground"
                  onClick={() => void copyText(agent.answer ?? '')}
                >
                  <IconCopy size={11} stroke={1.8} />
                  {t('components.common.copy')}
                </button>
              </div>
              <pre className="max-h-64 overflow-auto whitespace-pre-wrap break-words font-mono text-[11.5px] text-foreground">
                {agent.answer}
              </pre>
            </div>
          ) : null}

          {agent.error ? <p className="text-[11.5px] text-danger">{agent.error}</p> : null}
        </div>
      ) : null}
    </div>
  )
}

/** 头部摘要：跑的时候看步数，结束后看总步数、工具次数与耗时 */
function agentMeta(agent: AgentTrace): string {
  if (agent.state === 'running') {
    return agent.steps.length > 0
      ? translate('assistant.tool.agent.meta.steps', { count: agent.steps.length })
      : translate('assistant.tool.agent.meta.starting')
  }
  const parts: string[] = []
  if (typeof agent.stepCount === 'number') {
    parts.push(translate('assistant.tool.agent.meta.steps', { count: agent.stepCount }))
  }
  if (typeof agent.toolCalls === 'number' && agent.toolCalls > 0) {
    parts.push(translate('assistant.tool.agent.meta.tools', { count: agent.toolCalls }))
  }
  if (typeof agent.elapsed === 'number') parts.push(formatElapsed(agent.elapsed))
  return parts.join(' · ')
}

function stepMark(status: ToolStatus): string {
  return status === 'running' ? '◌' : status === 'ok' ? '✓' : '✕'
}

function stepTone(status: ToolStatus): string {
  return status === 'running' ? 'text-warning' : status === 'ok' ? 'text-success' : 'text-danger'
}

function summarizeArgs(args: string): string {
  const compact = args.replace(/\s+/g, ' ').trim()
  if (compact === '{}' || compact === '') return translate('assistant.tool.args.none')
  return compact.length > 60 ? `${compact.slice(0, 60)}…` : compact
}

function prettyJSON(raw: string): string {
  try {
    return JSON.stringify(JSON.parse(raw), null, 2)
  } catch {
    return raw
  }
}

/** 工具结果里带 yaml 字段时把它抽出来，直接给「新建压测」用 */
function extractYaml(content?: string): string | null {
  if (!content) return null
  try {
    const parsed = JSON.parse(content) as Record<string, unknown>
    const value = parsed?.yaml
    return typeof value === 'string' && value.trim() ? value : null
  } catch {
    return null
  }
}

function formatElapsed(milliseconds: number): string {
  if (milliseconds < 1000) return `${milliseconds}ms`
  return `${(milliseconds / 1000).toFixed(2)}s`
}
