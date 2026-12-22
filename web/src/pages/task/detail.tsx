import { Select } from '@/components/select'
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconArrowLeft, IconChartHistogram } from '@tabler/icons-react'
import { Link, useNavigate, useParams } from 'react-router'
import clsx from 'clsx'
import { toast } from 'sonner'
import { api, errorText, SLAVE_STATE, TASK_STATE, type Slave, type StartTaskOptions } from '@/lib/api'
import { formatDateTime, formatDuration, formatNumber, toNumber } from '@/lib/format'
import { slaveStateLabel, taskStateLabel, taskStateTone, TERMINAL_TASK_STATES } from '@/lib/labels'
import { useRefresh } from '@/lib/refresh'
import { useConsoleStream } from '@/lib/stream'
import { useConfirm } from '@/components/confirm'
import { EmptyState, Kpi, Panel, PanelHead, StatusBadge } from '@/components/ui'
import { FlowExecutionView } from './components/flow-execution-view'

type SelectionMode = 'all' | 'specific' | 'region'

/** config_data 在 Go 侧是 []byte，JSON 序列化后为 base64，这里还原成可读配置 */
function decodeConfig(raw?: string | null): string {
  if (!raw) return '无配置数据'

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
  const { taskId = '' } = useParams()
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

  const taskQuery = useQuery({
    queryKey: ['task', taskId],
    queryFn: () => api.getTask(taskId),
    refetchInterval: enabled && !pushLive ? interval : false,
    enabled: Boolean(taskId),
  })

  const task = frame?.task ?? taskQuery.data
  const pending = task?.state === TASK_STATE.PENDING
  const terminal = TERMINAL_TASK_STATES.includes(task?.state ?? TASK_STATE.UNSPECIFIED)
  const decodedConfig = useMemo(() => decodeConfig(task?.config_data), [task?.config_data])

  // 任务级实时/终态统计：SSE 帧里已带同源数据，断流时回退到轮询接口
  const realtimeQuery = useQuery({
    queryKey: ['task-realtime', taskId],
    queryFn: () => api.taskRealtimeStats(taskId),
    refetchInterval: enabled && !pushLive ? interval : false,
    enabled: Boolean(taskId),
  })
  const realtime = frame?.realtime ?? realtimeQuery.data

  const slavesQuery = useQuery({
    queryKey: ['slaves'],
    queryFn: api.listSlaves,
    refetchInterval: enabled && !pushLive ? interval : false,
    enabled: pending,
  })

  const slaves = useMemo<Slave[]>(
    () => frame?.slaves ?? slavesQuery.data?.slaves ?? [],
    [frame, slavesQuery.data],
  )
  const regions = useMemo(
    () => Array.from(new Set(slaves.map(slave => slave.region).filter(Boolean))),
    [slaves],
  )

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['task', taskId] })
    void queryClient.invalidateQueries({ queryKey: ['tasks'] })
    void queryClient.invalidateQueries({ queryKey: ['runs'] })
  }

  const startMutation = useMutation({
    mutationFn: (options: StartTaskOptions) => api.startTask(taskId, options),
    onSuccess: () => {
      toast.success('任务已启动')
      invalidate()
    },
    onError: error => toast.error(`启动失败：${errorText(error)}`),
  })

  const stopMutation = useMutation({
    mutationFn: () => api.stopTask(taskId),
    onSuccess: () => {
      toast.success('任务已停止')
      invalidate()
    },
    onError: error => toast.error(`停止失败：${errorText(error)}`),
  })

  const retryMutation = useMutation({
    mutationFn: async () => {
      const created = await api.retryTask(taskId)
      const newId = created.new_task_id ?? ''
      if (!newId) throw new Error('接口未返回新任务 ID')
      try {
        await api.startTask(newId)
        return { newId, started: true, startError: '' }
      } catch (startError) {
        return { newId, started: false, startError: errorText(startError) }
      }
    },
    onSuccess: ({ newId, started, startError }) => {
      if (started) {
        toast.success(`已按原配置再次启动：${newId}`)
      } else {
        toast.warning('新任务已创建，但启动失败', { description: startError })
      }
      void queryClient.invalidateQueries({ queryKey: ['tasks'] })
      navigate(`/tasks/${newId}`)
    },
    onError: error => toast.error(`再次压测失败：${errorText(error)}`),
  })

  const handleRetry = async () => {
    const ok = await confirm({
      title: '再压一次',
      message: '将按原配置创建新任务并立即启动，完成后自动跳转到新任务详情',
      confirmText: '立即压测',
    })
    if (ok) retryMutation.mutate()
  }

  const copyConfig = async () => {
    try {
      await navigator.clipboard.writeText(decodedConfig)
      toast.success('任务配置已复制')
    } catch {
      toast.error('复制失败，请手动选中配置内容复制')
    }
  }

  const handleStart = () => {
    if (mode === 'specific') {
      if (selected.length === 0) {
        toast.warning('请至少选择一个节点')
        return
      }
      startMutation.mutate({ slave_ids: selected })
      return
    }
    if (mode === 'region') {
      if (!region) {
        toast.warning('请选择区域')
        return
      }
      startMutation.mutate({ slave_region: region })
      return
    }
    startMutation.mutate({})
  }

  const handleStop = async () => {
    const ok = await confirm({
      title: '停止任务',
      message: '将通知所有执行该任务的节点停止压测，已采集的数据会保留',
      confirmText: '停止',
      danger: true,
    })
    if (ok) stopMutation.mutate()
  }

  const handleReport = async () => {
    const toastId = toast.loading('正在生成终态报告…')
    try {
      const data = await api.taskReport(taskId)
      toast.success('报告已生成', { id: toastId })
      window.open(data.report_url, '_blank', 'noopener')
    } catch (error) {
      toast.error(`生成报告失败：${errorText(error)}`, { id: toastId })
    }
  }

  if (taskQuery.isPending) {
    return <div className="text-xs text-subtle">加载任务详情…</div>
  }

  if (taskQuery.isError || !task) {
    return (
      <EmptyState
        icon="!"
        title="加载任务失败"
        hint={errorText(taskQuery.error)}
        action={
          <Link className="btn btn-sm" to="/plans?tab=tasks">
            返回任务列表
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

  return (
    <>
      <div className="flex flex-col gap-2.5">
        <div className="flex items-center gap-2 text-xs text-subtle">
          <Link to="/plans?tab=tasks">任务</Link>
          <span>/</span>
          <span className="mono">{task.id}</span>
        </div>

        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2.5">
              <h2 className="mono break-all text-lg font-semibold">{task.id}</h2>
              <StatusBadge tone={taskStateTone(task.state)}>{taskStateLabel(task.state)}</StatusBadge>
            </div>
            <span className="text-xs text-subtle">
              {task.protocol || '—'} · {task.target || '—'}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <a
              className="btn btn-sm"
              href={`/realtime?task_id=${encodeURIComponent(task.id)}`}
              target="_blank"
              rel="noopener"
            >
              <IconChartHistogram size={14} stroke={1.7} />
              实时报告
            </a>
            <button type="button" className="btn btn-sm" onClick={() => void handleReport()}>
              生成终态报告
            </button>
            {running ? (
              <button
                type="button"
                className="btn btn-sm btn-danger"
                disabled={stopMutation.isPending}
                onClick={() => void handleStop()}
              >
                停止任务
              </button>
            ) : null}
            {terminal ? (
              <button
                type="button"
                className="btn btn-sm"
                disabled={retryMutation.isPending}
                onClick={() => void handleRetry()}
              >
                {retryMutation.isPending ? '启动中…' : '再压一次'}
              </button>
            ) : null}
            <Link className="btn btn-sm" to="/plans?tab=tasks">
              <IconArrowLeft size={14} stroke={1.7} />
              返回任务列表
            </Link>
          </div>
        </div>
      </div>

      {pending ? (
        <Panel>
          <PanelHead
            title="选择执行节点"
            subtitle="任务尚未启动，可指定节点或按区域分发"
            actions={
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => void slavesQuery.refetch()}
                disabled={slavesQuery.isFetching}
              >
                刷新节点
              </button>
            }
          />
          <div className="flex flex-col gap-1 px-4 py-3">
            <label className="flex items-center gap-2 py-1.5 text-sm">
              <input
                type="radio"
                className="accent-accent"
                checked={mode === 'all'}
                onChange={() => setMode('all')}
              />
              <span>使用所有可用节点</span>
            </label>

            <label className="flex items-center gap-2 py-1.5 text-sm">
              <input
                type="radio"
                className="accent-accent"
                checked={mode === 'specific'}
                onChange={() => setMode('specific')}
              />
              <span>指定节点</span>
              <span className="text-xs text-subtle">仅空闲节点可选</span>
            </label>
            <div className="ml-6 grid grid-cols-[repeat(auto-fill,minmax(200px,1fr))] gap-1.5 rounded-control border border-border bg-muted p-2.5">
              {slaves.length === 0 ? (
                <span className="text-xs text-subtle">暂无可用节点</span>
              ) : (
                slaves.map(slave => {
                  const disabled = slave.state !== SLAVE_STATE.IDLE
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
                })
              )}
            </div>

            <label className="flex flex-wrap items-center gap-2 py-1.5 text-sm">
              <input
                type="radio"
                className="accent-accent"
                checked={mode === 'region'}
                onChange={() => setMode('region')}
              />
              <span>按区域选择</span>
              <Select
                className="select"
                style={{ width: 180, height: 28 }}
                value={region}
                onChange={event => {
                  setMode('region')
                  setRegion(event.target.value)
                }}
              >
                <option value="">选择区域</option>
                {regions.map(item => (
                  <option key={item} value={item}>
                    {item}
                  </option>
                ))}
              </Select>
            </label>
          </div>
          <div className="flex justify-end gap-2 border-t border-border bg-muted px-4 py-3">
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={startMutation.isPending}
              onClick={handleStart}
            >
              启动任务
            </button>
          </div>
        </Panel>
      ) : null}

      {hasResult ? (
        <Panel>
          <PanelHead
            title="压测结果"
            subtitle={running ? '压测进行中，以下指标实时刷新' : '压测已结束，以下为最终统计'}
            actions={
              <span className={clsx('badge', failedRequests > 0 ? 'badge-bad' : 'badge-good')}>
                {failedRequests > 0 ? `有 ${formatNumber(failedRequests)} 个请求失败` : '全部请求成功'}
              </span>
            }
          />
          <div className="flex flex-col gap-4 p-5">
            <div className="kpi-grid">
              <Kpi
                label="总请求数"
                value={formatNumber(totalRequests)}
                foot={`成功 ${formatNumber(successRequests)} · 失败 ${formatNumber(failedRequests)}`}
              />
              <Kpi
                label="成功率"
                value={`${successRate.toFixed(1)}%`}
                tone={successRate >= 99 ? 'good' : 'bad'}
                foot="成功请求占比"
              />
              <Kpi
                label="QPS"
                value={formatNumber(realtime?.qps ?? 0, 1)}
                foot={running ? '当前实时吞吐' : '压测结束时吞吐'}
              />
              <Kpi
                label="平均延迟"
                value={`${formatNumber(realtime?.avg_latency ?? 0, 1)} ms`}
                foot={`P50 ${formatNumber(realtime?.p50_latency ?? 0, 0)} ms`}
              />
              <Kpi
                label="P95 延迟"
                value={`${Math.round(realtime?.p95_latency ?? 0)} ms`}
                foot={`P99 ${formatNumber(realtime?.p99_latency ?? 0, 0)} ms`}
              />
            </div>
            {statusEntries.length > 0 || errorEntries.length > 0 ? (
              <div className="flex flex-wrap gap-x-4 gap-y-2">
                {statusEntries.length > 0 ? (
                  <div className="flex flex-wrap items-center gap-1.5 text-xs">
                    <span className="text-subtle">状态码：</span>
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
                    <span className="text-subtle">错误类型：</span>
                    {errorEntries.map(([type, count]) => (
                      <span
                        key={type}
                        className="rounded bg-danger/10 px-1.5 py-0.5 font-mono text-[11px] text-danger"
                      >
                        {type} × {count}
                      </span>
                    ))}
                  </div>
                ) : null}
              </div>
            ) : null}
          </div>
        </Panel>
      ) : null}

      <div className="kpi-grid">
        <Kpi
          label="协议"
          value={<span className="text-lg uppercase">{task.protocol || '—'}</span>}
          foot="请求协议类型"
        />
        <Kpi label="总并发" value={task.total_workers || 0} foot="分发到全部节点的并发之和" />
        <Kpi
          label="持续时间"
          value={
            <span className="text-lg">
              {formatDuration(task.started_at, task.completed_at, task.duration)}
            </span>
          }
          foot="实际运行时长或计划时长"
        />
        <Kpi
          label="创建时间"
          value={<span className="text-sm font-medium">{formatDateTime(task.created_at)}</span>}
          foot="任务进入队列的时间"
        />
        <Kpi
          label="开始时间"
          value={<span className="text-sm font-medium">{formatDateTime(task.started_at)}</span>}
          foot="实际分发执行的时间"
        />
      </div>

      <Panel>
        <PanelHead title="分配的节点" subtitle={`${assigned.length} 个节点`} />
        <div className="p-5">
          {assigned.length === 0 ? (
            <p className="text-sm text-subtle">
              {pending ? '任务尚未启动，启动后这里会显示分发结果' : '该任务没有分配节点'}
            </p>
          ) : (
            <div className="grid grid-cols-[repeat(auto-fill,minmax(220px,1fr))] gap-2">
              {assigned.map(slaveId => {
                const slave = slaves.find(item => item.id === slaveId)
                const realtimeUrl =
                  slave && slave.ip && slave.realtime_port
                    ? `/realtime?slave_id=${encodeURIComponent(slaveId)}&realtime_url=${encodeURIComponent(
                        `http://${slave.ip}:${slave.realtime_port}`,
                      )}`
                    : `/realtime?slave_id=${encodeURIComponent(slaveId)}`

                return (
                  <div
                    key={slaveId}
                    className="flex items-center justify-between gap-2 rounded-control border border-border bg-muted px-2.5 py-2"
                  >
                    <Link className="mono text-xs text-foreground" to={`/slaves/${slaveId}`}>
                      {slaveId}
                    </Link>
                    <a className="text-xs" href={realtimeUrl} target="_blank" rel="noopener">
                      实时报告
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
          title="执行视图"
          subtitle="积木节点按实时/终态状态着色，点击节点查看每步请求数、成功率、耗时与错误明细"
        />
        <div className="p-4">
          <FlowExecutionView
            configText={decodedConfig}
            realtime={realtime}
            taskState={task.state}
          />
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title="任务配置"
          subtitle="创建任务时提交的原始配置"
          actions={
            <button type="button" className="btn btn-xs" onClick={() => void copyConfig()}>
              复制配置
            </button>
          }
        />
        <pre className="config-block">{decodedConfig}</pre>
      </Panel>
    </>
  )
}
