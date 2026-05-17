/**
 * 用例执行历史：按用例过滤的运行记录
 *
 * 对齐 MeterSphere v3 CASE 预览里的「执行历史」：每条记录给出状态、结果摘要与报告入口，
 * 失败时可以直接顺着报告定位是哪一步出的问题
 */
import { useQuery } from '@tanstack/react-query'
import { IconClock, IconExternalLink } from '@tabler/icons-react'
import { api, errorText } from '@/lib/api'
import { formatDateTime } from '@/lib/format'
import { EmptyState, TableSkeleton } from '@/components/ui'

/** 任务状态配色：完成/失败一眼区分，运行中继续用提示色 */
function stateClass(state: string): string {
  switch (state.toUpperCase()) {
    case 'COMPLETED':
    case 'SUCCESS':
      return 'badge badge-good'
    case 'FAILED':
    case 'ERROR':
      return 'badge badge-bad'
    case 'RUNNING':
    case 'PENDING':
      return 'badge badge-info'
    default:
      return 'badge badge-muted'
  }
}

export function CaseRuns({ caseId }: { caseId: string }) {
  const query = useQuery({
    queryKey: ['case-runs', caseId],
    queryFn: () => api.caseRuns(caseId),
  })

  if (query.isPending) return <TableSkeleton rows={3} />
  if (query.isError) {
    return (
      <EmptyState
        icon="!"
        title="加载执行历史失败"
        hint={errorText(query.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void query.refetch()}>
            重试
          </button>
        }
      />
    )
  }

  const runs = query.data?.runs ?? []
  if (runs.length === 0) {
    return (
      <EmptyState
        icon="◷"
        title="还没有执行记录"
        hint="从用例发起试跑（或计划里引用它）之后，这里会按时间倒序列出每一轮结果"
      />
    )
  }

  return (
    <div className="flex flex-col gap-2">
      <p className="flex items-center gap-1.5 text-xs text-subtle">
        <IconClock size={13} stroke={1.7} /> 执行历史（{runs.length}） · 最近 50 条，按开始时间倒序
      </p>
      <div className="overflow-x-auto">
        <table className="gs-table">
          <thead>
            <tr>
              <th>任务</th>
              <th>状态</th>
              <th className="cell-num">请求数</th>
              <th className="cell-num">成功率</th>
              <th className="cell-num">P95</th>
              <th>开始时间</th>
              <th className="cell-actions">报告</th>
            </tr>
          </thead>
          <tbody>
            {runs.map(run => (
              <tr key={run.task_id}>
                <td className="font-mono text-[11px]" title={run.task_id}>
                  {run.task_id.slice(0, 12)}
                </td>
                <td>
                  <span className={stateClass(run.state)}>{run.state}</span>
                </td>
                <td className="cell-num">{run.summary?.total_requests ?? '—'}</td>
                <td className="cell-num">
                  {run.summary ? `${(run.summary.success_rate * 100).toFixed(1)}%` : '—'}
                </td>
                <td className="cell-num">
                  {run.summary ? `${run.summary.p95_ms.toFixed(0)} ms` : '—'}
                </td>
                <td className="text-[11px] text-muted-fg">
                  {formatDateTime(run.started_at || run.created_at)}
                </td>
                <td className="cell-actions">
                  {run.report_url ? (
                    <a
                      className="btn btn-xs btn-ghost"
                      href={run.report_url}
                      target="_blank"
                      rel="noreferrer"
                      title="打开报告"
                    >
                      <IconExternalLink size={13} stroke={1.8} />
                    </a>
                  ) : (
                    <span className="text-[11px] text-subtle">未生成</span>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
