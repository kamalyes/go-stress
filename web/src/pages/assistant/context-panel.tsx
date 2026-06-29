/** 输入框 @ 上下文面板：文件、技能与会话三类候选 */

import type { AssistantContextFile, AssistantSessionMeta } from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'
import type { PaletteItem } from './slash'

export type ContextKind = 'file' | 'skill' | 'session'

/** 一条候选 */
export interface ContextItem {
  kind: ContextKind
  key: string
  label: string
  detail: string
  /** 选中后插入输入框的文本 */
  insert: string
}

const KIND_LABEL: Record<ContextKind, string> = {
  file: 'assistant.context.kind.file',
  skill: 'assistant.context.kind.skill',
  session: 'assistant.context.kind.session',
}

/**
 * 判断输入是否处于 @ 引用状态
 *
 * 只认「空白之后或开头」的 @，避免把邮箱地址 a@b.com 当成引用；
 * 返回的 start 是 @ 的下标，用于替换整段引用
 */
export function atQuery(draft: string): { query: string; start: number } | null {
  const match = /(^|\s)@([^\s@]*)$/.exec(draft)
  if (!match) return null
  const query = match[2] ?? ''
  return { query, start: draft.length - query.length - 1 }
}

/** 过滤并合并三类候选；文件优先，其次技能与会话 */
export function contextItems(
  files: AssistantContextFile[] | null,
  skills: PaletteItem[],
  sessions: AssistantSessionMeta[],
  query: string,
): ContextItem[] {
  const keyword = query.trim().toLowerCase()
  const hit = (text: string) => keyword === '' || text.toLowerCase().includes(keyword)

  const items: ContextItem[] = []
  for (const file of files ?? []) {
    if (!hit(file.path)) continue
    items.push({
      kind: 'file',
      key: `file-${file.path}`,
      label: file.path,
      detail: formatBytes(file.bytes),
      insert: `@${file.path}`,
    })
  }
  for (const skill of skills) {
    if (!hit(skill.name) && !hit(skill.title)) continue
    items.push({
      kind: 'skill',
      key: `skill-${skill.name}`,
      label: skill.title,
      detail: skill.description,
      insert: `/${skill.name}`,
    })
  }
  for (const session of sessions) {
    if (!hit(session.title)) continue
    items.push({
      kind: 'session',
      key: `session-${session.id}`,
      label: session.title,
      detail: translate('assistant.context.sessionDetail'),
      insert: `@session:${session.id}`,
    })
  }
  return items.slice(0, 12)
}

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return ''
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

/** @ 候选面板：键盘事件由输入框统一处理，这里只负责渲染 */
export function ContextPanel({
  items,
  activeIndex,
  onPick,
}: {
  items: ContextItem[]
  activeIndex: number
  onPick: (item: ContextItem) => void
}) {
  const { t } = useI18n()
  if (items.length === 0) return null

  return (
    <div className="slash-panel">
      {items.map((item, index) => (
        <button
          key={item.key}
          type="button"
          className={`slash-item${index === activeIndex ? ' is-active' : ''}`}
          // mousedown 阻止默认行为，避免输入框先失焦导致点击丢失
          onMouseDown={event => {
            event.preventDefault()
            onPick(item)
          }}
        >
          <span className="slash-name">{item.label}</span>
          <span className="slash-meta">
            <span className="slash-desc">{item.detail}</span>
          </span>
          <span className={`slash-kind${item.kind === 'skill' ? ' is-skill' : ''}`}>
            {t(KIND_LABEL[item.kind])}
          </span>
        </button>
      ))}
    </div>
  )
}
