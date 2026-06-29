import { useEffect, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { useQuery } from '@tanstack/react-query'
import { IconAlertCircle, IconSparkles } from '@tabler/icons-react'
import clsx from 'clsx'
import { api } from '@/lib/api'
import { formatTimeAgo } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import { FloatingPanel } from '@/components/floating-panel'
import { saveActiveSession } from '@/pages/assistant/active-session'

/**
 * 全局悬浮会话入口
 *
 * AI 助手不占功能区分段标签，任意页面右下角可一键呼出并恢复运行中 / 最近会话；
 * 与智能体总览共用 `assistant-hub` 缓存，不额外轮询。进入助手页后自身隐藏。
 */
export function AssistantFab() {
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const anchorRef = useRef<HTMLButtonElement>(null)
  const onAssistant = /^\/assistant/.test(pathname)

  const hubQuery = useQuery({
    queryKey: ['assistant-hub'],
    queryFn: api.assistantHub,
    refetchInterval: onAssistant ? false : 8000,
    retry: false,
    enabled: !onAssistant,
  })

  useEffect(() => {
    setOpen(false)
  }, [pathname])

  if (onAssistant) return null

  const hub = hubQuery.data
  const runs = hub?.runs ?? []
  const sessions = (hub?.sessions ?? []).slice(0, 5)
  const running = hub?.running ?? runs.length
  const approvals = hub?.pending_approvals ?? 0

  const openSession = (id?: string) => {
    if (id) saveActiveSession(id)
    setOpen(false)
    navigate('/assistant')
  }

  return (
    <div className="assistant-fab">
      <button
        ref={anchorRef}
        type="button"
        className={clsx('assistant-fab__trigger', open && 'is-open')}
        title={t('assistant.fab.openHint')}
        aria-label={t('assistant.fab.title')}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => setOpen(value => !value)}
      >
        <IconSparkles size={17} stroke={1.9} />
        <span className="assistant-fab__label">{t('assistant.fab.title')}</span>
        {running > 0 ? (
          <span className="assistant-fab__badge" title={t('assistant.fab.running', { count: running })}>
            {running}
          </span>
        ) : approvals > 0 ? (
          <span className="assistant-fab__alert" title={t('assistant.fab.approvals', { count: approvals })}>
            {approvals}
          </span>
        ) : null}
      </button>

      <FloatingPanel
        anchorRef={anchorRef}
        open={open}
        onClose={() => setOpen(false)}
        width={312}
        align="end"
        offset={10}
      >
        <div className="assistant-fab__panel">
          <div className="assistant-fab__head">
            <div className="assistant-fab__head-text">
              <b>{t('assistant.fab.title')}</b>
              <span>
                {running > 0
                  ? t('assistant.fab.running', { count: running })
                  : t('assistant.fab.subtitle')}
              </span>
            </div>
            <button type="button" className="btn btn-xs btn-primary" onClick={() => openSession()}>
              {t('assistant.fab.open')}
            </button>
          </div>

          {approvals > 0 ? (
            <button type="button" className="assistant-fab__approval" onClick={() => openSession()}>
              <IconAlertCircle size={14} stroke={1.9} />
              {t('assistant.fab.approvals', { count: approvals })}
            </button>
          ) : null}

          {runs.length > 0 ? (
            <div className="assistant-fab__section">
              <p className="assistant-fab__section-title">{t('assistant.fab.runs')}</p>
              {runs.slice(0, 4).map(run => (
                <button
                  key={run.session_id}
                  type="button"
                  className="assistant-fab__item is-running"
                  onClick={() => openSession(run.session_id)}
                >
                  <span className="assistant-fab__dot" />
                  <span className="assistant-fab__item-main">
                    <span className="assistant-fab__item-title">
                      {run.title || t('hub.untitledSession')}
                    </span>
                    <span className="assistant-fab__item-meta">
                      {run.activity || run.question}
                    </span>
                  </span>
                </button>
              ))}
            </div>
          ) : null}

          <div className="assistant-fab__section">
            <p className="assistant-fab__section-title">{t('assistant.fab.recent')}</p>
            {sessions.length === 0 ? (
              <p className="assistant-fab__empty">{t('assistant.fab.empty')}</p>
            ) : (
              sessions.map(session => (
                <button
                  key={session.id}
                  type="button"
                  className="assistant-fab__item"
                  onClick={() => openSession(session.id)}
                >
                  <span className="assistant-fab__item-main">
                    <span className="assistant-fab__item-title">
                      {session.title || t('hub.untitledSession')}
                    </span>
                    <span className="assistant-fab__item-meta">
                      {t('assistant.fab.turns', { count: session.turns })} · {formatTimeAgo(session.updated_at)}
                    </span>
                  </span>
                </button>
              ))
            )}
          </div>
        </div>
      </FloatingPanel>
    </div>
  )
}
