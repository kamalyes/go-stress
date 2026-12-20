import { useEffect, useMemo, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { toast } from 'sonner'
import { IconArrowsExchange, IconCopy, IconDownload, IconRefresh } from '@tabler/icons-react'
import clsx from 'clsx'
import { api, errorText, type ReportCompareView, type TaskState } from '@/lib/api'
import { formatDateTime, formatNumber } from '@/lib/format'
import { taskStateLabel, taskStateTone } from '@/lib/labels'
import { EmptyState, Kpi, Panel, PanelHead, StatusBadge } from '@/components/ui'

interface ComparableRun {
  task_id: string
  target?: string
  state?: TaskState
  generated_at?: string
  completed_at?: string
  summary?: {
    success_rate?: number
    qps?: number
    p95_ms?: number
  }
}

interface RunLabels {
  version: string
  environment: string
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

/** 单次对比最多纳入的轮数：再多曲线和表格都难读，也避免一次读太多报告 */
const MAX_COMPARE = 6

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

/** 报告多轮对比：选两轮以上运行，展示指标差异、置信区间、趋势曲线与 Markdown 导出 */
export function ComparePanel({ runs }: { runs: ComparableRun[] }) {
  const [selected, setSelected] = useState<string[]>([])
  const [labels, setLabels] = useState<Record<string, RunLabels>>({})
  const [showLabels, setShowLabels] = useState(false)
  const [result, setResult] = useState<ReportCompareView | null>(null)

  // 默认选中最近两轮；列表按时间倒序，转换后保持「最早一轮在前」作为基线
  useEffect(() => {
    if (runs.length === 0) {
      setSelected([])
      return
    }
    setSelected(current => {
      const ids = new Set(runs.map(run => run.task_id))
      const valid = current.filter(id => ids.has(id))
      if (valid.length >= 2) {
        return runs
          .filter(run => valid.includes(run.task_id))
          .map(run => run.task_id)
          .reverse()
      }
      if (runs.length >= 2) {
        return [runs[1].task_id, runs[0].task_id]
      }
      return [runs[0].task_id]
    })
  }, [runs])

  const selectedRuns = useMemo(() => {
    const index = new Map(runs.map(run => [run.task_id, run]))
    return selected
      .map(id => index.get(id))
      .filter((run): run is ComparableRun => Boolean(run))
  }, [runs, selected])

  const toggle = (id: string) => {
    setResult(null)
    const exists = selected.includes(id)
    if (!exists && selected.length >= MAX_COMPARE) {
      toast.info(`最多同时对比 ${MAX_COMPARE} 轮运行`)
      return
    }
    setSelected(current => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return runs
        .filter(run => next.has(run.task_id))
        .map(run => run.task_id)
        .reverse()
    })
  }

  const resetSelection = () => {
    setResult(null)
    if (runs.length >= 2) {
      setSelected([runs[1].task_id, runs[0].task_id])
      return
    }
    setSelected(runs.map(run => run.task_id))
  }

  const updateLabel = (id: string, key: keyof RunLabels, value: string) => {
    setResult(null)
    setLabels(prev => ({
      ...prev,
      [id]: { ...(prev[id] ?? { version: '', environment: '' }), [key]: value },
    }))
  }

  const compareMutation = useMutation({
    mutationFn: () =>
      api.compareReports(
        selected.map(id => {
          const tag = labels[id]
          return {
            run_id: id,
            version: tag?.version.trim() || undefined,
            environment: tag?.environment.trim() || undefined,
          }
        }),
      ),
    onSuccess: data => {
      setResult(data)
      toast.success(`已完成 ${selected.length} 轮对比`)
    },
    onError: error => toast.error(`对比失败：${errorText(error)}`),
  })

  const comparison = result?.comparison
  const markdown = result?.markdown ?? ''
  const compareRuns = comparison?.runs ?? []
  const pairs = comparison?.pairs ?? []
  const significantPairs = pairs.filter(pair => pair.significant).length

  const summaryByID = useMemo(() => {
    const map = new Map<string, (typeof compareRuns)[number]>()
    for (const run of compareRuns) {
      if (run.run_id) map.set(run.run_id, run)
    }
    return map
  }, [compareRuns])

  const runHeading = (id?: string) => {
    if (!id) return '—'
    const run = summaryByID.get(id)
    if (!run) return id
    return [run.label || id, run.version, run.environment].filter(Boolean).join(' · ')
  }

  const copyMarkdown = async () => {
    if (!markdown) return
    await navigator.clipboard?.writeText(markdown)
    toast.success('对比报告 Markdown 已复制')
  }

  const downloadMarkdown = () => {
    if (!markdown) return
    const blob = new Blob([markdown], { type: 'text/markdown;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = `report-compare-${new Date().toISOString().slice(0, 10)}.md`
    anchor.click()
    URL.revokeObjectURL(url)
  }

  const canCompare = selected.length >= 2 && !compareMutation.isPending

  return (
    <Panel>
      <PanelHead
        title="报告对比"
        subtitle="勾选两轮以上运行，最早一轮作为基线；支持多版本、多环境标签与趋势曲线"
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-[11.5px] text-muted-fg">
              已选 {selected.length} / {MAX_COMPARE} 轮
            </span>
            <button type="button" className="btn btn-xs" onClick={resetSelection}>
              <IconRefresh size={11} stroke={1.8} /> 最近两轮
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={!canCompare}
              onClick={() => compareMutation.mutate()}
            >
              <IconArrowsExchange size={13} stroke={1.8} />
              {compareMutation.isPending ? '对比中…' : '开始对比'}
            </button>
          </div>
        }
      />
      <div className="flex flex-col gap-3 p-4">
        {runs.length < 2 ? (
          <EmptyState
            icon="⇄"
            title="至少需要两轮运行"
            hint="完成两次压测并生成报告后，可在这里对比指标差异与趋势"
          />
        ) : (
          <div className="rounded-lg border border-border">
            <div className="max-h-56 overflow-auto">
              <table className="gs-table">
                <thead>
                  <tr>
                    <th className="w-8" />
                    <th>运行</th>
                    <th>目标</th>
                    <th>状态</th>
                    <th className="cell-num">成功率</th>
                    <th className="cell-num">P95</th>
                    <th>生成时间</th>
                  </tr>
                </thead>
                <tbody>
                  {runs.map(run => {
                    const order = selected.indexOf(run.task_id)
                    const checked = order >= 0
                    return (
                      <tr key={run.task_id} className={clsx(checked && 'bg-muted/40')}>
                        <td>
                          <input
                            type="checkbox"
                            aria-label={`选择 ${run.task_id}`}
                            checked={checked}
                            disabled={!checked && selected.length >= MAX_COMPARE}
                            onChange={() => toggle(run.task_id)}
                          />
                        </td>
                        <td className="cell-id">
                          <span className="font-mono text-[11.5px]">{run.task_id}</span>
                          {checked ? (
                            <span className="ml-1.5 rounded bg-primary/10 px-1 py-0.5 text-[10px] text-primary">
                              #{order + 1}
                              {order === 0 ? ' 基线' : ''}
                            </span>
                          ) : null}
                        </td>
                        <td className="cell-muted">{run.target || '—'}</td>
                        <td>
                          {run.state ? (
                            <StatusBadge tone={taskStateTone(run.state)}>
                              {taskStateLabel(run.state)}
                            </StatusBadge>
                          ) : (
                            '—'
                          )}
                        </td>
                        <td className="cell-num">
                          {run.summary ? `${formatMetric(run.summary.success_rate)}%` : '—'}
                        </td>
                        <td className="cell-num">
                          {run.summary ? `${formatMetric(run.summary.p95_ms, 1)} ms` : '—'}
                        </td>
                        <td className="cell-muted">
                          {formatDateTime(run.generated_at || run.completed_at)}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          </div>
        )}

        {selectedRuns.length > 0 ? (
          <div className="flex flex-col gap-2">
            <button
              type="button"
              className="btn btn-xs self-start"
              onClick={() => setShowLabels(current => !current)}
            >
              {showLabels ? '收起版本与环境' : '设置版本与环境'}
            </button>
            {showLabels ? (
              <div className="grid gap-2 sm:grid-cols-2">
                {selectedRuns.map((run, index) => (
                  <div
                    key={run.task_id}
                    className="flex flex-wrap items-center gap-2 rounded-lg border border-border px-2.5 py-2"
                  >
                    <span className="font-mono text-[11px] text-muted-fg">
                      #{index + 1}
                    </span>
                    <span className="min-w-0 flex-1 truncate font-mono text-[11.5px] text-foreground">
                      {run.task_id}
                    </span>
                    <input
                      className="input h-7 w-28 text-[11.5px]"
                      placeholder="版本，如 v0.3.0"
                      value={labels[run.task_id]?.version ?? ''}
                      onChange={event => updateLabel(run.task_id, 'version', event.target.value)}
                    />
                    <input
                      className="input h-7 w-28 text-[11.5px]"
                      placeholder="环境，如 prod"
                      value={labels[run.task_id]?.environment ?? ''}
                      onChange={event => updateLabel(run.task_id, 'environment', event.target.value)}
                    />
                  </div>
                ))}
              </div>
            ) : null}
          </div>
        ) : null}

        {selected.length < 2 ? (
          <p className="text-xs text-muted-fg">再勾选一轮运行即可开始对比</p>
        ) : !comparison ? (
          <p className="text-xs text-muted-fg">
            点击「开始对比」，结果会展示指标差异、显著性、置信区间与趋势曲线
          </p>
        ) : (
          <>
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <StatusBadge tone={trendTone(comparison.trend)}>
                趋势：{TREND_LABEL[comparison.trend ?? ''] ?? comparison.trend ?? '—'}
              </StatusBadge>
              {comparison.summary ? <span className="text-muted-fg">{comparison.summary}</span> : null}
              {markdown ? (
                <div className="ml-auto flex items-center gap-1">
                  <button type="button" className="btn btn-xs" onClick={() => void copyMarkdown()}>
                    <IconCopy size={11} stroke={1.8} /> 复制 Markdown
                  </button>
                  <button type="button" className="btn btn-xs" onClick={downloadMarkdown}>
                    <IconDownload size={11} stroke={1.8} /> 下载 Markdown
                  </button>
                </div>
              ) : null}
            </div>

            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
              <Kpi label="对比轮次" value={compareRuns.length} />
              <Kpi label="基线" value={runHeading(compareRuns[0]?.run_id)} />
              <Kpi label="最新" value={runHeading(compareRuns[compareRuns.length - 1]?.run_id)} />
              <Kpi
                label="显著对比"
                value={`${significantPairs} / ${pairs.length}`}
                tone={significantPairs > 0 ? 'info' : undefined}
              />
            </div>

            <div className="grid gap-3 lg:grid-cols-3">
              <TrendChart
                title="成功率趋势"
                unit="%"
                digits={2}
                color="var(--chart-2)"
                points={compareRuns.map((run, index) => ({
                  label: runHeading(run.run_id),
                  value: run.success_rate ?? 0,
                  short: `#${index + 1}`,
                }))}
              />
              <TrendChart
                title="QPS 趋势"
                unit=""
                digits={1}
                color="var(--chart-3)"
                points={compareRuns.map((run, index) => ({
                  label: runHeading(run.run_id),
                  value: run.qps ?? 0,
                  short: `#${index + 1}`,
                }))}
              />
              <TrendChart
                title="P95 延迟趋势"
                unit="ms"
                digits={1}
                color="var(--chart-4)"
                points={compareRuns.map((run, index) => ({
                  label: runHeading(run.run_id),
                  value: run.p95_latency_ms ?? 0,
                  short: `#${index + 1}`,
                }))}
              />
            </div>

            <div className="overflow-x-auto">
              <table className="gs-table">
                <thead>
                  <tr>
                    <th>运行</th>
                    <th>版本</th>
                    <th>环境</th>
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
                  {compareRuns.map(run => (
                    <tr key={run.run_id}>
                      <td className="cell-id">
                        {run.label || run.run_id}
                        {run.label && run.run_id ? (
                          <span className="ml-1 font-mono text-[10.5px] text-muted-fg">{run.run_id}</span>
                        ) : null}
                      </td>
                      <td>{run.version || '—'}</td>
                      <td>{run.environment || '—'}</td>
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

            {pairs.map(pair => (
              <div
                key={`${pair.base_run_id}-${pair.candidate_run_id}`}
                className="rounded-lg border border-border"
              >
                <div className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2 text-xs">
                  <span className="font-medium text-foreground">
                    {runHeading(pair.base_run_id)} → {runHeading(pair.candidate_run_id)}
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
                          <td
                            className={clsx(
                              'cell-muted text-[11.5px]',
                              metric.significant && 'text-foreground',
                            )}
                          >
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

interface TrendPoint {
  label: string
  short: string
  value: number
}

/**
 * 轻量趋势曲线：不引入图表库，按选中轮次顺序画折线，悬停展示运行与数值
 *
 * 纵轴按数据范围自适应并留 15% 余量；只有一个点时只画点，不画折线与面积
 */
function TrendChart({
  title,
  unit,
  digits,
  color,
  points,
}: {
  title: string
  unit: string
  digits: number
  color: string
  points: TrendPoint[]
}) {
  const width = 480
  const height = 150
  const pad = { left: 42, right: 14, top: 14, bottom: 26 }
  const finite = points.filter(point => Number.isFinite(point.value))
  if (finite.length === 0) {
    return (
      <div className="rounded-lg border border-border p-3 text-[11.5px] text-subtle">
        {title}：暂无数据
      </div>
    )
  }

  const rawMin = Math.min(...finite.map(point => point.value))
  const rawMax = Math.max(...finite.map(point => point.value))
  const spread = rawMax - rawMin
  const padding = spread === 0 ? Math.max(Math.abs(rawMax) * 0.05, 1) : spread * 0.15
  const min = Math.max(0, rawMin - padding)
  const max = rawMax + padding || 1
  const innerW = width - pad.left - pad.right
  const innerH = height - pad.top - pad.bottom
  const xOf = (index: number) =>
    pad.left + (finite.length === 1 ? innerW / 2 : (index / (finite.length - 1)) * innerW)
  const yOf = (value: number) =>
    pad.top + (1 - (value - min) / (max - min || 1)) * innerH
  const linePoints = finite.map((point, index) => `${xOf(index)},${yOf(point.value)}`).join(' ')
  const areaPoints = `${pad.left},${pad.top + innerH} ${linePoints} ${pad.left + innerW},${pad.top + innerH}`

  return (
    <div className="rounded-lg border border-border p-3">
      <div className="flex items-center justify-between text-[11.5px]">
        <span className="font-medium text-foreground">{title}</span>
        <span className="text-subtle">{unit ? `单位 ${unit}` : '按轮次顺序'}</span>
      </div>
      <svg
        viewBox={`0 0 ${width} ${height}`}
        className="mt-1 w-full"
        role="img"
        aria-label={`${title} 折线图`}
      >
        {[0, 0.5, 1].map(ratio => {
          const y = pad.top + innerH * ratio
          return (
            <line
              key={ratio}
              x1={pad.left}
              y1={y}
              x2={width - pad.right}
              y2={y}
              stroke="var(--border)"
              strokeDasharray="3 3"
            />
          )
        })}
        {finite.length > 1 ? (
          <>
            <polygon points={areaPoints} fill={color} opacity={0.08} />
            <polyline
              points={linePoints}
              fill="none"
              stroke={color}
              strokeWidth={2}
              strokeLinejoin="round"
              strokeLinecap="round"
            />
          </>
        ) : null}
        {finite.map((point, index) => (
          <g key={`${point.label}-${index}`}>
            <circle cx={xOf(index)} cy={yOf(point.value)} r={3.5} fill={color}>
              <title>
                {point.label} · {formatMetric(point.value, digits)}
                {unit}
              </title>
            </circle>
            <text
              x={xOf(index)}
              y={height - 8}
              textAnchor="middle"
              fontSize={10}
              fill="var(--muted-foreground)"
            >
              {point.short}
            </text>
          </g>
        ))}
        <text x={4} y={pad.top + 4} fontSize={10} fill="var(--muted-foreground)">
          {formatMetric(max, digits)}
        </text>
        <text x={4} y={pad.top + innerH} fontSize={10} fill="var(--muted-foreground)">
          {formatMetric(min, digits)}
        </text>
      </svg>
    </div>
  )
}
