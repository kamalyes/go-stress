import { useCallback, useRef, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
import { IconArrowsMaximize, IconLayoutSidebarRight, IconX } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'
import { RoleAvatar } from './avatars'
import type { AgentTrace, ChatMessage } from './types'

/** 工作台面板：任务概览 / 时间线 / 文件变更 / 浏览器实时 / 团队 / 本会话工具 */
export type WorkbenchPanelKey = 'overview' | 'timeline' | 'changes' | 'browser' | 'team' | 'tools'

export interface WorkbenchPanel {
  key: WorkbenchPanelKey
  title: string
  icon: ReactNode
  body: ReactNode
}

export interface WorkbenchState {
  /** 当前展开的面板；null 表示整块收起 */
  panel: WorkbenchPanelKey | null
  /** docked 停靠右侧 / floating 浮窗 */
  mode: 'docked' | 'floating'
  /** 停靠宽度 */
  width: number
  /** 浮窗位置与尺寸 */
  float: { x: number; y: number; w: number; h: number }
}

const STORAGE_KEY = 'go-stress-workbench'

const DEFAULT_STATE: WorkbenchState = {
  panel: 'overview',
  mode: 'docked',
  width: 336,
  float: { x: 120, y: 96, w: 420, h: 460 },
}

/** 停靠宽度范围：太窄看不清画面，太宽对话区没法用 */
const MIN_WIDTH = 320
const MAX_WIDTH = 620

export function loadWorkbench(): WorkbenchState {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    // 窄屏默认收起任务面板：否则侧栏与右栏同时盖住对话区，界面显得拥挤
    if (!raw) {
      return window.innerWidth < 1100 ? { ...DEFAULT_STATE, panel: null } : DEFAULT_STATE
    }
    const parsed = JSON.parse(raw) as Partial<WorkbenchState>
    const panel =
      parsed.panel === 'overview' ||
      parsed.panel === 'timeline' ||
      parsed.panel === 'changes' ||
      parsed.panel === 'browser' ||
      parsed.panel === 'team' ||
      parsed.panel === 'tools'
        ? parsed.panel
        : null
    const float = parsed.float
    return {
      panel,
      mode: parsed.mode === 'floating' ? 'floating' : 'docked',
      width: clamp(Number(parsed.width) || DEFAULT_STATE.width, MIN_WIDTH, MAX_WIDTH),
      float: {
        x: Number(float?.x) || DEFAULT_STATE.float.x,
        y: Number(float?.y) || DEFAULT_STATE.float.y,
        w: clamp(Number(float?.w) || DEFAULT_STATE.float.w, 320, 900),
        h: clamp(Number(float?.h) || DEFAULT_STATE.float.h, 260, 900),
      },
    }
  } catch {
    return DEFAULT_STATE
  }
}

export function saveWorkbench(state: WorkbenchState) {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(state))
  } catch {
    // 隐私模式下存不了，忽略
  }
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(Math.max(value, min), max)
}

interface WorkbenchProps {
  state: WorkbenchState
  panels: WorkbenchPanel[]
  onPatch: (patch: Partial<WorkbenchState>) => void
  onClose: () => void
}

/**
 * 工作台容器：面板默认停靠在对话右侧，也能弹成浮窗
 *
 * 拖动与缩放都直接用指针事件 + 局部状态，不走 React 每帧全量提交，
 * 也不做“邻居实时形变预览”——松手才落定尺寸，避免 omp-studio 文档里
 * 记的那种每帧强制回流的掉帧问题
 */
export function Workbench({ state, panels, onPatch, onClose }: WorkbenchProps) {
  const active = panels.find(item => item.key === state.panel)
  if (!active) return null
  if (state.mode === 'floating') {
    return <FloatingPanel state={state} panels={panels} active={active} onPatch={onPatch} onClose={onClose} />
  }
  return <DockedPanel state={state} panels={panels} active={active} onPatch={onPatch} onClose={onClose} />
}

