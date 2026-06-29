/**
 * 用例执行历史：按用例过滤的运行记录
 *
 * 对齐 MeterSphere v3 CASE 预览里的「执行历史」：每条记录给出状态、结果摘要与报告入口，
 * 失败时可以直接顺着报告定位是哪一步出的问题
 */
import { useQuery } from '@tanstack/react-query'
import { IconClock, IconExternalLink } from '@tabler/icons-react'
import { api, errorText } from '@/lib/api'
import { formatDateTime, formatNumber } from '@/lib/format'
import { EmptyState, TableSkeleton } from '@/components/ui'
import { TrendChart } from '@/components/trend-chart'
import { useI18n } from '@/lib/i18n'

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
  const { t } = useI18n()
  const query = useQuery({
    queryKey: ['case-runs', caseId],
    queryFn: () => api.caseRuns(caseId),
  })

  if (query.isPending) return <TableSkeleton rows={3} />
  if (query.isError) {
    return (
      <EmptyState
        icon="!"
        title={t('cases.runs.loadFailed')}
        hint={errorText(query.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void query.refetch()}>
            {t('cases.common.retry')}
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
        title={t('cases.runs.emptyTitle')}
        hint={t('cases.runs.emptyHint')}
      />
    )
  }

  // 有结果的运行按时间先后连成 P95 趋势；退化判断由服务端按同配置算好，这里只展示
  const trend = runs
    .filter(run => run.summary && run.summary.total_requests > 0)
    .map(run => ({ t: Date.parse(run.started_at || run.created_at) / 1000, value: run.summary!.p95_ms }))
    .filter(p => Number.isFinite(p.t))
    .sort((a, b) => a.t - b.t)

  return (
    <div className="flex flex-col gap-2">
      <p className="flex items-center gap-1.5 text-xs text-subtle">
        <IconClock size={13} stroke={1.7} /> {t('cases.runs.summary', { count: runs.length })}
      </p>
      {trend.length >= 2 && (
        <div className="rounded-md border border-border p-2">
          <p className="mb-1 text-[11px] text-subtle">{t('cases.runs.trendTitle')}</p>
          <TrendChart points={trend} height={90} />
        </div>
      )}
      <div className="overflow-x-auto">
        <table className="gs-table">
          <thead>
            <tr>
              <th>{t('cases.runs.col.task')}</th>
              <th>{t('cases.runs.col.state')}</th>
              <th className="cell-num">{t('cases.runs.col.requests')}</th>
              <th className="cell-num">{t('cases.runs.col.successRate')}</th>
              <th className="cell-num">P95</th>
              <th title={t('cases.runs.col.versusHint')}>{t('cases.runs.col.versus')}</th>
              <th>{t('cases.runs.col.startedAt')}</th>
              <th className="cell-actions">{t('cases.runs.col.report')}</th>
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
                <td className="cell-num">{run.summary ? formatNumber(run.summary.total_requests) : '—'}</td>
                <td className="cell-num">
                  {run.summary ? `${formatNumber(run.summary.success_rate, 2)}%` : '—'}
                </td>
                <td className="cell-num">
                  {run.summary ? `${run.summary.p95_ms.toFixed(0)} ms` : '—'}
                </td>
                <td>
                  {run.regressions && run.regressions.length > 0 ? (
                    <span className="flex flex-wrap gap-1">
                      {run.regressions.map(metric => (
                        <span key={metric} className="badge badge-bad">
                          {t(`cases.runs.regression.${metric}`)}
                        </span>
                      ))}
                    </span>
                  ) : (
                    <span className="text-[11px] text-subtle">—</span>
                  )}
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
                      title={t('cases.runs.openReport')}
                    >
                      <IconExternalLink size={13} stroke={1.8} />
                    </a>
                  ) : (
                    <span className="text-[11px] text-subtle">{t('cases.runs.notGenerated')}</span>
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
