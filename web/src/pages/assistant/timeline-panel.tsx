import { useMemo, useState } from 'react'
import { IconChevronDown, IconChevronRight } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'
import { RoleAvatar } from './avatars'
import type { AgentTrace, ChatMessage } from './types'

interface TimelineTurn {
  id: string
  prompt: string
  steers: string[]
  assistant?: ChatMessage
  branches: AgentTrace[]
}

function formatClock(timestamp?: number): string {
  if (!timestamp) return '--:--'
  const date = new Date(timestamp)
  return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
}

function formatDuration(milliseconds?: number): string {
  if (!milliseconds || milliseconds <= 0) return '—'
  if (milliseconds < 1000) return `${milliseconds}ms`
  const seconds = Math.round(milliseconds / 1000)
  if (seconds < 60) return `${seconds}s`
  return `${Math.floor(seconds / 60)}m${seconds % 60}s`
}

function formatTokens(tokens: number): string {
  if (tokens < 1000) return String(tokens)
  return `${(tokens / 1000).toFixed(1)}k`
}

/** 把消息流拆成轮次：用户提问为主干，中途插话并入当前轮，子 agent 作为分支挂在这一轮上 */
function buildTurns(messages: ChatMessage[]): TimelineTurn[] {
  const turns: TimelineTurn[] = []
  for (const message of messages) {
    if (message.role === 'user') {
      if (message.steering && turns.length > 0) {
        turns[turns.length - 1].steers.push(message.text)
        continue
      }
      turns.push({ id: message.id, prompt: message.text, steers: [], branches: [] })
      continue
    }
    const last = turns[turns.length - 1]
    const branches = message.tools
      .map(tool => tool.agent)
      .filter((agent): agent is AgentTrace => Boolean(agent))
    if (last && !last.assistant) {
      last.assistant = message
      last.branches = branches
    } else {
      turns.push({
        id: message.id,
        prompt: '',
        steers: [],
        assistant: message,
        branches,
      })
    }
  }
  return turns
}

/**
 * 时间线与子 Agent 分支视图
 *
 * 对齐 Agent HUD 的 Timeline：每一轮对话在主干线上占一行，本轮派出的子 agent
 * 作为分支挂在旁边，点击分支可展开模型决策与工具调用过程
 */
export function TimelinePanel({ messages }: { messages: ChatMessage[] }) {
  const { t } = useI18n()
  const turns = useMemo(() => buildTurns(messages), [messages])
  if (turns.length === 0) {
    return <p className="assistant-dock__empty">{t('assistant.workbench.timeline.empty')}</p>
  }
  return (
    <div className="assistant-timeline">
      {turns.map((turn, index) => (
        <TimelineTurnRow key={turn.id} turn={turn} index={index + 1} />
      ))}
    </div>
  )
}

