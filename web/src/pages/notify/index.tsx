/**
 * 通知机器人
 *
 * 群机器人是压测结果的出口：任务进入终态时把结果摘要推到群里，
 * 谁不用一直盯着控制台也能知道这一轮跑成什么样
 *
 * 交互上按「渠道卡片 + 群聊预览 + 投递时间线」组织：
 * 改任何一项都立刻保存（开关、条件、增删），预览用的是后端同一份模板
 */
import { Select } from '@/components/select'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconPlus, IconRefresh, IconRobot, IconSend, IconTrash } from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { Drawer } from '@/components/drawer'
import { EmptyState, Field, Kpi, Panel, PanelHead, SearchInput, Segmented, TableSkeleton } from '@/components/ui'
import { api, errorText, type NotifyChannel, type NotifyDelivery, type NotifyKind } from '@/lib/api'
import { formatDateTime, formatTimeAgo } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import { badgeClass } from '@/lib/labels'

const KIND_LABEL: Record<string, string> = {
  dingtalk: 'notify.kind.dingtalk',
  wecom: 'notify.kind.wecom',
}

const KIND_SHORT: Record<string, string> = {
  dingtalk: 'notify.kindShort.dingtalk',
  wecom: 'notify.kindShort.wecom',
}

// 品牌色只用于卡片头像与边框：面板本身仍跟随主题，深浅色都不突兀
const KIND_GRADIENT: Record<string, string> = {
  dingtalk: 'linear-gradient(135deg,#1677ff,#7cc4ff)',
  wecom: 'linear-gradient(135deg,#07c160,#7beaa8)',
}

const EVENT_LABEL: Record<string, string> = {
  task_completed: 'notify.event.taskCompleted',
  task_failed: 'notify.event.taskFailed',
  task_stopped: 'notify.event.taskStopped',
  test: 'notify.event.test',
}

const CHANNEL_FILTERS: Array<{ value: 'all' | 'enabled' | 'disabled'; label: string }> = [
  { value: 'all', label: 'notify.filter.all' },
  { value: 'enabled', label: 'notify.filter.enabled' },
  { value: 'disabled', label: 'notify.filter.disabled' },
]

function eventTone(event: string): 'good' | 'bad' | 'info' | 'muted' {
  switch (event) {
    case 'task_completed':
      return 'good'
    case 'task_failed':
      return 'bad'
    case 'task_stopped':
      return 'muted'
    default:
      return 'info'
  }
}

/** 极简 markdown 渲染：只认标题、列表、行内代码与链接，够展示模板文案 */
function renderInline(text: string, prefix: string): ReactNode[] {
  const nodes: ReactNode[] = []
  const pattern = /(`[^`]+`|\[[^\]]+\]\([^)]+\))/
  let rest = text
  let index = 0
  while (rest.length > 0) {
    const match = pattern.exec(rest)
    if (!match) {
      nodes.push(rest)
      break
    }
    if (match.index > 0) nodes.push(rest.slice(0, match.index))
    const token = match[0]
    if (token.startsWith('`')) {
      nodes.push(
        <code
          key={`${prefix}-${index++}`}
          className="rounded bg-black/10 px-1 py-0.5 font-mono text-[11px]"
        >
          {token.slice(1, -1)}
        </code>,
      )
    } else {
      const label = token.slice(1, token.indexOf(']'))
      const href = token.slice(token.indexOf('](') + 2, -1)
      nodes.push(
        <a
          key={`${prefix}-${index++}`}
          href={href}
          target="_blank"
          rel="noreferrer"
          className="text-primary hover:underline"
        >
          {label}
        </a>,
      )
    }
    rest = rest.slice(match.index + token.length)
  }
  return nodes
}

