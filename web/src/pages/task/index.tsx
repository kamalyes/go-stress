import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconPlus, IconRefresh } from '@tabler/icons-react'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText, TASK_STATE, type Task, type TaskState } from '@/lib/api'
import { formatDateTime, shortId, truncate } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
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

const FILTERS: Array<{ value: Filter; labelKey: string }> = [
  { value: 'all', labelKey: 'task.filter.all' },
  { value: TASK_STATE.PENDING, labelKey: 'task.filter.pending' },
  { value: TASK_STATE.RUNNING, labelKey: 'task.filter.running' },
  { value: TASK_STATE.COMPLETED, labelKey: 'task.filter.completed' },
  { value: TASK_STATE.FAILED, labelKey: 'task.filter.failed' },
  { value: TASK_STATE.STOPPED, labelKey: 'task.filter.stopped' },
]

/** 任务模块入口：规模概览 + 可筛选的任务表格 */
export function TaskListPage() {
  const { t } = useI18n()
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
      toast.success(t('task.toast.started', { id: taskId }))
      invalidate()
    },
    onError: error => toast.error(t('task.toast.startFailed', { error: errorText(error) })),
  })

  const stopMutation = useMutation({
    mutationFn: (taskId: string) => api.stopTask(taskId),
    onSuccess: () => {
      toast.success(t('task.toast.stopped'))
      invalidate()
    },
    onError: error => toast.error(t('task.toast.stopFailed', { error: errorText(error) })),
  })

  const retryMutation = useMutation({
    mutationFn: (taskId: string) => api.retryTask(taskId),
    onSuccess: data => {
      toast.success(t('task.toast.retryCreated', { id: data.new_task_id ?? '' }))
      invalidate()
    },
    onError: error => toast.error(t('task.toast.retryFailed', { error: errorText(error) })),
  })

  const handleStart = async (task: Task) => {
    const ok = await confirm({
      title: t('task.confirm.start.title'),
      message: (
        <>
          {t('task.confirm.start.messagePrefix')} <strong>{task.id}</strong> {t('task.confirm.start.messageSuffix')}
        </>
      ),
      confirmText: t('task.action.start'),
    })
    if (ok) startMutation.mutate(task.id)
  }

  const handleStop = async (task: Task) => {
    const ok = await confirm({
      title: t('task.confirm.stop.title'),
      message: t('task.confirm.stop.message'),
      confirmText: t('task.action.stop'),
      danger: true,
    })
    if (ok) stopMutation.mutate(task.id)
  }

  const handleRetry = async (task: Task) => {
    const ok = await confirm({
      title: t('task.confirm.retry.title'),
      message: t('task.confirm.retry.message'),
      confirmText: t('task.confirm.retry.confirm'),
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
      const verb =
        action === 'start'
          ? t('task.action.start')
          : action === 'stop'
            ? t('task.action.stop')
            : t('task.action.retry')
      toast.success(t('task.toast.batchSubmitted', { verb, count: targets.length }))
      setSelected([])
      await tasksQuery.refetch()
    },
    onError: error => toast.error(t('task.toast.batchFailed', { error: errorText(error) })),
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
      toast.info(t('task.toast.batchNoMatch'))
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
  const emptyTitle = tasks.length === 0 ? t('task.empty.title') : keyword ? t('task.empty.noMatch', { keyword }) : t('task.empty.filteredTitle')
  const filterOptions = FILTERS.map(item => ({ value: item.value, label: t(item.labelKey) }))

  return (
    <>
      <div className="kpi-grid">
        <Kpi label={t('task.kpi.total')} value={tasks.length} foot={t('task.kpi.totalFoot')} />
        <Kpi label={t('task.kpi.running')} value={running} tone="info" foot={t('task.kpi.runningFoot')} />
        <Kpi label={t('task.kpi.pending')} value={pending} foot={t('task.kpi.pendingFoot')} />
        <Kpi
          label={t('task.kpi.done')}
          value={done}
          tone="good"
          foot={failed > 0 ? t('task.kpi.doneFootFailed', { count: failed }) : t('task.kpi.doneFoot')}
        />
      </div>

      <Panel>
        <PanelHead
          title={t('task.list.title')}
          subtitle={t('task.list.subtitle', { total: tasks.length, visible: filtered.length })}
          actions={
            <>
              <SearchInput value={keyword} onChange={setKeyword} placeholder={t('task.list.searchPlaceholder')} />
              <Segmented options={filterOptions} value={filter} onChange={setFilter} />
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                title={t('shell.refresh')}
                onClick={() => void tasksQuery.refetch()}
              >
                <IconRefresh size={15} stroke={1.8} />
              </button>
              <button type="button" className="btn btn-sm btn-primary" onClick={() => navigate('/plans/new')}>
                <IconPlus size={14} stroke={1.9} />
                {t('task.action.create')}
              </button>
            </>
          }
        />

        {selected.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2 border-b border-border bg-muted px-5 py-2 text-xs">
            <span className="font-medium">{t('task.batch.selected', { count: selected.length })}</span>
            <button
              type="button"
              className="btn btn-xs"
              disabled={batch.isPending}
              onClick={() => runBatch('start')}
            >
              {t('task.batch.start')}
            </button>
            <button
              type="button"
              className="btn btn-xs btn-danger"
              disabled={batch.isPending}
              onClick={() => runBatch('stop')}
            >
              {t('task.batch.stop')}
            </button>
            <button
              type="button"
              className="btn btn-xs"
              disabled={batch.isPending}
              onClick={() => runBatch('retry')}
            >
              {t('task.batch.retry')}
            </button>
            <button
              type="button"
              className="btn btn-xs btn-ghost ml-auto"
              onClick={() => setSelected([])}
            >
              {t('task.batch.clear')}
            </button>
          </div>
        ) : null}

        {tasksQuery.isPending ? (
          <TableSkeleton />
        ) : tasksQuery.isError ? (
          <EmptyState
            icon="!"
            title={t('task.load.failed')}
            hint={errorText(tasksQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void tasksQuery.refetch()}>
                {t('run.reload')}
              </button>
            }
          />
        ) : filtered.length === 0 ? (
          <EmptyState
            icon="▤"
            title={emptyTitle}
            hint={
              tasks.length === 0
                ? t('task.empty.hintCreate')
                : t('task.empty.hintFiltered')
            }
            action={
              tasks.length === 0 ? (
                <button type="button" className="btn btn-sm btn-primary" onClick={() => navigate('/plans/new')}>
                  {t('task.action.create')}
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
                      aria-label={t('task.list.selectAllAria')}
                      checked={filtered.length > 0 && filtered.every(task => selected.includes(task.id))}
                      onChange={event =>
                        setSelected(event.target.checked ? filtered.map(task => task.id) : [])
                      }
                    />
                  </th>
                  <th>{t('task.col.id')}</th>
                  <th>{t('run.col.state')}</th>
                  <th>{t('run.col.protocol')}</th>
                  <th className="cell-num">{t('run.col.concurrency')}</th>
                  <th className="cell-num">{t('task.col.nodes')}</th>
                  <th>{t('run.col.target')}</th>
                  <th>{t('task.col.createdAt')}</th>
                  <th className="cell-actions">{t('task.col.actions')}</th>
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
                        aria-label={t('task.list.selectRowAria', { id: task.id })}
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
                            {t('task.action.start')}
                          </button>
                        ) : null}
                        {task.state === TASK_STATE.RUNNING ? (
                          <button
                            type="button"
                            className="btn btn-xs btn-danger"
                            disabled={busyTaskId === task.id}
                            onClick={() => void handleStop(task)}
                          >
                            {t('task.action.stop')}
                          </button>
                        ) : null}
                        {TERMINAL_TASK_STATES.includes(task.state ?? TASK_STATE.UNSPECIFIED) ? (
                          <button
                            type="button"
                            className="btn btn-xs"
                            disabled={busyTaskId === task.id}
                            onClick={() => void handleRetry(task)}
                          >
                            {t('task.action.retry')}
                          </button>
                        ) : null}
                        <button
                          type="button"
                          className="btn btn-xs"
                          onClick={() => navigate(`/tasks/${task.id}`)}
                        >
                          {t('task.action.detail')}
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
