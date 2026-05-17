import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconPlus, IconRefresh } from '@tabler/icons-react'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText, TASK_STATE, type Task, type TaskState } from '@/lib/api'
import { formatDateTime, shortId, truncate } from '@/lib/format'
import { taskStateLabel, taskStateTone, TERMINAL_TASK_STATES } from '@/lib/labels'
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

type Filter = 'all' | TaskState

const FILTERS: Array<{ value: Filter; label: string }> = [
  { value: 'all', label: '全部' },
  { value: TASK_STATE.PENDING, label: '待执行' },
  { value: TASK_STATE.RUNNING, label: '运行中' },
  { value: TASK_STATE.COMPLETED, label: '已完成' },
  { value: TASK_STATE.FAILED, label: '失败' },
  { value: TASK_STATE.STOPPED, label: '已停止' },
]

/** 任务模块入口：规模概览 + 可筛选的任务表格 */
export function TaskListPage() {
  const { enabled, interval } = useRefresh()
  // 任务状态走实时通道，断流时回退轮询
  const { frame, status } = useConsoleStream({ enabled })
  const pushLive = status === 'open'
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const navigate = useNavigate()

  const [filter, setFilter] = useState<Filter>('all')
  const [keyword, setKeyword] = useState('')
  const [selected, setSelected] = useState<string[]>([])

  const tasksQuery = useQuery({
    queryKey: ['tasks'],
    queryFn: api.listTasks,
    refetchInterval: enabled && !pushLive ? interval : false,
  })

  const tasks = useMemo(() => frame?.tasks ?? tasksQuery.data?.tasks ?? [], [frame, tasksQuery.data])

  const filtered = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    return tasks.filter(task => {
      if (filter !== 'all' && task.state !== filter) return false
      if (!query) return true
      return [task.id, task.protocol, task.target]
        .filter(Boolean)
        .some(value => String(value).toLowerCase().includes(query))
    })
  }, [tasks, filter, keyword])

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['tasks'] })
    void queryClient.invalidateQueries({ queryKey: ['runs'] })
  }

  const startMutation = useMutation({
    mutationFn: (taskId: string) => api.startTask(taskId),
    onSuccess: (_data, taskId) => {
      toast.success(`任务 ${taskId} 已启动`)
      invalidate()
    },
    onError: error => toast.error(`启动失败：${errorText(error)}`),
  })

  const stopMutation = useMutation({
    mutationFn: (taskId: string) => api.stopTask(taskId),
    onSuccess: () => {
      toast.success('任务已停止')
      invalidate()
    },
    onError: error => toast.error(`停止失败：${errorText(error)}`),
  })

  const retryMutation = useMutation({
    mutationFn: (taskId: string) => api.retryTask(taskId),
    onSuccess: data => {
      toast.success(`已创建重试任务：${data.new_task_id}`)
      invalidate()
    },
    onError: error => toast.error(`重试失败：${errorText(error)}`),
  })

  const handleStart = async (task: Task) => {
    const ok = await confirm({
      title: '启动任务',
      message: (
        <>
          任务 <strong>{task.id}</strong> 将立即分发到可选节点并开始执行
        </>
      ),
      confirmText: '启动',
    })
    if (ok) startMutation.mutate(task.id)
  }

  const handleStop = async (task: Task) => {
    const ok = await confirm({
      title: '停止任务',
      message: '将通知所有执行该任务的节点停止压测，已采集的数据会保留',
      confirmText: '停止',
      danger: true,
    })
    if (ok) stopMutation.mutate(task.id)
  }

  const handleRetry = async (task: Task) => {
    const ok = await confirm({
      title: '重试任务',
      message: '将按原配置创建一个新的待执行任务',
      confirmText: '创建副本',
    })
    if (ok) retryMutation.mutate(task.id)
  }

  const selectedTasks = filtered.filter(task => selected.includes(task.id))

  // 批量动作没有专门接口：按顺序逐个提交，遇到错误停下并给出原因
  const batch = useMutation({
    mutationFn: async (input: { tasks: Task[]; action: 'start' | 'stop' | 'retry' }) => {
      for (const task of input.tasks) {
        if (input.action === 'start') await api.startTask(task.id)
        else if (input.action === 'stop') await api.stopTask(task.id)
        else await api.retryTask(task.id)
      }
      return input
    },
    onSuccess: async ({ tasks: targets, action }) => {
      const verb = action === 'start' ? '启动' : action === 'stop' ? '停止' : '重试'
      toast.success(`已提交${verb}：${targets.length} 个任务`)
      setSelected([])
      await tasksQuery.refetch()
    },
    onError: error => toast.error(`批量操作失败：${errorText(error)}`),
  })

  /** 批量动作只作用在状态匹配的任务上，其余跳过并提示 */
  const runBatch = (action: 'start' | 'stop' | 'retry') => {
    const targets = selectedTasks.filter(task =>
      action === 'start'
        ? task.state === TASK_STATE.PENDING
        : action === 'stop'
          ? task.state === TASK_STATE.RUNNING
          : TERMINAL_TASK_STATES.includes(task.state ?? TASK_STATE.UNSPECIFIED),
    )
    if (targets.length === 0) {
      toast.info('所选任务里没有符合该操作的状态')
      return
    }
    batch.mutate({ tasks: targets, action })
  }

  const busyTaskId =
    (startMutation.isPending && startMutation.variables) ||
    (stopMutation.isPending && stopMutation.variables) ||
    (retryMutation.isPending && retryMutation.variables) ||
    null

  const running = tasks.filter(task => task.state === TASK_STATE.RUNNING).length
  const pending = tasks.filter(task => task.state === TASK_STATE.PENDING).length
  const failed = tasks.filter(task => task.state === TASK_STATE.FAILED).length
  const done = tasks.filter(task => TERMINAL_TASK_STATES.includes(task.state ?? TASK_STATE.UNSPECIFIED)).length
  const emptyTitle = tasks.length === 0 ? '暂无任务' : keyword ? `没有匹配「${keyword}」的任务` : '该状态下暂无任务'

  return (
    <>
      <div className="kpi-grid">
        <Kpi label="任务总数" value={tasks.length} foot="含待执行与已结束" />
        <Kpi label="运行中" value={running} tone="info" foot="正在分发或执行" />
        <Kpi label="待执行" value={pending} foot="创建后等待启动" />
        <Kpi
          label="已结束"
          value={done}
          tone="good"
          foot={failed > 0 ? `其中失败 ${failed} 个` : '完成 / 失败 / 停止'}
        />
      </div>

      <Panel>
        <PanelHead
          title="任务列表"
          subtitle={`共 ${tasks.length} 个 · 当前显示 ${filtered.length} 个`}
          actions={
            <>
              <SearchInput value={keyword} onChange={setKeyword} placeholder="搜索任务 ID / 协议 / 目标" />
              <Segmented options={FILTERS} value={filter} onChange={setFilter} />
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                title="刷新"
                onClick={() => void tasksQuery.refetch()}
              >
                <IconRefresh size={15} stroke={1.8} />
              </button>
              <button type="button" className="btn btn-sm btn-primary" onClick={() => navigate('/plans/new')}>
                <IconPlus size={14} stroke={1.9} />
                新建任务
              </button>
            </>
          }
        />

        {selected.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2 border-b border-border bg-muted px-5 py-2 text-xs">
            <span className="font-medium">已选 {selected.length} 个</span>
            <button
              type="button"
              className="btn btn-xs"
              disabled={batch.isPending}
              onClick={() => runBatch('start')}
            >
              批量启动
            </button>
            <button
              type="button"
              className="btn btn-xs btn-danger"
              disabled={batch.isPending}
              onClick={() => runBatch('stop')}
            >
              批量停止
            </button>
            <button
              type="button"
              className="btn btn-xs"
              disabled={batch.isPending}
              onClick={() => runBatch('retry')}
            >
              批量重试
            </button>
            <button
              type="button"
              className="btn btn-xs btn-ghost ml-auto"
              onClick={() => setSelected([])}
            >
              取消选择
            </button>
          </div>
        ) : null}

        {tasksQuery.isPending ? (
          <TableSkeleton />
        ) : tasksQuery.isError ? (
          <EmptyState
            icon="!"
            title="加载任务列表失败"
            hint={errorText(tasksQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void tasksQuery.refetch()}>
                重新加载
              </button>
            }
          />
        ) : filtered.length === 0 ? (
          <EmptyState
            icon="▤"
            title={emptyTitle}
            hint={
              tasks.length === 0
                ? '从「压测计划」新建一份压测，提交后任务会先进入待执行队列'
                : '调整筛选条件或清空搜索词后重试'
            }
            action={
              tasks.length === 0 ? (
                <button type="button" className="btn btn-sm btn-primary" onClick={() => navigate('/plans/new')}>
                  新建任务
                </button>
              ) : undefined
            }
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th className="w-9">
                    <input
                      type="checkbox"
                      aria-label="全选当前列表"
                      checked={filtered.length > 0 && filtered.every(task => selected.includes(task.id))}
                      onChange={event =>
                        setSelected(event.target.checked ? filtered.map(task => task.id) : [])
                      }
                    />
                  </th>
                  <th>任务 ID</th>
                  <th>状态</th>
                  <th>协议</th>
                  <th className="cell-num">并发</th>
                  <th className="cell-num">节点</th>
                  <th>目标</th>
                  <th>创建时间</th>
                  <th className="cell-actions">操作</th>
                </tr>
              </thead>
              <tbody>
                {filtered.map(task => (
                  <tr
                    key={task.id}
                    className="is-clickable"
                    onClick={() => navigate(`/tasks/${task.id}`)}
                  >
                    <td onClick={event => event.stopPropagation()}>
                      <input
                        type="checkbox"
                        aria-label={`选择 ${task.id}`}
                        checked={selected.includes(task.id)}
                        onChange={() =>
                          setSelected(previous =>
                            previous.includes(task.id)
                              ? previous.filter(id => id !== task.id)
                              : [...previous, task.id],
                          )
                        }
                      />
                    </td>
                    <td className="cell-id" title={task.id}>
                      {shortId(task.id)}
                    </td>
                    <td>
                      <StatusBadge tone={taskStateTone(task.state)}>{taskStateLabel(task.state)}</StatusBadge>
                    </td>
                    <td>{task.protocol || '—'}</td>
                    <td className="cell-num">{task.total_workers || 0}</td>
                    <td className="cell-num">{task.assigned_slaves?.length ?? 0}</td>
                    <td className="cell-muted" title={task.target}>
                      {truncate(task.target, 42) || '—'}
                    </td>
                    <td className="cell-muted">{formatDateTime(task.created_at)}</td>
                    <td className="cell-actions" onClick={event => event.stopPropagation()}>
                      <div className="cell-actions-inner">
                        {task.state === TASK_STATE.PENDING ? (
                          <button
                            type="button"
                            className="btn btn-xs btn-primary"
                            disabled={busyTaskId === task.id}
                            onClick={() => void handleStart(task)}
                          >
                            启动
                          </button>
                        ) : null}
                        {task.state === TASK_STATE.RUNNING ? (
                          <button
                            type="button"
                            className="btn btn-xs btn-danger"
                            disabled={busyTaskId === task.id}
                            onClick={() => void handleStop(task)}
                          >
                            停止
                          </button>
                        ) : null}
                        {TERMINAL_TASK_STATES.includes(task.state ?? TASK_STATE.UNSPECIFIED) ? (
                          <button
                            type="button"
                            className="btn btn-xs"
                            disabled={busyTaskId === task.id}
                            onClick={() => void handleRetry(task)}
                          >
                            重试
                          </button>
                        ) : null}
                        <button
                          type="button"
                          className="btn btn-xs"
                          onClick={() => navigate(`/tasks/${task.id}`)}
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
    </>
  )
}
