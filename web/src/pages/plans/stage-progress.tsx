import {
  IconAlertTriangle,
  IconCheck,
  IconClock,
  IconLoader2,
  IconPlayerPlay,
  IconX,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { planTaskPath } from '@/lib/plan-navigation'
import { Link } from 'react-router'
import { Panel, PanelHead, StatusBadge } from '@/components/ui'
import type { Plan } from '@/lib/api'
import { formatDateTime } from '@/lib/format'
import { useI18n } from '@/lib/i18n'

interface StageProgressItem {
  index: number
  name: string
  state?: string
  case_total?: number
  case_done?: number
  case_failed?: number
  current_case?: string
  task_ids?: string[] | null
  error?: string
  started_at?: string
  finished_at?: string
}

const STATE_LABEL_KEY: Record<string, string> = {
  pending: 'plans.stageState.pending',
  running: 'plans.stageState.running',
  done: 'plans.stageState.done',
  failed: 'plans.stageState.failed',
  skipped: 'plans.stageState.skipped',
}

/** 兼容生成枚举与领域字符串：统一成小写状态值 */
function normalizeState(raw?: string): string {
  const value = (raw || '').toLowerCase()
  if (value.includes('running')) return 'running'
  if (value.includes('done')) return 'done'
  if (value.includes('failed')) return 'failed'
  if (value.includes('skipped')) return 'skipped'
  if (value.includes('pending')) return 'pending'
  return value || 'pending'
}

function toneOf(state: string): 'muted' | 'info' | 'good' | 'bad' | 'warn' {
  switch (state) {
    case 'running':
      return 'info'
    case 'done':
      return 'good'
    case 'failed':
      return 'bad'
    case 'skipped':
      return 'warn'
    default:
      return 'muted'
  }
}

/** 没有后端进度时按阶段清单与当前阶段兜底推导 */
function deriveProgress(plan: Plan): StageProgressItem[] {
  const stages = plan.stages ?? []
  const stored = plan.stage_progress ?? []
  const currentIndex = stages.findIndex(stage => stage.name === plan.current_stage)
  return stages.map((stage, index) => {
    const hit = stored[index] ?? stored.find(item => item.index === index || item.name === stage.name)
    if (hit) return hit as StageProgressItem
    let state = 'pending'
    if (plan.running && currentIndex >= 0) {
      state = index < currentIndex ? 'done' : index === currentIndex ? 'running' : 'pending'
    }
    return {
      index,
      name: stage.name,
      state,
      case_total: stage.cases?.length ?? 0,
      case_done: state === 'done' ? stage.cases?.length ?? 0 : 0,
      case_failed: 0,
      current_case: state === 'running' ? plan.current_case : undefined,
    }
  })
}

/** 阶段进度与失败原因：执行中实时展示阶段状态、用例进度与错误卡片 */
export function StageProgress({
  plan,
  caseName,
  onRetry,
  busy,
}: {
  plan: Plan
  caseName: (caseId: string) => string
  onRetry?: () => void
  busy?: boolean
}) {
  const { t } = useI18n()
  const stateLabel = (state: string) => t(STATE_LABEL_KEY[state] ?? state)
  const items = deriveProgress(plan)
  const failedItems = items.filter(item => normalizeState(item.state) === 'failed')
  const failedStage = failedItems.find(item => item.error) ?? failedItems[0]
  const failureReason = failedStage?.error || plan.last_error || ''
  const pausedReason = plan.paused_reason || ''
  const hasFailure = Boolean(failureReason || pausedReason || failedItems.length > 0)

  const doneCount = items.filter(item => normalizeState(item.state) === 'done').length
  const runningCount = items.filter(item => normalizeState(item.state) === 'running').length
  const total = items.length
  const overallPercent = total === 0 ? 0 : Math.round((doneCount / total) * 100)

  if (total === 0 && !hasFailure) return null

  const subtitle =
    total === 0
      ? t('plans.progress.noStages')
      : [
          t('plans.progress.summary', { done: doneCount, total }),
          runningCount > 0 ? t('plans.progress.runningCount', { count: runningCount }) : '',
          plan.running && plan.current_stage
            ? t('plans.progress.currentStage', { stage: plan.current_stage })
            : '',
        ]
          .filter(Boolean)
          .join(' · ')

  return (
    <Panel>
      <PanelHead
        title={t('plans.progress.title')}
        subtitle={subtitle}
        actions={
          hasFailure && onRetry && !plan.running ? (
            <button type="button" className="btn btn-sm btn-primary" disabled={busy} onClick={onRetry}>
              <IconPlayerPlay size={13} stroke={1.9} /> {t('plans.progress.rerun')}
            </button>
          ) : null
        }
      />
      <div className="flex flex-col gap-3 p-4">
        {total > 0 ? (
          <div className="flex flex-col gap-1.5">
            <div className="flex items-center gap-1">
              {items.map((item, index) => {
                const state = normalizeState(item.state)
                return (
                  <span
                    key={`${item.name}-${index}`}
                    title={`${item.name} · ${stateLabel(state)}`}
                    className={clsx(
                      'h-1.5 flex-1 rounded-full transition-colors',
                      state === 'done' && 'bg-success',
                      state === 'running' && 'animate-pulse bg-primary',
                      state === 'failed' && 'bg-danger',
                      state === 'skipped' && 'bg-warning',
                      state === 'pending' && 'bg-border',
                    )}
                  />
                )
              })}
            </div>
            <span className="text-[11px] text-subtle">
              {t('plans.progress.overall', { percent: overallPercent })}
            </span>
          </div>
        ) : null}

        {hasFailure ? (
          <div className="rounded-control border border-danger/40 bg-danger/10 px-3 py-2.5 text-xs text-danger">
            <div className="flex flex-wrap items-center gap-2">
              <IconAlertTriangle size={14} stroke={2} />
              <span className="font-semibold">{t('plans.progress.failureReason')}</span>
              {failedStage?.name ? (
                <span className="opacity-80">
                  {t('plans.progress.failedStage', { stage: failedStage.name })}
                </span>
              ) : null}
              {plan.paused_reason ? (
                <span className="badge badge-muted">{pausedReason}</span>
              ) : null}
            </div>
            {failureReason ? (
              <p className="mt-1.5 whitespace-pre-wrap break-words font-mono text-[11.5px] opacity-90">
                {failureReason}
              </p>
            ) : null}
            {!failureReason && pausedReason ? (
              <p className="mt-1.5 text-[11.5px] opacity-90">{pausedReason}</p>
            ) : null}
            {failedStage?.current_case ? (
              <p className="mt-1 text-[11px] opacity-80">
                {t('plans.progress.failedCase', {
                  name: caseName(failedStage.current_case),
                  id: failedStage.current_case,
                })}
              </p>
            ) : null}
          </div>
        ) : null}

        {total > 0 ? (
          <div className="grid gap-2 sm:grid-cols-2">
            {items.map((item, index) => {
              const state = normalizeState(item.state)
              const caseTotal = item.case_total ?? 0
              const caseDone = item.case_done ?? 0
              const caseFailed = item.case_failed ?? 0
              const casePercent = caseTotal > 0 ? Math.round((caseDone / caseTotal) * 100) : 0
              const taskIds = item.task_ids ?? []
              return (
                <div
                  key={`${item.name}-${index}`}
                  className={clsx(
                    'rounded-control border bg-card px-3 py-2.5',
                    state === 'failed'
                      ? 'border-danger/50'
                      : state === 'running'
                        ? 'border-primary/40'
                        : 'border-border',
                  )}
                >
                  <div className="flex items-center gap-2">
                    <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full border border-border text-[10px] font-semibold text-muted-fg">
                      {index + 1}
                    </span>
                    <span className="min-w-0 flex-1 truncate text-xs font-semibold">{item.name}</span>
                    <StatusBadge tone={toneOf(state)}>
                      {state === 'running' ? (
                        <span className="inline-flex items-center gap-1">
                          <IconLoader2 size={10} stroke={2.2} className="animate-spin" />
                          {stateLabel(state)}
                        </span>
                      ) : state === 'done' ? (
                        <span className="inline-flex items-center gap-1">
                          <IconCheck size={10} stroke={2.4} />
                          {stateLabel(state)}
                        </span>
                      ) : state === 'failed' ? (
                        <span className="inline-flex items-center gap-1">
                          <IconX size={10} stroke={2.4} />
                          {stateLabel(state)}
                        </span>
                      ) : state === 'skipped' ? (
                        <span className="inline-flex items-center gap-1">
                          <IconClock size={10} stroke={2.2} />
                          {stateLabel(state)}
                        </span>
                      ) : (
                        stateLabel(state)
                      )}
                    </StatusBadge>
                  </div>

                  <div className="mt-2 flex items-center gap-2 text-[11px] text-muted-fg">
                    <span className="tabular-nums">
                      {t('plans.progress.cases', { done: caseDone, total: caseTotal })}
                      {caseFailed > 0
                        ? ` · ${t('plans.progress.failedCount', { count: caseFailed })}`
                        : ''}
                    </span>
                    <div className="h-1 flex-1 overflow-hidden rounded-full bg-muted">
                      <div
                        className={clsx(
                          'h-full rounded-full transition-all',
                          caseFailed > 0 ? 'bg-danger' : state === 'done' ? 'bg-success' : 'bg-primary',
                        )}
                        style={{ width: `${casePercent}%` }}
                      />
                    </div>
                  </div>

                  {state === 'running' && item.current_case ? (
                    <div className="mt-1 truncate text-[11px] text-muted-fg">
                      {t('plans.progress.currentCase', { name: caseName(item.current_case) })}
                    </div>
                  ) : null}
                  {item.error ? (
                    <div className="mt-1 break-words text-[11px] text-danger">{item.error}</div>
                  ) : null}
                  {item.started_at ? (
                    <div className="mt-1 text-[10.5px] text-subtle">
                      {t('plans.progress.startedAt', { time: formatDateTime(item.started_at) })}
                      {item.finished_at
                        ? ` · ${t('plans.progress.finishedAt', { time: formatDateTime(item.finished_at) })}`
                        : ''}
                    </div>
                  ) : null}
                  {taskIds.length > 0 ? (
                    <div className="mt-1.5 flex flex-wrap gap-1.5">
                      {taskIds.map(taskId => (
                        <Link
                          key={taskId}
                          to={planTaskPath(taskId, plan.id, 'overview')}
                          className="mono rounded border border-border px-1.5 py-0.5 text-[10.5px] text-muted-fg hover:text-foreground"
                        >
                          {taskId}
                        </Link>
                      ))}
                    </div>
                  ) : null}
                </div>
              )
            })}
          </div>
        ) : null}
      </div>
    </Panel>
  )
}
