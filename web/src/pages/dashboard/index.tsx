import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api, errorText, TASK_STATE, type Task } from '@/lib/api'
import { formatNumber, formatTimeAgo, toNumber, truncate } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import { taskStateLabel, taskStateTone } from '@/lib/labels'
import { useRefresh } from '@/lib/refresh'
import { useConsoleStream } from '@/lib/stream'
import { TrendChart } from '@/components/trend-chart'
import { EmptyState, Kpi, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'

/** 把数字缓动到目标值：2 秒一次的采样看起来像仪表盘在“跑”，而不是一跳一跳 */
function useAnimatedNumber(target: number, duration = 700): number {
  const [value, setValue] = useState(target)
  const currentRef = useRef(target)

  useEffect(() => {
    const from = currentRef.current
    if (from === target) return

    let frame = 0
    const start = performance.now()
    const tick = (now: number) => {
      const progress = Math.min(1, (now - start) / duration)
      // easeOutCubic：起手快、收尾稳，数字滚动不会显得拖沓
      const eased = 1 - Math.pow(1 - progress, 3)
      const next = from + (target - from) * eased
      currentRef.current = next
      setValue(next)
      if (progress < 1) frame = requestAnimationFrame(tick)
    }

    frame = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(frame)
  }, [target, duration])

  return value
}

/** 每秒触发一次重渲染，让「x 秒前」持续走动 */
function useTicker(interval = 1000) {
  const [, setTick] = useState(0)

  useEffect(() => {
    const timer = window.setInterval(() => setTick(value => value + 1), interval)
    return () => window.clearInterval(timer)
  }, [interval])
}

function clockOf(unixSeconds: number): string {
  return new Date(unixSeconds * 1000).toLocaleTimeString('zh-CN', { hour12: false })
}

interface FeedItem {
  key: string
  task: Task
  at: string
}

// 状态变化会改变 key，列表项因此重新挂载并播放一次淡入，形成“动态流”的观感
function buildFeed(tasks: Task[]): FeedItem[] {
  const items: FeedItem[] = []
  for (const task of tasks) {
    const at = task.completed_at || task.started_at || task.created_at
    if (!at) continue
    items.push({ key: `${task.id}-${task.state}`, task, at })
  }
  return items.sort((a, b) => new Date(b.at).getTime() - new Date(a.at).getTime()).slice(0, 8)
}

/** 总览：集群实时吞吐、计划状态与任务动态 */
export function DashboardPage() {
  const { t } = useI18n()
  const { enabled, interval } = useRefresh()
  // 总览数据走实时通道；推送不可用时才回退到轮询
  const { frame, status } = useConsoleStream({ enabled })
  const pushLive = status === 'open'
  // 每秒重渲染一次，让动态流里的相对时间持续变化
  useTicker(1000)

  const liveQuery = useQuery({
    queryKey: ['realtime-stats'],
    queryFn: api.realtimeStats,
    refetchInterval: enabled && !pushLive ? 2000 : false,
  })
  const slavesQuery = useQuery({
    queryKey: ['slaves'],
    queryFn: api.listSlaves,
    refetchInterval: enabled && !pushLive ? interval : false,
  })
  const tasksQuery = useQuery({
    queryKey: ['tasks'],
    queryFn: api.listTasks,
    refetchInterval: enabled && !pushLive ? interval : false,
  })
  const plansQuery = useQuery({ queryKey: ['plans-overview'], queryFn: api.listPlans, refetchInterval: 15000 })

  const planRows = useMemo(() => {
    type OverviewPlan = {
      id?: string
      name?: string
      goal?: { status?: string; summary?: string } | null
      next_run_at?: string
      consecutive_failures?: number
      paused_reason?: string
      enabled?: boolean
    }
    const raw = (plansQuery.data?.plans ?? []) as unknown as OverviewPlan[]
    return raw.map(plan => {
      const goalStatus = plan.goal?.status || ''
      const alerts: string[] = []
      if (plan.paused_reason) alerts.push(plan.paused_reason)
      if ((plan.consecutive_failures ?? 0) > 0) {
        alerts.push(t('dashboard.plans.consecutiveFailures', { count: plan.consecutive_failures ?? 0 }))
      }
      if (goalStatus === 'unmet') alerts.push(t('dashboard.plans.goalUnmet'))
      return {
        id: plan.id ?? '',
        name: plan.name || plan.id || t('dashboard.plans.unnamed'),
        goalStatus,
        nextRunAt: plan.next_run_at || '',
        alerts,
      }
    })
  }, [plansQuery.data, t])
  const planAlerts = planRows.filter(item => item.alerts.length > 0)

  const live = frame?.realtime ?? liveQuery.data
  const qps = useAnimatedNumber(live?.qps ?? 0)
  // 成功/失败与累计请求走同一条动画：只有累计在滚动时，压测中成功数会先跳到目标值，看起来比累计还多
  const totalRequests = useAnimatedNumber(toNumber(live?.total_requests))
  const successRequests = useAnimatedNumber(toNumber(live?.success_requests))
  const failedRequests = useAnimatedNumber(toNumber(live?.failed_requests))
  const successRate = useAnimatedNumber(live?.success_rate ?? 0)
  const p95 = useAnimatedNumber(live?.p95_latency ?? 0)

  const slaves = useMemo(() => frame?.slaves ?? slavesQuery.data?.slaves ?? [], [frame, slavesQuery.data])
  const tasks = useMemo(() => frame?.tasks ?? tasksQuery.data?.tasks ?? [], [frame, tasksQuery.data])
  const stats = frame?.slave_stats ?? slavesQuery.data?.stats
  const running = tasks.filter(task => task.state === TASK_STATE.RUNNING).length
  const online = stats?.online ?? (stats ? (stats.idle ?? 0) + (stats.running ?? 0) : 0)
  const points = live?.timeseries?.points ?? []
  const hasTraffic = toNumber(live?.total_requests) > 0
  // 窗口内一个非零点都没有时，不画一条贴底的直线占满整块高度
  const hasCurve = points.some(point => (point.qps ?? 0) > 0)

  const feed = useMemo(() => buildFeed(tasks), [tasks])

  return (
    <>
      <div className="kpi-grid kpi-grid-dense">
        <Kpi
          label={t('dashboard.kpi.qps')}
          value={formatNumber(qps, 1)}
          tone="info"
          foot={hasTraffic ? t('dashboard.kpi.qpsFootActive') : t('dashboard.kpi.qpsFootIdle')}
        />
        <Kpi
          label={t('dashboard.kpi.totalRequests')}
          value={formatNumber(totalRequests)}
          foot={
            live
              ? t('dashboard.kpi.requestsFoot', {
                  success: formatNumber(successRequests),
                  failed: formatNumber(failedRequests),
                })
              : t('dashboard.kpi.noStats')
          }
        />
        <Kpi
          label={t('dashboard.kpi.successRate')}
          value={`${successRate.toFixed(1)}%`}
          tone={successRate >= 99 ? 'good' : successRate > 0 ? 'bad' : undefined}
          foot={live ? t('dashboard.kpi.avgLatency', { ms: formatNumber(live.avg_latency, 1) }) : '—'}
        />
        <Kpi
          label={t('dashboard.kpi.p95')}
          value={`${Math.round(p95)} ms`}
          foot={live ? `P50 ${formatNumber(live.p50_latency, 0)} · P99 ${formatNumber(live.p99_latency, 0)}` : '—'}
        />
        <Kpi
          label={t('dashboard.kpi.onlineNodes')}
          value={`${online}/${slaves.length}`}
          tone={online > 0 ? 'good' : 'bad'}
          foot={t('dashboard.kpi.runningTasks', { count: running })}
        />
      </div>

      <Panel>
        <PanelHead
          title={t('dashboard.live.title')}
          subtitle={
            live?.task_id
              ? t('dashboard.live.subtitleTask', { id: live.task_id })
              : t('dashboard.live.subtitleAgg')
          }
          actions={
            <span className={hasTraffic ? 'flow-live' : 'flow-live is-idle'}>
              <span className="flow-live-dot" aria-hidden />
              {hasTraffic ? 'LIVE' : 'IDLE'}
            </span>
          }
        />
        <div className="flex flex-col gap-2 p-5">
          {liveQuery.isError ? (
            <div className="text-xs text-subtle">
              {t('dashboard.live.loadFailed', { error: errorText(liveQuery.error) })}
            </div>
          ) : hasCurve ? (
            <>
              <TrendChart
                points={points.map(point => ({ t: toNumber(point.t), value: point.qps ?? 0 }))}
                height={180}
                emptyText={t('dashboard.live.chartEmpty')}
              />
              {points.length >= 2 ? (
                <div className="flex flex-wrap gap-4 text-[11px] text-subtle">
                  <span>
                    {t('dashboard.live.peak', {
                      value: formatNumber(Math.max(...points.map(point => point.qps ?? 0)), 1),
                    })}
                  </span>
                  <span>
                    {t('dashboard.live.mean', {
                      value: formatNumber(
                        points.reduce((sum, point) => sum + (point.qps ?? 0), 0) / points.length,
                        1,
                      ),
                    })}
                  </span>
                  <span>
                    {clockOf(toNumber(points[0].t))} → {clockOf(toNumber(points[points.length - 1].t))}
                  </span>
                </div>
              ) : null}
            </>
          ) : (
            <div className="flex h-[92px] flex-col items-center justify-center gap-1 rounded-lg border border-dashed border-border text-xs text-subtle">
              <span>{t('dashboard.live.idleTitle')}</span>
              <span>{t('dashboard.live.idleHint')}</span>
            </div>
          )}
        </div>
      </Panel>

      <div className="grid gap-5 xl:grid-cols-2">
        <Panel>
          <PanelHead
            title={t('dashboard.plans.title')}
            subtitle={t('dashboard.plans.subtitle', { plans: planRows.length, alerts: planAlerts.length })}
            actions={
              <Link to="/plans" className="text-xs text-primary hover:underline">
                {t('dashboard.plans.view')}
              </Link>
            }
          />
          <div className="flex max-h-[260px] flex-col gap-2 overflow-auto p-4">
            {plansQuery.isLoading ? (
              <TableSkeleton rows={3} />
            ) : planRows.length === 0 ? (
              <EmptyState
                icon="◇"
                title={t('dashboard.plans.emptyTitle')}
                hint={t('dashboard.plans.emptyHint')}
              />
            ) : (
              planRows.slice(0, 8).map(plan => (
                <div key={plan.id} className="rounded-lg border border-border px-3 py-2">
                  <div className="flex items-center gap-2">
                    <Link to={`/plans/${plan.id}`} className="min-w-0 flex-1 truncate text-xs text-foreground hover:underline">
                      {plan.name}
                    </Link>
                    <StatusBadge
                      tone={
                        plan.goalStatus === 'met'
                          ? 'good'
                          : plan.goalStatus === 'unmet'
                            ? 'bad'
                            : plan.alerts.length > 0
                              ? 'warn'
                              : 'info'
                      }
                    >
                      {plan.goalStatus === 'met'
                        ? t('dashboard.plans.status.met')
                        : plan.goalStatus === 'unmet'
                          ? t('dashboard.plans.status.unmet')
                          : plan.alerts.length > 0
                            ? t('dashboard.plans.status.alert')
                            : t('dashboard.plans.status.none')}
                    </StatusBadge>
                  </div>
                  {plan.alerts.length > 0 && (
                    <div className="mt-1 text-xs text-danger">{plan.alerts.join(' · ')}</div>
                  )}
                  {plan.nextRunAt && (
                    <div className="mt-1 text-[11px] text-muted-fg">
                      {t('dashboard.plans.nextRun', { time: plan.nextRunAt })}
                    </div>
                  )}
                </div>
              ))
            )}
          </div>
        </Panel>
        <Panel>
          <PanelHead
            title={t('dashboard.feed.title')}
            subtitle={t('dashboard.feed.subtitle', { tasks: tasks.length, recent: feed.length })}
            actions={
              <span className={enabled ? 'flow-live' : 'flow-live is-idle'}>
                <span className="flow-live-dot" aria-hidden />
                {enabled ? 'SYNC' : 'PAUSED'}
              </span>
            }
          />
          {tasksQuery.isPending ? (
            <div className="p-5 text-xs text-subtle">{t('dashboard.feed.loading')}</div>
          ) : feed.length === 0 ? (
            <EmptyState
              icon="▤"
              title={t('dashboard.feed.emptyTitle')}
              hint={t('dashboard.feed.emptyHint')}
              action={
                <Link className="btn btn-sm btn-primary" to="/quick-start">
                  {t('dashboard.feed.quickStart')}
                </Link>
              }
            />
          ) : (
            <div className="flex flex-col">
              {feed.map(item => (
                <div
                  key={item.key}
                  className="dash-feed-item flex items-center justify-between gap-3 border-b border-border px-4 py-3 last:border-b-0"
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <StatusBadge tone={taskStateTone(item.task.state)}>
                      {taskStateLabel(item.task.state)}
                    </StatusBadge>
                    <Link
                      to={`/tasks/${item.task.id}`}
                      className="mono truncate text-xs text-foreground"
                      title={item.task.id}
                    >
                      {item.task.id}
                    </Link>
                    <span className="truncate text-[11px] text-subtle">
                      {truncate(item.task.target || item.task.protocol, 28)}
                    </span>
                  </div>
                  <span className="shrink-0 text-[11px] text-subtle">{formatTimeAgo(item.at)}</span>
                </div>
              ))}
            </div>
          )}
        </Panel>
      </div>
    </>
  )
}
