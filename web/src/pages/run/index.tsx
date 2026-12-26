import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router'
import clsx from 'clsx'
import { api, errorText, TASK_STATE, type TaskState } from '@/lib/api'
import { formatDateTime, formatNumber } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import { taskStateLabel, taskStateTone } from '@/lib/labels'
import { useRefresh } from '@/lib/refresh'
import { useConsoleStream } from '@/lib/stream'
import { EmptyState, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'
import { ActiveTasksPanel } from '@/pages/task'
import { ComparePanel } from './compare-panel'

/** 压测记录模块：终态摘要与报告入口 */
type ExportLanguage = 'REPORT_LANGUAGE_ZH_CN' | 'REPORT_LANGUAGE_ZH_TW' | 'REPORT_LANGUAGE_EN'

export function RunsPage() {
  const { enabled, interval } = useRefresh()
  const { t, locale } = useI18n()
  // 报告导出语言与界面语言解耦：初始化跟随界面语言，之后可单独切换
  const [exportLang, setExportLang] = useState<ExportLanguage>(() =>
    locale === 'zh-TW' ? 'REPORT_LANGUAGE_ZH_TW' : locale === 'en' ? 'REPORT_LANGUAGE_EN' : 'REPORT_LANGUAGE_ZH_CN',
  )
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
    // 待启动 / 运行中的任务在上方「进行中」面板，这里只列已结束的记录
    const list = (frame?.runs ?? runsQuery.data?.runs ?? []).filter(
      run => run.state !== TASK_STATE.PENDING && run.state !== TASK_STATE.RUNNING,
    )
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
    <div className="flex flex-col gap-4">
    <ActiveTasksPanel />
    <Panel>
      <PanelHead
        title={t('run.title')}
        subtitle={
          runs.length === 0
            ? t('run.subtitleEmpty')
            : visibleRuns.length === runs.length
              ? t('run.subtitleAll', { count: runs.length })
              : t('run.subtitleFiltered', { visible: visibleRuns.length, total: runs.length })
        }
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <label
              className="flex items-center gap-1 rounded-lg border border-border bg-card px-2 py-1 text-[11.5px]"
              title={t('run.exportLang')}
            >
              <span className="text-muted-fg">{t('run.exportLang')}</span>
              <select
                aria-label={t('run.exportLang')}
                className="bg-transparent text-foreground outline-none"
                value={exportLang}
                onChange={event => setExportLang(event.target.value as ExportLanguage)}
              >
                <option value="REPORT_LANGUAGE_ZH_CN">{t('run.exportLangZhCN')}</option>
                <option value="REPORT_LANGUAGE_ZH_TW">{t('run.exportLangZhTW')}</option>
                <option value="REPORT_LANGUAGE_EN">{t('run.exportLangEn')}</option>
              </select>
            </label>
            {states.length > 1 ? (
              <div
                className="flex items-center gap-0.5 rounded-lg border border-border bg-muted/50 p-0.5"
                role="group"
                aria-label={t('run.filterAria')}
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
                    {state === 'ALL' ? t('run.all') : taskStateLabel(state)}
                  </button>
                ))}
              </div>
            ) : null}
          </div>
        }
      />

      {runsQuery.isPending ? (
        <TableSkeleton rows={3} />
      ) : runsQuery.isError ? (
        <EmptyState
          icon="!"
          title={t('run.loadFailed')}
          hint={errorText(runsQuery.error)}
          action={
            <button type="button" className="btn btn-sm" onClick={() => void runsQuery.refetch()}>
              {t('run.reload')}
            </button>
          }
        />
      ) : runs.length === 0 ? (
        <EmptyState
          icon="◷"
          title={t('run.emptyTitle')}
          hint={t('run.emptyHint')}
          action={
            <button type="button" className="btn btn-sm btn-primary" onClick={() => navigate('/plans/new')}>
              {t('run.create')}
            </button>
          }
        />
      ) : visibleRuns.length === 0 ? (
        <EmptyState
          icon="◷"
          title={t('run.filteredEmptyTitle')}
          hint={t('run.filteredEmptyHint')}
          action={
            <button type="button" className="btn btn-sm" onClick={() => setStateFilter('ALL')}>
              {t('run.viewAll')}
            </button>
          }
        />
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th>{t('run.col.run')}</th>
                <th>{t('run.col.state')}</th>
                <th>{t('run.col.protocol')}</th>
                <th>{t('run.col.target')}</th>
                <th className="cell-num">{t('run.col.concurrency')}</th>
                <th className="cell-num">{t('run.col.qps')}</th>
                <th className="cell-num">{t('run.col.successRate')}</th>
                <th className="cell-num">{t('run.col.p95')}</th>
                <th>{t('run.col.gate')}</th>
                <th>{t('run.col.generatedAt')}</th>
                <th className="cell-actions">{t('run.col.report')}</th>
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
                          {summary.passed ? t('run.passed') : t('run.failed')}
                        </StatusBadge>
                      ) : (
                        <span className="cell-muted">—</span>
                      )}
                    </td>
                    <td className="cell-muted">{formatDateTime(run.generated_at || run.completed_at)}</td>
                    <td className="cell-actions" onClick={event => event.stopPropagation()}>
                      {run.report_url ? (
                        <div className="flex items-center justify-end gap-1">
                          <a className="btn btn-xs" href={run.report_url} target="_blank" rel="noopener">
                            {t('run.report')}
                          </a>
                          <a
                            className="btn btn-xs btn-ghost"
                            href={`/api/v1/report/export?run_id=${encodeURIComponent(run.task_id)}&format=REPORT_EXPORT_FORMAT_MD&lang=${exportLang}`}
                            title={t('run.exportMdTitle')}
                          >
                            MD
                          </a>
                          <a
                            className="btn btn-xs btn-ghost"
                            href={`/api/v1/report/export?run_id=${encodeURIComponent(run.task_id)}&format=REPORT_EXPORT_FORMAT_DOCX&lang=${exportLang}`}
                            title={t('run.exportDocxTitle')}
                          >
                            DOCX
                          </a>
                          <a
                            className="btn btn-xs btn-ghost"
                            href={`/api/v1/report/export?run_id=${encodeURIComponent(run.task_id)}&format=REPORT_EXPORT_FORMAT_PDF&lang=${exportLang}`}
                            title={t('run.exportPdfTitle')}
                          >
                            PDF
                          </a>
                        </div>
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
    <ComparePanel runs={runs} />
    </div>
  )
}
