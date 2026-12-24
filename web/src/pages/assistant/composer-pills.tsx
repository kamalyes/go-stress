import { useEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  IconAlertTriangle,
  IconCheck,
  IconChevronDown,
  IconCoin,
  IconHandStop,
  IconRobot,
  IconSettings,
  IconShieldCheck,
  IconSparkles,
  IconUsers,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { api, type ApprovalMode, type AssistantAgentRole, type AssistantModelCatalogModel, type AssistantUsage } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

/** 一轮对话的 token 记录（输入框左下角 token 日志用） */
export interface TokenTurn {
  id: string
  startedAt?: number
  elapsedMs?: number
  steps?: number
  usage: AssistantUsage
}

/** 参考控制台输入框左下角的胶囊样式：图标 + 文案 + 箭头 */
function Pill({
  icon,
  label,
  active,
  compact,
  owner,
  onClick,
}: {
  icon: ReactNode
  label: string
  active?: boolean
  /** compact：窄屏只留图标，避免底部工具栏被挤成两行 */
  compact?: boolean
  /** owner 弹层归属：点自己的触发器由触发器自己开合，点别人的直接切换 */
  owner: string
  onClick: () => void
}) {
  return (
    <button
      type="button"
      data-composer-trigger={owner}
      onClick={onClick}
      className={
        active
          ? 'flex h-7 shrink-0 items-center gap-1.5 rounded-full border border-primary/50 bg-primary/10 px-2.5 font-mono text-[11.5px] text-primary'
          : 'flex h-7 shrink-0 items-center gap-1.5 rounded-full border border-border bg-surface px-2.5 font-mono text-[11.5px] text-muted-fg transition hover:border-border-strong hover:text-foreground'
      }
    >
      {icon}
      <span className={`max-w-[8rem] truncate ${compact ? 'max-md:hidden' : ''}`}>{label}</span>
      <IconChevronDown size={11} stroke={2} className="opacity-60" />
    </button>
  )
}

/**
 * 弹层容器：点外面关闭，向上展开
 *
 * 不再用全屏遮罩：遮罩会盖住输入框整排按钮，点谁都是「先关菜单」，
 * 看起来就像按钮全都点不动改成文档级监听后，点别的胶囊可以顺手切换
 */
function Popover({
  children,
  onClose,
  owner,
  triggerRef,
  wide,
  className,
}: {
  children: ReactNode
  onClose: () => void
  owner: string
  triggerRef?: RefObject<HTMLButtonElement | null>
  wide?: boolean
  className?: string
}) {
  const popRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Element | null
      if (!target) return
      if (popRef.current?.contains(target)) return
      // 只放过「开这个弹层的按钮」，点别的胶囊时先关掉自己，让它接管
      const trigger = target.closest('[data-composer-trigger]')
      if (trigger && trigger.getAttribute('data-composer-trigger') === owner) return
      if (triggerRef?.current?.contains(target)) return
      onClose()
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    document.addEventListener('pointerdown', onPointerDown, true)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [onClose, owner, triggerRef])

  return (
    <div
      ref={popRef}
      className={clsx(
        'absolute bottom-[calc(100%+8px)] left-0 z-30 overflow-hidden rounded-[10px] border border-border-strong bg-background shadow-lg',
        wide ? 'w-[310px]' : 'w-[280px]',
        className,
      )}
    >
      {children}
    </div>
  )
}

/** 审批模式选项：文案与图标对齐控制台的四种审批方式 */
const APPROVAL_OPTIONS: {
  key: ApprovalMode
  labelKey: string
  descKey: string
  icon: ReactNode
  danger?: boolean
}[] = [
  {
    key: 'manual',
    labelKey: 'assistant.pill.approval.manual.label',
    descKey: 'assistant.pill.approval.manual.desc',
    icon: <IconHandStop size={16} stroke={1.8} />,
  },
  {
    key: 'auto',
    labelKey: 'assistant.pill.approval.auto.label',
    descKey: 'assistant.pill.approval.auto.desc',
    icon: <IconShieldCheck size={16} stroke={1.8} />,
  },
  {
    key: 'full',
    labelKey: 'assistant.pill.approval.full.label',
    descKey: 'assistant.pill.approval.full.desc',
    icon: <IconAlertTriangle size={16} stroke={1.8} />,
    danger: true,
  },
  {
    key: 'custom',
    labelKey: 'assistant.pill.approval.custom.label',
    descKey: 'assistant.pill.approval.custom.desc',
    icon: <IconSettings size={16} stroke={1.8} />,
  },
]

