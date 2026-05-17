import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconArrowLeft, IconChartHistogram } from '@tabler/icons-react'
import { Link, useNavigate, useParams } from 'react-router'
import { toast } from 'sonner'
import { api, errorText } from '@/lib/api'
import { formatBytes, formatDateTime, formatNumber, formatTimeAgo, toNumber } from '@/lib/format'
import { slaveStateLabel, slaveStateTone } from '@/lib/labels'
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
  if (failures <= 0) return '健康'
  if (failures < 3) return `警告 · 连续失败 ${failures} 次`
  return `严重 · 连续失败 ${failures} 次`
}

/** 资源趋势卡：右上角当前值，下面一段心跳采样曲线 */
function ResourceTrend({ title, unit, points }: { title: string; unit: string; points: TrendPoint[] }) {
  const last = points.length > 0 ? points[points.length - 1].value : null

  return (
    <div className="flex flex-col gap-2 rounded-lg border border-border p-4">
      <div className="flex items-baseline justify-between gap-2">
        <span className="info-label">{title}</span>
        <span className="text-sm font-semibold tabular-nums">
          {last === null ? '—' : `${formatNumber(last, 1)}${unit}`}
        </span>
      </div>
      <TrendChart points={points} height={120} emptyText="等待心跳采样（5 秒 / 点）" />
    </div>
  )
}