function DockedPanel({
  state,
  panels,
  active,
  onPatch,
  onClose,
}: WorkbenchProps & { active: WorkbenchPanel }) {
  const { t } = useI18n()
  const startResize = useCallback(
    (event: ReactPointerEvent<HTMLDivElement>) => {
      event.preventDefault()
      const startX = event.clientX
      const startWidth = state.width
      const move = (moveEvent: PointerEvent) => {
        onPatch({ width: clamp(startWidth - (moveEvent.clientX - startX), MIN_WIDTH, MAX_WIDTH) })
      }
      const stop = () => {
        window.removeEventListener('pointermove', move)
        window.removeEventListener('pointerup', stop)
      }
      window.addEventListener('pointermove', move)
      window.addEventListener('pointerup', stop)
    },
    [onPatch, state.width],
  )

  return (
    <aside className="assistant-dock" style={{ width: state.width }}>
      <header className="assistant-dock__head">
        <div className="assistant-dock__tabs">
          {panels.map(panel => (
            <button
              key={panel.key}
              type="button"
              title={panel.title}
              className={`assistant-dock__tab${panel.key === active.key ? ' is-active' : ''}`}
              onClick={() => onPatch({ panel: panel.key })}
            >
              {panel.icon}
            </button>
          ))}
        </div>
        <div className="assistant-dock__actions">
          <button
            type="button"
            title={t('assistant.workbench.action.popOut')}
            onClick={() => onPatch({ mode: 'floating' })}
          >
            <IconArrowsMaximize size={13} stroke={1.9} />
          </button>
          <button type="button" title={t('assistant.workbench.action.collapse')} onClick={onClose}>
            <IconX size={13} stroke={2} />
          </button>
        </div>
      </header>
      <div className="assistant-dock__body">{active.body}</div>
      <div
        className="assistant-dock__resizer"
        title={t('assistant.workbench.action.resizeWidth')}
        onPointerDown={startResize}
      />
    </aside>
  )
}

function FloatingPanel({
  state,
  panels,
  active,
  onPatch,
  onClose,
}: WorkbenchProps & { active: WorkbenchPanel }) {
  const { t } = useI18n()
  // 拖动/缩放过程只改局部 DOM，松手才写回 state，避免每帧重新渲染整棵对话
  const nodeRef = useRef<HTMLDivElement | null>(null)

  const startDrag = useCallback(
    (event: ReactPointerEvent<HTMLElement>) => {
      if (event.button !== 0) return
      const target = event.target as HTMLElement
      if (target.closest('button')) return
      event.preventDefault()
      const node = nodeRef.current
      if (!node) return
      const rect = state.float
      const startX = event.clientX
      const startY = event.clientY
      node.style.cursor = 'grabbing'
      const move = (moveEvent: PointerEvent) => {
        const x = clamp(rect.x + (moveEvent.clientX - startX), 8, window.innerWidth - 120)
        const y = clamp(rect.y + (moveEvent.clientY - startY), 8, window.innerHeight - 80)
        node.style.transform = `translate3d(${x - rect.x}px, ${y - rect.y}px, 0)`
      }
      const stop = (upEvent: PointerEvent) => {
        node.style.cursor = ''
        node.style.transform = ''
        window.removeEventListener('pointermove', move)
        window.removeEventListener('pointerup', stop)
        onPatch({
          float: {
            ...rect,
            x: clamp(rect.x + (upEvent.clientX - startX), 8, window.innerWidth - 120),
            y: clamp(rect.y + (upEvent.clientY - startY), 8, window.innerHeight - 80),
          },
        })
      }
      window.addEventListener('pointermove', move)
      window.addEventListener('pointerup', stop)
    },
    [onPatch, state.float],
  )

  const startResize = useCallback(
    (event: ReactPointerEvent<HTMLDivElement>) => {
      event.preventDefault()
      event.stopPropagation()
      const node = nodeRef.current
      if (!node) return
      const rect = state.float
      const startX = event.clientX
      const startY = event.clientY
      const move = (moveEvent: PointerEvent) => {
        node.style.width = `${clamp(rect.w + (moveEvent.clientX - startX), 320, window.innerWidth - rect.x - 8)}px`
        node.style.height = `${clamp(rect.h + (moveEvent.clientY - startY), 260, window.innerHeight - rect.y - 8)}px`
      }
      const stop = (upEvent: PointerEvent) => {
        window.removeEventListener('pointermove', move)
        window.removeEventListener('pointerup', stop)
        onPatch({
          float: {
            ...rect,
            w: clamp(rect.w + (upEvent.clientX - startX), 320, window.innerWidth - rect.x - 8),
            h: clamp(rect.h + (upEvent.clientY - startY), 260, window.innerHeight - rect.y - 8),
          },
        })
      }
      window.addEventListener('pointermove', move)
      window.addEventListener('pointerup', stop)
    },
    [onPatch, state.float],
  )

  return (
    <div
      ref={nodeRef}
      className="workbench-float"
      style={{
        left: state.float.x,
        top: state.float.y,
        width: state.float.w,
        height: state.float.h,
      }}
    >
      <header
        className="workbench-float__bar"
        onPointerDown={startDrag}
        onDoubleClick={() => onPatch({ mode: 'docked' })}
        title={t('assistant.workbench.action.dragTip')}
      >
        <span className="workbench-float__title">{active.title}</span>
        <div className="workbench-float__actions">
          {panels.map(panel => (
            <button
              key={panel.key}
              type="button"
              title={panel.title}
              className={`assistant-dock__tab${panel.key === active.key ? ' is-active' : ''}`}
              onClick={() => onPatch({ panel: panel.key })}
            >
              {panel.icon}
            </button>
          ))}
          <button
            type="button"
            title={t('assistant.workbench.action.dockRight')}
            onClick={() => onPatch({ mode: 'docked' })}
          >
            <IconLayoutSidebarRight size={13} stroke={1.9} />
          </button>
          <button type="button" title={t('assistant.workbench.action.closePanel')} onClick={onClose}>
            <IconX size={13} stroke={2} />
          </button>
        </div>
      </header>
      <div className="workbench-float__body">{active.body}</div>
      <div
        className="workbench-float__resize"
        onPointerDown={startResize}
        title={t('assistant.workbench.action.resize')}
      />
    </div>
  )
}

