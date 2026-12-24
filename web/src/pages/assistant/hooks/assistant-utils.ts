import type { AssistantSessionMeta } from '@/lib/api'
import { translate } from '@/lib/i18n'
export function formatTokens(tokens: number): string {
  if (tokens < 1000) return String(tokens)
  return `${(tokens / 1000).toFixed(1)}k`
}

/** 估算费用（美元）：小于 1 分保留四位小数，避免小额显示成 0 */
export function formatCost(cost?: number): string {
  const value = typeof cost === 'number' && Number.isFinite(cost) ? cost : 0
  if (value > 0 && value < 0.01) return `$${value.toFixed(4)}`
  return `$${value.toFixed(2)}`
}

/** 一轮对话的总耗时：不到 1 分钟按秒，超过按分秒 */
export function formatTurnDuration(milliseconds: number): string {
  if (milliseconds < 1000) return `${milliseconds}ms`
  const seconds = Math.round(milliseconds / 1000)
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  const rest = seconds % 60
  return rest > 0 ? `${minutes}m${rest}s` : `${minutes}m`
}

/** 主动停止后的收尾文案：每次随机一条，比静默结束更有反馈 */
export const STOP_NOTES = [
  'assistant.stopNote.1',
  'assistant.stopNote.2',
  'assistant.stopNote.3',
  'assistant.stopNote.4',
  'assistant.stopNote.5',
  'assistant.stopNote.6',
]

export function randomStopNote(): string {
  return translate(STOP_NOTES[Math.floor(Math.random() * STOP_NOTES.length)])
}

export const INPUT_HISTORY_KEY = 'go-stress.assistant.history'
export const INPUT_HISTORY_LIMIT = 50

export function loadInputHistory(): string[] {
  try {
    const raw = window.localStorage.getItem(INPUT_HISTORY_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed
      .filter((item): item is string => typeof item === 'string' && item.trim() !== '')
      .slice(-INPUT_HISTORY_LIMIT)
  } catch {
    return []
  }
}

export function saveInputHistory(items: string[]): void {
  try {
    window.localStorage.setItem(INPUT_HISTORY_KEY, JSON.stringify(items.slice(-INPUT_HISTORY_LIMIT)))
  } catch {
    // 隐私模式下写不了 localStorage，忽略即可
  }
}

/** 实时画面偏好：只在本次标签页内记住，刷新后会重新自动展开 */
export const LIVE_PREF_KEY = 'go-stress.assistant.live'

export function liveViewPreferred(): boolean {
  try {
    return window.sessionStorage.getItem(LIVE_PREF_KEY) !== 'off'
  } catch {
    return true
  }
}

export function rememberLiveView(open: boolean): void {
  try {
    window.sessionStorage.setItem(LIVE_PREF_KEY, open ? 'on' : 'off')
  } catch {
    // 隐私模式下写不了 sessionStorage，忽略即可
  }
}

/** 会话事件到达时把侧边栏条目补上或就地改名 */
export function upsertSession(
  sessions: AssistantSessionMeta[],
  id: string,
  title: string,
): AssistantSessionMeta[] {
  const now = new Date().toISOString()
  const existing = sessions.find(session => session.id === id)
  if (existing) {
    return sessions.map(session =>
      session.id === id ? { ...session, title, updated_at: now } : session,
    )
  }
  return [{ id, title, created_at: now, updated_at: now, turns: 0 }, ...sessions]
}
