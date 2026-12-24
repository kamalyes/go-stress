import {
  IconBolt,
  IconCircleCheckFilled,
  IconCopy,
  IconFileText,
  IconListCheck,
  IconMessage,
  IconShieldLock,
  IconTerminal2,
} from '@tabler/icons-react'
import { copyText } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'
import type { ChatMessage, TaskPlanItem, ToolRun } from './types'

export interface PendingApprovalItem {
  id: string
  label: string
  reason?: string
}

export interface RunningCommandItem {
  id: string
  command: string
  stopping: boolean
}

interface OverviewPanelProps {
  title?: string
  background?: string
  prerequisites: string[]
  items: TaskPlanItem[]
  messages: ChatMessage[]
  model: string
  approvals: number
  pendingApprovals?: PendingApprovalItem[]
  runningCommands?: RunningCommandItem[]
  onCancelCommand?: (id: string) => void | Promise<void>
  busy: boolean
}

/** 最近调用的工具：只看助手消息，新的排在前面 */
function recentTools(messages: ChatMessage[], limit = 6): ToolRun[] {
  const out: ToolRun[] = []
  for (let index = messages.length - 1; index >= 0 && out.length < limit; index -= 1) {
    const message = messages[index]
    if (message.role !== 'assistant') continue
    for (let toolIndex = message.tools.length - 1; toolIndex >= 0 && out.length < limit; toolIndex -= 1) {
      out.push(message.tools[toolIndex])
    }
  }
  return out
}

/** 会落盘文件的工具：参数里的 path 作为本次会话产出展示 */
const ARTIFACT_TOOLS = new Set(['workspace_write', 'workspace_edit', 'stress_save_config'])

interface SessionArtifact {
  id: string
  path: string
}

/** 从工具记录里提取本会话写入的文件，按路径去重、后写的排前面 */
function sessionArtifacts(messages: ChatMessage[], limit = 6): SessionArtifact[] {
  const out: SessionArtifact[] = []
  const seen = new Set<string>()
  for (let index = messages.length - 1; index >= 0 && out.length < limit; index -= 1) {
    const message = messages[index]
    if (message.role !== 'assistant') continue
    for (let toolIndex = message.tools.length - 1; toolIndex >= 0 && out.length < limit; toolIndex -= 1) {
      const tool = message.tools[toolIndex]
      if (!ARTIFACT_TOOLS.has(tool.name) || tool.status === 'error') continue
      let path = ''
      try {
        const parsed = JSON.parse(tool.args) as { path?: unknown }
        if (typeof parsed.path === 'string') path = parsed.path.trim()
      } catch {
        // 参数不是合法 JSON 时跳过这条记录
      }
      if (!path || seen.has(path)) continue
      seen.add(path)
      out.push({ id: tool.id, path })
    }
  }
  return out
}

/**
 * 任务面板：右侧贯穿会话的进度总览
 *
 * 对齐 Control 的右栏：当前步骤、最近工具与会话信息同屏可见，
 * 不需要在消息流里反复回滚找进度；数据全部来自当前会话，未额外发请求。
 */
