import { useState } from 'react'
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
      out.push({ id: tool.id, path, tool: tool.name, yaml: config, preview })
    } catch {
      // 参数不是合法 JSON 时跳过这条记录
    }
  }
  return out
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
  const ext = artifact.path.includes('.')
    ? artifact.path.split('.').pop()?.toUpperCase() || ''
    : ''
  const kind = t(
    artifact.tool === 'stress_save_config'
      ? 'assistant.artifact.kindConfig'
      : 'assistant.artifact.kindFile',
  )
  return (
    <div className="assistant-artifact-wrap">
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
          {artifact.preview ? (
            <button
              type="button"
              className="assistant-artifact__btn"
              onClick={() => setOpen(value => !value)}
            >
              {open ? t('assistant.artifact.collapse') : t('assistant.artifact.expand')}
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
      {open && artifact.preview ? (
        <div className="assistant-artifact__panel">
          <div className="assistant-artifact__panel-head">
            <span>{ext || 'TXT'}</span>
            <button
              type="button"
              onClick={() =>
                void copyText(artifact.preview as string, t('assistant.artifact.contentCopied'))
              }
            >
              <IconCopy size={11} stroke={1.8} />
              {t('assistant.artifact.copyContent')}
            </button>
          </div>
          <pre>{artifact.preview}</pre>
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

