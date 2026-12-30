import { Select } from '@/components/select'
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconArrowLeft, IconChartHistogram } from '@tabler/icons-react'
import { planReturnPath, planTaskPath } from '@/lib/plan-navigation'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import clsx from 'clsx'
import { toast } from 'sonner'
import { plannedRequestCount } from '@/lib/task-request'
import { canAssign, canSchedule } from '@/lib/scheduling'
import { api, errorText, TASK_STATE, type Slave, type StartTaskOptions } from '@/lib/api'
import { formatDateTime, formatDuration, formatNumber, toNumber } from '@/lib/format'
import { translate, useI18n } from '@/lib/i18n'
import { slaveStateLabel, taskStateLabel, taskStateTone, TERMINAL_TASK_STATES } from '@/lib/labels'
import { useRefresh } from '@/lib/refresh'
import { useConsoleStream } from '@/lib/stream'
import { useConfirm } from '@/components/confirm'
import { EmptyState, Kpi, Panel, PanelHead, StatusBadge } from '@/components/ui'
import { FlowExecutionView } from './components/flow-execution-view'
import { SlaveFailureList, slaveFailures, slaveReportUrl } from './components/slave-failures'

type SelectionMode = 'all' | 'specific' | 'region'

/** config_data 在 Go 侧是 []byte，JSON 序列化后为 base64，这里还原成可读配置 */
function decodeConfig(raw?: string | null): string {
  if (!raw) return translate('task.detail.noConfig')

  const parse = (text: string): string | null => {
    try {
      return JSON.stringify(JSON.parse(text), null, 2)
    } catch {
      return null
    }
  }

  const direct = parse(raw)
  if (direct) return direct

  try {
    const binary = atob(raw)
    const bytes = Uint8Array.from(binary, char => char.charCodeAt(0))
    const text = new TextDecoder().decode(bytes)
    return parse(text) ?? text
  } catch {
    return raw
  }
}

