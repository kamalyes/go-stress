import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconArrowLeft, IconChartHistogram } from '@tabler/icons-react'
import { Link, useNavigate, useParams } from 'react-router'
import { toast } from 'sonner'
import { api, errorText } from '@/lib/api'
import { formatBytes, formatDateTime, formatNumber, formatTimeAgo, toNumber } from '@/lib/format'
import { slaveStateLabel, slaveStateTone } from '@/lib/labels'
import { translate, useI18n } from '@/lib/i18n'
import { useRefresh } from '@/lib/refresh'
import { useConsoleStream } from '@/lib/stream'
import { useConfirm } from '@/components/confirm'
import { TrendChart, type TrendPoint } from '@/components/trend-chart'
import { EmptyState, Kpi, Meter, Panel, PanelHead, StatusBadge } from '@/components/ui'

function healthTone(failures: number): 'good' | 'warn' | 'bad' {
  if (failures <= 0) return 'good'
  if (failures < 3) return 'warn'
  return 'bad'
}

function healthText(failures: number): string {
  if (failures <= 0) return translate('node.health.healthy')
  if (failures < 3) return translate('node.health.warn', { count: failures })
  return translate('node.health.bad', { count: failures })
}

/** 资源趋势卡：右上角当前值，下面一段心跳采样曲线 */
function ResourceTrend({ title, unit, points }: { title: string; unit: string; points: TrendPoint[] }) {
  const { t } = useI18n()
  const last = points.length > 0 ? points[points.length - 1].value : null

  return (
    <div className="flex flex-col gap-2 rounded-lg border border-border p-4">
      <div className="flex items-baseline justify-between gap-2">
        <span className="info-label">{title}</span>
        <span className="text-sm font-semibold tabular-nums">
          {last === null ? '—' : `${formatNumber(last, 1)}${unit}`}
        </span>
      </div>
      <TrendChart points={points} height={120} emptyText={t('node.detail.trend.waiting')} />
    </div>
  )
}

