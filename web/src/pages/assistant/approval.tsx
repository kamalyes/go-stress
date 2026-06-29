import { useEffect, useState } from 'react'
import { IconAlertTriangle, IconShieldLock } from '@tabler/icons-react'
import type { AssistantApproval } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

/** 授权卡片的本地状态：pending 表示已点按钮、等待服务端确认，message 只在失败时出现 */
export interface ApprovalState {
  prompt: AssistantApproval
  pending: boolean
  message?: string
}

interface ApprovalCardProps {
  state: ApprovalState
  onResolve: (
    id: string,
    decision: 'allow' | 'deny',
    scope: 'session' | 'always',
    extra?: { message?: string; rule?: string },
  ) => void
}

/**
 * 授权卡片：模型要访问白名单外域名或执行高风险工具时挂在输入框上方
 *
 * 工具授权会把真正要执行的命令 / 目标文件摊开给用户看，危险命令单独标红；
 * 拒绝时可以写一句理由，服务端会原样回传给模型，让它换个做法而不是反复重试
 */
export function ApprovalCard({ state, onResolve }: ApprovalCardProps) {
  const { t } = useI18n()
  const { prompt, pending, message } = state
  const isTool = prompt.kind === 'tool'
  const warnings = prompt.warnings ?? []
  const [remaining, setRemaining] = useState(prompt.timeout_seconds)
  const [reason, setReason] = useState('')

  useEffect(() => {
    setRemaining(prompt.timeout_seconds)
  }, [prompt.id, prompt.timeout_seconds])

  useEffect(() => {
    if (remaining <= 0) return
    const timer = window.setInterval(() => {
      setRemaining(value => (value <= 1 ? 0 : value - 1))
    }, 1000)
    return () => window.clearInterval(timer)
  }, [remaining])

  return (
    <div className="rounded-[10px] border border-warning/40 bg-warning-soft px-3 py-2.5">
      <div className="flex items-start gap-2">
        <IconShieldLock size={14} stroke={1.8} className="mt-0.5 shrink-0 text-warning" />
        <div className="min-w-0 flex-1">
          <p className="text-[12px] font-medium text-warning">{t('assistant.approval.title')}</p>
          <p className="mt-0.5 text-[12px] leading-relaxed text-foreground">
            {isTool ? (
              <>
                {t('assistant.approval.desc.toolPrefix')}{' '}
                <span className="font-mono text-[12px] text-foreground">
                  {prompt.tool || t('assistant.approval.unknownTool')}
                </span>
                {t('assistant.approval.desc.toolSuffix')}
              </>
            ) : (
              <>
                {t('assistant.approval.desc.browserPrefix')}{' '}
                <span className="font-mono text-[12px] text-foreground">
                  {prompt.host || t('assistant.approval.unknownHost')}
                </span>
                {t('assistant.approval.desc.browserSuffix')}
              </>
            )}
          </p>
          {prompt.command ? (
            <pre className="mt-1.5 max-h-32 overflow-auto rounded-[8px] border border-warning/30 bg-surface px-2 py-1.5 font-mono text-[11.5px] leading-relaxed text-foreground">
              {prompt.command}
            </pre>
          ) : null}
          {prompt.path ? (
            <p className="mt-1 font-mono text-[11px] text-subtle">
              {t('assistant.approval.targetFile')}{' '}
              <span className="text-foreground">{prompt.path}</span>
            </p>
          ) : null}
          {warnings.length > 0 ? (
            <ul className="mt-1 flex flex-col gap-0.5">
              {warnings.map(warning => (
                <li key={warning} className="flex items-center gap-1 text-[11px] text-danger">
                  <IconAlertTriangle size={11} stroke={2} className="shrink-0" />
                  {warning}
                </li>
              ))}
            </ul>
          ) : null}
          {isTool && prompt.reason ? (
            <p className="mt-0.5 text-[11px] text-subtle">{prompt.reason}</p>
          ) : null}
          <p className="mt-0.5 font-mono text-[11px] text-subtle">
            {prompt.tool ? `${prompt.tool} · ` : ''}
            {message ||
              (remaining > 0
                ? t('assistant.approval.autoDeny', { seconds: remaining })
                : t('assistant.approval.timedOut'))}
          </p>
        </div>
      </div>

      <div className="mt-2 flex flex-wrap items-center gap-2">
        <button
          type="button"
          disabled={pending}
          onClick={() => onResolve(prompt.id, 'allow', 'session')}
          className="rounded-[8px] bg-primary px-2.5 py-1 font-mono text-[11px] font-medium text-primary-fg transition hover:opacity-90 disabled:opacity-40"
        >
          {isTool ? t('assistant.approval.action.allowTool') : t('assistant.approval.action.allowSession')}
        </button>
        {isTool && prompt.rule_key ? (
          <button
            type="button"
            disabled={pending}
            onClick={() => onResolve(prompt.id, 'allow', 'session', { rule: prompt.rule_key })}
            className="rounded-[8px] border border-border bg-surface px-2.5 py-1 font-mono text-[11px] text-foreground transition hover:bg-muted disabled:opacity-40"
            title={t('assistant.approval.ruleTip')}
          >
            {t('assistant.approval.action.allowRule', { rule: prompt.rule_label || prompt.rule_key })}
          </button>
        ) : null}
        {isTool ? null : (
          <button
            type="button"
            disabled={pending}
            onClick={() => onResolve(prompt.id, 'allow', 'always')}
            className="rounded-[8px] border border-border bg-surface px-2.5 py-1 font-mono text-[11px] text-foreground transition hover:bg-muted disabled:opacity-40"
            title={t('assistant.approval.alwaysTip')}
          >
            {t('assistant.approval.action.allowAlways')}
          </button>
        )}
        <button
          type="button"
          disabled={pending}
          onClick={() =>
            onResolve(prompt.id, 'deny', 'session', {
              message: reason.trim() || undefined,
            })
          }
          className="rounded-[8px] border border-border px-2.5 py-1 font-mono text-[11px] text-muted-fg transition hover:bg-muted disabled:opacity-40"
        >
          {t('assistant.approval.action.deny')}
        </button>
        <input
          value={reason}
          disabled={pending}
          onChange={event => setReason(event.target.value)}
          placeholder={t('assistant.approval.reasonPlaceholder')}
          className="h-6 min-w-0 flex-1 rounded-[6px] border border-border bg-surface px-2 font-mono text-[11px] text-foreground outline-none placeholder:text-subtle focus:border-primary/45 disabled:opacity-40"
          onKeyDown={event => {
            if (event.key !== 'Enter') return
            event.preventDefault()
            onResolve(prompt.id, 'deny', 'session', { message: reason.trim() || undefined })
          }}
        />
      </div>
    </div>
  )
}
