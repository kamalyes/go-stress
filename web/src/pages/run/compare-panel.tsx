import { useEffect, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { toast } from 'sonner'
import { IconArrowsExchange, IconCopy } from '@tabler/icons-react'
import clsx from 'clsx'
import { api, errorText, type ReportCompareView } from '@/lib/api'
import { formatNumber } from '@/lib/format'
import { EmptyState, Panel, PanelHead, StatusBadge } from '@/components/ui'

interface ComparableRun {
  task_id: string
  target?: string
  state?: string
}

const TREND_LABEL: Record<string, string> = {
  COMPARE_TREND_IMPROVING: '向好',
  COMPARE_TREND_REGRESSING: '变差',
  COMPARE_TREND_STABLE: '平稳',
  COMPARE_TREND_INSUFFICIENT: '数据不足',
}

const DIRECTION_LABEL: Record<string, string> = {
  COMPARE_DIRECTION_BETTER: '变好',
  COMPARE_DIRECTION_WORSE: '变差',
  COMPARE_DIRECTION_UNCHANGED: '持平',
}

function trendTone(trend?: string): 'good' | 'bad' | 'info' | 'muted' {
  if (trend === 'COMPARE_TREND_IMPROVING') return 'good'
  if (trend === 'COMPARE_TREND_REGRESSING') return 'bad'
  if (trend === 'COMPARE_TREND_STABLE') return 'info'
  return 'muted'
}

function directionTone(direction?: string): 'good' | 'bad' | 'muted' {
  if (direction === 'COMPARE_DIRECTION_BETTER') return 'good'
  if (direction === 'COMPARE_DIRECTION_WORSE') return 'bad'
  return 'muted'
}

function formatMetric(value?: number, digits = 2): string {
  if (value === undefined || value === null || Number.isNaN(value)) return '—'
  return formatNumber(value, digits)
}

/** 报告多轮对比：选基线与候选两轮运行，展示指标差异、置信区间、趋势与 Markdown 导出 */
export function ComparePanel({ runs }: { runs: ComparableRun[] }) {
  const [baseId, setBaseId] = useState('')
  const [candidateId, setCandidateId] = useState('')
  const [result, setResult] = useState<ReportCompareView | null>(null)

  useEffect(() => {
    if (runs.length < 2) return
    const ids = new Set(runs.map(run => run.task_id))
    if (!baseId || !ids.has(baseId)) {
      // 列表按时间倒序：默认拿较早一轮做基线、最新一轮做候选
      setBaseId(runs[1]?.task_id ?? '')
    }
    if (!candidateId || !ids.has(candidateId)) {
      setCandidateId(runs[0]?.task_id ?? '')
    }
  }, [runs, baseId, candidateId])

  const compareMutation = useMutation({
    mutationFn: () => api.compareReports([baseId, candidateId]),
    onSuccess: data => setResult(data),
    onError: error => toast.error(`对比失败：${errorText(error)}`),
  })

  const comparison = result?.comparison
  const markdown = result?.markdown ?? ''

  const copyMarkdown = async () => {
    if (!markdown) return
    await navigator.clipboard?.writeText(markdown)
    toast.success('对比报告 Markdown 已复制')
  }

  return (
    <Panel>
      <PanelHead
        title="报告对比"
        subtitle="选两轮运行作为基线与候选，对比指标差异、成功率置信区间与整体趋势"
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <label className="flex items-center gap-1 text-[11.5px] text-muted-fg">
              基线
              <select
                className="input h-7 max-w-44 text-[11.5px]"
                value={baseId}
                onChange={event => setBaseId(event.target.value)}
              >
                {runs.map(run => (
                  <option key={`base-${run.task_id}`} value={run.task_id}>
                    {run.task_id} · {run.target || '—'}
                  </option>
                ))}
              </select>
            </label>
            <IconArrowsExchange size={14} className="text-subtle" />
            <label className="flex items-center gap-1 text-[11.5px] text-muted-fg">
              候选
              <select
                className="input h-7 max-w-44 text-[11.5px]"
                value={candidateId}
                onChange={event => setCandidateId(event.target.value)}
              >
                {runs.map(run => (
                  <option key={`candidate-${run.task_id}`} value={run.task_id}>
                    {run.task_id} · {run.target || '—'}
                  </option>
                ))}
              </select>
            </label>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={runs.length < 2 || !baseId || !candidateId || baseId === candidateId || compareMutation.isPending}
              onClick={() => compareMutation.mutate()}
            >
              {compareMutation.isPending ? '对比中…' : '开始对比'}
            </button>
          </div>
        }
      />
      <div className="flex flex-col gap-3 p-4">
        {runs.length < 2 ? (
          <EmptyState icon="⇄" title="至少需要两轮运行" hint="完成两次压测并生成报告后，可在这里对比指标差异与趋势" />
        ) : !comparison ? (
          <p className="text-xs text-muted-fg">选择基线与候选后点击「开始对比」，结果会展示指标差异、显著性与置信区间</p>
        ) : (
          <>
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <StatusBadge tone={trendTone(comparison.trend)}>
                趋势：{TREND_LABEL[comparison.trend ?? ''] ?? comparison.trend ?? '—'}
              </StatusBadge>
              {comparison.summary ? <span className="text-muted-fg">{comparison.summary}</span> : null}
              {markdown ? (
                <button type="button" className="btn btn-xs ml-auto" onClick={() => void copyMarkdown()}>
                  <IconCopy size={11} stroke={1.8} /> 复制 Markdown
                </button>
              ) : null}
            </div>

            <div className="overflow-x-auto">
              <table className="gs-table">
                <thead>
                  <tr>
                    <th>运行</th>
                    <th className="cell-num">总请求</th>
                    <th className="cell-num">成功率</th>
                    <th className="cell-num">置信区间</th>
                    <th className="cell-num">QPS</th>
                    <th className="cell-num">平均延迟</th>
                    <th className="cell-num">P95</th>
                    <th className="cell-num">P99</th>
                  </tr>
                </thead>
                <tbody>
                  {(comparison.runs ?? []).map(run => (
                    <tr key={run.run_id}>
                      <td className="cell-id">
                        {run.run_id}
                        {run.label || run.version ? (
                          <span className="ml-1 text-[11px] text-muted-fg">
                            {run.label || run.version}
                          </span>
                        ) : null}
                      </td>
                      <td className="cell-num">{run.total_requests ?? '—'}</td>
                      <td className="cell-num">{formatMetric(run.success_rate)}%</td>
                      <td className="cell-num text-[11px] text-muted-fg">
                        {run.success_rate_lower !== undefined && run.success_rate_upper !== undefined
                          ? `${formatMetric(run.success_rate_lower)}% ~ ${formatMetric(run.success_rate_upper)}%`
                          : '—'}
                      </td>
                      <td className="cell-num">{formatMetric(run.qps, 1)}</td>
                      <td className="cell-num">{formatMetric(run.avg_latency_ms, 1)} ms</td>
                      <td className="cell-num">{formatMetric(run.p95_latency_ms, 1)} ms</td>
                      <td className="cell-num">{formatMetric(run.p99_latency_ms, 1)} ms</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            {(comparison.pairs ?? []).map(pair => (
              <div key={`${pair.base_run_id}-${pair.candidate_run_id}`} className="rounded-lg border border-border">
                <div className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2 text-xs">
                  <span className="font-medium text-foreground">
                    {pair.base_run_id} → {pair.candidate_run_id}
                  </span>
                  <StatusBadge tone={pair.significant ? 'warn' : 'muted'}>
                    {pair.significant ? '差异显著' : '差异不显著'}
                  </StatusBadge>
                  {pair.success_rate_diff !== undefined ? (
                    <span className="text-muted-fg">
                      成功率差异 {pair.success_rate_diff >= 0 ? '+' : ''}
                      {formatMetric(pair.success_rate_diff)}%
                    </span>
                  ) : null}
                </div>
                <div className="overflow-x-auto">
                  <table className="gs-table">
                    <thead>
                      <tr>
                        <th>指标</th>
                        <th className="cell-num">基线</th>
                        <th className="cell-num">候选</th>
                        <th className="cell-num">差值</th>
                        <th className="cell-num">变化</th>
                        <th>方向</th>
                        <th>说明</th>
                      </tr>
                    </thead>
                    <tbody>
                      {(pair.metrics ?? []).map(metric => (
                        <tr key={`${pair.base_run_id}-${metric.name}`}>
                          <td>{metric.name}</td>
                          <td className="cell-num">{formatMetric(metric.base, 1)}</td>
                          <td className="cell-num">{formatMetric(metric.candidate, 1)}</td>
                          <td className="cell-num">
                            {(metric.delta ?? 0) >= 0 ? '+' : ''}
                            {formatMetric(metric.delta, 1)}
                          </td>
                          <td className="cell-num">
                            {(metric.delta_percent ?? 0) >= 0 ? '+' : ''}
                            {formatMetric(metric.delta_percent, 1)}%
                          </td>
                          <td>
                            <StatusBadge tone={directionTone(metric.direction)}>
                              {DIRECTION_LABEL[metric.direction ?? ''] ?? metric.direction ?? '—'}
                            </StatusBadge>
                          </td>
                          <td className={clsx('cell-muted text-[11.5px]', metric.significant && 'text-foreground')}>
                            {metric.note || (metric.significant ? '统计显著' : '—')}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
                {pair.hints && pair.hints.length > 0 ? (
                  <ul className="flex flex-col gap-0.5 px-3 py-2 text-[11.5px] text-muted-fg">
                    {pair.hints.map(hint => (
                      <li key={hint}>· {hint}</li>
                    ))}
                  </ul>
                ) : null}
              </div>
            ))}
          </>
        )}
      </div>
    </Panel>
  )
}
