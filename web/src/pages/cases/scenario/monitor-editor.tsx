import { IconPlus, IconTrash } from '@tabler/icons-react'
import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import type { V1FlowAbortOnFailConfig, V1FlowBreakpointConfig, V1FlowMonitorConfig, V1FlowMonitorMetric } from '@/lib/api/business'

/** 被测服务指标：Prometheus 地址 + 若干 PromQL；压测结束后拉回与延迟做关联 */
export function MonitorEditor({
  value,
  onChange,
}: {
  value?: V1FlowMonitorConfig
  onChange: (next: V1FlowMonitorConfig | undefined) => void
}) {
  const { t } = useI18n()
  const metrics = value?.metrics ?? []
  const commit = (part: Partial<V1FlowMonitorConfig>) => {
    const next = { ...value, ...part }
    // 地址与指标都清空就去掉整段，避免留下一份校验必败的空配置
    onChange(!next.prometheus && !(next.metrics ?? []).length ? undefined : next)
  }
  const patchMetric = (index: number, part: Partial<V1FlowMonitorMetric>) =>
    commit({ metrics: metrics.map((item, i) => (i === index ? { ...item, ...part } : item)) })

  return (
    <div className="flex flex-col gap-2">
      <input
        className="input h-8 font-mono text-[11px]"
        value={value?.prometheus ?? ''}
        placeholder="http://prometheus:9090"
        onChange={event => commit({ prometheus: event.target.value.trim() })}
      />
      {metrics.map((metric, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <input
            className="input h-7 w-[22%] shrink-0 text-[11px]"
            value={metric.name ?? ''}
            placeholder={t('cases.settings.monitor.name')}
            onChange={event => patchMetric(index, { name: event.target.value })}
          />
          <input
            className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
            value={metric.query ?? ''}
            placeholder='sum(rate(process_cpu_seconds_total{job="order"}[30s]))'
            onChange={event => patchMetric(index, { query: event.target.value })}
          />
          <input
            className="input h-7 w-[12%] shrink-0 text-[11px]"
            value={metric.unit ?? ''}
            placeholder={t('cases.settings.monitor.unit')}
            onChange={event => patchMetric(index, { unit: event.target.value })}
          />
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title={t('cases.settings.monitor.remove')}
            onClick={() => commit({ metrics: metrics.filter((_, i) => i !== index) })}
          >
            <IconTrash size={12} stroke={1.8} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        disabled={metrics.length >= 12}
        onClick={() => commit({ metrics: [...metrics, { name: '', query: '' }] })}
      >
        <IconPlus size={12} stroke={1.8} /> {t('cases.settings.monitor.add')}
      </button>
    </div>
  )
}

/** 阈值熔断与 Apdex：运行中每秒判定达标线，不达标即停 */
export function AbortEditor({
  abort,
  apdexT,
  onChange,
}: {
  abort?: V1FlowAbortOnFailConfig
  apdexT?: string
  onChange: (part: { abort_on_fail?: V1FlowAbortOnFailConfig; apdex_t?: string }) => void
}) {
  const { t } = useI18n()
  const enabled = abort?.enabled ?? false
  return (
    <div className="grid gap-3 sm:grid-cols-3">
      <Field label={t('cases.settings.abort.title')} hint={t('cases.settings.abort.hint')}>
        <label className="flex h-8 w-fit items-center gap-2 text-xs text-muted-fg">
          <input
            type="checkbox"
            className="size-3.5 accent-[var(--primary)]"
            checked={enabled}
            onChange={event =>
              onChange({ abort_on_fail: event.target.checked ? { ...abort, enabled: true } : undefined })
            }
          />
          {t('cases.settings.abort.enable')}
        </label>
      </Field>
      {enabled ? (
        <>
          <Field label={t('cases.settings.abort.delay')}>
            <input
              className="input h-8 font-mono text-[11px]"
              value={abort?.delay ?? ''}
              placeholder="10s"
              onChange={event => onChange({ abort_on_fail: { ...abort, delay: event.target.value.trim() || undefined } })}
            />
          </Field>
          <Field label={t('cases.settings.abort.minRequests')}>
            <input
              className="input h-8"
              type="number"
              min={0}
              value={Number(abort?.min_requests ?? 0) || ''}
              placeholder="100"
              onChange={event => {
                const n = Math.max(0, Math.floor(Number(event.target.value) || 0))
                onChange({ abort_on_fail: { ...abort, min_requests: n ? String(n) : undefined } })
              }}
            />
          </Field>
        </>
      ) : null}
      <Field label={t('cases.settings.apdexT')} hint={t('cases.settings.apdexTHint')}>
        <input
          className="input h-8 font-mono text-[11px]"
          value={apdexT ?? ''}
          placeholder="500ms"
          onChange={event => onChange({ apdex_t: event.target.value.trim() || undefined })}
        />
      </Field>
    </div>
  )
}

/** 破坏点测试：配合并发或速率爬升一直加压，窗口 P95 或错误率连续越线就自动停止 */
export function BreakpointEditor({
  value,
  onChange,
}: {
  value?: V1FlowBreakpointConfig
  onChange: (value?: V1FlowBreakpointConfig) => void
}) {
  const { t } = useI18n()
  const enabled = value?.enabled ?? false
  const text = (key: 'p95' | 'sustain' | 'delay', placeholder: string) => (
    <Field label={t(`cases.settings.breakpoint.${key}`)}>
      <input
        className="input h-8 font-mono text-[11px]"
        value={value?.[key] ?? ''}
        placeholder={placeholder}
        onChange={event => onChange({ ...value, [key]: event.target.value.trim() || undefined })}
      />
    </Field>
  )
  return (
    <div className="flex flex-col gap-2">
      <Field label={t('cases.settings.breakpoint.title')} hint={t('cases.settings.breakpoint.hint')}>
        <label className="flex h-8 w-fit items-center gap-2 text-xs text-muted-fg">
          <input
            type="checkbox"
            className="size-3.5 accent-[var(--primary)]"
            checked={enabled}
            onChange={event => onChange(event.target.checked ? { ...value, enabled: true } : undefined)}
          />
          {t('cases.settings.breakpoint.enable')}
        </label>
      </Field>
      {enabled ? (
        <div className="grid gap-3 sm:grid-cols-4">
          {text('p95', '800ms')}
          <Field label={t('cases.settings.breakpoint.errorRate')}>
            <input
              className="input h-8"
              type="number"
              min={0}
              max={100}
              step={0.1}
              value={value?.error_rate ? Number((value.error_rate * 100).toFixed(2)) : ''}
              placeholder="5"
              onChange={event => {
                const pct = Math.min(100, Math.max(0, Number(event.target.value) || 0))
                onChange({ ...value, error_rate: pct ? pct / 100 : undefined })
              }}
            />
          </Field>
          {text('sustain', '3s')}
          {text('delay', '10s')}
        </div>
      ) : null}
    </div>
  )
}