/** 任务详情：分发策略、运行概况、分配节点与原始配置 */
export function TaskDetailPage() {
  const { t, locale } = useI18n()
  const { taskId = '' } = useParams()
  const [params] = useSearchParams()
  const returnPath = planReturnPath(params)
  const backLabel = t(returnPath ? 'task.detail.backToPlan' : 'task.detail.backToList')
  const { enabled, interval } = useRefresh()
  // 任务详情走带 task_id 的实时通道：状态变化与节点列表一起推
  const { frame, status } = useConsoleStream({ enabled, taskId })
  const pushLive = status === 'open'
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const navigate = useNavigate()

  const [mode, setMode] = useState<SelectionMode>('all')
  const [selected, setSelected] = useState<string[]>([])
  const [region, setRegion] = useState('')
  // 失败节点按错误类型筛选：null 表示看全部失败 | EN filter failing slaves by error type
  const [errorFilter, setErrorFilter] = useState<string | null>(null)

  const taskQuery = useQuery({
    queryKey: ['task', taskId],
    queryFn: () => api.getTask(taskId),
    refetchInterval: enabled && !pushLive ? interval : false,
    enabled: Boolean(taskId),
  })

  const task = frame?.task ?? taskQuery.data
  const pending = task?.state === TASK_STATE.PENDING
  const terminal = TERMINAL_TASK_STATES.includes(task?.state ?? TASK_STATE.UNSPECIFIED)
  const decodedConfig = useMemo(() => decodeConfig(task?.config_data), [task?.config_data, locale])
  const plannedRequests = useMemo(() => plannedRequestCount(decodedConfig), [decodedConfig])

  // 任务级实时/终态统计：SSE 帧里已带同源数据，断流时回退到轮询接口
  const realtimeQuery = useQuery({
    queryKey: ['task-realtime', taskId],
    queryFn: () => api.taskRealtimeStats(taskId),
    refetchInterval: enabled && !pushLive ? interval : false,
    enabled: Boolean(taskId),
  })
  const realtime = frame?.realtime ?? realtimeQuery.data
  const failuresBySlave = useMemo(
    () => slaveFailures(realtime, errorFilter ? { error: errorFilter } : {}),
    [realtime, errorFilter],
  )
  const failedCountBySlave = useMemo(
    () => new Map(slaveFailures(realtime).map(item => [item.slaveId, item.failed])),
    [realtime],
  )

  const slavesQuery = useQuery({
    queryKey: ['slaves'],
    queryFn: api.listSlaves,
    refetchInterval: enabled && !frame?.slaves ? interval : false,
    enabled: pending,
  })

  const slaves = useMemo<Slave[]>(
    () => frame?.slaves ?? slavesQuery.data?.slaves ?? [],
    [frame, slavesQuery.data],
  )
  const available = slaves.filter(canSchedule)
  const idleIds = new Set(slaves.filter(canAssign).map(slave => slave.id))
  const visibleSelection = selected.filter(id => slaves.some(slave => slave.id === id))
  const regions = useMemo(
    () => Array.from(new Set(slaves.filter(canAssign).map(slave => slave.region).filter(Boolean))),
    [slaves],
  )

  const canStart = mode === 'specific'
    ? visibleSelection.length > 0 && visibleSelection.every(id => idleIds.has(id))
    : mode === 'region' ? Boolean(region) && regions.includes(region) : available.length > 0

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['task', taskId] })
    void queryClient.invalidateQueries({ queryKey: ['tasks'] })
    void queryClient.invalidateQueries({ queryKey: ['runs'] })
  }

  const startMutation = useMutation({
    mutationFn: (options: StartTaskOptions) => api.startTask(taskId, options),
    onSuccess: () => {
      toast.success(t('task.toast.started', { id: taskId }))
      invalidate()
    },
    onError: error => toast.error(t('task.toast.startFailed', { error: errorText(error) })),
  })

  const stopMutation = useMutation({
    mutationFn: () => api.stopTask(taskId),
    onSuccess: () => {
      toast.success(t('task.toast.stopped'))
      invalidate()
    },
    onError: error => toast.error(t('task.toast.stopFailed', { error: errorText(error) })),
  })

  const retryMutation = useMutation({
    mutationFn: async () => {
      const created = await api.retryTask(taskId)
      const newId = created.new_task_id ?? ''
      if (!newId) throw new Error(t('task.detail.missingNewId'))
      try {
        await api.startTask(newId)
        return { newId, started: true, startError: '' }
      } catch (startError) {
        return { newId, started: false, startError: errorText(startError) }
      }
    },
    onSuccess: ({ newId, started, startError }) => {
      if (started) {
        toast.success(t('task.detail.toast.restarted', { id: newId }))
      } else {
        toast.warning(t('task.detail.toast.createdStartFailed'), { description: startError })
      }
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
      navigate(returnPath
        ? planTaskPath(newId, params.get('planId')!, params.get('tab') === 'runs' ? 'runs' : 'overview')
        : `/tasks/${newId}`)
    },
    onError: error => toast.error(t('task.detail.toast.rerunFailed', { error: errorText(error) })),
  })

  const handleRetry = async () => {
    const ok = await confirm({
      title: t('task.detail.confirm.retry.title'),
      message: t('task.detail.confirm.retry.message'),
      confirmText: t('task.detail.confirm.retry.confirm'),
    })
    if (ok) retryMutation.mutate()
  }

  const copyConfig = async () => {
    try {
      await navigator.clipboard.writeText(decodedConfig)
      toast.success(t('task.detail.toast.configCopied'))
    } catch {
      toast.error(t('task.detail.toast.copyFailed'))
    }
  }

  const handleStart = () => {
    if (!canStart) return
    if (mode === 'specific') {
      if (visibleSelection.length === 0) {
        toast.warning(t('task.detail.toast.selectSlaveRequired'))
        return
      }
      startMutation.mutate({ slave_ids: visibleSelection })
      return
    }
    if (mode === 'region') {
      if (!region) {
        toast.warning(t('task.detail.toast.selectRegionRequired'))
        return
      }
      startMutation.mutate({ slave_region: region })
      return
    }
    startMutation.mutate({})
  }

  const handleStop = async () => {
    const ok = await confirm({
      title: t('task.confirm.stop.title'),
      message: t('task.confirm.stop.message'),
      confirmText: t('task.action.stop'),
      danger: true,
    })
    if (ok) stopMutation.mutate()
  }

  const handleReport = async () => {
    const toastId = toast.loading(t('task.detail.toast.reportGenerating'))
    try {
      const data = await api.taskReport(taskId)
      toast.success(t('task.detail.toast.reportGenerated'), { id: toastId })
      window.open(data.report_url, '_blank', 'noopener')
    } catch (error) {
      toast.error(t('task.detail.toast.reportFailed', { error: errorText(error) }), { id: toastId })
    }
  }

  if (taskQuery.isPending) {
    return <div className="text-xs text-subtle">{t('task.detail.loading')}</div>
  }

  if (taskQuery.isError || !task) {
    return (
      <EmptyState
        icon="!"
        title={t('task.detail.loadFailed')}
        hint={errorText(taskQuery.error)}
        action={
          <Link className="btn btn-sm" to={returnPath ?? '/runs'}>
            {backLabel}
          </Link>
        }
      />
    )
  }

  const assigned = task.assigned_slaves ?? []
  const running = task.state === TASK_STATE.RUNNING
  const totalRequests = toNumber(realtime?.total_requests)
  const successRequests = toNumber(realtime?.success_requests)
  const failedRequests = toNumber(realtime?.failed_requests)
  const successRate = realtime?.success_rate ?? 0
  const errorEntries = Object.entries(realtime?.errors ?? {})
  const statusEntries = Object.entries(realtime?.status_codes ?? {})
  const hasResult = totalRequests > 0
  // 任务失败时结果区先说为什么失败：全部请求成功也可能因达标线不过而失败
  const failureReason = task.state === TASK_STATE.FAILED ? task.metadata?.failure_reason ?? '' : ''

  return (
    <>
      <div className="flex flex-col gap-2.5">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2.5">
              <h2 className="mono break-all text-lg font-semibold">{task.id}</h2>
              <StatusBadge tone={taskStateTone(task.state)}>{taskStateLabel(task.state)}</StatusBadge>
            </div>
            <span className="break-all text-xs text-subtle">
              {task.protocol || '—'} · {task.target || '—'}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {!pending ? (
              <a
                className="btn btn-sm"
                href={`/realtime?task_id=${encodeURIComponent(task.id)}`}
                target="_blank"
                rel="noopener"
              >
                <IconChartHistogram size={14} stroke={1.7} />
                {t('task.detail.realtimeReport')}
              </a>
            ) : null}
            {terminal || hasResult ? (
              <button type="button" className="btn btn-sm" onClick={() => void handleReport()}>
                {t('task.detail.generateReport')}
              </button>
            ) : null}
            {running ? (
              <button
                type="button"
                className="btn btn-sm btn-danger"
                disabled={stopMutation.isPending}
                onClick={() => void handleStop()}
              >
                {t('task.detail.stopTask')}
              </button>
            ) : null}
            {terminal ? (
              <button
                type="button"
                className="btn btn-sm"
                disabled={retryMutation.isPending}
                onClick={() => void handleRetry()}
              >
                {retryMutation.isPending ? t('task.detail.starting') : t('task.detail.rerun')}
              </button>
            ) : null}
            <Link className="btn btn-sm" to={returnPath ?? '/runs'}>
              <IconArrowLeft size={14} stroke={1.7} />
              {backLabel}
            </Link>
          </div>
        </div>
      </div>

      {pending ? (
        <Panel>
          <PanelHead
            title={t('task.detail.selectSlaves.title')}
            subtitle={t('task.detail.selectSlaves.subtitle')}
            actions={
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => void slavesQuery.refetch()}
                disabled={slavesQuery.isFetching}
              >
                {t('task.detail.selectSlaves.refresh')}
              </button>
            }
          />
          {slaves.length > 0 ? (
            <div className="flex flex-col gap-1 px-4 py-3">
              <label className="flex items-center gap-2 py-1.5 text-sm">
                <input
                  type="radio"
                  className="accent-accent"
                  checked={mode === 'all'}
                  onChange={() => setMode('all')}
                />
                <span>{t('task.detail.selectSlaves.all')}</span>
              </label>

              <label className="flex items-center gap-2 py-1.5 text-sm">
                <input
                  type="radio"
                  className="accent-accent"
                  checked={mode === 'specific'}
                  onChange={() => setMode('specific')}
                />
                <span>{t('task.detail.selectSlaves.specific')}</span>
                <span className="text-xs text-subtle">{t('task.detail.selectSlaves.idleOnly')}</span>
              </label>
              <div className="ml-6 grid grid-cols-[repeat(auto-fill,minmax(200px,1fr))] gap-1.5 rounded-control border border-border bg-muted p-2.5">
                {slaves.map(slave => {
                  const disabled = !canAssign(slave) && !selected.includes(slave.id)
                  return (
                    <label
                      key={slave.id}
                      className={clsx('flex items-center gap-1.5 text-xs', disabled && 'opacity-50')}
                    >
                      <input
                        type="checkbox"
                        className="accent-accent"
                        disabled={disabled}
                        checked={selected.includes(slave.id)}
                        onChange={event => {
                          setMode('specific')
                          setSelected(prev =>
                            event.target.checked ? [...prev, slave.id] : prev.filter(id => id !== slave.id),
                          )
                        }}
                      />
                      <span className="mono">{slave.id}</span>
                      <span className="text-xs text-subtle">{slaveStateLabel(slave.state)}</span>
                    </label>
                  )
                })}
              </div>

              <label className="flex flex-wrap items-center gap-2 py-1.5 text-sm">
                <input
                  type="radio"
                  className="accent-accent"
                  checked={mode === 'region'}
                  onChange={() => setMode('region')}
                />
                <span>{t('task.detail.selectSlaves.region')}</span>
                <Select
                  className="select"
                  style={{ width: 180, height: 28 }}
                  value={region}
                  onChange={event => {
                    setMode('region')
                    setRegion(event.target.value)
                  }}
                >
                  <option value="">{t('task.detail.selectSlaves.regionPlaceholder')}</option>
                  {regions.map(item => (
                    <option key={item} value={item}>
                      {item}
                    </option>
                  ))}
                </Select>
              </label>
            </div>
          ) : null}
          <div className="flex flex-wrap items-center justify-end gap-2 border-t border-border bg-muted px-4 py-3">
            {!canStart ? (
              <span role="status" className="mr-auto text-xs text-muted-fg">
                {available.length === 0 ? (
                  <>
                    {slavesQuery.isPending ? t('quickStart.summary.checkingNodes') : t(slavesQuery.isError ? 'quickStart.summary.nodeError' : 'task.detail.selectSlaves.empty')}
                    <Link className="ml-2 text-primary underline" to="/nodes">{t('quickStart.banner.goNodes')}</Link>
                  </>
                ) : t(mode === 'region' ? 'task.detail.toast.selectRegionRequired' : 'task.detail.toast.selectSlaveRequired')}
              </span>
            ) : null}
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={!canStart || startMutation.isPending}
              onClick={handleStart}
            >
              {t('task.detail.startTask')}
            </button>
          </div>
        </Panel>
      ) : null}

      {hasResult ? (
        <Panel>
          <PanelHead
            title={t('task.detail.result.title')}
            subtitle={running ? t('task.detail.result.subtitleRunning') : t('task.detail.result.subtitleDone')}
            actions={
              failureReason ? (
                <span className="badge badge-bad max-w-[560px] truncate" title={failureReason}>
                  {failureReason}
                </span>
              ) : (
                <span className={clsx('badge', failedRequests > 0 ? 'badge-bad' : 'badge-good')}>
                  {failedRequests > 0
                    ? t('task.detail.result.failedRequests', { count: formatNumber(failedRequests) })
                    : t('task.detail.result.allSuccess')}
                </span>
              )
            }
          />
          <div className="flex flex-col gap-4 p-5">
            <div className="kpi-grid kpi-grid-dense">
              <Kpi
                label={t('task.detail.kpi.totalRequests')}
                value={formatNumber(totalRequests)}
                foot={t('task.detail.kpi.successFailedFoot', {
                  success: formatNumber(successRequests),
                  failed: formatNumber(failedRequests),
                })}
              />
              <Kpi
                label={t('run.col.successRate')}
                value={`${successRate.toFixed(1)}%`}
                tone={successRate >= 99 ? 'good' : 'bad'}
                foot={t('task.detail.kpi.successRateFoot')}
              />
              <Kpi
                label={t('run.col.qps')}
                value={formatNumber(realtime?.qps ?? 0, 1)}
                foot={running ? t('task.detail.kpi.qpsFootRunning') : t('task.detail.kpi.qpsFootDone')}
              />
              <Kpi
                label={t('task.detail.kpi.avgLatency')}
                value={`${formatNumber(realtime?.avg_latency ?? 0, 1)} ms`}
                foot={`P50 ${formatNumber(realtime?.p50_latency ?? 0, 0)} ms`}
              />
              <Kpi
                label={t('task.detail.kpi.p95Latency')}
                value={`${Math.round(realtime?.p95_latency ?? 0)} ms`}
                foot={`P99 ${formatNumber(realtime?.p99_latency ?? 0, 0)} ms`}
              />
            </div>
            {statusEntries.length > 0 || errorEntries.length > 0 ? (
              <div className="flex flex-wrap gap-x-4 gap-y-2">
                {statusEntries.length > 0 ? (
                  <div className="flex flex-wrap items-center gap-1.5 text-xs">
                    <span className="text-subtle">{t('task.detail.result.statusCodes')}</span>
                    {statusEntries.map(([code, count]) => (
                      <span
                        key={code}
                        className={clsx(
                          'rounded px-1.5 py-0.5 font-mono text-[11px]',
                          code.startsWith('2') ? 'bg-success/10 text-success' : 'bg-danger/10 text-danger',
                        )}
                      >
                        {code} × {count}
                      </span>
                    ))}
                  </div>
                ) : null}
                {errorEntries.length > 0 ? (
                  <div className="flex flex-wrap items-center gap-1.5 text-xs">
                    <span className="text-subtle">{t('task.detail.result.errorTypes')}</span>
                    {errorEntries.map(([type, count]) => (
                      <button
                        key={type}
                        type="button"
                        title={
                          errorFilter === type
                            ? t('task.detail.result.clearFilter')
                            : t('task.detail.result.filterByError')
                        }
                        onClick={() => setErrorFilter(prev => (prev === type ? null : type))}
                        className={clsx(
                          'cursor-pointer rounded bg-danger/10 px-1.5 py-0.5 font-mono text-[11px] text-danger hover:bg-danger/20',
                          errorFilter === type && 'ring-1 ring-danger',
                        )}
                      >
                        {type} × {count}
                      </button>
                    ))}
                  </div>
                ) : null}
              </div>
            ) : null}
            {failedRequests > 0 ? (
              <div className="flex flex-col gap-2">
                <div className="flex flex-wrap items-center gap-2 text-xs">
                  <span className="font-medium">{t('task.detail.result.failedSlaves')}</span>
                  {errorFilter ? (
                    <>
                      <span className="text-subtle">{t('task.detail.result.errorLabel')}</span>
                      <span className="mono max-w-[480px] truncate text-danger" title={errorFilter}>
                        {errorFilter}
                      </span>
                      <button type="button" className="btn btn-xs" onClick={() => setErrorFilter(null)}>
                        {t('task.detail.result.viewAllFailures')}
                      </button>
                    </>
                  ) : (
                    <span className="text-subtle">{t('task.detail.result.filterHint')}</span>
                  )}
                </div>
                <SlaveFailureList
                  failures={failuresBySlave}
                  taskId={task.id}
                  slaves={slaves}
                  empty={t('task.detail.result.failuresEmpty')}
                />
              </div>
            ) : null}
          </div>
        </Panel>
      ) : null}

      <div className="kpi-grid kpi-grid-dense">
        <Kpi
          label={t('run.col.protocol')}
          value={<span className="text-lg uppercase">{task.protocol || '—'}</span>}
          foot={t('task.detail.kpi.protocolFoot')}
        />
        <Kpi label={t('task.detail.kpi.totalConcurrency')} value={task.total_workers || 0} foot={t('task.detail.kpi.totalConcurrencyFoot')} />
        <Kpi
          label={t(plannedRequests ? 'task.detail.kpi.plannedRequests' : 'task.detail.kpi.duration')}
          value={
            <span className="text-lg">
              {plannedRequests ? formatNumber(plannedRequests.total) : formatDuration(task.started_at, task.completed_at, task.duration)}
            </span>
          }
          foot={plannedRequests
            ? t('task.detail.kpi.requestBreakdown', plannedRequests)
            : t('task.detail.kpi.durationFoot')}
        />
        <Kpi
          label={t('task.col.createdAt')}
          value={<span className="text-sm font-medium">{formatDateTime(task.created_at)}</span>}
          foot={t('task.detail.kpi.createdAtFoot')}
        />
        {!pending ? (
          <>
            <Kpi
              label={t('task.detail.kpi.startedAt')}
              value={<span className="text-sm font-medium">{formatDateTime(task.started_at)}</span>}
              foot={t('task.detail.kpi.startedAtFoot')}
            />
            <Kpi
              label={t('task.detail.kpi.completedAt')}
              value={<span className="text-sm font-medium">{task.completed_at ? formatDateTime(task.completed_at) : '—'}</span>}
              foot={t('task.detail.kpi.completedAtFoot')}
            />
          </>
        ) : null}
      </div>

      <Panel>
        <PanelHead title={t('task.detail.assigned.title')} subtitle={t('task.detail.assigned.subtitle', { count: assigned.length })} />
        <div className="p-5">
          {assigned.length === 0 ? (
            <p className="text-sm text-subtle">
              {pending ? t('task.detail.assigned.pendingHint') : t('task.detail.assigned.emptyHint')}
            </p>
          ) : (
            <div className="grid grid-cols-[repeat(auto-fill,minmax(220px,1fr))] gap-2">
              {assigned.map(slaveId => {
                const slave = slaves.find(item => item.id === slaveId)
                const failed = failedCountBySlave.get(slaveId) ?? 0
                const realtimeUrl = slaveReportUrl(slaveId, task.id, slave, failed > 0)

                return (
                  <div
                    key={slaveId}
                    className={clsx(
                      'flex items-center justify-between gap-2 rounded-control border px-2.5 py-2',
                      failed > 0 ? 'border-danger/40 bg-danger/5' : 'border-border bg-muted',
                    )}
                  >
                    <Link className="mono text-xs text-foreground" to={`/slaves/${slaveId}`}>
                      {slaveId}
                    </Link>
                    {failed > 0 ? (
                      <span className="mono text-[11px] text-danger">{t('task.detail.assigned.failed', { count: formatNumber(failed) })}</span>
                    ) : null}
                    <a className="text-xs" href={realtimeUrl} target="_blank" rel="noopener">
                      {failed > 0 ? t('task.detail.assigned.failureDetail') : t('task.detail.realtimeReport')}
                    </a>
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title={t('task.detail.execution.title')}
          subtitle={t('task.detail.execution.subtitle')}
        />
        <div className="p-4">
          <FlowExecutionView
            configText={decodedConfig}
            realtime={realtime}
            taskState={task.state}
            taskId={task.id}
            slaves={slaves}
          />
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title={t('task.detail.config.title')}
          subtitle={t('task.detail.config.subtitle')}
          actions={
            <button type="button" className="btn btn-xs" onClick={() => void copyConfig()}>
              {t('task.detail.config.copy')}
            </button>
          }
        />
        <pre className="config-block">{decodedConfig}</pre>
      </Panel>
    </>
  )
}
