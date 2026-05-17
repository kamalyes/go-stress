import { useEffect, useMemo, useState } from 'react'
import {
  IconEdit,
  IconLayoutSidebarLeftCollapse,
  IconMessage,
  IconPlus,
  IconSearch,
  IconTrash,
} from '@tabler/icons-react'
import clsx from 'clsx'
import type { AssistantSessionMeta } from '@/lib/api'

/**
 * 会话侧边栏
 *
 * 布局对齐 Open WebUI / LibreChat：顶部「新对话」，下面搜索框，
 * 列表按更新时间分组（今天 / 昨天 / 近 7 天 / 更早），条目悬停出现重命名与删除
 */
export function SessionSidebar({
  sessions,
  activeId,
  runningIds,
  collapsed,
  onToggleCollapse,
  onSelect,
  onCreate,
  onRename,
  onDelete,
  width,
}: {
  sessions: AssistantSessionMeta[]
  activeId: string
  /** 正在后台跑的会话：条目标运行中，删除前要先停 */
  runningIds: string[]
  collapsed: boolean
  onToggleCollapse: () => void
  onSelect: (id: string) => void
  onCreate: () => void
  onRename: (id: string, title: string) => void
  onDelete: (id: string) => void
  /** 展开时的宽度：外层拖拽分栏传进来 */
  width?: number
}) {
  const [keyword, setKeyword] = useState('')
  const [editingId, setEditingId] = useState('')
  const [draft, setDraft] = useState('')
  // 会话可能几百个：先渲染一屏，滚到底再续，避免一次挂满 DOM
  const [limit, setLimit] = useState(SESSION_PAGE_SIZE)

  useEffect(() => {
    setLimit(SESSION_PAGE_SIZE)
  }, [keyword])

  const groups = useMemo(() => groupSessions(sessions, keyword), [sessions, keyword])
  const { groups: visibleGroups, total } = useMemo(() => takeGroups(groups, limit), [groups, limit])

  if (collapsed) {
    return (
      <div className="assistant-rail">
        <button
          type="button"
          className="assistant-rail-btn"
          title="展开会话列表"
          onClick={onToggleCollapse}
        >
          <IconLayoutSidebarLeftCollapse size={16} stroke={1.8} className="rotate-180" />
        </button>
        <button type="button" className="assistant-rail-btn" title="新对话" onClick={onCreate}>
          <IconPlus size={16} stroke={2} />
        </button>
      </div>
    )
  }

  const startRename = (session: AssistantSessionMeta) => {
    setEditingId(session.id)
    setDraft(session.title)
  }

  const commitRename = () => {
    const title = draft.trim()
    if (editingId && title) onRename(editingId, title)
    setEditingId('')
    setDraft('')
  }

  return (
    <aside className="assistant-sidebar" style={width ? { width } : undefined}>
      <div className="assistant-sidebar-head">
        <button type="button" className="assistant-new-btn" onClick={onCreate}>
          <IconPlus size={14} stroke={2.2} />
          新对话
        </button>
        <button
          type="button"
          className="assistant-rail-btn"
          title="收起会话列表"
          onClick={onToggleCollapse}
        >
          <IconLayoutSidebarLeftCollapse size={15} stroke={1.8} />
        </button>
      </div>

      <div className="assistant-search">
        <IconSearch size={13} stroke={1.8} />
        <input
          value={keyword}
          placeholder="搜索会话"
          spellCheck={false}
          onChange={event => setKeyword(event.target.value)}
        />
      </div>

      <div
        className="assistant-session-list"
        onScroll={event => {
          const node = event.currentTarget
          // 距底部 120px 内就续一页，滚动时不至于空一截
          if (node.scrollTop + node.clientHeight < node.scrollHeight - 120) return
          setLimit(current => (current < total ? current + SESSION_PAGE_SIZE : current))
        }}
      >
        {groups.length === 0 ? (
          <p className="assistant-session-empty">
            {sessions.length === 0 ? '还没有会话，直接提问即可开始' : '没有匹配的会话'}
          </p>
        ) : (
          <>
            {visibleGroups.map(group => (
            <div key={group.label} className="assistant-session-group">
              <span className="assistant-session-group-label">{group.label}</span>
              {group.items.map(session => (
                <div
                  key={session.id}
                  className={clsx(
                    'assistant-session-item',
                    session.id === activeId && 'is-active',
                  )}
                >
                  {editingId === session.id ? (
                    <input
                      autoFocus
                      className="assistant-session-rename"
                      value={draft}
                      onChange={event => setDraft(event.target.value)}
                      onBlur={commitRename}
                      onKeyDown={event => {
                        if (event.key === 'Enter') commitRename()
                        if (event.key === 'Escape') {
                          setEditingId('')
                          setDraft('')
                        }
                      }}
                    />
                  ) : (
                    <button
                      type="button"
                      className="assistant-session-main"
                      onClick={() => onSelect(session.id)}
                      title={session.title}
                    >
                      <IconMessage size={13} stroke={1.7} className="shrink-0 opacity-60" />
                      <span className="truncate">{session.title}</span>
                      {runningIds.includes(session.id) ? (
                        <span
                          className="ml-auto h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-primary"
                          title="运行中"
                        />
                      ) : null}
                    </button>
                  )}
                  <span className="assistant-session-actions">
                    <button
                      type="button"
                      title="重命名"
                      onClick={() => startRename(session)}
                    >
                      <IconEdit size={12} stroke={1.8} />
                    </button>
                    <button
                      type="button"
                      title="删除"
                      disabled={runningIds.includes(session.id)}
                      onClick={() => onDelete(session.id)}
                    >
                      <IconTrash size={12} stroke={1.8} />
                    </button>
                  </span>
                </div>
              ))}
            </div>
            ))}
            {total > limit ? (
              <button
                type="button"
                className="assistant-session-more"
                onClick={() => setLimit(current => current + SESSION_PAGE_SIZE)}
              >
                加载更多（{Math.min(limit, total)}/{total}）
              </button>
            ) : null}
          </>
        )}
      </div>
    </aside>
  )
}