function TimelineTurnRow({ turn, index }: { turn: TimelineTurn; index: number }) {
  const { t } = useI18n()
  const [showAll, setShowAll] = useState(false)
  const assistant = turn.assistant
  const state = assistant?.state ?? 'done'
  const tools = assistant?.tools.filter(tool => !tool.agent) ?? []
  const failedTools = tools.filter(tool => tool.status === 'error').length
  const runningTools = tools.filter(tool => tool.status === 'running').length
  const visibleBranches = showAll ? turn.branches : turn.branches.slice(0, 3)
  const hiddenBranches = turn.branches.length - visibleBranches.length
  const stateLabel =
    state === 'streaming'
      ? t('assistant.timeline.state.running')
      : state === 'error'
        ? t('assistant.timeline.state.error')
        : t('assistant.timeline.state.done')

  return (
    <div className={`assistant-timeline__row is-${state}`}>
      <div className="assistant-timeline__rail">
        <span className="assistant-timeline__dot" />
        <span className="assistant-timeline__line" />
      </div>
      <div className="assistant-timeline__body">
        <div className="assistant-timeline__head">
          <span className="assistant-timeline__index">
            {t('assistant.timeline.turn', { index })}
          </span>
          <span className="assistant-timeline__clock">{formatClock(assistant?.startedAt)}</span>
          <span className={`assistant-timeline__state is-${state}`}>{stateLabel}</span>
        </div>

        {turn.prompt ? (
          <p className="assistant-timeline__prompt" title={turn.prompt}>
            {turn.prompt}
          </p>
        ) : null}
        {turn.steers.map((steer, steerIndex) => (
          <p key={steerIndex} className="assistant-timeline__steer" title={steer}>
            <span>{t('assistant.timeline.steering')}</span>
            {steer}
          </p>
        ))}

        <div className="assistant-timeline__meta">
          {assistant?.tools.length ? (
            <span>{t('assistant.timeline.tools', { count: assistant.tools.length })}</span>
          ) : null}
          {runningTools > 0 ? (
            <span className="is-running">
              {t('assistant.workbench.tools.running', { count: runningTools })}
            </span>
          ) : null}
          {failedTools > 0 ? (
            <span className="is-error">
              {t('assistant.workbench.tools.failed', { count: failedTools })}
            </span>
          ) : null}
          {assistant?.elapsedMs ? <span>{formatDuration(assistant.elapsedMs)}</span> : null}
          {assistant?.usage ? <span>{formatTokens(assistant.usage.total_tokens)} tok</span> : null}
          {turn.branches.length > 0 ? (
            <span className="is-branch">
              {t('assistant.timeline.branches', { count: turn.branches.length })}
            </span>
          ) : null}
        </div>

        {visibleBranches.length > 0 ? (
          <div className="assistant-timeline__branches">
            {visibleBranches.map(branch => (
              <BranchRow key={branch.id} branch={branch} />
            ))}
            {hiddenBranches > 0 ? (
              <button
                type="button"
                className="assistant-timeline__more"
                onClick={() => setShowAll(true)}
              >
                {t('assistant.timeline.moreBranches', { count: hiddenBranches })}
              </button>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  )
}

function BranchRow({ branch }: { branch: AgentTrace }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const stateLabel =
    branch.state === 'running'
      ? t('assistant.timeline.state.running')
      : branch.state === 'error'
        ? t('assistant.timeline.state.error')
        : t('assistant.timeline.state.done')

  return (
    <div className={`assistant-timeline__branch is-${branch.state}`}>
      <button
        type="button"
        className="assistant-timeline__branch-head"
        title={branch.task || t('assistant.timeline.branch.hint')}
        onClick={() => setOpen(value => !value)}
      >
        {open ? (
          <IconChevronDown size={11} stroke={1.9} />
        ) : (
          <IconChevronRight size={11} stroke={1.9} />
        )}
        <RoleAvatar role={branch.role} size={16} />
        <span className="assistant-timeline__branch-role">{branch.role}</span>
        <span className={`assistant-timeline__branch-state is-${branch.state}`}>{stateLabel}</span>
      </button>
      {branch.task ? (
        <p className="assistant-timeline__branch-task" title={branch.task}>
          {branch.task}
        </p>
      ) : null}
      <p className="assistant-timeline__branch-meta">
        {t('assistant.timeline.steps', {
          count: branch.stepCount ?? branch.steps.length,
        })}
        {branch.elapsed ? ` · ${formatDuration(branch.elapsed)}` : ''}
        {branch.error ? ` · ${branch.error}` : ''}
      </p>
      {open ? (
        branch.steps.length > 0 ? (
          <ol className="assistant-timeline__steps">
            {branch.steps.map(step => (
              <li key={step.seq} className={`is-${step.status}`}>
                <span className="assistant-timeline__step-kind">
                  {step.kind === 'model'
                    ? t('assistant.timeline.step.model')
                    : t('assistant.timeline.step.tool')}
                </span>
                <span className="assistant-timeline__step-label">{step.label}</span>
                {step.elapsed ? (
                  <span className="assistant-timeline__step-elapsed">
                    {formatDuration(step.elapsed)}
                  </span>
                ) : null}
                {step.detail ? (
                  <span className="assistant-timeline__step-detail" title={step.detail}>
                    {step.detail}
                  </span>
                ) : null}
                {step.error ? (
                  <span className="assistant-timeline__step-error">{step.error}</span>
                ) : null}
              </li>
            ))}
          </ol>
        ) : (
          <p className="assistant-timeline__branch-empty">{t('assistant.timeline.branch.hint')}</p>
        )
      ) : null}
      {branch.answer ? (
        <p className="assistant-timeline__branch-answer" title={branch.answer}>
          {branch.answer}
        </p>
      ) : null}
    </div>
  )
}