export function OverviewPanel({
  title,
  background,
  prerequisites,
  items,
  messages,
  model,
  approvals,
  pendingApprovals = [],
  runningCommands = [],
  onCancelCommand,
  busy,
}: OverviewPanelProps) {
  const { t } = useI18n()
  const done = items.filter(item => item.status === 'done').length
  const percent = items.length > 0 ? Math.round((done / items.length) * 100) : 0
  const tools = recentTools(messages)
  const artifacts = sessionArtifacts(messages)
  const messageCount = messages.length

  return (
    <div className="assistant-overview">
      <div className="assistant-overview__head">
        <span className="assistant-overview__title">
          <IconListCheck size={14} stroke={1.9} />
          {t('assistant.overview.title')}
        </span>
        <span className={busy ? 'assistant-overview__state is-running' : 'assistant-overview__state'}>
          <span className="assistant-overview__dot" />
          {busy ? t('assistant.overview.statusRunning') : t('assistant.overview.statusIdle')}
        </span>
      </div>

      {pendingApprovals.length > 0 ? (
        <section className="assistant-overview__section is-pending">
          <div className="assistant-overview__section-head">
            <span>{t('assistant.overview.pendingTitle')}</span>
            <span className="assistant-overview__count">{pendingApprovals.length}</span>
          </div>
          <ul className="assistant-overview__pending">
            {pendingApprovals.map(item => (
              <li key={item.id}>
                <IconShieldLock size={13} stroke={1.8} />
                <div className="assistant-overview__pending-body">
                  <span className="assistant-overview__pending-label">{item.label}</span>
                  {item.reason ? (
                    <span className="assistant-overview__pending-reason">{item.reason}</span>
                  ) : null}
                </div>
              </li>
            ))}
          </ul>
          <p className="assistant-overview__pending-hint">
            {t('assistant.overview.pendingHint')}
          </p>
        </section>
      ) : null}

      {runningCommands.length > 0 ? (
        <section className="assistant-overview__section is-commands">
          <div className="assistant-overview__section-head">
            <span>{t('assistant.overview.runningCommands')}</span>
            <span className="assistant-overview__count">{runningCommands.length}</span>
          </div>
          <ul className="assistant-overview__commands">
            {runningCommands.map(item => (
              <li key={item.id}>
                <IconTerminal2 size={13} stroke={1.8} />
                <span className="assistant-overview__command-text" title={item.command}>
                  {item.command}
                </span>
                <button
                  type="button"
                  disabled={item.stopping}
                  title={t('assistant.page.commands.cancelTip')}
                  onClick={() => void onCancelCommand?.(item.id)}
                >
                  {item.stopping
                    ? t('assistant.page.commands.stopping')
                    : t('assistant.tool.action.stop')}
                </button>
              </li>
            ))}
          </ul>
        </section>
      ) : null}

      <section className="assistant-overview__section">
        <div className="assistant-overview__section-head">
          <span>{t('assistant.overview.progress')}</span>
          {items.length > 0 ? (
            <span className="assistant-overview__count">
              {done}/{items.length}
            </span>
          ) : null}
        </div>
        {items.length > 0 ? (
          <>
            {title ? <div className="assistant-overview__plan-title">{title}</div> : null}
            {background ? (
              <div className="assistant-overview__background">
                <span className="assistant-overview__subhead">{t('assistant.overview.background')}</span>
                <p>{background}</p>
              </div>
            ) : null}
            {prerequisites.length > 0 ? (
              <div className="assistant-overview__prereqs">
                <span className="assistant-overview__subhead">{t('assistant.overview.prerequisites')}</span>
                <ul>
                  {prerequisites.map((item, index) => (
                    <li key={`${index}-${item}`}>
                      <span className="assistant-overview__prereq-dot" />
                      <span>{item}</span>
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}
            <div className="assistant-overview__bar">
              <span style={{ width: `${percent}%` }} />
            </div>
            <ul className="assistant-overview__steps">
              {items.map((item, index) => (
                <li
                  key={`${index}-${item.text}`}
                  className={
                    item.status === 'done' ? 'is-done' : item.status === 'doing' ? 'is-doing' : ''
                  }
                >
                  <span className={`assistant-overview__step-badge is-${item.status}`}>
                    {item.status === 'done' ? (
                      <IconCircleCheckFilled size={15} className="text-success" />
                    ) : (
                      index + 1
                    )}
                  </span>
                  <span className="assistant-overview__step-text">{item.text}</span>
                </li>
              ))}
            </ul>
          </>
        ) : (
          <p className="assistant-overview__empty">{t('assistant.overview.noPlan')}</p>
        )}
      </section>

      <section className="assistant-overview__section">
        <div className="assistant-overview__section-head">
          <span>{t('assistant.overview.tools')}</span>
          {tools.length > 0 ? <span className="assistant-overview__count">{tools.length}</span> : null}
        </div>
        {tools.length > 0 ? (
          <ul className="assistant-overview__tools">
            {tools.map(tool => (
              <li key={tool.id}>
                <span
                  className={
                    tool.status === 'error'
                      ? 'assistant-overview__tool-dot is-error'
                      : tool.status === 'running'
                        ? 'assistant-overview__tool-dot is-running'
                        : 'assistant-overview__tool-dot'
                  }
                />
                <span className="assistant-overview__tool-name">{tool.name}</span>
                {tool.elapsed ? (
                  <span className="assistant-overview__tool-elapsed">{tool.elapsed}ms</span>
                ) : null}
              </li>
            ))}
          </ul>
        ) : (
          <p className="assistant-overview__empty">{t('assistant.overview.noTools')}</p>
        )}
      </section>

      <section className="assistant-overview__section">
        <div className="assistant-overview__section-head">
          <span>{t('assistant.overview.artifacts')}</span>
          {artifacts.length > 0 ? (
            <span className="assistant-overview__count">{artifacts.length}</span>
          ) : null}
        </div>
        {artifacts.length > 0 ? (
          <ul className="assistant-overview__artifacts">
            {artifacts.map(artifact => (
              <li key={artifact.id}>
                <button
                  type="button"
                  title={t('assistant.overview.copyArtifactPath')}
                  onClick={() => void copyText(artifact.path, t('assistant.overview.artifactCopied'))}
                >
                  <IconFileText size={13} stroke={1.8} />
                  <span className="assistant-overview__artifact-path">{artifact.path}</span>
                  <IconCopy size={12} stroke={1.8} className="assistant-overview__artifact-copy" />
                </button>
              </li>
            ))}
          </ul>
        ) : (
          <p className="assistant-overview__empty">{t('assistant.overview.noArtifacts')}</p>
        )}
      </section>

      <section className="assistant-overview__section">
        <div className="assistant-overview__section-head">
          <span>{t('assistant.overview.session')}</span>
        </div>
        <dl className="assistant-overview__facts">
          <div>
            <dt>
              <IconBolt size={12} stroke={1.9} />
              {t('assistant.overview.model')}
            </dt>
            <dd title={model}>{model || '—'}</dd>
          </div>
          <div>
            <dt>
              <IconMessage size={12} stroke={1.9} />
              {t('assistant.overview.messages')}
            </dt>
            <dd>{messageCount}</dd>
          </div>
          <div>
            <dt>
              <IconShieldLock size={12} stroke={1.9} />
              {t('assistant.overview.approvals')}
            </dt>
            <dd className={approvals > 0 ? 'is-warning' : undefined}>{approvals}</dd>
          </div>
        </dl>
      </section>
    </div>
  )
}