/**
 * 工具访问模式：切换后立即落盘并热生效
 *
 * 完全访问会跳过人工确认，所以用橙色图标与文字持续提示风险
 */
export function AccessPill({
  mode,
  pending,
  onSelect,
  onOpenSettings,
}: {
  mode: ApprovalMode
  pending: number
  onSelect: (mode: ApprovalMode) => void
  onOpenSettings?: () => void
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const current = APPROVAL_OPTIONS.find(item => item.key === mode) ?? APPROVAL_OPTIONS[0]
  const currentLabel = t(current.labelKey)
  return (
    <div className="relative">
      <button
        type="button"
        title={t('assistant.pill.approvalModeTitle', { label: currentLabel })}
        data-composer-trigger="access"
        onClick={() => setOpen(value => !value)}
        className={
          current.danger
            ? 'flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-warning/50 bg-warning/10 px-2.5 font-mono text-[11.5px] text-warning'
            : 'flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-border bg-surface px-2.5 font-mono text-[11.5px] text-muted-fg transition hover:border-border-strong hover:text-foreground'
        }
      >
        {current.icon}
        <span className="max-md:hidden">{currentLabel}</span>
        {pending > 0 ? (
          <span className="rounded-full bg-warning/20 px-1.5 text-[10px] text-warning">{pending}</span>
        ) : null}
        <IconChevronDown size={11} stroke={2} className="opacity-60" />
      </button>
      {open ? (
        <Popover wide owner="access" onClose={() => setOpen(false)}>
          <div className="flex items-center justify-between gap-2 px-3.5 pb-1.5 pt-2.5">
            <span className="text-[11px] uppercase tracking-wider text-subtle">
              {t('assistant.pill.approval.question')}
            </span>
            {onOpenSettings ? (
              <button
                type="button"
                className="text-[11px] text-primary hover:underline"
                onClick={() => {
                  setOpen(false)
                  onOpenSettings()
                }}
              >
                {t('assistant.pill.approval.learnMore')}
              </button>
            ) : null}
          </div>
          <div className="pb-1">
            {APPROVAL_OPTIONS.map(option => {
              const selected = option.key === mode
              return (
                <button
                  key={option.key}
                  type="button"
                  onClick={() => {
                    setOpen(false)
                    if (!selected) onSelect(option.key)
                  }}
                  className="flex w-full items-start gap-2.5 px-3.5 py-2 text-left transition hover:bg-surface"
                >
                  <span className={option.danger ? 'mt-0.5 text-warning' : 'mt-0.5 text-muted-fg'}>
                    {option.icon}
                  </span>
                  <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className={option.danger ? 'text-xs text-warning' : 'text-xs text-foreground'}>
                      {t(option.labelKey)}
                    </span>
                    <span className={option.danger ? 'text-[11px] leading-snug text-warning/80' : 'text-[11px] leading-snug text-subtle'}>
                      {t(option.descKey)}
                    </span>
                  </span>
                  {selected ? (
                    <IconCheck
                      size={14}
                      stroke={2.4}
                      className={option.danger ? 'mt-0.5 shrink-0 text-warning' : 'mt-0.5 shrink-0 text-success'}
                    />
                  ) : null}
                </button>
              )
            })}
          </div>
        </Popover>
      ) : null}
    </div>
  )
}

/** 子 agent 选择：本轮直接由选中的角色执行 */
export function AgentPill({
  agents,
  activeAgent,
  onPick,
}: {
  agents: AssistantAgentRole[]
  activeAgent: string
  onPick: (name: string) => void
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const pick = (name: string) => {
    onPick(name)
    setOpen(false)
  }
  return (
    <div className="relative">
      <Pill
        icon={<IconRobot size={13} stroke={1.8} />}
        label={activeAgent || t('assistant.pill.agent.main')}
        active={open || Boolean(activeAgent)}
        compact
        owner="agent"
        onClick={() => setOpen(value => !value)}
      />
      {open ? (
        <Popover owner="agent" onClose={() => setOpen(false)}>
          <div className="border-b border-border px-3 py-2 text-[11px] uppercase tracking-wider text-subtle">
            {t('assistant.pill.agent.choose')}
          </div>
          <button
            type="button"
            onClick={() => pick('')}
            className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs text-foreground transition hover:bg-surface"
          >
            <span>
              {t('assistant.pill.agent.main')}
              <span className="ml-1 text-subtle">{t('assistant.pill.agent.auto')}</span>
            </span>
            {activeAgent ? null : <IconCheck size={13} stroke={2} className="text-primary" />}
          </button>
          {agents.map(agent => (
            <button
              key={agent.name}
              type="button"
              onClick={() => pick(agent.name)}
              className="flex w-full items-start justify-between gap-2 border-t border-border/60 px-3 py-2 text-left transition hover:bg-surface"
            >
              <span className="flex flex-col gap-0.5">
                <span className="text-xs text-foreground">{agent.title || agent.name}</span>
                {agent.description ? (
                  <span className="text-[11px] leading-snug text-subtle">{agent.description}</span>
                ) : null}
              </span>
              {activeAgent === agent.name ? (
                <IconCheck size={13} stroke={2} className="mt-0.5 shrink-0 text-primary" />
              ) : null}
            </button>
          ))}
          {agents.length === 0 ? (
            <p className="px-3 py-3 text-[11px] text-subtle">{t('assistant.pill.agent.empty')}</p>
          ) : null}
        </Popover>
      ) : null}
    </div>
  )
}

/** 团队模式开关：开启后队长拆解目标、并行派发多个子 agent，再汇总结论 */
export function TeamPill({ active, onClick }: { active: boolean; onClick: () => void }) {
  const { t } = useI18n()
  return (
    <button
      type="button"
      title={t('assistant.pill.team.title')}
      onClick={onClick}
      className={
        active
          ? 'flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-primary/50 bg-primary/10 px-2.5 font-mono text-[11.5px] text-primary'
          : 'flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-border bg-surface px-2.5 font-mono text-[11.5px] text-muted-fg transition hover:border-border-strong hover:text-foreground'
      }
    >
      <IconUsers size={13} stroke={1.8} />
      <span className="max-md:hidden">{t('assistant.pill.team.label')}</span>
    </button>
  )
}

/** 模型胶囊：列出端点支持的模型，选中即热切换 */
const CAPABILITY_KEYS: Record<string, string> = {
  chat: 'assistant.picker.cap.chat',
  tools: 'assistant.picker.cap.tools',
  vision: 'assistant.picker.cap.vision',
  reasoning: 'assistant.picker.cap.reasoning',
}

function formatContext(value?: number): string {
  if (!value || value <= 0) return '—'
  if (value >= 1_000_000) {
    const millions = value / 1_000_000
    return `${Number.isInteger(millions) ? millions : millions.toFixed(1)}M`
  }
  if (value >= 1000) return `${Math.round(value / 1000)}K`
  return String(value)
}

function formatPrice(value?: number): string {
  if (value === undefined || value === null) return '—'
  if (value === 0) return '$0'
  return `$${value < 0.01 ? value.toFixed(4) : value.toFixed(2)}`
}

interface ModelEntry {
  key: string
  model: string
  label: string
  provider: string
  channelId?: string
  active: boolean
  meta?: AssistantModelCatalogModel
}

/** 模型胶囊：按厂商分组展示通道与模型，右侧展示能力 / 上下文 / 计费，点选即切换 */
export function ModelPill({
  current,
  models,
  loading,
  error,
  onPick,
  onOpenSettings,
}: {
  current: string
  models: string[]
  loading?: boolean
  error?: string
  onPick: (model: string, channelId?: string) => void
  onOpenSettings?: () => void
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const [hovered, setHovered] = useState<string | null>(null)

  const catalogQuery = useQuery({
    queryKey: ['assistant-model-catalog'],
    queryFn: api.assistantModelCatalog,
    enabled: open,
    staleTime: 60_000,
    retry: false,
  })
  const channelsQuery = useQuery({
    queryKey: ['assistant-channels'],
    queryFn: api.assistantChannels,
    enabled: open,
    staleTime: 15_000,
    retry: false,
  })

  const { entries, groups } = useMemo(() => {
    const catalog = catalogQuery.data?.catalog
    const catalogModels = catalog?.models ?? []
    const providers = catalog?.providers ?? []
    const metaByModel = new Map(catalogModels.map(item => [item.id, item]))
    const providerName = (id?: string) =>
      providers.find(item => item.id === id)?.name || t('assistant.picker.group.unknownProvider')

    const channels = (channelsQuery.data?.channels ?? []).filter(channel => channel.enabled)
    const activeChannelId = channelsQuery.data?.active_channel_id ?? ''
    const effectiveActive =
      activeChannelId || channels.find(channel => channel.model === current)?.id || ''

    const list: ModelEntry[] = []
    const seenModels = new Set<string>()
    for (const channel of channels) {
      const meta = metaByModel.get(channel.model)
      list.push({
        key: `ch:${channel.id}`,
        model: channel.model,
        label: meta?.display_name || channel.model,
        provider: channel.name?.trim() || (meta ? providerName(meta.provider) : '') || channel.base_url,
        channelId: channel.id,
        active: effectiveActive ? channel.id === effectiveActive : channel.model === current,
        meta,
      })
      seenModels.add(channel.model)
    }
    for (const model of models) {
      if (seenModels.has(model)) continue
      const meta = metaByModel.get(model)
      list.push({
        key: `m:${model}`,
        model,
        label: meta?.display_name || model,
        provider: meta ? providerName(meta.provider) : t('assistant.picker.group.unknownProvider'),
        active: channels.length === 0 && model === current,
        meta,
      })
      seenModels.add(model)
    }

    const grouped = new Map<string, ModelEntry[]>()
    for (const entry of list) {
      const bucket = grouped.get(entry.provider) ?? []
      bucket.push(entry)
      grouped.set(entry.provider, bucket)
    }
    return { entries: list, groups: [...grouped.entries()] }
  }, [catalogQuery.data, channelsQuery.data, models, current, t])

  const detail =
    entries.find(entry => entry.key === hovered) ?? entries.find(entry => entry.active) ?? entries[0]
  const detailCaps = (detail?.meta?.capabilities ?? []).filter(Boolean)
  const detailTags = (detail?.meta?.tags ?? []).filter(Boolean)
  const detailFree =
    detail?.meta?.input_price_per_m === 0 && detail?.meta?.output_price_per_m === 0

  const close = () => {
    setOpen(false)
    setHovered(null)
  }

  return (
    <div className="relative min-w-0">
      <Pill
        icon={<IconSparkles size={13} stroke={1.8} />}
        label={detail?.meta?.display_name || current || t('assistant.pill.model.choose')}
        active={open}
        compact
        owner="model"
        onClick={() => setOpen(value => !value)}
      />
      {open ? (
        <Popover
          wide
          className="w-[min(720px,calc(100vw-32px))]"
          owner="model"
          onClose={close}
        >
          <div className="flex max-h-[380px] max-sm:flex-col">
            <div className="w-[272px] shrink-0 overflow-y-auto border-r border-border max-sm:w-full max-sm:border-b max-sm:border-r-0">
              <div className="flex items-center justify-between border-b border-border px-3 py-2">
                <span className="text-[11px] uppercase tracking-wider text-subtle">
                  {t('assistant.pill.model.switch')}
                </span>
                {loading ? (
                  <span className="text-[11px] text-subtle">{t('assistant.pill.model.loading')}</span>
                ) : null}
              </div>
              {entries.length === 0 ? (
                <p className="px-3 py-3 text-[11px] text-subtle">{t('assistant.pill.model.empty')}</p>
              ) : (
                groups.map(([provider, list]) => (
                  <div key={provider} className="py-1">
                    <p className="px-3 py-1 text-[10.5px] font-medium uppercase tracking-wider text-subtle">
                      {provider}
                    </p>
                    {list.map(entry => (
                      <button
                        key={entry.key}
                        type="button"
                        onMouseEnter={() => setHovered(entry.key)}
                        onFocus={() => setHovered(entry.key)}
                        onClick={() => {
                          close()
                          if (!entry.active) onPick(entry.model, entry.channelId)
                        }}
                        className={clsx(
                          'flex w-full items-center justify-between gap-2 px-3 py-1.5 text-left transition',
                          entry.active ? 'bg-primary/10' : 'hover:bg-surface',
                        )}
                      >
                        <span className="min-w-0">
                          <span className="mono block truncate text-xs text-foreground">{entry.label}</span>
                          {entry.label !== entry.model ? (
                            <span className="mono block truncate text-[10.5px] text-subtle">{entry.model}</span>
                          ) : null}
                        </span>
                        {entry.active ? (
                          <IconCheck size={14} stroke={2.4} className="shrink-0 text-success" />
                        ) : null}
                      </button>
                    ))}
                  </div>
                ))
              )}
            </div>
            <div className="min-w-0 flex-1 overflow-y-auto p-3 max-sm:max-h-[220px]">
              {detail ? (
                <div className="flex flex-col gap-3">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <b className="truncate text-[13px] text-foreground">{detail.label}</b>
                      {detail.active ? (
                        <span className="shrink-0 rounded-full bg-success/12 px-1.5 py-0.5 text-[10px] font-medium text-success">
                          {t('assistant.picker.active')}
                        </span>
                      ) : null}
                    </div>
                    <p className="mono mt-0.5 truncate text-[11px] text-subtle">{detail.model}</p>
                    <p className="mt-1 truncate text-[11px] text-muted-fg">
                      {detail.channelId
                        ? t('assistant.picker.channel', { name: detail.provider })
                        : detail.provider}
                    </p>
                  </div>
                  {detail.meta ? (
                    <>
                      {detailCaps.length > 0 ? (
                        <div>
                          <p className="mb-1 text-[10.5px] uppercase tracking-wider text-subtle">
                            {t('assistant.picker.capabilities')}
                          </p>
                          <div className="flex flex-wrap gap-1">
                            {detailCaps.map(cap => (
                              <span
                                key={cap}
                                className="rounded-[6px] border border-border bg-muted px-1.5 py-0.5 text-[10.5px] text-foreground"
                              >
                                {CAPABILITY_KEYS[cap] ? t(CAPABILITY_KEYS[cap]) : cap}
                              </span>
                            ))}
                          </div>
                        </div>
                      ) : null}
                      <div className="grid grid-cols-2 gap-2 text-[11px]">
                        <div className="rounded-[8px] border border-border bg-surface px-2 py-1.5">
                          <span className="block text-[10px] text-subtle">
                            {t('assistant.picker.contextWindow')}
                          </span>
                          <b className="mono text-foreground">{formatContext(detail.meta.context_window)}</b>
                        </div>
                        <div className="rounded-[8px] border border-border bg-surface px-2 py-1.5">
                          <span className="block text-[10px] text-subtle">
                            {t('assistant.picker.maxOutput')}
                          </span>
                          <b className="mono text-foreground">{formatContext(detail.meta.max_output)}</b>
                        </div>
                        <div className="rounded-[8px] border border-border bg-surface px-2 py-1.5">
                          <span className="block text-[10px] text-subtle">
                            {t('assistant.picker.inputPrice')}
                          </span>
                          <b className="mono text-foreground">
                            {detailFree
                              ? t('assistant.picker.free')
                              : `${formatPrice(detail.meta.input_price_per_m)} ${t('assistant.picker.perMillion')}`}
                          </b>
                        </div>
                        <div className="rounded-[8px] border border-border bg-surface px-2 py-1.5">
                          <span className="block text-[10px] text-subtle">
                            {t('assistant.picker.outputPrice')}
                          </span>
                          <b className="mono text-foreground">
                            {detailFree
                              ? t('assistant.picker.free')
                              : `${formatPrice(detail.meta.output_price_per_m)} ${t('assistant.picker.perMillion')}`}
                          </b>
                        </div>
                      </div>
                      {detailTags.length > 0 ? (
                        <div className="flex flex-wrap items-center gap-1">
                          <span className="text-[10.5px] text-subtle">{t('assistant.picker.tags')}</span>
                          {detailTags.map(tag => (
                            <span
                              key={tag}
                              className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-fg"
                            >
                              {tag}
                            </span>
                          ))}
                        </div>
                      ) : null}
                    </>
                  ) : (
                    <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] leading-relaxed text-muted-fg">
                      {t('assistant.picker.noMetadata')}
                    </p>
                  )}
                  <p className="text-[10.5px] leading-snug text-subtle">{t('assistant.picker.hint')}</p>
                </div>
              ) : null}
            </div>
          </div>
          {error && models.length <= 1 ? (
            <p className="border-t border-border px-3 py-2 text-[11px] leading-snug text-warning">
              {t('assistant.pill.model.enumFailed', { error })}
            </p>
          ) : null}
          {onOpenSettings ? (
            <button
              type="button"
              className="flex w-full items-center gap-2 border-t border-border px-3 py-2 text-left text-[11.5px] text-muted-fg transition hover:bg-surface hover:text-foreground"
              onClick={() => {
                close()
                onOpenSettings()
              }}
            >
              <IconSettings size={13} stroke={1.8} />
              {t('assistant.pill.model.manage')}
            </button>
          ) : null}
        </Popover>
      ) : null}
    </div>
  )
}

/** Token 用量胶囊：累计值 + 每轮明细日志 + 全局用量入口 */
export function TokenPill({
  turns,
  totals,
  onOpenUsage,
}: {
  turns: TokenTurn[]
  totals: AssistantUsage
  onOpenUsage?: () => void
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const recent = [...turns].reverse().slice(0, 12)
  return (
    <div className="relative">
      <Pill
        icon={<IconCoin size={13} stroke={1.8} />}
        label={formatTokens(totals.total_tokens)}
        active={open}
        owner="token"
        onClick={() => setOpen(value => !value)}
      />
      {open ? (
        <Popover owner="token" onClose={() => setOpen(false)}>
          <div className="border-b border-border px-3 py-2">
            <div className="text-[11px] uppercase tracking-wider text-subtle">
              {t('assistant.pill.token.title')}
            </div>
            <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 font-mono text-[11.5px]">
              <span>
                {t('assistant.pill.token.input', { value: formatTokens(totals.prompt_tokens) })}
              </span>
              <span>
                {t('assistant.pill.token.output', { value: formatTokens(totals.completion_tokens) })}
              </span>
              <span className="text-foreground">
                {t('assistant.pill.token.total', { value: formatTokens(totals.total_tokens) })}
              </span>
            </div>
          </div>
          <div className="max-h-[260px] overflow-y-auto">
            {recent.length === 0 ? (
              <p className="px-3 py-3 text-[11px] text-subtle">{t('assistant.pill.token.empty')}</p>
            ) : (
              recent.map(turn => (
                <div
                  key={turn.id}
                  className="flex flex-col gap-0.5 border-b border-border/50 px-3 py-2 text-[11.5px] last:border-b-0"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono text-muted-fg">
                      {formatClock(turn.startedAt)} · {formatDuration(turn.elapsedMs)}
                      {turn.steps ? t('assistant.pill.token.steps', { count: turn.steps }) : ''}
                    </span>
                    <span className="font-mono text-foreground">{formatTokens(turn.usage.total_tokens)}</span>
                  </div>
                  <span className="font-mono text-[11px] text-subtle">
                    {t('assistant.pill.token.io', {
                      prompt: formatTokens(turn.usage.prompt_tokens),
                      completion: formatTokens(turn.usage.completion_tokens),
                    })}
                  </span>
                </div>
              ))
            )}
          </div>
          {onOpenUsage ? (
            <button
              type="button"
              className="assistant-pill-more"
              onClick={() => {
                setOpen(false)
                onOpenUsage()
              }}
            >
              {t('assistant.usage.open')}
            </button>
          ) : null}
        </Popover>
      ) : null}
    </div>
  )
}

function formatTokens(tokens: number): string {
  if (tokens < 1000) return String(tokens)
  return `${(tokens / 1000).toFixed(1)}k`
}

function formatClock(timestamp?: number): string {
  if (!timestamp) return '--:--'
  const date = new Date(timestamp)
  return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
}

function formatDuration(milliseconds?: number): string {
  if (!milliseconds || milliseconds <= 0) return '—'
  if (milliseconds < 1000) return `${milliseconds}ms`
  const seconds = Math.round(milliseconds / 1000)
  if (seconds < 60) return `${seconds}s`
  return `${Math.floor(seconds / 60)}m${seconds % 60}s`
}
