import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router'
import clsx from 'clsx'
import { api, errorText, TASK_STATE, type TaskState } from '@/lib/api'
import { formatDateTime, formatNumber } from '@/lib/format'
import { taskStateLabel, taskStateTone } from '@/lib/labels'
import { useRefresh } from '@/lib/refresh'
import { useConsoleStream } from '@/lib/stream'
import { EmptyState, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'

/** 压测记录模块：终态摘要与报告入口 */
export function RunsPage() {
  const { enabled, interval } = useRefresh()
  // 压测记录随任务终态变化，走实时通道；断流时回退轮询
  const { frame, status } = useConsoleStream({ enabled })
  const pushLive = status === 'open'
  const navigate = useNavigate()
  const [stateFilter, setStateFilter] = useState<'ALL' | TaskState>('ALL')

  const runsQuery = useQuery({
    queryKey: ['runs'],
    queryFn: api.listRuns,
    refetchInterval: enabled && !pushLive ? interval : false,
  })

  const runs = useMemo(() => {
    const list = frame?.runs ?? runsQuery.data?.runs ?? []
    return list.slice().sort((left, right) => {
      return new Date(right.created_at || 0).getTime() - new Date(left.created_at || 0).getTime()
    })
  }, [frame, runsQuery.data])

  // 只列出记录里实际出现过的终态，按常见程度排序
  const states = useMemo<Array<'ALL' | TaskState>>(() => {
    const present = new Set(
      runs.map(run => run.state).filter((state): state is TaskState => Boolean(state)),
    )
    const preferred: TaskState[] = [TASK_STATE.COMPLETED, TASK_STATE.FAILED, TASK_STATE.STOPPED]
    const ordered: TaskState[] = [
      ...preferred.filter(state => present.has(state)),
      ...Array.from(present).filter(state => !preferred.includes(state)),
    ]
    if (stateFilter !== 'ALL' && !ordered.includes(stateFilter)) ordered.push(stateFilter)
    return ordered
  }, [runs, stateFilter])

  const visibleRuns = useMemo(
    () => (stateFilter === 'ALL' ? runs : runs.filter(run => run.state === stateFilter)),
    [runs, stateFilter],
  )
  const filters: Array<'ALL' | TaskState> = ['ALL', ...states]

  return (
    <Panel>
      <PanelHead
        title="压测记录"
        subtitle={
          runs.length === 0
            ? '任务结束或生成报告后出现在这里'
            : visibleRuns.length === runs.length
              ? `共 ${runs.length} 次运行`
              : `显示 ${visibleRuns.length} / 共 ${runs.length} 次运行`
        }
        actions={
          states.length > 1 ? (
            <div
              className="flex items-center gap-0.5 rounded-lg border border-border bg-muted/50 p-0.5"
              role="group"
              aria-label="按执行状态筛选"
            >
              {filters.map(state => (
                <button
                  key={state}
                  type="button"
                  className={clsx(
                    'rounded-md px-2 py-1 text-[11.5px] font-medium transition-colors',
                    stateFilter === state
                      ? 'bg-card text-foreground shadow-sm'
                      : 'text-muted-fg hover:text-foreground',
                  )}
                  onClick={() => setStateFilter(state)}
                >
                  {state === 'ALL' ? '全部' : taskStateLabel(state)}
                </button>
              ))}
            </div>
          ) : null
        }
      />

      {runsQuery.isPending ? (
        <TableSkeleton rows={3} />
      ) : runsQuery.isError ? (
        <EmptyState
          icon="!"
          title="加载压测记录失败"
          hint={errorText(runsQuery.error)}
          action={
            <button type="button" className="btn btn-sm" onClick={() => void runsQuery.refetch()}>
              重新加载
            </button>
          }
        />
      ) : runs.length === 0 ? (
        <EmptyState
          icon="◷"
          title="暂无压测记录"
          hint="完成一次压测并生成报告后，这里会列出每次运行的 QPS、成功率、P95 与报告入口"
          action={
            <button type="button" className="btn btn-sm btn-primary" onClick={() => navigate('/plans/new')}>
              新建压测
            </button>
          }
        />
      ) : visibleRuns.length === 0 ? (
        <EmptyState
          icon="◷"
          title="当前状态下没有记录"
          hint="切换其它状态，或清空筛选查看全部运行"
          action={
            <button type="button" className="btn btn-sm" onClick={() => setStateFilter('ALL')}>
              查看全部
            </button>
          }
        />
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th>运行</th>
                <th>状态</th>
                <th>协议</th>
                <th>目标</th>
                <th className="cell-num">并发</th>
                <th className="cell-num">QPS</th>
                <th className="cell-num">成功率</th>
                <th className="cell-num">P95</th>
                <th>门禁</th>
                <th>生成时间</th>
                <th className="cell-actions">报告</th>
              </tr>
            </thead>
            <tbody>
              {visibleRuns.map(run => {
                const summary = run.summary
                return (
                  <tr
                    key={run.task_id}
                    className="is-clickable"
                    onClick={() => navigate(`/tasks/${run.task_id}`)}
                  >
                    <td className="cell-id" onClick={event => event.stopPropagation()}>
                      <Link to={`/tasks/${run.task_id}`}>{run.task_id}</Link>
                    </td>
                    <td>
                      <StatusBadge tone={taskStateTone(run.state)}>{taskStateLabel(run.state)}</StatusBadge>
                    </td>
                    <td>{run.protocol || '—'}</td>
                    <td className="cell-muted" title={run.target}>
                      {run.target || '—'}
                    </td>
                    <td className="cell-num">{run.concurrency || 0}</td>
                    <td className="cell-num">{summary ? formatNumber(summary.qps, 1) : '—'}</td>
                    <td className="cell-num">{summary ? `${formatNumber(summary.success_rate, 2)}%` : '—'}</td>
                    <td className="cell-num">{summary ? `${formatNumber(summary.p95_ms, 1)} ms` : '—'}</td>
                    <td>
                      {summary ? (
                        <StatusBadge tone={summary.passed ? 'good' : 'bad'}>
                          {summary.passed ? '达标' : '未达标'}
                        </StatusBadge>
                      ) : (
                        <span className="cell-muted">—</span>
                      )}
                    </td>
                    <td className="cell-muted">{formatDateTime(run.generated_at || run.completed_at)}</td>
                    <td className="cell-actions" onClick={event => event.stopPropagation()}>
                      {run.report_url ? (
                        <a className="btn btn-xs" href={run.report_url} target="_blank" rel="noopener">
                          报告
                        </a>
                      ) : (
                        <span className="cell-muted">—</span>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  )
}
