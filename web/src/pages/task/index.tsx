import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText, TASK_STATE, type Task } from '@/lib/api'
import { formatDateTime, shortId, truncate } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import { taskStateLabel, taskStateTone } from '@/lib/labels'
import { canSchedule } from '@/lib/scheduling'
import { useRefresh } from '@/lib/refresh'
import type { ConsoleStreamFrame } from '@/lib/stream'
import { useConfirm } from '@/components/confirm'
import { Panel, PanelHead, StatusBadge } from '@/components/ui'

/**
 * 进行中的压测：待启动与运行中的任务，嵌在压测记录页顶部
 *
 * 结束后的任务进入下方记录表，这里不再重复列出；没有进行中的任务时整块不显示
 */
export function ActiveTasksPanel({ frame, pushLive }: { frame: ConsoleStreamFrame | null; pushLive: boolean }) {
  const { t } = useI18n()
  const { enabled, interval } = useRefresh()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const navigate = useNavigate()
  const [selected, setSelected] = useState<string[]>([])

  const tasksQuery = useQuery({
    queryKey: ['tasks'],
    queryFn: api.listTasks,
    refetchInterval: enabled && !pushLive ? interval : false,
  })

  const tasks = useMemo(
    () =>
      (frame?.tasks ?? tasksQuery.data?.tasks ?? []).filter(
        task => task.state === TASK_STATE.PENDING || task.state === TASK_STATE.RUNNING,
      ),
    [frame, tasksQuery.data],
  )

  const hasPending = tasks.some(task => task.state === TASK_STATE.PENDING)
  const slavesQuery = useQuery({
    queryKey: ['slaves'],
    queryFn: api.listSlaves,
    enabled: hasPending && !frame?.slaves,
    refetchInterval: interval,
  })
  const canStart = (frame?.slaves ?? slavesQuery.data?.slaves ?? []).some(canSchedule)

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

  const selectedTasks = tasks.filter(task => selected.includes(task.id))

  // 批量动作没有专门接口：按顺序逐个提交，遇到错误停下并给出原因
  const batch = useMutation({
    mutationFn: async (input: { tasks: Task[]; action: 'start' | 'stop' }) => {
      for (const task of input.tasks) {
        if (input.action === 'start') await api.startTask(task.id)
        else await api.stopTask(task.id)
      }
      return input
    },
    onSuccess: ({ tasks: targets, action }) => {
      const verb = action === 'start' ? t('task.action.start') : t('task.action.stop')
      toast.success(t('task.toast.batchSubmitted', { verb, count: targets.length }))
      setSelected([])
      invalidate()
    },
    onError: error => toast.error(t('task.toast.batchFailed', { error: errorText(error) })),
  })

  const runBatch = (action: 'start' | 'stop') => {
    const want = action === 'start' ? TASK_STATE.PENDING : TASK_STATE.RUNNING
    const targets = selectedTasks.filter(task => task.state === want)
    if (targets.length === 0) {
      toast.info(t('task.toast.batchNoMatch'))
      return
    }
    batch.mutate({ tasks: targets, action })
  }

  const busyTaskId =
    (startMutation.isPending && startMutation.variables) || (stopMutation.isPending && stopMutation.variables) || null

  if (tasks.length === 0) return null

  return (
    <Panel>
      <PanelHead
        title={t('task.active.title')}
        subtitle={t('task.active.subtitle', {
          running: tasks.filter(task => task.state === TASK_STATE.RUNNING).length,
          pending: tasks.filter(task => task.state === TASK_STATE.PENDING).length,
        })}
      />
        {hasPending && !canStart ? (
          <div className="flex flex-wrap gap-2 border-b border-border px-5 py-2 text-xs text-muted-fg" role="status">
            {slavesQuery.isPending ? t('quickStart.summary.checkingNodes') : t(slavesQuery.isError ? 'quickStart.summary.nodeError' : 'task.detail.selectSlaves.empty')}
            <Link className="text-primary underline" to="/nodes">{t('quickStart.banner.goNodes')}</Link>
          </div>
        ) : null}
        {selectedTasks.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2 border-b border-border bg-muted px-5 py-2 text-xs">
            <span className="font-medium">{t('task.batch.selected', { count: selectedTasks.length })}</span>
            <button
              type="button"
              className="btn btn-xs"
              disabled={batch.isPending || !canStart || !selectedTasks.some(task => task.state === TASK_STATE.PENDING)}
              onClick={() => runBatch('start')}
            >
              {t('task.batch.start')}
            </button>
            <button
              type="button"
              className="btn btn-xs btn-danger"
              disabled={batch.isPending || !selectedTasks.some(task => task.state === TASK_STATE.RUNNING)}
              onClick={() => runBatch('stop')}
            >
              {t('task.batch.stop')}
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

        <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th className="w-9">
                    <input
                      type="checkbox"
                      aria-label={t('task.list.selectAllAria')}
                      checked={tasks.length > 0 && tasks.every(task => selected.includes(task.id))}
                      onChange={event =>
                        setSelected(event.target.checked ? tasks.map(task => task.id) : [])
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
                {tasks.map(task => (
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
                            disabled={!canStart || batch.isPending || busyTaskId === task.id}
                            onClick={() => void handleStart(task)}
                          >
                            {t('task.action.start')}
                          </button>
                        ) : null}
                        {task.state === TASK_STATE.RUNNING ? (
                          <button
                            type="button"
                            className="btn btn-xs btn-danger"
                            disabled={batch.isPending || busyTaskId === task.id}
                            onClick={() => void handleStop(task)}
                          >
                            {t('task.action.stop')}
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
    </Panel>
  )
}
