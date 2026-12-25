import { useEffect, useMemo, useRef, useState } from 'react'
import { IconCopy, IconFileText } from '@tabler/icons-react'
import { copyText } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'
import { ToolCard } from '../tool-card'
import { parseTaskPlan } from '../task-plan'
import type { TaskPlanData, ToolRun } from '../types'
export function MessageTools({
  tools,
  onUseConfig,
  onCancel,
}: {
  tools: ToolRun[]
  onUseConfig: (yaml: string) => void
  onCancel: (id: string) => void
}) {
  const others = tools.filter(tool => tool.name !== TASK_PLAN_TOOL)

  return (
    <div className="flex flex-col gap-1.5">
      {others.map(tool => (
        <ToolCard key={tool.id} tool={tool} onUseConfig={onUseConfig} onCancel={onCancel} />
      ))}
    </div>
  )
}

/** 会落盘文件的工具：产出卡片直接从工具入参里取 path */
const ARTIFACT_TOOLS = new Set(['workspace_write', 'workspace_edit', 'stress_save_config'])

interface MessageArtifact {
  id: string
  path: string
  tool: string
  yaml?: string
  preview?: string
  /** workspace_edit 的新旧文本：用于在对话里展示「改了哪几行」 */
  before?: string
  after?: string
}

export interface DiffRow {
  type: 'same' | 'remove' | 'add'
  text: string
}

/** 轻量行级 diff：截取公共前后缀并保留 3 行上下文，足够在产出卡片里看懂改动 */
export function diffLines(before: string, after: string): {
  rows: DiffRow[]
  added: number
  removed: number
  hidden: number
} {
  const a = before === '' ? [] : before.split('\n')
  const b = after === '' ? [] : after.split('\n')
  let start = 0
  while (start < a.length && start < b.length && a[start] === b[start]) start += 1
  let endA = a.length - 1
  let endB = b.length - 1
  while (endA >= start && endB >= start && a[endA] === b[endB]) {
    endA -= 1
    endB -= 1
  }
  const rows: DiffRow[] = []
  for (let i = Math.max(0, start - 3); i < start; i += 1) {
    rows.push({ type: 'same', text: a[i] })
  }
  for (let i = start; i <= endA; i += 1) rows.push({ type: 'remove', text: a[i] })
  for (let j = start; j <= endB; j += 1) rows.push({ type: 'add', text: b[j] })
  for (let i = endA + 1; i <= Math.min(a.length - 1, endA + 3); i += 1) {
    rows.push({ type: 'same', text: a[i] })
  }
  const added = Math.max(0, endB - start + 1)
  const removed = Math.max(0, endA - start + 1)
  const limited = rows.slice(0, 200)
  return { rows: limited, added, removed, hidden: rows.length - limited.length }
}

/** 当前消息写入的文件：按路径去重，便于像 Control 一样把文件直接交付到对话里 */
function artifactsOfMessage(tools: ToolRun[]): MessageArtifact[] {
  const out: MessageArtifact[] = []
  const seen = new Set<string>()
  for (const tool of tools) {
    if (!ARTIFACT_TOOLS.has(tool.name) || tool.status === 'error') continue
    try {
      const parsed = JSON.parse(tool.args) as {
        path?: unknown
        config?: unknown
        content?: unknown
        old_string?: unknown
        new_string?: unknown
      }
      if (typeof parsed.path !== 'string' || !parsed.path.trim()) continue
      const path = parsed.path.trim()
      if (seen.has(path)) continue
      seen.add(path)
      const config =
        tool.name === 'stress_save_config' && typeof parsed.config === 'string'
          ? parsed.config
          : undefined
      const preview =
        config ??
        (typeof parsed.content === 'string'
          ? parsed.content
          : typeof parsed.new_string === 'string'
            ? parsed.new_string
            : undefined)
      const isEdit = tool.name === 'workspace_edit'
      const before = isEdit && typeof parsed.old_string === 'string' ? parsed.old_string : undefined
      const after =
        isEdit && typeof parsed.new_string === 'string' ? parsed.new_string : undefined
      out.push({ id: tool.id, path, tool: tool.name, yaml: config, preview, before, after })
    } catch {
      // 参数不是合法 JSON 时跳过这条记录
    }
  }
  return out
}

/**
 * 把元素底部滚进最近的滚动容器：只往下滚到刚好露出底部，且不让元素顶部滚出视口
 */
function revealInScroller(el: HTMLElement | null) {
  if (!el) return
  let scroller = el.parentElement
  while (scroller && !/(auto|scroll)/.test(getComputedStyle(scroller).overflowY)) {
    scroller = scroller.parentElement
  }
  if (!scroller) return
  const box = el.getBoundingClientRect()
  const view = scroller.getBoundingClientRect()
  const gap = 12
  const delta = Math.min(box.bottom - view.bottom + gap, box.top - view.top - gap)
  if (delta > 0) scroller.scrollBy({ top: delta, behavior: 'smooth' })
}

