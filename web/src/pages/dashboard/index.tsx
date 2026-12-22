import { useEffect, useMemo, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api, errorText, TASK_STATE, type Slave, type Task } from '@/lib/api'
import { formatNumber, formatTimeAgo, toNumber, truncate } from '@/lib/format'
import { slaveStateLabel, slaveStateTone, taskStateLabel, taskStateTone } from '@/lib/labels'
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

function ResourceBar({ label, percent }: { label: string; percent: number | null }) {
  const value = percent === null ? null : Math.min(100, Math.max(0, percent))
  const tone = value === null ? '' : value >= 85 ? ' is-bad' : value >= 60 ? ' is-warn' : ''

  return (
    <div className="flex items-center gap-2">
      <span className="w-8 shrink-0 text-[10px] uppercase tracking-wide text-subtle">{label}</span>
      <div className="dash-bar">
        <div className={`dash-bar-fill${tone}`} style={{ width: `${value ?? 0}%` }} />
      </div>
      <span className="w-10 shrink-0 text-right text-[11px] tabular-nums text-muted-fg">
        {value === null ? '—' : `${Math.round(value)}%`}
      </span>
    </div>
  )
}

function NodeRow({ slave }: { slave: Slave }) {
  const usage = slave.resource_usage

  return (
    <div className="flex items-center gap-3 border-b border-border px-4 py-3 last:border-b-0">
      <Link
        to={`/slaves/${slave.id}`}
        title={slave.id}
        className="mono w-32 shrink-0 truncate text-xs text-foreground"
      >
        {slave.id}
      </Link>
      <div className="flex shrink-0 items-center gap-1.5">
        <StatusBadge tone={slaveStateTone(slave.state)}>{slaveStateLabel(slave.state)}</StatusBadge>
        {slave.draining ? <StatusBadge tone="warn">已驱逐</StatusBadge> : null}
      </div>
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <ResourceBar label="CPU" percent={usage?.cpu_percent ?? null} />
        <ResourceBar label="内存" percent={usage?.memory_percent ?? null} />
      </div>
    </div>
  )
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

/** 总览：集群实时吞吐、节点资源与任务动态 */
export function DashboardPage() {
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
  const graphQuery = useQuery({ queryKey: ['asset-graph'], queryFn: api.assetGraph, refetchInterval: 30000 })
  const regressionsQuery = useQuery({ queryKey: ['regressions'], queryFn: api.listRegressions, refetchInterval: 30000 })
  const checkpointsQuery = useQuery({ queryKey: ['checkpoints'], queryFn: api.listCheckpoints, refetchInterval: 30000 })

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
      if ((plan.consecutive_failures ?? 0) > 0) alerts.push(`连续失败 ${plan.consecutive_failures} 次`)
      if (goalStatus === 'unmet') alerts.push('最近一次目标未达标')
      return {
        id: plan.id ?? '',
        name: plan.name || plan.id || '未命名计划',
        goalStatus,
        nextRunAt: plan.next_run_at || '',
        alerts,
      }
    })
  }, [plansQuery.data])
  const planAlerts = planRows.filter(item => item.alerts.length > 0)

  const live = frame?.realtime ?? liveQuery.data
  const qps = useAnimatedNumber(live?.qps ?? 0)
  const totalRequests = useAnimatedNumber(toNumber(live?.total_requests))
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

  const nodeRows = useMemo(
    () =>
      [...slaves].sort(
        (a, b) => (b.resource_usage?.cpu_percent ?? 0) - (a.resource_usage?.cpu_percent ?? 0),
      ),
    [slaves],
  )
  const feed = useMemo(() => buildFeed(tasks), [tasks])

  return (
    <>
      <div className="kpi-grid">
        <Kpi
          label="当前 QPS"
          value={formatNumber(qps, 1)}
          tone="info"
          foot={hasTraffic ? '所有节点聚合吞吐' : '等待压测流量'}
        />
        <Kpi
          label="累计请求"
          value={formatNumber(totalRequests)}
          foot={
            live
              ? `成功 ${formatNumber(toNumber(live.success_requests))} · 失败 ${formatNumber(
                  toNumber(live.failed_requests),
                )}`
              : '暂无统计'
          }
        />
        <Kpi
          label="成功率"
          value={`${successRate.toFixed(1)}%`}
          tone={successRate >= 99 ? 'good' : successRate > 0 ? 'bad' : undefined}
          foot={live ? `平均 ${formatNumber(live.avg_latency, 1)} ms` : '—'}
        />
        <Kpi
          label="P95 延迟"
          value={`${Math.round(p95)} ms`}
          foot={live ? `P50 ${formatNumber(live.p50_latency, 0)} · P99 ${formatNumber(live.p99_latency, 0)}` : '—'}
        />
        <Kpi
          label="在线节点"
          value={`${online}/${slaves.length}`}
          tone={online > 0 ? 'good' : 'bad'}
          foot={`运行任务 ${running}`}
        />
      </div>

      <div className="grid gap-4 lg:grid-cols-2">
        <Panel>
          <PanelHead
            title="目标进度与告警"
            subtitle={`${planRows.length} 个计划 · ${planAlerts.length} 条告警 · 目标未达标或自动暂停会在这里提示`}
            actions={
              <Link to="/plans" className="text-xs text-primary hover:underline">
                查看计划
              </Link>
            }
          />
          <div className="flex max-h-[260px] flex-col gap-2 overflow-auto p-4">
            {plansQuery.isLoading ? (
              <TableSkeleton rows={3} />
            ) : planRows.length === 0 ? (
              <EmptyState icon="◇" title="暂无压测计划" hint="创建计划并设置目标闸门后，这里展示目标进度与异常" />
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
                        ? '目标达标'
                        : plan.goalStatus === 'unmet'
                          ? '目标未达标'
                          : plan.alerts.length > 0
                            ? '有告警'
                            : '未设置目标'}
                    </StatusBadge>
                  </div>
                  {plan.alerts.length > 0 && (
                    <div className="mt-1 text-xs text-danger">{plan.alerts.join(' · ')}</div>
                  )}
                  {plan.nextRunAt && (
                    <div className="mt-1 text-[11px] text-muted-fg">下次运行：{plan.nextRunAt}</div>
                  )}
                </div>
              ))
            )}
          </div>
        </Panel>

        <Panel>
          <PanelHead
            title="资产与回归"
            subtitle="接口资产图、证据回归库与长稳断点一屏汇总"
            actions={
              <Link to="/operations" className="text-xs text-primary hover:underline">
                进入资产与治理
              </Link>
            }
          />
          <div className="grid grid-cols-2 gap-3 p-4 sm:grid-cols-3">
            <Kpi label="接口节点" value={String(graphQuery.data?.summary.apis ?? 0)} />
            <Kpi label="用例节点" value={String(graphQuery.data?.summary.cases ?? 0)} />
            <Kpi label="计划节点" value={String(graphQuery.data?.summary.plans ?? 0)} />
            <Kpi label="回归规格" value={String(regressionsQuery.data?.specs.length ?? 0)} />
            <Kpi label="长稳断点" value={String(checkpointsQuery.data?.checkpoints.length ?? 0)} />
            <Kpi label="孤立节点" value={String(graphQuery.data?.summary.orphans ?? 0)} />
          </div>
        </Panel>
      </div>

      <Panel>
        <PanelHead
          title="实时吞吐"
          subtitle={live?.task_id ? `任务 ${live.task_id}` : '集群聚合视图 · 实时推送'}
          actions={
            <span className={hasTraffic ? 'flow-live' : 'flow-live is-idle'}>
              <span className="flow-live-dot" aria-hidden />
              {hasTraffic ? 'LIVE' : 'IDLE'}
            </span>
          }
        />
        <div className="flex flex-col gap-2 p-5">
          {liveQuery.isError ? (
            <div className="text-xs text-subtle">实时统计加载失败：{errorText(liveQuery.error)}</div>
          ) : hasCurve ? (
            <>
              <TrendChart
                points={points.map(point => ({ t: toNumber(point.t), value: point.qps ?? 0 }))}
                height={180}
                emptyText="压测开始后这里会实时采样，曲线会自动“刷”起来"
              />
              {points.length >= 2 ? (
                <div className="flex flex-wrap gap-4 text-[11px] text-subtle">
                  <span>
                    峰值 {formatNumber(Math.max(...points.map(point => point.qps ?? 0)), 1)} QPS
                  </span>
                  <span>
                    均值{' '}
                    {formatNumber(
                      points.reduce((sum, point) => sum + (point.qps ?? 0), 0) / points.length,
                      1,
                    )}{' '}
                    QPS
                  </span>
                  <span>
                    {clockOf(toNumber(points[0].t))} → {clockOf(toNumber(points[points.length - 1].t))}
                  </span>
                </div>
              ) : null}
            </>
          ) : (
            <div className="flex h-[92px] flex-col items-center justify-center gap-1 rounded-lg border border-dashed border-border text-xs text-subtle">
              <span>当前没有流量</span>
              <span>发起压测后，这里会实时刷新吞吐曲线</span>
            </div>
          )}
        </div>
      </Panel>

      <div className="grid gap-5 xl:grid-cols-[1.15fr_1fr]">
        <Panel>
          <PanelHead
            title="节点资源"
            subtitle={`${slaves.length} 个节点 · 按 CPU 使用率排序`}
            actions={
              <Link className="btn btn-xs" to="/nodes">
                管理节点
              </Link>
            }
          />
          {slavesQuery.isPending ? (
            <div className="p-5 text-xs text-subtle">加载节点资源…</div>
          ) : slaves.length === 0 ? (
            <EmptyState icon="◇" title="暂无节点" hint="Slave 注册后这里会实时显示 CPU 与内存占用" />
          ) : (
            <div className="flex flex-col">
              {nodeRows.map(slave => (
                <NodeRow key={slave.id} slave={slave} />
              ))}
            </div>
          )}
        </Panel>

        <Panel>
          <PanelHead
            title="动态"
            subtitle={`${tasks.length} 个任务 · 最近 ${feed.length} 条`}
            actions={
              <span className={enabled ? 'flow-live' : 'flow-live is-idle'}>
                <span className="flow-live-dot" aria-hidden />
                {enabled ? 'SYNC' : 'PAUSED'}
              </span>
            }
          />
          {tasksQuery.isPending ? (
            <div className="p-5 text-xs text-subtle">加载任务动态…</div>
          ) : feed.length === 0 ? (
            <EmptyState
              icon="▤"
              title="还没有任务"
              hint="新建并启动一次压测，任务状态变化会实时出现在这里"
              action={
                <Link className="btn btn-sm btn-primary" to="/quick-start">
                  快速压测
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
