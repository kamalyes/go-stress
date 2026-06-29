import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText, SLAVE_STATE, type Slave } from '@/lib/api'
import { OFFLINE_SLAVE_STATES, RUNNING_SLAVE_STATES, slaveStateLabel, slaveStateTone } from '@/lib/labels'
import { formatDateTime, formatTimeAgo } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import { useRefresh } from '@/lib/refresh'
import { useConsoleStream } from '@/lib/stream'
import { useConfirm } from '@/components/confirm'
import {
  EmptyState,
  Kpi,
  Panel,
  PanelHead,
  SearchInput,
  Segmented,
  StatusBadge,
  TableSkeleton,
} from '@/components/ui'

type Filter = 'all' | 'idle' | 'running' | 'offline'

const FILTERS: Array<{ value: Filter; label: string }> = [
  { value: 'all', label: 'node.filter.all' },
  { value: 'idle', label: 'node.filter.idle' },
  { value: 'running', label: 'node.filter.running' },
  { value: 'offline', label: 'node.filter.offline' },
]

/** 节点模块入口：容量概览 + 节点表格 */
export function NodeListPage() {
  const { t } = useI18n()
  const { enabled, interval } = useRefresh()
  // 节点列表与资源占用走实时通道，断流时回退轮询
  const { frame, status } = useConsoleStream({ enabled })
  const pushLive = status === 'open'
  const navigate = useNavigate()
  const confirm = useConfirm()
  const queryClient = useQueryClient()
  const [filter, setFilter] = useState<Filter>('all')
  const [keyword, setKeyword] = useState('')

  const slavesQuery = useQuery({
    queryKey: ['slaves'],
    queryFn: api.listSlaves,
    refetchInterval: enabled && !pushLive ? interval : false,
  })

  const slaves = useMemo(() => frame?.slaves ?? slavesQuery.data?.slaves ?? [], [frame, slavesQuery.data])
  const blocked = useMemo(() => frame?.blocked ?? slavesQuery.data?.blocked ?? [], [frame, slavesQuery.data])
  const stats = frame?.slave_stats ?? slavesQuery.data?.stats

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['slaves'] })
  }

  const drainMutation = useMutation({
    mutationFn: ({ id, action }: { id: string; action: 'drain' | 'undrain' }) =>
      action === 'drain' ? api.drainSlave(id) : api.undrainSlave(id),
    onSuccess: (_data, vars) => {
      toast.success(vars.action === 'drain' ? t('node.toast.drained') : t('node.toast.undrained'))
      invalidate()
    },
    onError: error => toast.error(t('node.toast.opFailed', { error: errorText(error) })),
  })

  const removeMutation = useMutation({
    mutationFn: ({ id, force }: { id: string; force: boolean }) => api.removeSlave(id, force),
    onSuccess: () => {
      toast.success(t('node.toast.removed'))
      invalidate()
    },
    onError: error => toast.error(t('node.toast.removeFailed', { error: errorText(error) })),
  })

  const restoreMutation = useMutation({
    mutationFn: (id: string) => api.restoreSlave(id),
    onSuccess: () => {
      toast.success(t('node.toast.restored'))
      invalidate()
    },
    onError: error => toast.error(t('node.toast.restoreFailed', { error: errorText(error) })),
  })

  const handleDrainToggle = async (slave: Slave) => {
    if (slave.draining) {
      drainMutation.mutate({ id: slave.id, action: 'undrain' })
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
    if (ok) drainMutation.mutate({ id: slave.id, action: 'drain' })
  }

  const handleRemove = async (slave: Slave) => {
    const running = slave.running_tasks?.length ?? 0
    const ok = await confirm({
      title: t('node.confirm.remove.title'),
      message:
        running > 0
          ? t('node.confirm.remove.messageRunning', { id: slave.id, count: running })
          : t('node.confirm.remove.messageIdle', { id: slave.id }),
      confirmText: running > 0 ? t('node.confirm.remove.confirmForce') : t('node.confirm.remove.confirm'),
      danger: true,
    })
    if (ok) removeMutation.mutate({ id: slave.id, force: running > 0 })
  }

  const busyId =
    (drainMutation.isPending && drainMutation.variables?.id) ||
    (removeMutation.isPending && removeMutation.variables?.id) ||
    (restoreMutation.isPending && restoreMutation.variables) ||
    null

  const filtered = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    return slaves.filter(slave => {
      if (filter === 'idle' && slave.state !== SLAVE_STATE.IDLE) return false
      if (filter === 'running' && !RUNNING_SLAVE_STATES.includes(slave.state ?? SLAVE_STATE.UNSPECIFIED)) return false
      if (filter === 'offline' && !OFFLINE_SLAVE_STATES.includes(slave.state ?? SLAVE_STATE.UNSPECIFIED)) return false
      if (!query) return true
      return [slave.id, slave.region, slave.ip, slave.hostname]
        .filter(Boolean)
        .some(value => String(value).toLowerCase().includes(query))
    })
  }, [slaves, filter, keyword])

  const total = stats ? (stats.idle ?? 0) + (stats.running ?? 0) + (stats.offline ?? 0) + (stats.error ?? 0) : slaves.length
  const online = stats?.online ?? (stats ? (stats.idle ?? 0) + (stats.running ?? 0) : 0)
  const drainingCount = slaves.filter(slave => slave.draining).length

  const openRealtime = (slave: Slave) => {
    let url = `/realtime?slave_id=${encodeURIComponent(slave.id)}`
    if (slave.ip && slave.realtime_port) {
      url += `&realtime_url=${encodeURIComponent(`http://${slave.ip}:${slave.realtime_port}`)}`
    }
    window.open(url, '_blank', 'noopener')
  }

  return (
    <>
      <div className="kpi-grid">
        <Kpi label={t('node.kpi.total')} value={total} foot={t('node.kpi.totalFoot')} />
        <Kpi label={t('node.kpi.idle')} value={stats?.idle ?? 0} tone="good" foot={t('node.kpi.idleFoot')} />
        <Kpi label={t('node.kpi.running')} value={stats?.running ?? 0} tone="info" foot={t('node.kpi.runningFoot')} />
        <Kpi label={t('node.kpi.offline')} value={stats?.offline ?? 0} foot={t('node.kpi.offlineFoot')} />
        <Kpi label={t('node.kpi.error')} value={stats?.error ?? 0} tone="bad" foot={t('node.kpi.errorFoot')} />
      </div>

      <Panel>
        <PanelHead
          title={t('node.list.title')}
          subtitle={
            t('node.list.subtitle', { total, online }) +
            (drainingCount > 0 ? t('node.list.subtitleDraining', { count: drainingCount }) : '')
          }
          actions={
            <>
              <SearchInput
                value={keyword}
                onChange={setKeyword}
                placeholder={t('node.list.searchPlaceholder')}
              />
              <Segmented
                options={FILTERS.map(item => ({ value: item.value, label: t(item.label) }))}
                value={filter}
                onChange={setFilter}
              />
            </>
          }
        />

        {slavesQuery.isPending ? (
          <TableSkeleton rows={3} />
        ) : slavesQuery.isError ? (
          <EmptyState
            icon="!"
            title={t('node.list.loadFailed')}
            hint={errorText(slavesQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void slavesQuery.refetch()}>
                {t('node.list.reload')}
              </button>
            }
          />
        ) : filtered.length === 0 ? (
          <EmptyState
            icon="◇"
            title={slaves.length === 0 ? t('node.list.emptyTitle') : t('node.list.noMatchTitle')}
            hint={
              slaves.length === 0
                ? t('node.list.emptyHint')
                : t('node.list.noMatchHint')
            }
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('node.col.node')}</th>
                  <th>{t('node.col.state')}</th>
                  <th>{t('node.col.region')}</th>
                  <th>{t('node.col.address')}</th>
                  <th className="cell-num">CPU</th>
                  <th className="cell-num">{t('node.col.memory')}</th>
                  <th className="cell-num">{t('node.col.runningTasks')}</th>
                  <th>{t('node.col.lastHeartbeat')}</th>
                  <th className="cell-actions">{t('node.col.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {filtered.map(slave => (
                  <tr
                    key={slave.id}
                    className="is-clickable"
                    onClick={() => navigate(`/slaves/${slave.id}`)}
                  >
                    <td className="cell-id">{slave.id}</td>
                    <td>
                      <div className="flex flex-wrap items-center gap-1.5">
                        <StatusBadge tone={slaveStateTone(slave.state)}>{slaveStateLabel(slave.state)}</StatusBadge>
                        {slave.draining ? <StatusBadge tone="warn">{t('node.evicted')}</StatusBadge> : null}
                      </div>
                    </td>
                    <td>{slave.region || 'default'}</td>
                    <td className="cell-muted">
                      {slave.ip && slave.grpc_port ? `${slave.ip}:${slave.grpc_port}` : slave.hostname || '—'}
                    </td>
                    <td className="cell-num">
                      {slave.resource_usage ? `${Math.round(slave.resource_usage.cpu_percent ?? 0)}%` : '—'}
                    </td>
                    <td className="cell-num">
                      {slave.resource_usage ? `${Math.round(slave.resource_usage.memory_percent ?? 0)}%` : '—'}
                    </td>
                    <td className="cell-num">{slave.running_tasks?.length ?? 0}</td>
                    <td className="cell-muted">{formatTimeAgo(slave.last_heartbeat)}</td>
                    <td className="cell-actions" onClick={event => event.stopPropagation()}>
                      <div className="cell-actions-inner">
                        <button type="button" className="btn btn-xs" onClick={() => openRealtime(slave)}>
                          {t('node.action.realtime')}
                        </button>
                        <button
                          type="button"
                          className="btn btn-xs"
                          disabled={busyId === slave.id}
                          onClick={() => void handleDrainToggle(slave)}
                        >
                          {slave.draining ? t('node.action.undrain') : t('node.action.drain')}
                        </button>
                        <button
                          type="button"
                          className="btn btn-xs"
                          disabled={busyId === slave.id}
                          onClick={() => void handleRemove(slave)}
                        >
                          {t('node.action.remove')}
                        </button>
                        <button
                          type="button"
                          className="btn btn-xs"
                          onClick={() => navigate(`/slaves/${slave.id}`)}
                        >
                          {t('node.action.detail')}
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      {blocked.length > 0 ? (
        <Panel>
          <PanelHead
            title={t('node.blocked.title')}
            subtitle={t('node.blocked.subtitle', { count: blocked.length })}
          />
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('node.blocked.col.node')}</th>
                  <th>{t('node.blocked.col.blockedAt')}</th>
                  <th className="cell-actions">{t('node.blocked.col.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {blocked.map(item => (
                  <tr key={item.id}>
                    <td className="cell-id">{item.id}</td>
                    <td className="cell-muted">{formatDateTime(item.blocked_at)}</td>
                    <td className="cell-actions">
                      <div className="cell-actions-inner">
                        <button
                          type="button"
                          className="btn btn-xs"
                          disabled={busyId === item.id}
                          onClick={() => restoreMutation.mutate(item.id)}
                        >
                          {t('node.action.restore')}
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Panel>
      ) : null}
    </>
  )
}