/** 群聊气泡里的消息体 */
function MessageBody({ markdown }: { markdown: string }) {
  return (
    <div className="flex flex-col gap-1.5">
      {markdown.split('\n').map((line, index) => {
        if (!line.trim()) return null
        const key = `line-${index}`
        if (line.startsWith('## ')) {
          return (
            <p key={key} className="text-[13px] font-semibold text-foreground">
              {renderInline(line.slice(3), key)}
            </p>
          )
        }
        if (line.startsWith('- ')) {
          return (
            <div key={key} className="flex gap-1.5 text-xs leading-relaxed text-muted-fg">
              <span className="mt-[7px] h-1 w-1 shrink-0 rounded-full bg-current" />
              <span className="min-w-0">{renderInline(line.slice(2), key)}</span>
            </div>
          )
        }
        return (
          <p key={key} className="text-xs text-muted-fg">
            {renderInline(line, key)}
          </p>
        )
      })}
    </div>
  )
}

/** 渠道卡片：头像、开关、条件、掩码地址与操作 */
function ChannelCard({
  channel,
  busy,
  onToggle,
  onEdit,
  onTest,
  onDelete,
}: {
  channel: NotifyChannel
  busy: boolean
  onToggle: () => void
  onEdit: () => void
  onTest: () => void
  onDelete: () => void
}) {
  const { t } = useI18n()
  const kind = channel.kind ?? 'wecom'
  return (
    <div
      className={clsx(
        'group relative cursor-pointer overflow-hidden rounded-[12px] border border-border bg-card p-3.5 transition',
        channel.enabled ? 'shadow-sm hover:shadow-md' : 'opacity-70 hover:opacity-90',
      )}
      title={t('notify.card.editTitle')}
      onClick={onEdit}
    >
      <span
        className="absolute inset-x-0 top-0 h-[3px]"
        style={{ background: KIND_GRADIENT[kind] ?? KIND_GRADIENT.wecom }}
      />
      <div className="flex items-start gap-3">
        <span
          className="grid h-10 w-10 shrink-0 place-items-center rounded-[10px] text-[15px] font-bold text-white shadow-sm"
          style={{ background: KIND_GRADIENT[kind] ?? KIND_GRADIENT.wecom }}
        >
          {KIND_SHORT[kind] ? t(KIND_SHORT[kind]) : t('notify.kindShort.fallback')}
        </span>
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <div className="flex items-center gap-2">
            <span className="truncate text-sm font-semibold">{channel.name}</span>
            <span className={clsx(badgeClass(channel.enabled ? 'good' : 'muted'))}>
              <span className="dot" />
              {channel.enabled ? t('notify.card.enabled') : t('notify.card.disabled')}
            </span>
          </div>
          <span className="text-xs text-subtle">
            {KIND_LABEL[kind] ? t(KIND_LABEL[kind]) : kind}
          </span>
          <span className="truncate font-mono text-[11px] text-subtle" title={channel.url}>
            {channel.url || t('notify.card.noWebhook')}
          </span>
        </div>
        <label className="switch shrink-0" onClick={event => event.stopPropagation()}>
          <input type="checkbox" checked={channel.enabled} disabled={busy} onChange={onToggle} />
          <span className="track" />
        </label>
      </div>

      <div className="mt-3 flex items-center justify-between gap-2">
        <span className={clsx(badgeClass(channel.on === 'failure' ? 'warn' : 'info'))}>
          <span className="dot" />
          {channel.on === 'failure' ? t('notify.card.onFailure') : t('notify.card.onAlways')}
        </span>
        <div className="flex items-center gap-1" onClick={event => event.stopPropagation()}>
          <button type="button" className="btn btn-xs btn-ghost" disabled={busy} onClick={onTest}>
            <IconSend size={12} stroke={1.9} /> {t('notify.card.test')}
          </button>
          <button type="button" className="btn btn-xs btn-ghost" onClick={onEdit}>
            {t('notify.card.edit')}
          </button>
          <button type="button" className="btn btn-xs btn-ghost" onClick={onDelete}>
            <IconTrash size={12} stroke={1.9} />
          </button>
        </div>
      </div>
    </div>
  )
}

interface ChannelDraft {
  id: string
  name: string
  kind: NotifyKind
  url: string
  on: 'always' | 'failure'
  enabled: boolean
}

const EMPTY_CHANNEL: ChannelDraft = {
  id: '',
  name: '',
  kind: 'wecom',
  url: '',
  on: 'always',
  enabled: true,
}

