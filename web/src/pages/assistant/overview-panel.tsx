import {
  IconBolt,
  IconCircle,
  IconCircleCheckFilled,
  IconListCheck,
  IconLoader2,
  IconMessage,
  IconShieldLock,
  IconTool,
} from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'
import { formatTokens } from './hooks/assistant-utils'
import type { ChatMessage, TaskPlanItem, ToolRun } from './types'

interface OverviewPanelProps {
  title?: string
  background?: string
  prerequisites: string[]
  items: TaskPlanItem[]
  messages: ChatMessage[]
  model: string
  toolsCount: number
  tokens: number
  approvals: number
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
  toolsCount,
  tokens,
  approvals,
  busy,
}: OverviewPanelProps) {
  const { t } = useI18n()
  const done = items.filter(item => item.status === 'done').length
  const percent = items.length > 0 ? Math.round((done / items.length) * 100) : 0
  const tools = recentTools(messages)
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
                <li key={`${index}-${item.text}`} className={item.status === 'done' ? 'is-done' : ''}>
                  <span className="assistant-overview__step-icon">
                    {item.status === 'done' ? (
                      <IconCircleCheckFilled size={14} className="text-success" />
                    ) : item.status === 'doing' ? (
                      <IconLoader2 size={13} className="animate-spin text-primary" stroke={2.2} />
                    ) : (
                      <IconCircle size={14} className="text-subtle/60" stroke={1.6} />
                    )}
                  </span>
                  <span className="assistant-overview__step-no">{index + 1}</span>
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
              <IconTool size={12} stroke={1.9} />
              {t('assistant.overview.toolsCount')}
            </dt>
            <dd>{toolsCount}</dd>
          </div>
          <div>
            <dt>
              <IconBolt size={12} stroke={1.9} />
              {t('assistant.overview.tokens')}
            </dt>
            <dd>{formatTokens(tokens)}</dd>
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
