import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { IconX } from '@tabler/icons-react'
import { api, errorText, type AssistantUsagePoint } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

type UsageRange = 'today' | '7d' | '30d' | '90d' | 'year' | 'all'

const RANGES: UsageRange[] = ['today', '7d', '30d', '90d', 'year', 'all']

/** 趋势柱里按模型堆叠时保留的模型数，其余归入「其他」 */
const STACK_MODELS = 4

interface HeatCell {
  date: string
  tokens: number
  cost: number
  level: number
}

interface HeatWeek {
  key: string
  cells: Array<HeatCell | null>
  /** 这一列落在月初时显示月份标签，其余列为 undefined */
  month?: number
}

/** 解析 YYYY-MM-DD 为本地日期，避免按 UTC 解析导致跨天错位 */
function parseDay(value: string): Date {
  const [year, month, day] = value.split('-').map(Number)
  return new Date(year, (month || 1) - 1, day || 1)
}

function formatDay(date: Date): string {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

/** 按日序列生成 GitHub 风格热力图：周一为一列第一天，空格子用于对齐 */
function buildHeatmap(series: AssistantUsagePoint[]): HeatWeek[] {
  if (series.length === 0) return []
  const byDate = new Map(series.map(point => [point.date, point]))
  const maxTokens = Math.max(1, ...series.map(point => point.total_tokens))
  const first = parseDay(series[0].date)
  const end = parseDay(series[series.length - 1].date)
  const cursor = new Date(first)
  cursor.setDate(cursor.getDate() - ((cursor.getDay() + 6) % 7))

  const weeks: HeatWeek[] = []
  let lastMonth = 0
  while (cursor <= end) {
    const cells: Array<HeatCell | null> = []
    let month = 0
    for (let day = 0; day < 7; day += 1) {
      const date = formatDay(cursor)
      const point = byDate.get(date)
      if (!point) {
        // 区间内没有用量的日子按 0 级灰格补齐，首尾对齐用的补位仍保持透明
        cells.push(
          cursor >= first && cursor <= end ? { date, tokens: 0, cost: 0, level: 0 } : null,
        )
      } else {
        const ratio = point.total_tokens / maxTokens
        const level =
          point.total_tokens <= 0 ? 0 : ratio <= 0.25 ? 1 : ratio <= 0.5 ? 2 : ratio <= 0.75 ? 3 : 4
        cells.push({ date, tokens: point.total_tokens, cost: point.cost_usd, level })
      }
      // 每月头七天所在的那一列贴一次月份标签
      if (!month && cursor.getDate() <= 7) month = cursor.getMonth() + 1
      cursor.setDate(cursor.getDate() + 1)
    }
    if (month === lastMonth) month = 0
    if (month) lastMonth = month
    weeks.push({ key: formatDay(cursor), cells, month: month || undefined })
  }
  return weeks
}

/**
 * 全局 Token 用量统计抽屉
 *
 * 对齐 Agent HUD 的「Know your token usage」与 EvoFlow 的费用统计：
 * 按时间区间展示 token、估算成本、活跃热力图、按模型堆叠的趋势、供应商/模型占比和高用量会话
 */
export function AssistantUsageDrawer({
  open,
  onClose,
  onOpenSession,
}: {
  open: boolean
  onClose: () => void
  onOpenSession?: (id: string) => void
}) {
  const { t } = useI18n()
  const [range, setRange] = useState<UsageRange>('30d')
  const usageQuery = useQuery({
    queryKey: ['assistant-usage', range],
    queryFn: () => api.assistantUsage(range, 'daily'),
    enabled: open,
  })
  const usage = usageQuery.data?.usage

  const models = useMemo(() => {
    if (!usage?.by_model) return []
    return Object.entries(usage.by_model)
      .map(([model, info]) => ({ model, ...info }))
      .sort((left, right) => right.total_tokens - left.total_tokens)
  }, [usage])
  const providers = useMemo(
    () => [...(usage?.by_provider ?? [])].sort((left, right) => right.tokens - left.tokens),
    [usage],
  )
  const series = usage?.time_series ?? []
  const maxSeries = Math.max(1, ...series.map(point => point.total_tokens))
  const maxModel = Math.max(1, ...models.map(model => model.total_tokens))

  // 参与堆叠的头部模型：按区间内总 token 取前几名，其余模型归入「其他」
  const stackModels = useMemo(() => {
    const totals = new Map<string, number>()
    for (const point of series) {
      if (!point.models) continue
      for (const [model, tokens] of Object.entries(point.models)) {
        totals.set(model, (totals.get(model) ?? 0) + tokens)
      }
    }
    return [...totals.entries()]
      .sort((left, right) => right[1] - left[1])
      .slice(0, STACK_MODELS)
      .map(([model]) => model)
  }, [series])
  const colorIndex = (model: string) => {
    const index = stackModels.indexOf(model)
    return index >= 0 ? index : STACK_MODELS
  }
  const hasOther = series.some(
    point => point.models && Object.keys(point.models).some(model => colorIndex(model) === STACK_MODELS),
  )
  // 热力图至少覆盖两周才画，短区间直接看趋势柱更清楚
  const heatWeeks = useMemo(() => (series.length >= 14 ? buildHeatmap(series) : []), [series])

  // 抽屉未打开时不渲染遮罩：否则查询未启用会一直停在 loading，挡住整个助手页
  if (!open) return null

  return (
    <div
      className="drawer-mask"
      onClick={event => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div
        className="drawer assistant-usage-drawer"
        role="dialog"
        aria-modal="true"
        aria-label={t('assistant.usage.title')}
      >
        <div className="drawer-head">
          <div>
            <h3>{t('assistant.usage.title')}</h3>
            <p className="text-xs text-muted-fg">{t('assistant.usage.subtitle')}</p>
          </div>
          <button
            type="button"
            className="btn-remove"
            onClick={onClose}
            aria-label={t('components.common.close')}
          >
            <IconX size={14} stroke={1.8} />
          </button>
        </div>

        <div className="drawer-body">
          <div className="assistant-usage-ranges" role="tablist">
            {RANGES.map(item => (
              <button
                key={item}
                type="button"
                role="tab"
                aria-selected={range === item}
                className={`assistant-usage-range${range === item ? ' is-active' : ''}`}
                onClick={() => setRange(item)}
              >
                {t(`assistant.usage.range.${item}`)}
              </button>
            ))}
          </div>

          {usageQuery.isPending ? (
            <p className="text-sm text-subtle">{t('assistant.usage.loading')}</p>
          ) : usageQuery.isError ? (
            <p className="text-sm text-[var(--danger)]">
              {t('assistant.usage.loadFailed', { error: errorText(usageQuery.error) })}
            </p>
          ) : !usage || (usage.total_tokens === 0 && usage.sessions === 0) ? (
            <p className="text-sm text-subtle">{t('assistant.usage.empty')}</p>
          ) : (
            <>
              <div className="assistant-usage-kpis">
                <Kpi label={t('assistant.usage.kpi.tokens')} value={formatTokens(usage.total_tokens)} />
                <Kpi
                  label={t('assistant.usage.kpi.cost')}
                  value={formatCost(usage.total_cost_usd)}
                  hint={t('assistant.usage.pricedNote')}
                />
                <Kpi
                  label={t('assistant.usage.kpi.sessions')}
                  value={t('assistant.usage.sessionsValue', {
                    sessions: usage.sessions,
                    turns: usage.turns,
                  })}
                />
                <Kpi
                  label={t('assistant.usage.kpi.activeDays')}
                  value={String(usage.active_days ?? 0)}
                  hint={t('assistant.usage.kpi.avgPerDay', {
                    value: formatTokens(usage.tokens_per_active_day ?? 0),
                  })}
                />
              </div>

              {range !== 'today' ? (
                <div className="assistant-usage-now">
                  <span>
                    {t('assistant.usage.now.today', {
                      tokens: formatTokens(usage.today_tokens),
                      cost: formatCost(usage.today_cost_usd),
                    })}
                  </span>
                  <span>
                    {t('assistant.usage.now.month', {
                      tokens: formatTokens(usage.month_tokens),
                      cost: formatCost(usage.month_cost_usd),
                    })}
                  </span>
                </div>
              ) : null}

              {(usage.unpriced_tokens ?? 0) > 0 ? (
                <p className="assistant-usage-note">
                  {t('assistant.usage.kpi.unpriced', {
                    value: formatTokens(usage.unpriced_tokens ?? 0),
                  })}
                </p>
              ) : null}

              {heatWeeks.length > 0 ? (
                <section className="assistant-usage-section">
                  <h4>{t('assistant.usage.heatmap.title')}</h4>
                  <div className="assistant-usage-heat">
                    <div className="assistant-usage-heat__grid">
                      {heatWeeks.map(week => (
                        <div key={week.key} className="assistant-usage-heat__week">
                          <span className="assistant-usage-heat__month">
                            {week.month
                              ? t('assistant.usage.heatmap.month', { month: week.month })
                              : ''}
                          </span>
                          {week.cells.map((cell, index) =>
                            cell ? (
                              <span
                                key={`${week.key}-${index}`}
                                className={`assistant-usage-heat__cell is-${cell.level}`}
                                title={`${cell.date} · ${formatTokens(cell.tokens)} · ${formatCost(cell.cost)}`}
                              />
                            ) : (
                              <span
                                key={`${week.key}-${index}`}
                                className="assistant-usage-heat__cell is-empty"
                              />
                            ),
                          )}
                        </div>
                      ))}
                    </div>
                    <div className="assistant-usage-heat__legend">
                      <span>{t('assistant.usage.heatmap.less')}</span>
                      {[0, 1, 2, 3, 4].map(level => (
                        <span key={level} className={`assistant-usage-heat__cell is-${level}`} />
                      ))}
                      <span>{t('assistant.usage.heatmap.more')}</span>
                    </div>
                  </div>
                </section>
              ) : null}

              {series.length > 0 ? (
                <section className="assistant-usage-section">
                  <h4>{t('assistant.usage.trend')}</h4>
                  <div className="assistant-usage-trend">
                    {series.map(point => {
                      const segments =
                        point.models && Object.keys(point.models).length > 0
                          ? Object.entries(point.models)
                              .map(([model, tokens]) => ({
                                key: model,
                                color: colorIndex(model),
                                share:
                                  point.total_tokens > 0
                                    ? (tokens / point.total_tokens) * 100
                                    : 100,
                              }))
                              .sort((left, right) => left.color - right.color)
                          : [{ key: 'total', color: -1, share: 100 }]
                      return (
                        <div
                          key={point.date}
                          className="assistant-usage-bar"
                          title={`${point.date} · ${formatTokens(point.total_tokens)} · ${formatCost(point.cost_usd)}`}
                        >
                          <span
                            className="assistant-usage-bar__stack"
                            style={{
                              height: `${Math.max(4, Math.round((point.total_tokens / maxSeries) * 100))}%`,
                            }}
                          >
                            {segments.map(segment => (
                              <span
                                key={segment.key}
                                className={`assistant-usage-seg ${segment.color < 0 ? 'is-total' : `is-${segment.color}`}`}
                                style={{ height: `${segment.share}%` }}
                              />
                            ))}
                          </span>
                        </div>
                      )
                    })}
                  </div>
                  <div className="assistant-usage-trend-axis">
                    <span>{series[0]?.date}</span>
                    <span>{series[series.length - 1]?.date}</span>
                  </div>
                  {stackModels.length > 0 ? (
                    <div className="assistant-usage-legend">
                      {stackModels.map(model => (
                        <span key={model} title={model}>
                          <i className={`assistant-usage-legend__dot is-${colorIndex(model)}`} />
                          <span className="assistant-usage-legend__name">{model}</span>
                        </span>
                      ))}
                      {hasOther ? (
                        <span>
                          <i className={`assistant-usage-legend__dot is-${STACK_MODELS}`} />
                          <span className="assistant-usage-legend__name">
                            {t('assistant.usage.trendOther')}
                          </span>
                        </span>
                      ) : null}
                    </div>
                  ) : null}
                </section>
              ) : null}

              {providers.length > 0 ? (
                <section className="assistant-usage-section">
                  <h4>{t('assistant.usage.byProvider')}</h4>
                  <div className="assistant-usage-list">
                    {providers.map(item => (
                      <div key={item.provider} className="assistant-usage-row">
                        <div className="assistant-usage-row__head">
                          <span className="truncate">{item.name || item.provider}</span>
                          <span className="font-mono">
                            {formatTokens(item.tokens)} · {formatCost(item.cost_usd)}
                          </span>
                        </div>
                        <div className="assistant-usage-track">
                          <span style={{ width: `${Math.max(2, Math.round(item.share * 100))}%` }} />
                        </div>
                      </div>
                    ))}
                  </div>
                </section>
              ) : null}

              {models.length > 0 ? (
                <section className="assistant-usage-section">
                  <h4>{t('assistant.usage.byModel')}</h4>
                  <div className="assistant-usage-list">
                    {models.slice(0, 8).map(item => (
                      <div key={item.model} className="assistant-usage-row">
                        <div className="assistant-usage-row__head">
                          <span className="truncate" title={item.model}>
                            {item.model}
                            {item.provider ? (
                              <span className="assistant-usage-provider">{item.provider}</span>
                            ) : null}
                          </span>
                          <span className="font-mono">
                            {formatTokens(item.total_tokens)} · {formatCost(item.cost_usd)}
                          </span>
                        </div>
                        <div className="assistant-usage-track">
                          <span
                            style={{
                              width: `${Math.max(2, Math.round((item.total_tokens / maxModel) * 100))}%`,
                            }}
                          />
                        </div>
                      </div>
                    ))}
                  </div>
                </section>
              ) : null}

              {(usage.top_sessions ?? []).length > 0 ? (
                <section className="assistant-usage-section">
                  <h4>{t('assistant.usage.topSessions')}</h4>
                  <div className="assistant-usage-list">
                    {(usage.top_sessions ?? []).map(item => (
                      <button
                        key={item.id}
                        type="button"
                        className="assistant-usage-session"
                        disabled={!onOpenSession}
                        onClick={() => {
                          onOpenSession?.(item.id)
                          onClose()
                        }}
                      >
                        <span className="truncate">{item.title}</span>
                        <span className="assistant-usage-session__meta">
                          {t('assistant.usage.turns', { count: item.turns })} ·{' '}
                          {formatTokens(item.total_tokens)}
                        </span>
                      </button>
                    ))}
                  </div>
                </section>
              ) : null}
            </>
          )}
        </div>
      </div>
    </div>
  )
}

function Kpi({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="assistant-usage-kpi">
      <span className="assistant-usage-kpi__label">{label}</span>
      <span className="assistant-usage-kpi__value">{value}</span>
      {hint ? <span className="assistant-usage-kpi__hint">{hint}</span> : null}
    </div>
  )
}

function formatTokens(tokens: number): string {
  if (tokens < 1000) return String(Math.round(tokens))
  if (tokens < 1_000_000) return `${(tokens / 1000).toFixed(1)}k`
  return `${(tokens / 1_000_000).toFixed(2)}M`
}

function formatCost(value?: number): string {
  if (value === undefined || Number.isNaN(value)) return '—'
  if (value === 0) return '$0'
  if (value >= 1) return `$${value.toFixed(2)}`
  if (value >= 0.01) return `$${value.toFixed(4)}`
  return `$${value.toFixed(6)}`
}
