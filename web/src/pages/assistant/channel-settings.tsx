import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconPlus, IconTrash } from '@tabler/icons-react'
import { toast } from 'sonner'
import {
  api,
  errorText,
  type AssistantBudget,
  type AssistantChannel,
  type AssistantChannelStats,
} from '@/lib/api'
import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import { formatCost, formatTokens } from './hooks/assistant-utils'

/** 用量统计的时间区间选项 */
const USAGE_RANGES = [
  { value: 'today', labelKey: 'assistant.channel.range.today' },
  { value: '7d', labelKey: 'assistant.channel.range.7d' },
  { value: '30d', labelKey: 'assistant.channel.range.30d' },
  { value: 'month', labelKey: 'assistant.channel.range.month' },
  { value: 'all', labelKey: 'assistant.channel.range.all' },
]

/** 通道草稿：密钥留空表示沿用旧密钥 */
interface ChannelDraft {
  id: string
  name: string
  base_url: string
  model: string
  api_key: string
  api_key_set: boolean
  roles: string
  priority: string
  weight: string
  enabled: boolean
  failure_threshold: string
  cooldown_seconds: string
}

function toDraft(channel: AssistantChannel): ChannelDraft {
  return {
    id: channel.id,
    name: channel.name ?? '',
    base_url: channel.base_url,
    model: channel.model,
    api_key: '',
    api_key_set: Boolean(channel.api_key_set),
    roles: (channel.roles ?? []).join(','),
    priority: String(channel.priority ?? 0),
    weight: String(channel.weight ?? 1),
    enabled: channel.enabled,
    failure_threshold: String(channel.failure_threshold ?? 0),
    cooldown_seconds: String(channel.cooldown_seconds ?? 0),
  }
}

function splitList(raw: string): string[] {
  return raw
    .split(/[,，]/)
    .map(item => item.trim())
    .filter(Boolean)
}

function toChannel(draft: ChannelDraft): AssistantChannel {
  return {
    id: draft.id.trim(),
    name: draft.name.trim() || undefined,
    base_url: draft.base_url.trim(),
    model: draft.model.trim(),
    api_key: draft.api_key.trim() || undefined,
    roles: splitList(draft.roles),
    priority: Number(draft.priority) || 0,
    weight: Number(draft.weight) || 1,
    enabled: draft.enabled,
    failure_threshold: Number(draft.failure_threshold) || 0,
    cooldown_seconds: Number(draft.cooldown_seconds) || 0,
  }
}

function emptyChannel(index: number): ChannelDraft {
  return {
    id: `channel-${index + 1}`,
    name: '',
    base_url: '',
    model: '',
    api_key: '',
    api_key_set: false,
    roles: '',
    priority: '0',
    weight: '1',
    enabled: true,
    failure_threshold: '0',
    cooldown_seconds: '0',
  }
}

