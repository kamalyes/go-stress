import { useMemo, useState } from 'react'
import { IconChevronDown, IconChevronRight, IconCopy, IconFileDiff } from '@tabler/icons-react'
import { copyText } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'
import { diffLines } from './components/message-tools'
import type { ChatMessage } from './types'

/** 会落盘文件的工具：只有它们计入会话文件变更汇总 */
const CHANGE_TOOLS = new Set(['workspace_write', 'workspace_edit', 'stress_save_config'])

interface FileChange {
  path: string
  /** 最近一次改动它的工具名 */
  tool: string
  /** 本会话累计新增与删除行数 */
  added: number
  removed: number
  edits: number
  /** 最近一次编辑的新旧文本，用于展开看行级 diff */
  before?: string
  after?: string
  /** 最近一次写入的完整内容（写入类工具没有新旧文本） */
  preview?: string
}

/** 把一条工具调用折算成文件变更：编辑算差异行数，写入按整文件计新增 */
function recordChange(tool: { name: string; args: string }, changes: Map<string, FileChange>) {
  let parsed: {
    path?: unknown
    content?: unknown
    config?: unknown
    old_string?: unknown
    new_string?: unknown
  }
  try {
    parsed = JSON.parse(tool.args) as typeof parsed
  } catch {
    // 参数不是合法 JSON 时跳过这条记录
    return
  }
  if (typeof parsed.path !== 'string' || !parsed.path.trim()) return
  const path = parsed.path.trim()
  const change = changes.get(path) ?? { path, tool: tool.name, added: 0, removed: 0, edits: 0 }
  change.tool = tool.name
  change.edits += 1
  if (tool.name === 'workspace_edit') {
    const before = typeof parsed.old_string === 'string' ? parsed.old_string : ''
    const after = typeof parsed.new_string === 'string' ? parsed.new_string : ''
    const diff = diffLines(before, after)
    change.added += diff.added
    change.removed += diff.removed
    change.before = before
    change.after = after
    delete change.preview
  } else {
    const body =
      typeof parsed.content === 'string'
        ? parsed.content
        : typeof parsed.config === 'string'
          ? parsed.config
          : ''
    change.added += body === '' ? 0 : body.split('\n').length
    change.preview = body
    delete change.before
    delete change.after
  }
  changes.set(path, change)
}

/** 汇总整个会话的文件变更：按路径合并，后一次改动覆盖最近一次内容 */
function collectChanges(messages: ChatMessage[]): FileChange[] {
  const changes = new Map<string, FileChange>()
  for (const message of messages) {
    if (message.role !== 'assistant') continue
    for (const tool of message.tools) {
      if (!CHANGE_TOOLS.has(tool.name) || tool.status === 'error') continue
      recordChange(tool, changes)
    }
  }
  return [...changes.values()].sort((left, right) => {
    const leftTotal = left.added + left.removed
    const rightTotal = right.added + right.removed
    if (leftTotal !== rightTotal) return rightTotal - leftTotal
    if (left.edits !== right.edits) return right.edits - left.edits
    return left.path.localeCompare(right.path)
  })
}

/**
 * 本会话文件变更面板
 *
 * 对齐 Agent HUD 的 Changes 视图：把会话里写过的文件按路径汇总，
 * 显示累计增删行数，点开可看最近一次的 diff 或写入内容
 */
export function ChangesPanel({ messages }: { messages: ChatMessage[] }) {
  const { t } = useI18n()
  const [openPaths, setOpenPaths] = useState<string[]>([])
  const changes = useMemo(() => collectChanges(messages), [messages])
  if (changes.length === 0) {
    return <p className="assistant-dock__empty">{t('assistant.changes.empty')}</p>
  }
  const totalAdded = changes.reduce((sum, change) => sum + change.added, 0)
  const totalRemoved = changes.reduce((sum, change) => sum + change.removed, 0)
  const toggle = (path: string) => {
    setOpenPaths(previous =>
      previous.includes(path) ? previous.filter(item => item !== path) : [...previous, path],
    )
  }

  return (
    <div className="assistant-changes">
      <div className="assistant-changes__head">
        <span>{t('assistant.changes.files', { count: changes.length })}</span>
        <span className="assistant-changes__total">
          <span className="is-add">+{totalAdded}</span>
          <span className="is-remove">-{totalRemoved}</span>
        </span>
      </div>
      <ul className="assistant-changes__list">
        {changes.map(change => {
          const open = openPaths.includes(change.path)
          const diff =
            change.before !== undefined && change.after !== undefined
              ? diffLines(change.before, change.after)
              : null
          return (
            <li key={change.path} className="assistant-changes__item">
              <div className="assistant-changes__row">
                <button
                  type="button"
                  className="assistant-changes__toggle"
                  title={change.path}
                  onClick={() => toggle(change.path)}
                >
                  {open ? (
                    <IconChevronDown size={11} stroke={1.9} />
                  ) : (
                    <IconChevronRight size={11} stroke={1.9} />
                  )}
                  <IconFileDiff size={13} stroke={1.8} />
                  <span className="assistant-changes__path">{change.path}</span>
                </button>
                <span className="assistant-changes__stat">
                  <span className="is-add">+{change.added}</span>
                  <span className="is-remove">-{change.removed}</span>
                  <span className="assistant-changes__edits">
                    {t('assistant.changes.edits', { count: change.edits })}
                  </span>
                  <button
                    type="button"
                    title={t('assistant.overview.copyArtifactPath')}
                    aria-label={t('assistant.overview.copyArtifactPath')}
                    onClick={() =>
                      void copyText(change.path, t('assistant.overview.artifactCopied'))
                    }
                  >
                    <IconCopy size={11} stroke={1.8} />
                  </button>
                </span>
              </div>
              {open ? (
                diff ? (
                  <div className="assistant-changes__diff">
                    {diff.rows.map((row, index) => (
                      <div
                        key={`${index}-${row.type}`}
                        className={`assistant-artifact__diff-line is-${row.type}`}
                      >
                        <span className="assistant-artifact__diff-mark">
                          {row.type === 'add' ? '+' : row.type === 'remove' ? '-' : ' '}
                        </span>
                        <span>{row.text || ' '}</span>
                      </div>
                    ))}
                    {diff.hidden > 0 ? (
                      <div className="assistant-artifact__diff-more">
                        {t('assistant.artifact.moreLines', { count: diff.hidden })}
                      </div>
                    ) : null}
                  </div>
                ) : change.preview ? (
                  <pre className="assistant-changes__preview">{change.preview}</pre>
                ) : (
                  <p className="assistant-changes__hint">{t('assistant.changes.noDiff')}</p>
                )
              ) : null}
            </li>
          )
        })}
      </ul>
    </div>
  )
}
