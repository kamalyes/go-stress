import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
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
import type { ApprovalMode, AssistantAgentRole, AssistantUsage } from '@/lib/api'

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
}: {
  children: ReactNode
  onClose: () => void
  owner: string
  triggerRef?: RefObject<HTMLButtonElement | null>
  wide?: boolean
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
      className={`absolute bottom-[calc(100%+8px)] left-0 z-30 overflow-hidden rounded-[10px] border border-border-strong bg-background shadow-lg ${
        wide ? 'w-[310px]' : 'w-[280px]'
      }`}
    >
      {children}
    </div>
  )
}

/** 审批模式选项：文案与图标对齐控制台的四种审批方式 */
const APPROVAL_OPTIONS: {
  key: ApprovalMode
  label: string
  description: string
  icon: ReactNode
  danger?: boolean
}[] = [
  {
    key: 'manual',
    label: '手动审批',
    description: '重要操作由你确认',
    icon: <IconHandStop size={16} stroke={1.8} />,
  },
  {
    key: 'auto',
    label: '自动审批',
    description: '白名单外的域名自动放行并记录审计',
    icon: <IconShieldCheck size={16} stroke={1.8} />,
  },
  {
    key: 'full',
    label: '完全访问',
    description: '不经审批，直接在本机运行',
    icon: <IconAlertTriangle size={16} stroke={1.8} />,
    danger: true,
  },
  {
    key: 'custom',
    label: '自定义',
    description: '按配置文件的白名单规则放行',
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
  const [open, setOpen] = useState(false)
  const current = APPROVAL_OPTIONS.find(item => item.key === mode) ?? APPROVAL_OPTIONS[0]
  return (
    <div className="relative">
      <button
        type="button"
        title={`审批模式：${current.label}`}
        data-composer-trigger="access"
        onClick={() => setOpen(value => !value)}
        className={
          current.danger
            ? 'flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-warning/50 bg-warning/10 px-2.5 font-mono text-[11.5px] text-warning'
            : 'flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-border bg-surface px-2.5 font-mono text-[11.5px] text-muted-fg transition hover:border-border-strong hover:text-foreground'
        }
      >
        {current.icon}
        <span className="max-md:hidden">{current.label}</span>
        {pending > 0 ? (
          <span className="rounded-full bg-warning/20 px-1.5 text-[10px] text-warning">{pending}</span>
        ) : null}
        <IconChevronDown size={11} stroke={2} className="opacity-60" />
      </button>
      {open ? (
        <Popover wide owner="access" onClose={() => setOpen(false)}>
          <div className="flex items-center justify-between gap-2 px-3.5 pb-1.5 pt-2.5">
            <span className="text-[11px] uppercase tracking-wider text-subtle">如何批准 Agent 的操作？</span>
            {onOpenSettings ? (
              <button
                type="button"
                className="text-[11px] text-primary hover:underline"
                onClick={() => {
                  setOpen(false)
                  onOpenSettings()
                }}
              >
                了解详情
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
                      {option.label}
                    </span>
                    <span className={option.danger ? 'text-[11px] leading-snug text-warning/80' : 'text-[11px] leading-snug text-subtle'}>
                      {option.description}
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
  const [open, setOpen] = useState(false)
  const pick = (name: string) => {
    onPick(name)
    setOpen(false)
  }
  return (
    <div className="relative">
      <Pill
        icon={<IconRobot size={13} stroke={1.8} />}
        label={activeAgent || '主 Agent'}
        active={open || Boolean(activeAgent)}
        compact
        owner="agent"
        onClick={() => setOpen(value => !value)}
      />
      {open ? (
        <Popover owner="agent" onClose={() => setOpen(false)}>
          <div className="border-b border-border px-3 py-2 text-[11px] uppercase tracking-wider text-subtle">
            选择执行角色
          </div>
          <button
            type="button"
            onClick={() => pick('')}
            className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs text-foreground transition hover:bg-surface"
          >
            <span>
              主 Agent
              <span className="ml-1 text-subtle">按工具自动编排</span>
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
            <p className="px-3 py-3 text-[11px] text-subtle">当前没有可用的子 agent 角色</p>
          ) : null}
        </Popover>
      ) : null}
    </div>
  )
}

/** 团队模式开关：开启后队长拆解目标、并行派发多个子 agent，再汇总结论 */
export function TeamPill({ active, onClick }: { active: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      title="团队模式：队长拆解任务，并行派发多个子 agent"
      onClick={onClick}
      className={
        active
          ? 'flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-primary/50 bg-primary/10 px-2.5 font-mono text-[11.5px] text-primary'
          : 'flex h-7 shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-border bg-surface px-2.5 font-mono text-[11.5px] text-muted-fg transition hover:border-border-strong hover:text-foreground'
      }
    >
      <IconUsers size={13} stroke={1.8} />
      <span className="max-md:hidden">团队</span>
    </button>
  )
}

/** 模型胶囊：列出端点支持的模型，选中即热切换 */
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
  onPick: (model: string) => void
  onOpenSettings?: () => void
}) {
  const [open, setOpen] = useState(false)
  return (
    <div className="relative min-w-0">
      <Pill
        icon={<IconSparkles size={13} stroke={1.8} />}
        label={current || '选择模型'}
        active={open}
        compact
        owner="model"
        onClick={() => setOpen(value => !value)}
      />
      {open ? (
        <Popover wide owner="model" onClose={() => setOpen(false)}>
          <div className="flex items-center justify-between border-b border-border px-3 py-2">
            <span className="text-[11px] uppercase tracking-wider text-subtle">切换模型</span>
            {loading ? <span className="text-[11px] text-subtle">加载中…</span> : null}
          </div>
          <div className="max-h-[280px] overflow-y-auto py-1">
            {models.length === 0 ? (
              <p className="px-3 py-3 text-[11px] text-subtle">
                当前端点没有返回可用模型，可在模型设置里手填模型名
              </p>
            ) : (
              models.map(model => {
                const selected = model === current
                return (
                  <button
                    key={model}
                    type="button"
                    onClick={() => {
                      setOpen(false)
                      if (!selected) onPick(model)
                    }}
                    className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left transition hover:bg-surface"
                  >
                    <span className="mono min-w-0 truncate text-xs text-foreground">{model}</span>
                    {selected ? (
                      <IconCheck size={14} stroke={2.4} className="shrink-0 text-success" />
                    ) : null}
                  </button>
                )
              })
            )}
          </div>
          {error && models.length <= 1 ? (
            <p className="border-t border-border px-3 py-2 text-[11px] leading-snug text-warning">
              无法枚举模型：{error}
            </p>
          ) : null}
          {onOpenSettings ? (
            <button
              type="button"
              className="flex w-full items-center gap-2 border-t border-border px-3 py-2 text-left text-[11.5px] text-muted-fg transition hover:bg-surface hover:text-foreground"
              onClick={() => {
                setOpen(false)
                onOpenSettings()
              }}
            >
              <IconSettings size={13} stroke={1.8} />
              添加 / 管理模型
            </button>
          ) : null}
        </Popover>
      ) : null}
    </div>
  )
}

/** Token 用量胶囊：累计值 + 每轮明细日志 */export function TokenPill({ turns, totals }: { turns: TokenTurn[]; totals: AssistantUsage }) {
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
            <div className="text-[11px] uppercase tracking-wider text-subtle">Token 用量</div>
            <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 font-mono text-[11.5px]">
              <span>输入 {formatTokens(totals.prompt_tokens)}</span>
              <span>输出 {formatTokens(totals.completion_tokens)}</span>
              <span className="text-foreground">合计 {formatTokens(totals.total_tokens)}</span>
            </div>
          </div>
          <div className="max-h-[260px] overflow-y-auto">
            {recent.length === 0 ? (
              <p className="px-3 py-3 text-[11px] text-subtle">本轮会话还没有 token 消耗记录</p>
            ) : (
              recent.map(turn => (
                <div
                  key={turn.id}
                  className="flex flex-col gap-0.5 border-b border-border/50 px-3 py-2 text-[11.5px] last:border-b-0"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono text-muted-fg">
                      {formatClock(turn.startedAt)} · {formatDuration(turn.elapsedMs)}
                      {turn.steps ? ` · ${turn.steps} 步` : ''}
                    </span>
                    <span className="font-mono text-foreground">{formatTokens(turn.usage.total_tokens)}</span>
                  </div>
                  <span className="font-mono text-[11px] text-subtle">
                    入 {formatTokens(turn.usage.prompt_tokens)} · 出 {formatTokens(turn.usage.completion_tokens)}
                  </span>
                </div>
              ))
            )}
          </div>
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