/** 每次续加载的会话条数 */
const SESSION_PAGE_SIZE = 40

/** 按条数截断分组列表，保留分组结构 */
function takeGroups(
  groups: SessionGroup[],
  limit: number,
): { groups: SessionGroup[]; total: number } {
  const total = groups.reduce((sum, group) => sum + group.items.length, 0)
  if (total <= limit) return { groups, total }

  let left = limit
  const sliced: SessionGroup[] = []
  for (const group of groups) {
    if (left <= 0) break
    const items = group.items.slice(0, left)
    sliced.push({ label: group.label, items })
    left -= items.length
  }
  return { groups: sliced, total }
}

interface SessionGroup {
  label: string
  items: AssistantSessionMeta[]
}

/** 按更新时间分组：今天 / 昨天 / 近 7 天 / 更早 */
function groupSessions(sessions: AssistantSessionMeta[], keyword: string): SessionGroup[] {
  const query = keyword.trim().toLowerCase()
  const filtered = query
    ? sessions.filter(session => session.title.toLowerCase().includes(query))
    : sessions

  const now = new Date()
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  const startOfYesterday = startOfToday - 24 * 60 * 60 * 1000
  const startOfWeek = startOfToday - 7 * 24 * 60 * 60 * 1000

  const buckets: SessionGroup[] = [
    { label: '今天', items: [] },
    { label: '昨天', items: [] },
    { label: '近 7 天', items: [] },
    { label: '更早', items: [] },
  ]

  for (const session of filtered) {
    const at = new Date(session.updated_at).getTime()
    if (at >= startOfToday) buckets[0].items.push(session)
    else if (at >= startOfYesterday) buckets[1].items.push(session)
    else if (at >= startOfWeek) buckets[2].items.push(session)
    else buckets[3].items.push(session)
  }

  return buckets.filter(bucket => bucket.items.length > 0)
}