/** 节点详情：状态、系统资源与任务历史 */
export function NodeDetailPage() {
  const { t } = useI18n()
  const { slaveId = '' } = useParams()
  const { enabled, interval } = useRefresh()
  // 节点详情走带 slave_id 的实时通道，节点信息与资源采样一起推
  const { frame, status } = useConsoleStream({ enabled, slaveId })
  const pushLive = status === 'open'
  const navigate = useNavigate()
  const confirm = useConfirm()
  const queryClient = useQueryClient()

  const slaveQuery = useQuery({
    queryKey: ['slave', slaveId],
    queryFn: () => api.getSlave(slaveId),
    refetchInterval: enabled && !pushLive ? interval : false,
    enabled: Boolean(slaveId),
  })

  // 资源趋势：Master 按心跳滚动保存 120 个点，实时通道不可用时回退轮询
  const historyQuery = useQuery({
    queryKey: ['slave-history', slaveId],
    queryFn: () => api.getSlaveHistory(slaveId, 120),
    refetchInterval: enabled && !pushLive ? interval : false,
    enabled: Boolean(slaveId),
  })

  const historyPoints = frame?.history ?? historyQuery.data?.points ?? []
  const cpuPoints: TrendPoint[] = historyPoints.map(point => ({
    t: Date.parse(point.timestamp ?? '') / 1000,
    value: point.cpu_percent ?? 0,
  }))
  const memoryPoints: TrendPoint[] = historyPoints.map(point => ({
    t: Date.parse(point.timestamp ?? '') / 1000,
    value: point.memory_percent ?? 0,
  }))

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['slave', slaveId] })
    void queryClient.invalidateQueries({ queryKey: ['slaves'] })
  }

  const drainMutation = useMutation({
    mutationFn: (action: 'drain' | 'undrain') =>
      action === 'drain' ? api.drainSlave(slaveId) : api.undrainSlave(slaveId),
    onSuccess: (_data, action) => {
      toast.success(action === 'drain' ? t('node.toast.drained') : t('node.toast.undrained'))
      invalidate()
    },
    onError: error => toast.error(t('node.toast.opFailed', { error: errorText(error) })),
  })

  const removeMutation = useMutation({
    mutationFn: (force: boolean) => api.removeSlave(slaveId, force),
    onSuccess: () => {
      toast.success(t('node.toast.removed'))
      void queryClient.invalidateQueries({ queryKey: ['slaves'] })
      navigate('/nodes')
    },
    onError: error => toast.error(t('node.toast.removeFailed', { error: errorText(error) })),
  })

  const slave = frame?.slave ?? slaveQuery.data

  if (slaveQuery.isPending) {
    return <div className="text-xs text-subtle">{t('node.detail.loading')}</div>
  }

  if (slaveQuery.isError || !slave) {
    return (
      <EmptyState
        icon="!"
        title={t('node.detail.loadFailed')}
        hint={errorText(slaveQuery.error)}
        action={
          <Link className="btn btn-sm" to="/nodes">
            {t('node.detail.backToList')}
          </Link>
        }
      />
    )
  }

  const failures = slave.health_check_fail ?? 0
  const runningTasks = slave.running_tasks ?? []
  const usage = slave.resource_usage
  const address = slave.ip && slave.grpc_port ? `${slave.ip}:${slave.grpc_port}` : slave.hostname || '—'
  const realtimeUrl =
    slave.ip && slave.realtime_port
      ? `/realtime?slave_id=${encodeURIComponent(slave.id)}&realtime_url=${encodeURIComponent(
          `http://${slave.ip}:${slave.realtime_port}`,
        )}`
      : `/realtime?slave_id=${encodeURIComponent(slave.id)}`

  const handleDrainToggle = async () => {
    if (slave.draining) {
      drainMutation.mutate('undrain')
      return
    }
    const ok = await confirm({
      title: t('node.confirm.drain.title'),
      message: (
        <>
          {t('node.confirm.drain.before')} <strong>{slave.id}</strong>{' '}
          {t('node.confirm.drain.after')}
        </>
      ),
      confirmText: t('node.confirm.drain.confirm'),
    })
    if (ok) drainMutation.mutate('drain')
  }

  const handleRemove = async () => {
    const ok = await confirm({
      title: t('node.confirm.remove.title'),
      message:
        runningTasks.length > 0
          ? t('node.confirm.remove.messageRunning', { id: slave.id, count: runningTasks.length })
          : t('node.confirm.remove.messageIdle', { id: slave.id }),
      confirmText:
        runningTasks.length > 0 ? t('node.confirm.remove.confirmForce') : t('node.confirm.remove.confirm'),
      danger: true,
    })
    if (ok) removeMutation.mutate(runningTasks.length > 0)
  }

  return (
    <>
      <div className="flex flex-col gap-2.5">
        <div className="flex items-center gap-2 text-xs text-subtle">
          <Link to="/nodes">{t('node.detail.breadcrumbNodes')}</Link>
          <span>/</span>
          <span className="mono">{slave.id}</span>
        </div>

        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2.5">
              <h2 className="mono break-all text-lg font-semibold">{slave.id}</h2>
              <StatusBadge tone={slaveStateTone(slave.state)}>{slaveStateLabel(slave.state)}</StatusBadge>
              <StatusBadge tone={healthTone(failures)}>{healthText(failures)}</StatusBadge>
              {slave.draining ? (
                <StatusBadge tone="warn">
                  {t('node.detail.evictedAt', { time: formatDateTime(slave.draining_at) })}
                </StatusBadge>
              ) : null}
            </div>
            <span className="text-xs text-subtle">
              {slave.region || 'default'} · {address}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <a className="btn btn-sm" href={realtimeUrl} target="_blank" rel="noopener">
              <IconChartHistogram size={14} stroke={1.7} />
              {t('node.detail.action.realtime')}
            </a>
            <button
              type="button"
              className="btn btn-sm"
              onClick={() => void handleDrainToggle()}
              disabled={drainMutation.isPending}
            >
              {slave.draining ? t('node.action.undrain') : t('node.action.drain')}
            </button>
            <button
              type="button"
              className="btn btn-sm"
              onClick={() => void handleRemove()}
              disabled={removeMutation.isPending}
            >
              {t('node.detail.action.forceOffline')}
            </button>
            <button
              type="button"
              className="btn btn-sm"
              onClick={() => void slaveQuery.refetch()}
              disabled={slaveQuery.isFetching}
            >
              {t('node.detail.action.refresh')}
            </button>
            <Link className="btn btn-sm" to="/nodes">
              <IconArrowLeft size={14} stroke={1.7} />
              {t('node.detail.back')}
            </Link>
          </div>
        </div>
      </div>

      <div className="kpi-grid">
        <Kpi
          label={t('node.detail.kpi.load')}
          value={`${Math.round((slave.current_load || 0) * 100)}%`}
          tone={(slave.current_load || 0) >= 0.85 ? 'bad' : (slave.current_load || 0) >= 0.6 ? 'info' : 'good'}
          foot={t('node.detail.kpi.loadFoot')}
        />
        <Kpi
          label={t('node.detail.kpi.runningTasks')}
          value={runningTasks.length}
          foot={slave.current_task_id || t('node.detail.kpi.noPrimaryTask')}
        />
        <Kpi
          label={t('node.detail.kpi.healthFailures')}
          value={failures}
          tone={failures > 0 ? 'bad' : 'good'}
          foot={healthText(failures)}
        />
        <Kpi
          label={t('node.detail.kpi.lastHeartbeat')}
          value={<span className="text-base">{formatTimeAgo(slave.last_heartbeat)}</span>}
          foot={formatDateTime(slave.last_heartbeat)}
        />
      </div>

      <Panel>
        <PanelHead title={t('node.detail.panel.info')} />
        <div className="info-grid">
          <div className="info-item">
            <span className="info-label">{t('node.detail.field.nodeId')}</span>
            <span className="info-value mono">{slave.id}</span>
          </div>
          <div className="info-item">
            <span className="info-label">{t('node.detail.field.address')}</span>
            <span className="info-value mono">{address}</span>
          </div>
          <div className="info-item">
            <span className="info-label">{t('node.detail.field.region')}</span>
            <span className="info-value">{slave.region || 'default'}</span>
          </div>
          <div className="info-item">
            <span className="info-label">{t('node.detail.field.hostname')}</span>
            <span className="info-value mono">{slave.hostname || '—'}</span>
          </div>
          <div className="info-item">
            <span className="info-label">{t('node.detail.field.version')}</span>
            <span className="info-value mono">{slave.version || '—'}</span>
          </div>
          <div className="info-item">
            <span className="info-label">{t('node.detail.field.registeredAt')}</span>
            <span className="info-value">{formatDateTime(slave.registered_at)}</span>
          </div>
          <div className="info-item">
            <span className="info-label">{t('node.detail.field.currentTask')}</span>
            <span className="info-value">
              {slave.current_task_id ? (
                <Link to={`/tasks/${slave.current_task_id}`}>{slave.current_task_id}</Link>
              ) : (
                t('node.detail.none')
              )}
            </span>
          </div>
          <div className="info-item">
            <span className="info-label">{t('node.detail.field.totalRequests')}</span>
            <span className="info-value">{formatNumber(toNumber(slave.total_requests))}</span>
          </div>
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title={t('node.detail.panel.resources')}
          subtitle={
            usage
              ? t('node.detail.resources.collectedAt', { time: formatDateTime(usage.timestamp) })
              : t('node.detail.resources.noReport')
          }
        />
        <div className="grid grid-cols-[repeat(auto-fit,minmax(220px,1fr))] gap-5 p-5">
          <Meter
            label={t('node.detail.meter.cpu')}
            percent={usage?.cpu_percent ?? null}
            detail={t('node.detail.meter.cpuCores', { count: slave.cpu_cores || 0 })}
          />
          <Meter
            label={t('node.detail.meter.memory')}
            percent={usage?.memory_percent ?? null}
            detail={
              usage
                ? `${formatBytes(toNumber(usage.memory_used))} / ${formatBytes(
                    toNumber(usage.memory_total) || toNumber(slave.memory),
                  )}`
                : '—'
            }
          />
          <Meter
            label={t('node.detail.meter.disk')}
            percent={usage?.disk_io_util ?? null}
            detail={usage ? t('node.detail.meter.diskUnsupported') : '—'}
          />
          <div className="flex flex-col gap-1">
            <span className="info-label">{t('node.detail.meter.load')}</span>
            <span className="text-base font-semibold">
              {usage && (usage.load_average ?? 0) > 0 ? formatNumber(usage.load_average, 2) : '—'}
            </span>
            <span className="hint">
              {usage && ((usage.network_in_mbps ?? 0) > 0 || (usage.network_out_mbps ?? 0) > 0)
                ? t('node.detail.meter.network', {
                    in: formatNumber(usage.network_in_mbps, 1),
                    out: formatNumber(usage.network_out_mbps, 1),
                  })
                : t('node.detail.meter.noLoad')}
            </span>
          </div>
        </div>

        <div className="grid gap-4 border-t border-border p-5 md:grid-cols-2">
          <ResourceTrend title={t('node.detail.trend.cpu')} unit="%" points={cpuPoints} />
          <ResourceTrend title={t('node.detail.trend.memory')} unit="%" points={memoryPoints} />
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title={t('node.detail.history.title')}
          subtitle={t('node.detail.history.subtitle', { count: runningTasks.length })}
        />
        {runningTasks.length === 0 ? (
          <EmptyState
            icon="▤"
            title={t('node.detail.history.emptyTitle')}
            hint={t('node.detail.history.emptyHint')}
          />
        ) : (
          <div>
            {runningTasks.map(taskId => (
              <div
                key={taskId}
                className="flex items-center justify-between gap-3 border-b border-border px-4 py-2.5 last:border-b-0"
              >
                <Link className="mono text-xs text-foreground" to={`/tasks/${taskId}`}>
                  {taskId}
                </Link>
                <Link className="text-xs" to={`/tasks/${taskId}`}>
                  {t('node.detail.history.viewTask')}
                </Link>
              </div>
            ))}
          </div>
        )}
      </Panel>
    </>
  )
}
