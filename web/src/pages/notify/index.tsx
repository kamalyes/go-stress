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
import { badgeClass } from '@/lib/labels'

const KIND_LABEL: Record<string, string> = {
  dingtalk: '钉钉群机器人',
  wecom: '企业微信群机器人',
}

const KIND_SHORT: Record<string, string> = {
  dingtalk: '钉',
  wecom: '企',
}

// 品牌色只用于卡片头像与边框：面板本身仍跟随主题，深浅色都不突兀
const KIND_GRADIENT: Record<string, string> = {
  dingtalk: 'linear-gradient(135deg,#1677ff,#7cc4ff)',
  wecom: 'linear-gradient(135deg,#07c160,#7beaa8)',
}

const EVENT_LABEL: Record<string, string> = {
  task_completed: '任务完成',
  task_failed: '任务失败',
  task_stopped: '任务停止',
  test: '测试消息',
}

const CHANNEL_FILTERS: Array<{ value: 'all' | 'enabled' | 'disabled'; label: string }> = [
  { value: 'all', label: '全部' },
  { value: 'enabled', label: '已启用' },
  { value: 'disabled', label: '已停用' },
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
  const kind = channel.kind ?? 'wecom'
  return (
    <div
      className={clsx(
        'group relative cursor-pointer overflow-hidden rounded-[12px] border border-border bg-card p-3.5 transition',
        channel.enabled ? 'shadow-sm hover:shadow-md' : 'opacity-70 hover:opacity-90',
      )}
      title="点击编辑通知渠道"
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
          {KIND_SHORT[kind] ?? '机'}
        </span>
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <div className="flex items-center gap-2">
            <span className="truncate text-sm font-semibold">{channel.name}</span>
            <span className={clsx(badgeClass(channel.enabled ? 'good' : 'muted'))}>
              <span className="dot" />
              {channel.enabled ? '已启用' : '已停用'}
            </span>
          </div>
          <span className="text-xs text-subtle">{KIND_LABEL[kind] ?? kind}</span>
          <span className="truncate font-mono text-[11px] text-subtle" title={channel.url}>
            {channel.url || '未配置 webhook'}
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
          {channel.on === 'failure' ? '仅失败时推送' : '每轮都推送'}
        </span>
        <div className="flex items-center gap-1" onClick={event => event.stopPropagation()}>
          <button type="button" className="btn btn-xs btn-ghost" disabled={busy} onClick={onTest}>
            <IconSend size={12} stroke={1.9} /> 测试
          </button>
          <button type="button" className="btn btn-xs btn-ghost" onClick={onEdit}>
            编辑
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
      title={channel ? `编辑机器人：${channel.name}` : '新增机器人'}
      subtitle="webhook 只落盘在 Master，列表与回显都是掩码"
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
            <IconSend size={13} stroke={1.9} /> 发送测试
          </button>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || !draft.name.trim()}
            onClick={() => onSubmit(draft)}
          >
            {pending ? '保存中…' : '保存'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <Field label="名称" required hint="群里认的是这个名字，建议写用途，如「压测告警群」">
          <input
            className="input"
            value={draft.name}
            placeholder="压测告警群"
            autoFocus
            onChange={event => patch({ name: event.target.value })}
          />
        </Field>
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          <Field label="平台">
            <Select
              className="select"
              value={draft.kind}
              onChange={event => patch({ kind: event.target.value as NotifyKind })}
            >
              <option value="wecom">企业微信群机器人</option>
              <option value="dingtalk">钉钉群机器人</option>
            </Select>
          </Field>
          <Field label="触发条件">
            <Select
              className="select"
              value={draft.on}
              onChange={event => patch({ on: event.target.value as 'always' | 'failure' })}
            >
              <option value="always">每轮结束都推送</option>
              <option value="failure">仅失败时推送</option>
            </Select>
          </Field>
        </div>
        <Field
          label="Webhook 地址"
          required
          hint="已保存的渠道显示掩码；不改动就保持原值。地址只落盘在 Master，列表不回传明文"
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
          保存后立即启用
        </label>
      </div>
    </Drawer>
  )
}

