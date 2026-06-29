import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import {
  IconActivity,
  IconChartDots,
  IconClock,
  IconHeartbeat,
} from '@tabler/icons-react'
import { api, errorText, type RuntimeHistogram } from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'
import { EmptyState, Kpi, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'
import { TrendChart } from '@/components/trend-chart'
import type { BadgeTone } from '@/lib/labels'

/** 轮询间隔：运行时指标变化比任务慢，5 秒足够看趋势又不让服务端空转 */
const POLL_MS = 5000

/** 窗口文案由秒数动态生成，后端下发可选窗口即可，前端不再维护平行清单 */
function windowLabel(seconds: number): string {
  if (seconds <= 0) return '—'
  return seconds % 60 === 0
    ? translate('observability.window.minutes', { n: seconds / 60 })
    : translate('observability.window.seconds', { n: seconds })
}

/** 审批裁决文案：后端记录的是英文枚举，页面统一翻成可读动作 */
const DECISION_LABEL: Record<string, string> = {
  allow: 'observability.decision.allow',
  deny: 'observability.decision.deny',
  timeout: 'observability.decision.timeout',
  auto_allow: 'observability.decision.auto_allow',
  auto_deny: 'observability.decision.auto_deny',
}

function secondsText(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return '—'
  return seconds >= 1 ? `${seconds.toFixed(2)} s` : `${(seconds * 1000).toFixed(0)} ms`
}

function latencyText(hist?: RuntimeHistogram | null): string {
  if (!hist || hist.Count <= 0) return '—'
  return secondsText(hist.Sum / hist.Count)
}

/** P95 由后端按 histogram_quantile 桶内插值算好，前端只负责格式化 */
function p95Text(hist?: RuntimeHistogram | null): string {
  if (!hist || hist.Count <= 0) return '—'
  return secondsText(hist.P95)
}

function rateText(errors: number, calls: number): string {
  if (calls <= 0) return '—'
  return `${((errors / calls) * 100).toFixed(1)}%`
}

function tokenText(tokens: number): string {
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(1)}M`
  if (tokens >= 1_000) return `${(tokens / 1_000).toFixed(1)}k`
  return String(tokens)
}

function timeText(iso: string): string {
  // Go 零值时间（0001-01-01）表示从未调用，统一显示占位符
  if (!iso || iso.startsWith('0001')) return '—'
  const at = Date.parse(iso)
  if (Number.isNaN(at)) return '—'
  return new Date(at).toLocaleString('zh-CN', { hour12: false })
}

function statusTone(status: string): BadgeTone {
  if (status.startsWith('2')) return 'good'
  if (status.startsWith('3')) return 'info'
  if (status.startsWith('4')) return 'warn'
  if (status.startsWith('5')) return 'bad'
  return 'muted'
}

/**
 * 运行时可观测页：把进程内指标注册表摊开成一屏
 *
 * 数据与 Prometheus 文本端点同源（metrics.RuntimeSnapshot），不另做统计口径；
 * 均值用 Count / Sum，P95 由后端插值算好，趋势图只消费后端采样环。
 */
export function ObservabilityPage() {
  const { t } = useI18n()
  // 选中的分区与窗口都是空值起步：首次取快照后按后端下发的元数据确定默认值
  const [areaKey, setAreaKey] = useState<string | null>(null)
  const [windowSeconds, setWindowSeconds] = useState<number | null>(null)
  const query = useQuery({
    queryKey: ['observability-runtime', windowSeconds],
    queryFn: () => api.runtimeMetrics(windowSeconds ?? undefined),
    refetchInterval: POLL_MS,
  })

  const mcpTools = useMemo(() => query.data?.MCPTools ?? [], [query.data])
  const models = useMemo(() => query.data?.Models ?? [], [query.data])
  const tools = useMemo(() => query.data?.Tools ?? [], [query.data])
  const approvals = useMemo(() => query.data?.Approvals ?? [], [query.data])
  const knowledge = useMemo(() => query.data?.Knowledge ?? [], [query.data])
  const httpRoutes = useMemo(() => query.data?.HTTP ?? [], [query.data])
  const trend = useMemo(() => query.data?.Trend ?? [], [query.data])
  const trendAreas = useMemo(() => query.data?.TrendAreas ?? [], [query.data])
  const trendWindows = useMemo(() => query.data?.TrendWindowOptions ?? [], [query.data])

  const activeArea = areaKey ?? trendAreas[0]?.Key ?? ''
  const activeWindow = query.data?.TrendWindowSeconds ?? windowSeconds ?? 0

  const trendPoints = useMemo(
    () =>
      trend
        .map(point => ({ t: Date.parse(point.At) / 1000, value: point.Values[activeArea] ?? 0 }))
        .filter(point => Number.isFinite(point.t)),
    [activeArea, trend],
  )
  const trendValues = trendPoints.map(point => point.value)
  const trendCurrent = trendValues.length > 0 ? trendValues[trendValues.length - 1] : 0
  const trendPeak = trendValues.length > 0 ? Math.max(...trendValues) : 0

  const totals = useMemo(() => {
    const sum = (items: Array<{ Calls: number }>) => items.reduce((acc, item) => acc + item.Calls, 0)
    const approvalTotal = approvals.reduce((acc, item) => acc + item.Count, 0)
    return {
      models: sum(models),
      tools: sum(tools),
      approvals: approvalTotal,
      knowledge: sum(knowledge),
      http: httpRoutes.reduce((acc, item) => acc + item.Calls, 0),
    }
  }, [approvals, httpRoutes, knowledge, models, tools])

  const mcp = query.data?.MCP
  const mcpTone: BadgeTone = !mcp?.Enabled ? 'muted' : mcp.Healthy ? 'good' : 'bad'

  if (query.isLoading) {
    return (
      <Panel>
        <PanelHead title={t('observability.panel.title')} subtitle={t('observability.panel.loading')} />
        <TableSkeleton rows={5} />
      </Panel>
    )
  }

  if (query.isError) {
    return (
      <Panel>
        <PanelHead title={t('observability.panel.title')} subtitle={t('observability.panel.loadFailed')} />
        <EmptyState
          icon={<IconActivity size={20} stroke={1.7} />}
          title={t('observability.errorTitle')}
          hint={errorText(query.error)}
        />
      </Panel>
    )
  }

  return (
    <>
      <div className="grid gap-3 md:grid-cols-3 xl:grid-cols-6">
        <div className="rounded-[12px] border border-border bg-surface p-4">
          <div className="flex items-center gap-2 text-[13px] font-medium text-foreground">
            <IconHeartbeat size={15} stroke={1.8} className="text-primary" />
            {t('observability.mcp.title')}
          </div>
          <div className="mt-2 flex items-center gap-2">
            <StatusBadge tone={mcpTone}>
              {!mcp?.Enabled
                ? t('observability.mcp.disabled')
                : mcp.Healthy
                  ? t('observability.mcp.healthy')
                  : t('observability.mcp.unavailable')}
            </StatusBadge>
            <span className="text-[12px] text-subtle">
              {t('observability.mcp.toolCount', { count: mcp?.Tools ?? 0 })}
            </span>
          </div>
          <p className="mt-2 text-[11px] text-subtle">
            {t('observability.mcp.lastCall', { time: timeText(mcp?.LastCallAt ?? '') })}
          </p>
          {mcp?.LastError ? (
            <p className="mt-1 break-words text-[11px] text-danger">{mcp.LastError}</p>
          ) : null}
        </div>

        <Kpi
          label={t('observability.kpi.models')}
          value={totals.models}
          foot={t('observability.kpi.modelsFoot', { count: models.length })}
        />
        <Kpi
          label={t('observability.kpi.tools')}
          value={totals.tools}
          foot={t('observability.kpi.toolsFoot', { count: tools.length })}
        />
        <Kpi
          label={t('observability.kpi.approvals')}
          value={totals.approvals}
          foot={t('observability.kpi.approvalsFoot', { count: approvals.length })}
        />
        <Kpi
          label={t('observability.kpi.knowledge')}
          value={totals.knowledge}
          foot={t('observability.kpi.knowledgeFoot', { count: knowledge.length })}
        />
        <Kpi
          label={t('observability.kpi.http')}
          value={totals.http}
          foot={t('observability.kpi.httpFoot', { count: httpRoutes.length })}
        />
      </div>

      <Panel>
        <PanelHead
          title={t('observability.trend.title')}
          subtitle={
            query.data?.TrendWindowSeconds
              ? t('observability.trend.subtitle', {
                  window: windowLabel(query.data.TrendWindowSeconds),
                  interval: query.data.TrendIntervalSeconds,
                })
              : t('observability.trend.subtitleWaiting')
          }
          actions={
            <div className="flex flex-wrap items-center gap-1">
              {trendWindows.map(seconds => (
                <button
                  key={seconds}
                  type="button"
                  className={clsx('btn btn-xs', activeWindow === seconds && 'btn-primary')}
                  disabled={query.isFetching && windowSeconds === seconds}
                  onClick={() => setWindowSeconds(seconds)}
                >
                  {windowLabel(seconds)}
                </button>
              ))}
            </div>
          }
        />
        <div className="flex flex-wrap items-center gap-1 px-4 pb-2">
          {trendAreas.map(area => (
            <button
              key={area.Key}
              type="button"
              className={clsx('btn btn-xs', activeArea === area.Key && 'btn-primary')}
              onClick={() => setAreaKey(area.Key)}
            >
              {area.Label}
            </button>
          ))}
        </div>
        <div className="px-4">
          <TrendChart
            points={trendPoints}
            height={160}
            emptyText={t('observability.trend.empty')}
          />
        </div>
        <div className="flex flex-wrap items-center gap-4 border-t border-border px-4 py-2 text-[11px] text-subtle">
          <span>{t('observability.trend.current', { value: secondsText(trendCurrent) })}</span>
          <span>{t('observability.trend.peak', { value: secondsText(trendPeak) })}</span>
          <span>{t('observability.trend.points', { count: trendPoints.length })}</span>
          <span className="ml-auto">{t('observability.trend.hint')}</span>
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title={t('observability.mcpTools.title')}
          subtitle={t('observability.mcpTools.subtitle')}
        />
        <div className="overflow-x-auto">
          {mcpTools.length === 0 ? (
            <p className="px-4 py-4 text-[12px] text-subtle">{t('observability.mcpTools.empty')}</p>
          ) : (
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('observability.col.tool')}</th>
                  <th className="cell-num">{t('observability.col.calls')}</th>
                  <th className="cell-num">{t('observability.col.errors')}</th>
                  <th className="cell-num">{t('observability.col.errorRate')}</th>
                  <th className="cell-num">{t('observability.col.avgLatency')}</th>
                  <th className="cell-num">P95</th>
                </tr>
              </thead>
              <tbody>
                {mcpTools.map(item => (
                  <tr key={item.Tool}>
                    <td className="cell-id font-mono text-[11.5px]">{item.Tool}</td>
                    <td className="cell-num">{item.Calls}</td>
                    <td className="cell-num">{item.Errors}</td>
                    <td className="cell-num">{rateText(item.Errors, item.Calls)}</td>
                    <td className="cell-num">{latencyText(item.Latency)}</td>
                    <td className="cell-num">{p95Text(item.Latency)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </Panel>

      <Panel>
        <PanelHead title={t('observability.models.title')} subtitle={t('observability.models.subtitle')} />
        <div className="overflow-x-auto">
          {models.length === 0 ? (
            <p className="px-4 py-4 text-[12px] text-subtle">{t('observability.models.empty')}</p>
          ) : (
            <table className="gs-table">
              <thead>
                <tr>
                  <th>Provider</th>
                  <th>{t('observability.models.col.model')}</th>
                  <th>{t('observability.models.col.role')}</th>
                  <th className="cell-num">{t('observability.col.calls')}</th>
                  <th className="cell-num">{t('observability.col.errorRate')}</th>
                  <th className="cell-num">{t('observability.models.col.tokens')}</th>
                  <th className="cell-num">{t('observability.col.avgLatency')}</th>
                  <th className="cell-num">P95</th>
                </tr>
              </thead>
              <tbody>
                {models.map(item => (
                  <tr key={`${item.Provider}/${item.Model}/${item.Role}`}>
                    <td className="cell-id font-mono text-[11.5px]">{item.Provider}</td>
                    <td className="font-mono text-[11.5px]">{item.Model}</td>
                    <td>{item.Role}</td>
                    <td className="cell-num">{item.Calls}</td>
                    <td className="cell-num">{rateText(item.Errors, item.Calls)}</td>
                    <td className="cell-num">
                      {tokenText(item.PromptTokens)} / {tokenText(item.CompletionTokens)}
                    </td>
                    <td className="cell-num">{latencyText(item.Latency)}</td>
                    <td className="cell-num">{p95Text(item.Latency)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </Panel>

      <div className="grid gap-5 xl:grid-cols-2">
        <Panel>
          <PanelHead title={t('observability.tools.title')} subtitle={t('observability.tools.subtitle')} />
          <div className="overflow-x-auto">
            {tools.length === 0 ? (
              <p className="px-4 py-4 text-[12px] text-subtle">{t('observability.tools.empty')}</p>
            ) : (
              <table className="gs-table">
                <thead>
                  <tr>
                    <th>{t('observability.col.tool')}</th>
                    <th className="cell-num">{t('observability.col.calls')}</th>
                    <th className="cell-num">{t('observability.col.errorRate')}</th>
                    <th className="cell-num">{t('observability.col.avgLatency')}</th>
                    <th className="cell-num">P95</th>
                  </tr>
                </thead>
                <tbody>
                  {tools.map(item => (
                    <tr key={item.Tool}>
                      <td className="cell-id font-mono text-[11.5px]">{item.Tool}</td>
                      <td className="cell-num">{item.Calls}</td>
                      <td className="cell-num">{rateText(item.Errors, item.Calls)}</td>
                      <td className="cell-num">{latencyText(item.Latency)}</td>
                      <td className="cell-num">{p95Text(item.Latency)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        </Panel>

        <Panel>
          <PanelHead
            title={t('observability.approvals.title')}
            subtitle={t('observability.approvals.subtitle')}
          />
          <div className="overflow-x-auto">
            {approvals.length === 0 ? (
              <p className="px-4 py-4 text-[12px] text-subtle">{t('observability.approvals.empty')}</p>
            ) : (
              <table className="gs-table">
                <thead>
                  <tr>
                    <th>{t('observability.approvals.col.decision')}</th>
                    <th className="cell-num">{t('observability.approvals.col.count')}</th>
                    <th className="cell-num">{t('observability.approvals.col.share')}</th>
                  </tr>
                </thead>
                <tbody>
                  {approvals.map(item => {
                    const share = totals.approvals > 0 ? (item.Count / totals.approvals) * 100 : 0
                    return (
                      <tr key={item.Decision}>
                        <td>{t(DECISION_LABEL[item.Decision] ?? item.Decision)}</td>
                        <td className="cell-num">{item.Count}</td>
                        <td className="cell-num">
                          <div className="flex items-center justify-end gap-1.5">
                            <div className="h-1 w-16 overflow-hidden rounded-full bg-muted">
                              <div
                                className="h-full rounded-full bg-primary"
                                style={{ width: `${Math.min(100, Math.round(share))}%` }}
                              />
                            </div>
                            <span className="w-10 text-right tabular-nums">{share.toFixed(1)}%</span>
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            )}
          </div>
        </Panel>
      </div>

      <Panel>
        <PanelHead
          title={t('observability.knowledge.title')}
          subtitle={t('observability.knowledge.subtitle')}
        />
        <div className="overflow-x-auto">
          {knowledge.length === 0 ? (
            <p className="px-4 py-4 text-[12px] text-subtle">{t('observability.knowledge.empty')}</p>
          ) : (
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('observability.knowledge.col.op')}</th>
                  <th className="cell-num">{t('observability.col.calls')}</th>
                  <th className="cell-num">{t('observability.col.errorRate')}</th>
                  <th className="cell-num">{t('observability.knowledge.col.hits')}</th>
                  <th className="cell-num">{t('observability.col.avgLatency')}</th>
                  <th className="cell-num">P95</th>
                </tr>
              </thead>
              <tbody>
                {knowledge.map(item => (
                  <tr key={item.Operation}>
                    <td className="cell-id font-mono text-[11.5px]">{item.Operation}</td>
                    <td className="cell-num">{item.Calls}</td>
                    <td className="cell-num">{rateText(item.Errors, item.Calls)}</td>
                    <td className="cell-num">{item.Hits}</td>
                    <td className="cell-num">{latencyText(item.Latency)}</td>
                    <td className="cell-num">{p95Text(item.Latency)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title={t('observability.http.title')}
          subtitle={
            <span className="flex items-center gap-1.5">
              <IconClock size={12} stroke={1.8} />
              {t('observability.http.subtitle', { seconds: POLL_MS / 1000 })}
            </span>
          }
          actions={
            <span className="flex items-center gap-1.5 text-[11px] text-subtle">
              <IconChartDots size={13} stroke={1.8} />
              {t('observability.http.actions')}
            </span>
          }
        />
        <div className="overflow-x-auto">
          {httpRoutes.length === 0 ? (
            <p className="px-4 py-4 text-[12px] text-subtle">{t('observability.http.empty')}</p>
          ) : (
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('observability.http.col.method')}</th>
                  <th>{t('observability.http.col.route')}</th>
                  <th>{t('observability.http.col.status')}</th>
                  <th className="cell-num">{t('observability.col.calls')}</th>
                  <th className="cell-num">{t('observability.col.avgLatency')}</th>
                  <th className="cell-num">P95</th>
                </tr>
              </thead>
              <tbody>
                {httpRoutes.map(item => (
                  <tr key={`${item.Method} ${item.Route} ${item.Status}`}>
                    <td className="font-mono text-[11.5px]">{item.Method}</td>
                    <td className="cell-id font-mono text-[11.5px]">{item.Route}</td>
                    <td>
                      <StatusBadge tone={statusTone(item.Status)}>{item.Status}</StatusBadge>
                    </td>
                    <td className="cell-num">{item.Calls}</td>
                    <td className="cell-num">{latencyText(item.Latency)}</td>
                    <td className="cell-num">{p95Text(item.Latency)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </Panel>
    </>
  )
}