/** 渠道编辑弹窗：新建时可直接发测试，确认 webhook 可用再保存 */
function ChannelDialog({
  open,
  channel,
  pending,
  onClose,
  onSubmit,
  onTest,
}: {
  open: boolean
  channel: NotifyChannel | null
  pending: boolean
  onClose: () => void
  onSubmit: (draft: ChannelDraft) => void
  onTest: (draft: ChannelDraft) => void
}) {
  const { t } = useI18n()
  const [draft, setDraft] = useState<ChannelDraft>(EMPTY_CHANNEL)

  useEffect(() => {
    if (!open) return
    setDraft(
      channel
        ? {
            id: channel.id,
            name: channel.name,
            kind: channel.kind,
            url: channel.url,
            on: channel.on,
            enabled: channel.enabled,
          }
        : EMPTY_CHANNEL,
    )
  }, [open, channel])

  const patch = (value: Partial<ChannelDraft>) => setDraft(previous => ({ ...previous, ...value }))

  return (
    <Drawer
      open={open}
      title={channel ? t('notify.dialog.titleEdit', { name: channel.name }) : t('notify.dialog.titleCreate')}
      subtitle={t('notify.dialog.subtitle')}
      width={560}
      onClose={onClose}
      footer={
        <>
          <button
            type="button"
            className="btn btn-sm btn-ghost mr-auto"
            disabled={pending}
            onClick={() => onTest(draft)}
          >
            <IconSend size={13} stroke={1.9} /> {t('notify.dialog.sendTest')}
          </button>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('notify.dialog.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || !draft.name.trim()}
            onClick={() => onSubmit(draft)}
          >
            {pending ? t('notify.dialog.saving') : t('notify.dialog.save')}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <Field label={t('notify.dialog.field.name')} required hint={t('notify.dialog.hint.name')}>
          <input
            className="input"
            value={draft.name}
            placeholder={t('notify.dialog.placeholder.name')}
            autoFocus
            onChange={event => patch({ name: event.target.value })}
          />
        </Field>
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          <Field label={t('notify.dialog.field.platform')}>
            <Select
              className="select"
              value={draft.kind}
              onChange={event => patch({ kind: event.target.value as NotifyKind })}
            >
              <option value="wecom">{t('notify.kind.wecom')}</option>
              <option value="dingtalk">{t('notify.kind.dingtalk')}</option>
            </Select>
          </Field>
          <Field label={t('notify.dialog.field.on')}>
            <Select
              className="select"
              value={draft.on}
              onChange={event => patch({ on: event.target.value as 'always' | 'failure' })}
            >
              <option value="always">{t('notify.dialog.option.onAlways')}</option>
              <option value="failure">{t('notify.dialog.option.onFailure')}</option>
            </Select>
          </Field>
        </div>
        <Field
          label={t('notify.dialog.field.webhook')}
          required
          hint={t('notify.dialog.hint.webhook')}
        >
          <input
            className="input mono"
            value={draft.url}
            placeholder={
              draft.kind === 'wecom'
                ? 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...'
                : 'https://oapi.dingtalk.com/robot/send?access_token=...'
            }
            spellCheck={false}
            onChange={event => patch({ url: event.target.value })}
          />
        </Field>
        <label className="switch">
          <input
            type="checkbox"
            checked={draft.enabled}
            onChange={event => patch({ enabled: event.target.checked })}
          />
          <span className="track" />
          {t('notify.dialog.enableOnSave')}
        </label>
      </div>
    </Drawer>
  )
}

export function NotifyPage() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()

  const notifyQuery = useQuery({ queryKey: ['notify'], queryFn: api.notifySettings })

  const [channels, setChannels] = useState<NotifyChannel[]>([])
  const [enabled, setEnabled] = useState(true)
  const [keyword, setKeyword] = useState('')
  const [stateFilter, setStateFilter] = useState<'all' | 'enabled' | 'disabled'>('all')
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<NotifyChannel | null>(null)

  // 服务端数据到达后同步本地副本：保存成功会 invalidate，这里再对齐一次
  useEffect(() => {
    const settings = notifyQuery.data?.settings
    if (!settings) return
    setChannels(settings.channels ?? [])
    setEnabled(settings.enabled)
  }, [notifyQuery.data])

  const save = useMutation({
    mutationFn: (input: { enabled: boolean; channels: NotifyChannel[] }) => api.saveNotify(input),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['notify'] })
    },
    onError: error => toast.error(t('notify.toast.saveFailed'), { description: errorText(error) }),
  })

  /** 任何改动都立即保存：开关、条件、增删都按「所见即所存」处理 */
  const commit = (next: { channels?: NotifyChannel[]; enabled?: boolean }) => {
    const payload = {
      enabled: next.enabled ?? enabled,
      channels: next.channels ?? channels,
    }
    setChannels(payload.channels)
    setEnabled(payload.enabled)
    save.mutate(payload)
  }

  const test = useMutation({
    mutationFn: (input: { id?: string; channel?: Partial<NotifyChannel> }) => api.testNotify(input),
    onSuccess: ({ delivery }) => {
      toast.success(t('notify.toast.testSent', { channel: delivery.channel }), {
        description: t('notify.toast.testLatency', { ms: delivery.latency_ms }),
      })
      void queryClient.invalidateQueries({ queryKey: ['notify'] })
    },
    onError: error => {
      toast.error(t('notify.toast.testFailed'), { description: errorText(error) })
      void queryClient.invalidateQueries({ queryKey: ['notify'] })
    },
  })

  const deliveries = notifyQuery.data?.deliveries ?? []
  const preview = notifyQuery.data?.preview
  const failedCount = deliveries.filter(item => !item.ok).length
  const enabledCount = channels.filter(item => item.enabled).length
  const maxChannels = notifyQuery.data?.max_channels ?? 8
  const filteredChannels = channels.filter(channel => {
    if (stateFilter === 'enabled' && !channel.enabled) return false
    if (stateFilter === 'disabled' && channel.enabled) return false
    const query = keyword.trim().toLowerCase()
    if (!query) return true
    return [channel.name, channel.kind, channel.url]
      .filter(Boolean)
      .some(value => String(value).toLowerCase().includes(query))
  })

  const submitChannel = (draft: ChannelDraft) => {
    const nextChannel: NotifyChannel = {
      id: draft.id,
      name: draft.name.trim(),
      kind: draft.kind,
      url: draft.url.trim(),
      on: draft.on,
      enabled: draft.enabled,
    }
    const next = editing
      ? channels.map(item => (item.id === editing.id ? nextChannel : item))
      : [...channels, nextChannel]
    commit({ channels: next })
    setDialogOpen(false)
    setEditing(null)
    toast.success(editing ? t('notify.toast.updated') : t('notify.toast.added'))
  }

  const removeChannel = async (channel: NotifyChannel) => {
    const ok = await confirm({
      title: t('notify.delete.title'),
      message: t('notify.delete.message', { name: channel.name }),
      confirmText: t('notify.delete.confirm'),
      danger: true,
    })
    if (!ok) return
    commit({ channels: channels.filter(item => item.id !== channel.id) })
  }

  const timeline = useMemo<NotifyDelivery[]>(() => deliveries.slice(0, 20), [deliveries])

  return (
    <>
      <div className="kpi-grid">
        <Kpi
          label={t('notify.kpi.channels')}
          value={channels.length}
          foot={t('notify.kpi.channelsFoot', { max: maxChannels, enabled: enabledCount })}
        />
        <Kpi
          label={t('notify.kpi.switch')}
          value={enabled ? t('notify.kpi.switchOn') : t('notify.kpi.switchOff')}
          tone={enabled ? 'good' : 'bad'}
          foot={enabled ? t('notify.kpi.switchOnFoot') : t('notify.kpi.switchOffFoot')}
        />
        <Kpi label={t('notify.kpi.recent')} value={deliveries.length} foot={t('notify.kpi.recentFoot')} />
        <Kpi
          label={t('notify.kpi.failed')}
          value={failedCount}
          tone={failedCount > 0 ? 'bad' : 'good'}
          foot={failedCount > 0 ? t('notify.kpi.failedFoot') : t('notify.kpi.failedFootNone')}
        />
      </div>

      <div className="grid grid-cols-1 gap-4 xl:grid-cols-[1.1fr_0.9fr]">
        <Panel>
          <PanelHead
            title={t('notify.panel.channels.title')}
            subtitle={t('notify.panel.channels.subtitle')}
            actions={
              <>
                <label className="switch">
                  <input
                    type="checkbox"
                    checked={enabled}
                    onChange={event => commit({ enabled: event.target.checked })}
                  />
                  <span className="track" />
                  {t('notify.panel.switch')}
                </label>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  title={t('notify.panel.refresh')}
                  onClick={() => void notifyQuery.refetch()}
                >
                  <IconRefresh size={15} stroke={1.8} />
                </button>
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  disabled={channels.length >= maxChannels}
                  onClick={() => {
                    setEditing(null)
                    setDialogOpen(true)
                  }}
                >
                  <IconPlus size={14} stroke={1.9} /> {t('notify.panel.add')}
                </button>
              </>
            }
          />

          {notifyQuery.isPending ? (
            <div className="p-5">
              <TableSkeleton rows={3} />
            </div>
          ) : notifyQuery.isError ? (
            <div className="p-5">
              <EmptyState
                icon="!"
                title={t('notify.loadFailed')}
                hint={errorText(notifyQuery.error)}
                action={
                  <button type="button" className="btn btn-sm" onClick={() => void notifyQuery.refetch()}>
                    {t('notify.retry')}
                  </button>
                }
              />
            </div>
          ) : channels.length === 0 ? (
            <div className="p-5">
              <EmptyState
                icon={<IconRobot size={26} stroke={1.6} />}
                title={t('notify.empty.title')}
                hint={t('notify.empty.hint')}
                action={
                  <button
                    type="button"
                    className="btn btn-sm btn-primary"
                    onClick={() => {
                      setEditing(null)
                      setDialogOpen(true)
                    }}
                  >
                    {t('notify.empty.action')}
                  </button>
                }
              />
            </div>
          ) : (
            <div className="flex flex-col">
              <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2">
                <SearchInput
                  value={keyword}
                  onChange={setKeyword}
                  placeholder={t('notify.search.placeholder')}
                />
                <Segmented
                  options={CHANNEL_FILTERS.map(item => ({ value: item.value, label: t(item.label) }))}
                  value={stateFilter}
                  onChange={setStateFilter}
                />
                <span className="text-xs text-subtle">
                  {t('notify.list.count', { count: filteredChannels.length })}
                </span>
              </div>
              {filteredChannels.length === 0 ? (
                <div className="p-5">
                  <EmptyState
                    icon="⌕"
                    title={t('notify.noMatch.title')}
                    hint={t('notify.noMatch.hint')}
                  />
                </div>
              ) : (
                <div className="grid grid-cols-1 gap-3 p-4 md:grid-cols-2">
                  {filteredChannels.map(channel => (
                <ChannelCard
                  key={channel.id}
                  channel={channel}
                  busy={save.isPending}
                  onToggle={() =>
                    commit({
                      channels: channels.map(item =>
                        item.id === channel.id ? { ...item, enabled: !item.enabled } : item,
                      ),
                    })
                  }
                  onEdit={() => {
                    setEditing(channel)
                    setDialogOpen(true)
                  }}
                  onTest={() => test.mutate({ id: channel.id })}
                  onDelete={() => void removeChannel(channel)}
                />
                  ))}
                </div>
              )}
            </div>
          )}

          <div className="border-t border-border px-5 py-3 text-xs text-muted-fg">
            {t('notify.footnote.part1')}
            <code>{notifyQuery.data?.config_path || 'notify.json'}</code>
            {t('notify.footnote.part2')}
          </div>
        </Panel>

        <Panel>
          <PanelHead
            title={t('notify.preview.title')}
            subtitle={t('notify.preview.subtitle')}
          />
          <div className="p-4">
            <div
              className="rounded-[12px] border border-border p-3"
              style={{
                background:
                  'linear-gradient(180deg, color-mix(in oklab, var(--muted) 70%, transparent), transparent)',
              }}
            >
              <div className="flex items-start gap-2.5">
                <span
                  className="grid h-9 w-9 shrink-0 place-items-center rounded-[9px] text-[13px] font-bold text-white"
                  style={{ background: 'linear-gradient(135deg,#334155,#0f172a)' }}
                >
                  GS
                </span>
                <div className="flex min-w-0 flex-1 flex-col gap-1">
                  <div className="flex items-center gap-2">
                    <span className="text-xs font-semibold text-foreground">
                      {t('notify.preview.sender')}
                    </span>
                    <span className="rounded border border-border px-1 py-0.5 text-[10px] text-subtle">
                      {t('notify.preview.badge')}
                    </span>
                    <span className="text-[10px] text-subtle">{t('notify.preview.justNow')}</span>
                  </div>
                  <div className="rounded-[10px] rounded-tl-[2px] border border-border bg-card px-3 py-2.5 shadow-sm">
                    {preview ? (
                      <MessageBody markdown={preview.markdown} />
                    ) : (
                      <span className="text-xs text-subtle">{t('notify.preview.loading')}</span>
                    )}
                  </div>
                  <span className="text-[10px] text-subtle">
                    {t('notify.preview.note', {
                      title: preview?.title ?? t('notify.preview.defaultTitle'),
                    })}
                  </span>
                </div>
              </div>
            </div>

            <ul className="mt-3 flex flex-col gap-1.5 text-xs text-muted-fg">
              <li>· {t('notify.preview.bullet1')}</li>
              <li>· {t('notify.preview.bullet2')}</li>
              <li>· {t('notify.preview.bullet3')}</li>
            </ul>
          </div>
        </Panel>
      </div>

      <Panel className="mt-4">
        <PanelHead
          title={t('notify.deliveries.title')}
          subtitle={
            deliveries.length > 0
              ? t('notify.deliveries.subtitle', { count: deliveries.length, failed: failedCount })
              : t('notify.deliveries.subtitleEmpty')
          }
          actions={
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              disabled={channels.length === 0}
              onClick={() => {
                const target = channels.find(item => item.enabled) ?? channels[0]
                if (target) test.mutate({ id: target.id })
              }}
            >
              <IconSend size={13} stroke={1.9} /> {t('notify.deliveries.sendTest')}
            </button>
          }
        />
        {timeline.length === 0 ? (
          <EmptyState
            icon="⇢"
            title={t('notify.deliveries.emptyTitle')}
            hint={t('notify.deliveries.emptyHint')}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('notify.col.time')}</th>
                  <th>{t('notify.col.channel')}</th>
                  <th>{t('notify.col.event')}</th>
                  <th>{t('notify.col.task')}</th>
                  <th>{t('notify.col.result')}</th>
                  <th className="cell-num">{t('notify.col.latency')}</th>
                  <th>{t('notify.col.error')}</th>
                </tr>
              </thead>
              <tbody>
                {timeline.map(item => (
                  <tr key={item.id}>
                    <td className="cell-muted" title={formatDateTime(item.at)}>
                      {formatTimeAgo(item.at)}
                    </td>
                    <td>{item.channel}</td>
                    <td>
                      <span className={badgeClass(eventTone(item.event))}>
                        <span className="dot" />
                        {EVENT_LABEL[item.event] ? t(EVENT_LABEL[item.event]) : item.event}
                      </span>
                    </td>
                    <td className="font-mono text-xs">{item.task_id || '—'}</td>
                    <td>
                      <span className={badgeClass(item.ok ? 'good' : 'bad')}>
                        <span className="dot" />
                        {item.ok ? t('notify.result.delivered') : t('notify.result.failed')}
                      </span>
                    </td>
                    <td className="cell-num">{item.latency_ms}ms</td>
                    <td className="cell-muted max-w-[320px] truncate" title={item.error}>
                      {item.error || '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      <ChannelDialog
        open={dialogOpen}
        channel={editing}
        pending={save.isPending}
        onClose={() => {
          setDialogOpen(false)
          setEditing(null)
        }}
        onSubmit={submitChannel}
        onTest={draft =>
          test.mutate({
            id: draft.id || undefined,
            channel: {
              id: draft.id,
              name: draft.name,
              kind: draft.kind,
              url: draft.url,
              on: draft.on,
            },
          })
        }
      />
    </>
  )
}