export function NotifyPage() {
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
    onError: error => toast.error('保存通知配置失败', { description: errorText(error) }),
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
      toast.success(`测试消息已送达「${delivery.channel}」`, {
        description: `耗时 ${delivery.latency_ms}ms`,
      })
      void queryClient.invalidateQueries({ queryKey: ['notify'] })
    },
    onError: error => {
      toast.error('测试发送失败', { description: errorText(error) })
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
    toast.success(editing ? '机器人已更新' : '机器人已添加')
  }

  const removeChannel = async (channel: NotifyChannel) => {
    const ok = await confirm({
      title: '删除机器人',
      message: (
        <>
          删除「{channel.name}」后，任务结束不再推送到这个群
        </>
      ),
      confirmText: '删除',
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
          label="机器人渠道"
          value={channels.length}
          foot={`上限 ${maxChannels} 个 · 已启用 ${enabledCount}`}
        />
        <Kpi
          label="总开关"
          value={enabled ? '推送中' : '已暂停'}
          tone={enabled ? 'good' : 'bad'}
          foot={enabled ? '任务终态会推给启用的渠道' : '渠道保留配置但不再发送'}
        />
        <Kpi label="最近投递" value={deliveries.length} foot="只保留最近 50 条记录" />
        <Kpi
          label="投递失败"
          value={failedCount}
          tone={failedCount > 0 ? 'bad' : 'good'}
          foot={failedCount > 0 ? '看下方错误原因，常见是 webhook 失效' : 'webhook 均可用'}
        />
      </div>

      <div className="grid grid-cols-1 gap-4 xl:grid-cols-[1.1fr_0.9fr]">
        <Panel>
          <PanelHead
            title="机器人渠道"
            subtitle="任务完成 / 失败 / 停止时推送结果摘要，默认企业微信，也支持钉钉"
            actions={
              <>
                <label className="switch">
                  <input
                    type="checkbox"
                    checked={enabled}
                    onChange={event => commit({ enabled: event.target.checked })}
                  />
                  <span className="track" />
                  总开关
                </label>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  title="刷新"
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
                  <IconPlus size={14} stroke={1.9} /> 新增机器人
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
                title="加载通知配置失败"
                hint={errorText(notifyQuery.error)}
                action={
                  <button type="button" className="btn btn-sm" onClick={() => void notifyQuery.refetch()}>
                    重试
                  </button>
                }
              />
            </div>
          ) : channels.length === 0 ? (
            <div className="p-5">
              <EmptyState
                icon={<IconRobot size={26} stroke={1.6} />}
                title="还没有接入机器人"
                hint="在群里添加「自定义机器人」，把 webhook 地址贴进来即可；先发一条测试确认能收到"
                action={
                  <button
                    type="button"
                    className="btn btn-sm btn-primary"
                    onClick={() => {
                      setEditing(null)
                      setDialogOpen(true)
                    }}
                  >
                    新增第一个机器人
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
                  placeholder="搜索机器人名称 / webhook"
                />
                <Segmented options={CHANNEL_FILTERS} value={stateFilter} onChange={setStateFilter} />
                <span className="text-xs text-subtle">共 {filteredChannels.length} 个</span>
              </div>
              {filteredChannels.length === 0 ? (
                <div className="p-5">
                  <EmptyState icon="⌕" title="没有匹配的机器人" hint="调整搜索词或筛选条件后重试" />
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
            配置落在 Master 的 <code>{notifyQuery.data?.config_path || 'notify.json'}</code>（权限 0600，webhook
            不回传明文）；投递记录只留内存，重启清空
          </div>
        </Panel>

        <Panel>
          <PanelHead
            title="消息预览"
            subtitle="与真实推送同一份模板，字段取自最近一次任务的结构"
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
                    <span className="text-xs font-semibold text-foreground">Go-Stress 助手</span>
                    <span className="rounded border border-border px-1 py-0.5 text-[10px] text-subtle">
                      机器人
                    </span>
                    <span className="text-[10px] text-subtle">刚刚</span>
                  </div>
                  <div className="rounded-[10px] rounded-tl-[2px] border border-border bg-card px-3 py-2.5 shadow-sm">
                    {preview ? (
                      <MessageBody markdown={preview.markdown} />
                    ) : (
                      <span className="text-xs text-subtle">正在加载模板…</span>
                    )}
                  </div>
                  <span className="text-[10px] text-subtle">
                    真实消息以 markdown 形式发到群里，标题为「{preview?.title ?? '压测完成：目标'}」
                  </span>
                </div>
              </div>
            </div>

            <ul className="mt-3 flex flex-col gap-1.5 text-xs text-muted-fg">
              <li>· 推送内容：状态、任务 ID、协议与并发、成功率、QPS 与 P95/P99、报告链接</li>
              <li>· 计划内的任务额外带上计划名与阶段，便于区分是哪一条流水线</li>
              <li>· 「仅失败时推送」的渠道在任务成功时不发送，避免刷屏</li>
            </ul>
          </div>
        </Panel>
      </div>

      <Panel className="mt-4">
        <PanelHead
          title="最近投递"
          subtitle={
            deliveries.length > 0
              ? `${deliveries.length} 条记录 · 失败 ${failedCount} 条`
              : '测试消息与任务推送都会记在这里'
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
              <IconSend size={13} stroke={1.9} /> 给第一个渠道发测试
            </button>
          }
        />
        {timeline.length === 0 ? (
          <EmptyState
            icon="⇢"
            title="还没有投递记录"
            hint="点某个机器人的「测试」，或等下一轮压测结束，这里会显示发送结果与耗时"
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>时间</th>
                  <th>渠道</th>
                  <th>事件</th>
                  <th>任务</th>
                  <th>结果</th>
                  <th className="cell-num">耗时</th>
                  <th>错误</th>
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
                        {EVENT_LABEL[item.event] ?? item.event}
                      </span>
                    </td>
                    <td className="font-mono text-xs">{item.task_id || '—'}</td>
                    <td>
                      <span className={badgeClass(item.ok ? 'good' : 'bad')}>
                        <span className="dot" />
                        {item.ok ? '已送达' : '失败'}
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