/** 单条产出卡片：支持展开预览与复制内容 */
function ArtifactCard({
  artifact,
  onUseConfig,
}: {
  artifact: MessageArtifact
  onUseConfig: (yaml: string) => void
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const wrapRef = useRef<HTMLDivElement>(null)
  // 展开后把预览滚进可视区：卡片在底部时面板展开在视口之外，看着像没反应
  useEffect(() => {
    if (open) revealInScroller(wrapRef.current)
  }, [open])
  const ext = artifact.path.includes('.')
    ? artifact.path.split('.').pop()?.toUpperCase() || ''
    : ''
  const kind = t(
    artifact.tool === 'stress_save_config'
      ? 'assistant.artifact.kindConfig'
      : 'assistant.artifact.kindFile',
  )
  const diff = useMemo(
    () =>
      artifact.before !== undefined && artifact.after !== undefined
        ? diffLines(artifact.before, artifact.after)
        : null,
    [artifact.after, artifact.before],
  )
  return (
    <div className="assistant-artifact-wrap" ref={wrapRef}>
      <div className="assistant-artifact">
        <span className="assistant-artifact__icon">
          <IconFileText size={16} stroke={1.8} />
        </span>
        <div className="assistant-artifact__body">
          <span className="assistant-artifact__path" title={artifact.path}>
            {artifact.path}
          </span>
          <span className="assistant-artifact__meta">
            {ext ? `${kind} · ${ext}` : kind}
          </span>
        </div>
        <div className="assistant-artifact__actions">
          {diff || artifact.preview ? (
            <button
              type="button"
              className="assistant-artifact__btn"
              onClick={() => setOpen(value => !value)}
            >
              {open
                ? t('assistant.artifact.collapse')
                : diff
                  ? t('assistant.artifact.viewDiff')
                  : t('assistant.artifact.expand')}
            </button>
          ) : null}
          {artifact.yaml ? (
            <button
              type="button"
              className="assistant-artifact__btn is-primary"
              onClick={() => onUseConfig(artifact.yaml as string)}
            >
              {t('assistant.artifact.useConfig')}
            </button>
          ) : null}
          <button
            type="button"
            className="assistant-artifact__btn"
            title={t('assistant.overview.copyArtifactPath')}
            aria-label={t('assistant.overview.copyArtifactPath')}
            onClick={() => void copyText(artifact.path, t('assistant.overview.artifactCopied'))}
          >
            <IconCopy size={12} stroke={1.8} />
          </button>
        </div>
      </div>
      {open && (diff || artifact.preview) ? (
        <div className="assistant-artifact__panel">
          <div className="assistant-artifact__panel-head">
            {diff ? (
              <span className="assistant-artifact__diff-stat">
                <span>{t('assistant.artifact.diffLabel')}</span>
                <span className="is-add">+{diff.added}</span>
                <span className="is-remove">-{diff.removed}</span>
              </span>
            ) : (
              <span>{ext || 'TXT'}</span>
            )}
            <button
              type="button"
              onClick={() =>
                void copyText(artifact.preview ?? '', t('assistant.artifact.contentCopied'))
              }
            >
              <IconCopy size={11} stroke={1.8} />
              {t('assistant.artifact.copyContent')}
            </button>
          </div>
          {diff ? (
            <div className="assistant-artifact__diff">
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
          ) : (
            <pre>{artifact.preview}</pre>
          )}
        </div>
      ) : null}
    </div>
  )
}

/** 对话内产出卡片：文件直接交到消息里，支持预览、复制内容、压测配置回填 */
export function MessageArtifacts({
  tools,
  onUseConfig,
}: {
  tools: ToolRun[]
  onUseConfig: (yaml: string) => void
}) {
  const artifacts = artifactsOfMessage(tools)
  if (artifacts.length === 0) return null
  return (
    <div className="flex flex-col gap-1.5">
      {artifacts.map(artifact => (
        <ArtifactCard key={artifact.id} artifact={artifact} onUseConfig={onUseConfig} />
      ))}
    </div>
  )
}

/** 取最近一次 task_plan 提交的计划：后一次整表覆盖前一次 */
export function latestPlan(tools: ToolRun[]): TaskPlanData | null {
  for (let index = tools.length - 1; index >= 0; index -= 1) {
    const tool = tools[index]
    if (tool.name !== TASK_PLAN_TOOL) continue
    const plan = parseTaskPlan(tool.args)
    if (plan.items.length > 0) return plan
  }
  return null
}

/** 命令面板里显示命令原文，取不到就退回工具名 + 参数摘要 */
export function commandOf(tool: ToolRun): string {
  try {
    const parsed = JSON.parse(tool.args) as { command?: unknown }
    if (typeof parsed.command === 'string' && parsed.command.trim()) {
      return parsed.command.trim()
    }
  } catch {
    // 参数不是合法 JSON 时按原文展示
  }
  return `${tool.name} ${tool.args.replace(/\s+/g, ' ').trim()}`.trim()
}

/** 任务清单工具名：前端据此把它从普通工具卡片里摘出来单独渲染 */
export const TASK_PLAN_TOOL = 'task_plan'
/** 会跑命令的工具：只有它们参与「N 个命令正在后台运行」面板 */
export const COMMAND_TOOLS = new Set(['shell_run', 'stress_run'])

