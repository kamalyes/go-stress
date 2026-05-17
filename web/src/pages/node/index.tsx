import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText, SLAVE_STATE, type Slave } from '@/lib/api'
import { OFFLINE_SLAVE_STATES, RUNNING_SLAVE_STATES, slaveStateLabel, slaveStateTone } from '@/lib/labels'
import { formatDateTime, formatTimeAgo } from '@/lib/format'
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
  { value: 'all', label: '全部' },
  { value: 'idle', label: '空闲' },
  { value: 'running', label: '运行中' },
  { value: 'offline', label: '离线' },
]

/** 节点模块入口：容量概览 + 节点表格 */
export function NodeListPage() {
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
      toast.success(vars.action === 'drain' ? '已驱逐节点，不再分配新任务' : '已恢复参与调度')
      invalidate()
    },
    onError: error => toast.error(`操作失败：${errorText(error)}`),
  })

  const removeMutation = useMutation({
    mutationFn: ({ id, force }: { id: string; force: boolean }) => api.removeSlave(id, force),
    onSuccess: () => {
      toast.success('节点已强制下线')
      invalidate()
    },
    onError: error => toast.error(`下线失败：${errorText(error)}`),
  })

  const restoreMutation = useMutation({
    mutationFn: (id: string) => api.restoreSlave(id),
    onSuccess: () => {
      toast.success('已解除拉黑，等待节点重新注册')
      invalidate()
    },
    onError: error => toast.error(`恢复失败：${errorText(error)}`),
  })

  const handleDrainToggle = async (slave: Slave) => {
    if (slave.draining) {
      drainMutation.mutate({ id: slave.id, action: 'undrain' })
      return
    }
    const ok = await confirm({
      title: '驱逐节点',
      message: (
        <>
          节点 <strong>{slave.id}</strong> 将不再接收新任务；正在执行的任务会继续跑完
        </>
      ),
      confirmText: '驱逐',
    })
    if (ok) drainMutation.mutate({ id: slave.id, action: 'drain' })
  }

  const handleRemove = async (slave: Slave) => {
    const running = slave.running_tasks?.length ?? 0
    const ok = await confirm({
      title: '强制下线',
      message:
        running > 0
          ? `节点 ${slave.id} 仍有 ${running} 个任务在运行，强制下线会中断它们，且该节点会被拉黑直到手动恢复`
          : `节点 ${slave.id} 将被移出集群并拉黑，直到手动恢复接入`,
      confirmText: running > 0 ? '强制下线' : '下线',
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
        <Kpi label="节点总数" value={total} foot="已注册到 Master 的 Slave" />
        <Kpi label="空闲" value={stats?.idle ?? 0} tone="good" foot="可立即接收任务" />
        <Kpi label="运行中" value={stats?.running ?? 0} tone="info" foot="正在压测" />
        <Kpi label="离线" value={stats?.offline ?? 0} foot="心跳超时或不可达" />
        <Kpi label="错误" value={stats?.error ?? 0} tone="bad" foot="需要人工介入" />
      </div>

      <Panel>
        <PanelHead
          title="节点列表"
          subtitle={`共 ${total} 个 · 在线 ${online}${drainingCount > 0 ? ` · 已驱逐 ${drainingCount}` : ''}`}
          actions={
            <>
              <SearchInput value={keyword} onChange={setKeyword} placeholder="搜索节点 ID / 区域 / 地址" />
              <Segmented options={FILTERS} value={filter} onChange={setFilter} />
            </>
          }
        />

        {slavesQuery.isPending ? (
          <TableSkeleton rows={3} />
        ) : slavesQuery.isError ? (
          <EmptyState
            icon="!"
            title="加载节点列表失败"
            hint={errorText(slavesQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void slavesQuery.refetch()}>
                重新加载
              </button>
            }
          />
        ) : filtered.length === 0 ? (
          <EmptyState
            icon="◇"
            title={slaves.length === 0 ? '暂无节点' : '没有匹配的节点'}
            hint={
              slaves.length === 0
                ? '启动 Slave 并指向当前 Master 的 gRPC 端口后，节点会自动注册'
                : '调整筛选条件或清空搜索词后重试'
            }
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>节点</th>
                  <th>状态</th>
                  <th>区域</th>
                  <th>地址</th>
                  <th className="cell-num">CPU</th>
                  <th className="cell-num">内存</th>
                  <th className="cell-num">运行任务</th>
                  <th>最后心跳</th>
                  <th className="cell-actions">操作</th>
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
                        {slave.draining ? <StatusBadge tone="warn">已驱逐</StatusBadge> : null}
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
                          实时报告
                        </button>
                        <button
                          type="button"
                          className="btn btn-xs"
                          disabled={busyId === slave.id}
                          onClick={() => void handleDrainToggle(slave)}
                        >
                          {slave.draining ? '恢复调度' : '驱逐'}
                        </button>
                        <button
                          type="button"
                          className="btn btn-xs"
                          disabled={busyId === slave.id}
                          onClick={() => void handleRemove(slave)}
                        >
                          下线
                        </button>
                        <button
                          type="button"
                          className="btn btn-xs"
                          onClick={() => navigate(`/slaves/${slave.id}`)}
                        >
                          详情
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
            title="已强制下线"
            subtitle={`${blocked.length} 个节点被拉黑，心跳注册会被拒绝`}
          />
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>节点</th>
                  <th>下线时间</th>
                  <th className="cell-actions">操作</th>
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
                          恢复接入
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