/** 团队面板：本轮所有子 agent 的角色、任务、状态与结论 */
export function TeamPanel({ members }: { members: AgentTrace[] }) {
  const { t } = useI18n()
  if (members.length === 0) {
    return <p className="assistant-dock__empty">{t('assistant.workbench.team.empty')}</p>
  }
  return (
    <div className="assistant-dock__list">
      {members.map(member => (
        <div key={member.id} className="assistant-dock__item">
          <div className="flex items-center gap-1.5">
            <RoleAvatar role={member.role} size={20} />
            <span className="font-mono text-[11.5px] text-foreground">{member.role}</span>
            <span
              className={
                member.state === 'running'
                  ? 'ml-auto rounded-full bg-primary/10 px-1.5 py-0.5 text-[10px] text-primary'
                  : member.state === 'error'
                    ? 'ml-auto rounded-full bg-danger/10 px-1.5 py-0.5 text-[10px] text-danger'
                    : 'ml-auto rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-fg'
              }
            >
              {member.state === 'running'
                ? t('assistant.workbench.team.status.running')
                : member.state === 'error'
                  ? t('assistant.workbench.team.status.failed')
                  : t('assistant.workbench.team.status.done')}
            </span>
          </div>
          {member.task ? (
            <p className="mt-1 text-[11.5px] leading-relaxed text-muted-fg">{member.task}</p>
          ) : null}
          <p className="mt-0.5 font-mono text-[10.5px] text-subtle">
            {t('assistant.tool.agent.meta.steps', { count: member.stepCount ?? member.steps.length })}
            {member.error ? ` · ${member.error}` : ''}
          </p>
          {member.answer ? (
            <p className="mt-1 max-h-24 overflow-y-auto whitespace-pre-wrap text-[11px] leading-relaxed text-subtle">
              {member.answer}
            </p>
          ) : null}
        </div>
      ))}
    </div>
  )
}

/** 本会话工具面板：按工具聚合调用次数与最近状态，快速判断这轮动了什么 */
export function SessionToolsPanel({ messages }: { messages: ChatMessage[] }) {
  const { t } = useI18n()
  const stats = new Map<string, { count: number; failed: number; running: number; last?: string }>()
  for (const message of messages) {
    for (const tool of message.tools) {
      const current = stats.get(tool.name) ?? { count: 0, failed: 0, running: 0 }
      current.count += 1
      if (tool.status === 'error') current.failed += 1
      if (tool.status === 'running') current.running += 1
      current.last = tool.args
      stats.set(tool.name, current)
    }
  }
  const rows = [...stats.entries()].sort((a, b) => b[1].count - a[1].count)
  if (rows.length === 0) {
    return <p className="assistant-dock__empty">{t('assistant.workbench.tools.empty')}</p>
  }
  return (
    <div className="assistant-dock__list">
      {rows.map(([name, stat]) => (
        <div key={name} className="assistant-dock__item">
          <div className="flex items-center gap-2">
            <span className="font-mono text-[11.5px] text-foreground">{name}</span>
            <span className="ml-auto font-mono text-[10.5px] text-subtle">
              {t('assistant.workbench.tools.count', { count: stat.count })}
            </span>
          </div>
          <p className="mt-0.5 flex flex-wrap gap-1.5 font-mono text-[10.5px] text-subtle">
            {stat.failed > 0 ? (
              <span className="text-danger">
                {t('assistant.workbench.tools.failed', { count: stat.failed })}
              </span>
            ) : null}
            {stat.running > 0 ? (
              <span className="text-primary">
                {t('assistant.workbench.tools.running', { count: stat.running })}
              </span>
            ) : null}
            {stat.failed === 0 && stat.running === 0 ? (
              <span>{t('assistant.workbench.tools.allOk')}</span>
            ) : null}
          </p>
          {stat.last ? (
            <p className="mt-0.5 truncate font-mono text-[10.5px] text-subtle" title={stat.last}>
              {stat.last}
            </p>
          ) : null}
        </div>
      ))}
    </div>
  )
}