/** 节点详情：状态、系统资源与任务历史 */
export function NodeDetailPage() {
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
      toast.success(action === 'drain' ? '已驱逐节点，不再分配新任务' : '已恢复参与调度')
      invalidate()
    },
    onError: error => toast.error(`操作失败：${errorText(error)}`),
  })

  const removeMutation = useMutation({
    mutationFn: (force: boolean) => api.removeSlave(slaveId, force),
    onSuccess: () => {
      toast.success('节点已强制下线')
      void queryClient.invalidateQueries({ queryKey: ['slaves'] })
      navigate('/nodes')
    },
    onError: error => toast.error(`下线失败：${errorText(error)}`),
  })

  const slave = frame?.slave ?? slaveQuery.data

  if (slaveQuery.isPending) {
    return <div className="text-xs text-subtle">加载节点详情…</div>
  }

  if (slaveQuery.isError || !slave) {
    return (
      <EmptyState
        icon="!"
        title="加载节点失败"
        hint={errorText(slaveQuery.error)}
        action={
          <Link className="btn btn-sm" to="/nodes">
            返回节点列表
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
      title: '驱逐节点',
      message: (
        <>
          节点 <strong>{slave.id}</strong> 将不再接收新任务；正在执行的任务会继续跑完
        </>
      ),
      confirmText: '驱逐',
    })
    if (ok) drainMutation.mutate('drain')
  }

  const handleRemove = async () => {
    const ok = await confirm({
      title: '强制下线',
      message:
        runningTasks.length > 0
          ? `节点 ${slave.id} 仍有 ${runningTasks.length} 个任务在运行，强制下线会中断它们，且该节点会被拉黑直到手动恢复`
          : `节点 ${slave.id} 将被移出集群并拉黑，直到手动恢复接入`,
      confirmText: runningTasks.length > 0 ? '强制下线' : '下线',
      danger: true,
    })
    if (ok) removeMutation.mutate(runningTasks.length > 0)
  }

  return (
    <>
      <div className="flex flex-col gap-2.5">
        <div className="flex items-center gap-2 text-xs text-subtle">
          <Link to="/nodes">节点</Link>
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
                <StatusBadge tone="warn">已驱逐 · {formatDateTime(slave.draining_at)}</StatusBadge>
              ) : null}
            </div>
            <span className="text-xs text-subtle">
              {slave.region || 'default'} · {address}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <a className="btn btn-sm" href={realtimeUrl} target="_blank" rel="noopener">
              <IconChartHistogram size={14} stroke={1.7} />
              实时报告
            </a>
            <button
              type="button"
              className="btn btn-sm"
              onClick={() => void handleDrainToggle()}
              disabled={drainMutation.isPending}
            >
              {slave.draining ? '恢复调度' : '驱逐'}
            </button>
            <button
              type="button"
              className="btn btn-sm"
              onClick={() => void handleRemove()}
              disabled={removeMutation.isPending}
            >
              强制下线
            </button>
            <button
              type="button"
              className="btn btn-sm"
              onClick={() => void slaveQuery.refetch()}
              disabled={slaveQuery.isFetching}
            >
              刷新
            </button>
            <Link className="btn btn-sm" to="/nodes">
              <IconArrowLeft size={14} stroke={1.7} />
              返回列表
            </Link>
          </div>
        </div>
      </div>

      <div className="kpi-grid">
        <Kpi
          label="当前负载"
          value={`${Math.round((slave.current_load || 0) * 100)}%`}
          tone={(slave.current_load || 0) >= 0.85 ? 'bad' : (slave.current_load || 0) >= 0.6 ? 'info' : 'good'}
          foot="Master 视角的节点压力"
        />
        <Kpi label="运行任务" value={runningTasks.length} foot={slave.current_task_id || '当前无主任务'} />
        <Kpi label="健康检查失败" value={failures} tone={failures > 0 ? 'bad' : 'good'} foot={healthText(failures)} />
        <Kpi
          label="最后心跳"
          value={<span className="text-base">{formatTimeAgo(slave.last_heartbeat)}</span>}
          foot={formatDateTime(slave.last_heartbeat)}
        />
      </div>

      <Panel>
        <PanelHead title="节点信息" />
        <div className="info-grid">
          <div className="info-item">
            <span className="info-label">节点 ID</span>
            <span className="info-value mono">{slave.id}</span>
          </div>
          <div className="info-item">
            <span className="info-label">地址</span>
            <span className="info-value mono">{address}</span>
          </div>
          <div className="info-item">
            <span className="info-label">区域</span>
            <span className="info-value">{slave.region || 'default'}</span>
          </div>
          <div className="info-item">
            <span className="info-label">主机名</span>
            <span className="info-value mono">{slave.hostname || '—'}</span>
          </div>
          <div className="info-item">
            <span className="info-label">版本</span>
            <span className="info-value mono">{slave.version || '—'}</span>
          </div>
          <div className="info-item">
            <span className="info-label">注册时间</span>
            <span className="info-value">{formatDateTime(slave.registered_at)}</span>
          </div>
          <div className="info-item">
            <span className="info-label">当前任务</span>
            <span className="info-value">
              {slave.current_task_id ? <Link to={`/tasks/${slave.current_task_id}`}>{slave.current_task_id}</Link> : '无'}
            </span>
          </div>
          <div className="info-item">
            <span className="info-label">累计请求数</span>
            <span className="info-value">{formatNumber(toNumber(slave.total_requests))}</span>
          </div>
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title="系统资源"
          subtitle={usage ? `采集于 ${formatDateTime(usage.timestamp)}` : '节点尚未上报资源用量'}
        />
        <div className="grid grid-cols-[repeat(auto-fit,minmax(220px,1fr))] gap-5 p-5">
          <Meter label="CPU 使用率" percent={usage?.cpu_percent ?? null} detail={`${slave.cpu_cores || 0} 核`} />
          <Meter
            label="内存使用率"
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
            label="磁盘 IO"
            percent={usage?.disk_io_util ?? null}
            detail={usage ? '节点暂未上报该指标' : '—'}
          />
          <div className="flex flex-col gap-1">
            <span className="info-label">系统负载</span>
            <span className="text-base font-semibold">
              {usage && (usage.load_average ?? 0) > 0 ? formatNumber(usage.load_average, 2) : '—'}
            </span>
            <span className="hint">
              {usage && ((usage.network_in_mbps ?? 0) > 0 || (usage.network_out_mbps ?? 0) > 0)
                ? `网络入 ${formatNumber(usage.network_in_mbps, 1)} Mbps · 出 ${formatNumber(usage.network_out_mbps, 1)} Mbps`
                : '节点暂未上报负载与网络指标'}
            </span>
          </div>
        </div>

        <div className="grid gap-4 border-t border-border p-5 md:grid-cols-2">
          <ResourceTrend title="CPU 趋势" unit="%" points={cpuPoints} />
          <ResourceTrend title="内存趋势" unit="%" points={memoryPoints} />
        </div>
      </Panel>

      <Panel>
        <PanelHead title="任务历史" subtitle={`${runningTasks.length} 个进行中的任务`} />
        {runningTasks.length === 0 ? (
          <EmptyState icon="▤" title="暂无任务历史" hint="该节点当前没有执行中的任务" />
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
                  查看任务
                </Link>
              </div>
            ))}
          </div>
        )}
      </Panel>
    </>
  )
}