/** 多模型通道、token 预算与用量：挂在模型设置抽屉里 */
export function ChannelSettingsPanel() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const channelsQuery = useQuery({ queryKey: ['assistant-channels'], queryFn: api.assistantChannels })
  const [usageRange, setUsageRange] = useState('all')
  const usageQuery = useQuery({
    queryKey: ['assistant-usage', usageRange],
    queryFn: () => api.assistantUsage(usageRange),
  })

  const [channels, setChannels] = useState<ChannelDraft[]>([])
  const [daily, setDaily] = useState('0')
  const [monthly, setMonthly] = useState('0')
  const [sessionLimit, setSessionLimit] = useState('0')

  const data = channelsQuery.data
  useEffect(() => {
    if (!data) return
    setChannels((data.channels ?? []).map(toDraft))
    const budget = data.budget ?? ({} as AssistantBudget)
    setDaily(String(budget.daily_token_limit ?? 0))
    setMonthly(String(budget.monthly_token_limit ?? 0))
    setSessionLimit(String(budget.session_token_limit ?? 0))
  }, [data])

  const saveMutation = useMutation({
    mutationFn: () =>
      api.saveAssistantChannels({
        channels: channels.map(toChannel),
        daily_token_limit: Number(daily) || 0,
        monthly_token_limit: Number(monthly) || 0,
        session_token_limit: Number(sessionLimit) || 0,
      }),
    onSuccess: () => {
      toast.success(t('assistant.channel.toast.saved'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-channels'] })
      void queryClient.invalidateQueries({ queryKey: ['assistant-settings'] })
      void queryClient.invalidateQueries({ queryKey: ['assistant-usage'] })
    },
    onError: error => toast.error(t('assistant.settings.toast.saveFailed', { error: errorText(error) })),
  })

  const patchChannel = (index: number, patch: Partial<ChannelDraft>) => {
    setChannels(previous => previous.map((item, position) => (position === index ? { ...item, ...patch } : item)))
  }

  const statsById = new Map<string, AssistantChannelStats>()
  for (const stat of data?.stats ?? []) statsById.set(stat.id, stat)
  const usage = usageQuery.data?.usage
  const series = usage?.time_series ?? []
  const seriesPeak = Math.max(1, ...series.map(point => point.total_tokens))

  return (
    <div className="flex flex-col gap-4 border-t border-border pt-4">
      <div className="flex items-center justify-between">
        <div>
          <h4 className="text-sm font-medium">{t('assistant.channel.head.title')}</h4>
          <p className="text-xs text-subtle">{t('assistant.channel.head.subtitle')}</p>
        </div>
        <button
          type="button"
          className="btn btn-xs btn-ghost"
          onClick={() => setChannels(previous => [...previous, emptyChannel(previous.length)])}
        >
          <IconPlus size={13} stroke={1.9} /> {t('assistant.channel.action.addChannel')}
        </button>
      </div>

      {channelsQuery.isPending ? (
        <p className="text-xs text-subtle">{t('assistant.channel.loading')}</p>
      ) : channelsQuery.isError ? (
        <p className="text-xs text-[var(--danger)]">
          {t('assistant.channel.loadFailed', { error: errorText(channelsQuery.error) })}
        </p>
      ) : channels.length === 0 ? (
        <p className="text-xs text-subtle">{t('assistant.channel.empty')}</p>
      ) : (
        <div className="flex flex-col gap-2">
          {channels.map((channel, index) => {
            const stat = statsById.get(channel.id)
            return (
              <div key={`${channel.id}-${index}`} className="rounded-lg border border-border bg-surface p-3">
                <div className="flex items-center gap-2">
                  <label className="flex items-center gap-1.5 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      checked={channel.enabled}
                      onChange={event => patchChannel(index, { enabled: event.target.checked })}
                    />
                    {t('assistant.channel.field.enabled')}
                  </label>
                  <input
                    className="input mono h-7 min-w-0 flex-1 text-xs"
                    value={channel.id}
                    placeholder={t('assistant.channel.placeholder.id')}
                    onChange={event => patchChannel(index, { id: event.target.value })}
                  />
                  <input
                    className="input h-7 min-w-0 flex-1 text-xs"
                    value={channel.name}
                    placeholder={t('assistant.channel.placeholder.name')}
                    onChange={event => patchChannel(index, { name: event.target.value })}
                  />
                  <button
                    type="button"
                    className="btn-remove"
                    aria-label={t('assistant.channel.aria.deleteChannel')}
                    onClick={() => setChannels(previous => previous.filter((_, position) => position !== index))}
                  >
                    <IconTrash size={13} stroke={1.8} />
                  </button>
                </div>

                <div className="mt-2 grid grid-cols-2 gap-2">
                  <input
                    className="input mono h-7 text-xs"
                    value={channel.base_url}
                    placeholder="https://api.example.com/v1"
                    onChange={event => patchChannel(index, { base_url: event.target.value })}
                  />
                  <input
                    className="input mono h-7 text-xs"
                    value={channel.model}
                    placeholder={t('assistant.channel.placeholder.model')}
                    onChange={event => patchChannel(index, { model: event.target.value })}
                  />
                  <input
                    className="input mono h-7 text-xs"
                    type="password"
                    autoComplete="off"
                    value={channel.api_key}
                    placeholder={
                      channel.api_key_set
                        ? t('assistant.channel.placeholder.keySet')
                        : t('assistant.channel.placeholder.apiKey')
                    }
                    onChange={event => patchChannel(index, { api_key: event.target.value })}
                  />
                  <input
                    className="input mono h-7 text-xs"
                    value={channel.roles}
                    placeholder={t('assistant.channel.placeholder.roles')}
                    onChange={event => patchChannel(index, { roles: event.target.value })}
                  />
                  <div className="grid grid-cols-4 gap-1.5">
                    <input
                      className="input h-7 text-xs"
                      type="number"
                      min={0}
                      title={t('assistant.channel.field.priority.title')}
                      placeholder={t('assistant.channel.field.priority.placeholder')}
                      value={channel.priority}
                      onChange={event => patchChannel(index, { priority: event.target.value })}
                    />
                    <input
                      className="input h-7 text-xs"
                      type="number"
                      min={1}
                      title={t('assistant.channel.field.weight.title')}
                      placeholder={t('assistant.channel.field.weight.placeholder')}
                      value={channel.weight}
                      onChange={event => patchChannel(index, { weight: event.target.value })}
                    />
                    <input
                      className="input h-7 text-xs"
                      type="number"
                      min={0}
                      title={t('assistant.channel.field.threshold.title')}
                      placeholder={t('assistant.channel.field.threshold.placeholder')}
                      value={channel.failure_threshold}
                      onChange={event => patchChannel(index, { failure_threshold: event.target.value })}
                    />
                    <input
                      className="input h-7 text-xs"
                      type="number"
                      min={0}
                      title={t('assistant.channel.field.cooldown.title')}
                      placeholder={t('assistant.channel.field.cooldown.placeholder')}
                      value={channel.cooldown_seconds}
                      onChange={event => patchChannel(index, { cooldown_seconds: event.target.value })}
                    />
                  </div>
                  <div className="flex items-center gap-2 text-[11px] text-subtle">
                    {stat ? (
                      <>
                        <span>{t('assistant.channel.stat.requests', { count: stat.requests })}</span>
                        <span>{t('assistant.channel.stat.failures', { count: stat.failures })}</span>
                        <span>{t('assistant.channel.stat.circuitOpens', { count: stat.circuit_opens })}</span>
                        {stat.circuit_open ? (
                          <span className="text-danger">{t('assistant.channel.stat.circuitOpen')}</span>
                        ) : null}
                      </>
                    ) : (
                      <span>{t('assistant.channel.stat.none')}</span>
                    )}
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      )}

      <div className="grid grid-cols-3 gap-2">
        <Field label={t('assistant.channel.budget.daily.label')} hint={t('assistant.channel.budget.hint')}>
          <input
            className="input"
            type="number"
            min={0}
            value={daily}
            onChange={event => setDaily(event.target.value)}
          />
        </Field>
        <Field label={t('assistant.channel.budget.monthly.label')} hint={t('assistant.channel.budget.hint')}>
          <input
            className="input"
            type="number"
            min={0}
            value={monthly}
            onChange={event => setMonthly(event.target.value)}
          />
        </Field>
        <Field label={t('assistant.channel.budget.session.label')} hint={t('assistant.channel.budget.hint')}>
          <input
            className="input"
            type="number"
            min={0}
            value={sessionLimit}
            onChange={event => setSessionLimit(event.target.value)}
          />
        </Field>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-xs text-subtle">
          {usage
            ? t('assistant.channel.usage.summary', {
                total: formatTokens(usage.total_tokens),
                cost: formatCost(usage.total_cost_usd),
                today: formatTokens(usage.today_tokens),
                month: formatTokens(usage.month_tokens),
              })
            : t('assistant.channel.usage.none')}
        </span>
        <div className="flex flex-wrap items-center gap-1">
          {USAGE_RANGES.map(item => (
            <button
              key={item.value}
              type="button"
              className={`btn btn-xs ${usageRange === item.value ? 'btn-primary' : 'btn-ghost'}`}
              onClick={() => setUsageRange(item.value)}
            >
              {t(item.labelKey)}
            </button>
          ))}
          <button
            type="button"
            className="btn btn-xs btn-primary ml-1"
            disabled={saveMutation.isPending}
            onClick={() => saveMutation.mutate()}
          >
            {saveMutation.isPending
              ? t('assistant.channel.action.saving')
              : t('assistant.channel.action.save')}
          </button>
        </div>
      </div>

      {usage ? (
        <div className="flex flex-col gap-3 rounded-lg border border-border bg-muted px-3 py-2 text-xs text-subtle">
          <div className="flex flex-wrap gap-x-4 gap-y-1">
            <span>{t('assistant.channel.usage.sessions', { count: usage.sessions })}</span>
            <span>{t('assistant.channel.usage.turns', { count: usage.turns })}</span>
            <span>
              {t('assistant.channel.usage.input', { value: formatTokens(usage.prompt_tokens) })}
            </span>
            <span>
              {t('assistant.channel.usage.output', { value: formatTokens(usage.completion_tokens) })}
            </span>
            {usage.active_days ? (
              <span>{t('assistant.channel.usage.activeDays', { count: usage.active_days })}</span>
            ) : null}
            {usage.tokens_per_active_day ? (
              <span>
                {t('assistant.channel.usage.dailyAvg', {
                  value: formatTokens(Math.round(usage.tokens_per_active_day)),
                })}
              </span>
            ) : null}
            <span>
              {t('assistant.channel.usage.cost', { cost: formatCost(usage.total_cost_usd) })}
            </span>
            {usage.cost_quality && (usage.unpriced_tokens ?? 0) > 0 ? (
              <span title={t('assistant.channel.usage.unpricedTip')}>
                {t('assistant.channel.usage.unpricedShare', { share: usage.cost_quality.unpriced })}
              </span>
            ) : null}
          </div>

          {series.length > 0 ? (
            <div>
              <div className="mb-1 flex items-center justify-between text-[11px]">
                <span>{t('assistant.channel.usage.trend')}</span>
                <span>{t('assistant.channel.usage.peak', { value: formatTokens(seriesPeak) })}</span>
              </div>
              <div className="flex h-16 items-end gap-1">
                {series.slice(-30).map(point => (
                  <div
                    key={point.date}
                    className="min-w-[4px] flex-1 rounded-t bg-primary/60"
                    style={{ height: `${Math.max(4, Math.round((point.total_tokens / seriesPeak) * 100))}%` }}
                    title={`${point.date} · ${formatTokens(point.total_tokens)} tokens · ${formatCost(point.cost_usd)}`}
                  />
                ))}
              </div>
            </div>
          ) : null}

          {usage.by_provider && usage.by_provider.length > 0 ? (
            <div>
              <div className="mb-1 text-[11px]">{t('assistant.channel.usage.byProvider')}</div>
              <div className="flex flex-col gap-0.5">
                {usage.by_provider.map(item => (
                  <div key={item.provider} className="flex items-center justify-between gap-2">
                    <span className="truncate">{item.name || item.provider}</span>
                    <span className="mono shrink-0">
                      {formatTokens(item.tokens)} · {formatCost(item.cost_usd)} · {item.share.toFixed(1)}%
                    </span>
                  </div>
                ))}
              </div>
            </div>
          ) : null}

          {usage.by_model && Object.keys(usage.by_model).length > 0 ? (
            <div>
              <div className="mb-1 text-[11px]">{t('assistant.channel.usage.byModel')}</div>
              <div className="flex flex-col gap-0.5">
                {Object.entries(usage.by_model)
                  .sort(([, left], [, right]) => right.total_tokens - left.total_tokens)
                  .map(([model, item]) => (
                    <div key={model} className="flex items-center justify-between gap-2">
                      <span className="mono truncate">
                        {model}
                        {item.priced === false ? (
                          <span className="ml-1 text-[10px]">{t('assistant.channel.usage.unpriced')}</span>
                        ) : null}
                      </span>
                      <span className="mono shrink-0">
                        {formatTokens(item.total_tokens)} · {formatCost(item.cost_usd)}
                      </span>
                    </div>
                  ))}
              </div>
            </div>
          ) : null}

          {usage.top_sessions && usage.top_sessions.length > 0 ? (
            <div>
              <div className="mb-1 text-[11px]">{t('assistant.channel.usage.topSessions')}</div>
              <div className="flex flex-col gap-0.5">
                {usage.top_sessions.map(item => (
                  <div key={item.id} className="flex items-center justify-between gap-2">
                    <span className="truncate">{item.title || item.id}</span>
                    <span className="mono shrink-0">
                      {formatTokens(item.total_tokens)} · {formatCost(item.cost_usd)}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
