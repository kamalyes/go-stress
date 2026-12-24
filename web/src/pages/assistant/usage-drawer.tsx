import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { IconX } from '@tabler/icons-react'
import { api, errorText } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

type UsageRange = 'today' | '7d' | '30d' | '90d' | 'all'

const RANGES: UsageRange[] = ['today', '7d', '30d', '90d', 'all']

/**
 * 全局 Token 用量统计抽屉
 *
 * 对齐 Agent HUD 的「Know your token usage」与 EvoFlow 的费用统计：
 * 按时间区间展示 token、估算成本、供应商/模型占比、趋势和高用量会话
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
              {(usage.unpriced_tokens ?? 0) > 0 ? (
                <p className="assistant-usage-note">
                  {t('assistant.usage.kpi.unpriced', {
                    value: formatTokens(usage.unpriced_tokens ?? 0),
                  })}
                </p>
              ) : null}

              {series.length > 0 ? (
                <section className="assistant-usage-section">
                  <h4>{t('assistant.usage.trend')}</h4>
                  <div className="assistant-usage-trend">
                    {series.map(point => (
                      <div
                        key={point.date}
                        className="assistant-usage-bar"
                        title={`${point.date} · ${formatTokens(point.total_tokens)} · ${formatCost(point.cost_usd)}`}
                      >
                        <span
                          className="assistant-usage-bar__fill"
                          style={{ height: `${Math.max(4, Math.round((point.total_tokens / maxSeries) * 100))}%` }}
                        />
                      </div>
                    ))}
                  </div>
                  <div className="assistant-usage-trend-axis">
                    <span>{series[0]?.date}</span>
                    <span>{series[series.length - 1]?.date}</span>
                  </div>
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
