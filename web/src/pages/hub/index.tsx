import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import {
  IconActivity,
  IconArrowUpRight,
  IconCircleStop,
  IconClock,
  IconHistory,
  IconRefresh,
  IconShieldLock,
} from '@tabler/icons-react'
import {
  api,
  errorText,
  type AssistantApproval,
  type AssistantHubApproval,
  type AssistantHubRun,
} from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'
import { ApprovalCard, type ApprovalState } from '@/pages/assistant/approval'
import { saveActiveSession } from '@/pages/assistant/active-session'

/** 轮询间隔：跨会话总览要看「实时在跑」，不必更快，也别让服务端空转 */
const POLL_MS = 3000

const MODE_LABEL: Record<string, string> = {
  manual: 'hub.mode.manual',
  auto: 'hub.mode.auto',
  full: 'hub.mode.full',
  custom: 'hub.mode.custom',
}

function durationText(seconds: number): string {
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m ${seconds % 60}s`
  return `${Math.floor(minutes / 60)}h ${minutes % 60}m`
}

function tokenText(tokens: number): string {
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(1)}M`
  if (tokens >= 1_000) return `${(tokens / 1_000).toFixed(1)}k`
  return String(tokens)
}

function agoText(iso: string): string {
  const at = Date.parse(iso)
  if (Number.isNaN(at)) return ''
  const diff = Math.max(0, Date.now() - at) / 1000
  if (diff < 60) return translate('hub.ago.justNow')
  if (diff < 3600) return translate('hub.ago.minutes', { n: Math.floor(diff / 60) })
  if (diff < 86400) return translate('hub.ago.hours', { n: Math.floor(diff / 3600) })
  return translate('hub.ago.days', { n: Math.floor(diff / 86400) })
}

/** 运行时长按本地时钟算：轮询间隔只有 3 秒，秒数不能跟着服务端跳 */
function elapsedOf(run: AssistantHubRun, now: number): number {
  const at = Date.parse(run.started_at)
  if (Number.isNaN(at)) return run.elapsed_seconds
  return Math.max(0, Math.round((now - at) / 1000))
}

/** Hub 的待审批压成助手页那张卡片：两处判定逻辑共用一份 */
function toApprovalState(item: AssistantHubApproval, pending: boolean): ApprovalState {
  const prompt: AssistantApproval = {
    id: item.id,
    kind: item.kind,
    tool: item.tool,
    host: item.host,
    command: item.command,
    path: item.path,
    warnings: item.warnings ?? [],
    // 卡片自己倒计时：换成「还剩多少秒」，等了一会儿的卡片也不会从 120 重新数
    timeout_seconds: Math.max(1, item.timeout_seconds - item.waiting_seconds),
  }
  return { prompt, pending }
}

/**
 * Agent Hub：跨会话总览
 *
 * 助手会话都在后台跑，散在侧边栏里看不出「谁在跑、谁在等授权」
 * 这里把它们收在一屏：运行中可以停止、待审批可以当场批、最近会话一键跳回去
 */
export function HubPage() {
  const { t } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [resolving, setResolving] = useState('')
  const [now, setNow] = useState(() => Date.now())

  const hubQuery = useQuery({
    queryKey: ['assistant-hub'],
    queryFn: api.assistantHub,
    refetchInterval: POLL_MS,
  })

  // 运行时长每秒走一格，不必为此去问服务端
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [])

  const hub = hubQuery.data
  const runs = hub?.runs ?? []
  const approvals = hub?.approvals ?? []
  // 只有提问过的会话才值得跳：空会话点进去和新建没区别
  const sessions = (hub?.sessions ?? []).filter(item => item.turns > 0)
  const runTitles = new Map(runs.map(run => [run.session_id, run.title]))
  const sessionTitles = new Map(sessions.map(item => [item.id, item.title]))

  const refresh = () => void queryClient.invalidateQueries({ queryKey: ['assistant-hub'] })

  const stopMutation = useMutation({
    mutationFn: api.stopAssistantSession,
    onSuccess: data => {
      if (data.stopped) toast.success(t('hub.toast.stopSent'))
      else toast.info(t('hub.toast.alreadyDone'))
      refresh()
    },
    onError: error => toast.error(t('hub.toast.stopFailed', { error: errorText(error) })),
  })

  const resolveMutation = useMutation({
    mutationFn: (input: { id: string; decision: 'allow' | 'deny'; rule?: string }) =>
      api.resolveAssistantApproval(
        input.id,
        input.decision,
        'session',
        input.rule ? { rule: input.rule } : {},
      ),
    onSuccess: (_data, input) => {
      toast.success(input.decision === 'allow' ? t('hub.toast.allowed') : t('hub.toast.denied'))
      refresh()
    },
    onError: error => toast.error(t('hub.toast.resolveFailed', { error: errorText(error) })),
    onSettled: () => setResolving(''),
  })

  const openSession = (id: string) => {
    if (!id) return
    // 与助手页共用「当前会话」，跳过去就是这段对话
    saveActiveSession(id)
    navigate('/assistant')
  }

  const stats = [
    {
      label: t('hub.stat.running'),
      value: String(hub?.running ?? 0),
      hint: t('hub.stat.runningHint'),
      icon: IconActivity,
    },
    {
      label: t('hub.stat.pending'),
      value: String(hub?.pending_approvals ?? 0),
      hint: t('hub.stat.pendingHint'),
      icon: IconShieldLock,
    },
    {
      label: t('hub.stat.todayTokens'),
      value: tokenText(hub?.today_tokens ?? 0),
      hint: t('hub.stat.todayTokensHint'),
      icon: IconHistory,
    },
    {
      label: t('hub.stat.approvalMode'),
      value: t(MODE_LABEL[hub?.approval_mode ?? ''] ?? 'hub.mode.manual'),
      hint: t('hub.stat.approvalModeHint'),
      icon: IconClock,
    },
  ]

  return (
    <div className="flex flex-col gap-5">
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        {stats.map(item => (
          <div key={item.label} className="rounded-[14px] border border-border bg-surface p-4 shadow-sm">
            <div className="flex items-center gap-2 text-[13px] font-medium text-foreground">
              <item.icon size={15} stroke={1.8} className="text-primary" />
              {item.label}
            </div>
            <p className="mt-2 text-[22px] font-semibold text-foreground">{item.value}</p>
            <p className="text-[11px] text-subtle">{item.hint}</p>
          </div>
        ))}
      </div>

      <div className="grid gap-4 xl:grid-cols-3">
      <section className="flex flex-col overflow-hidden rounded-[14px] border border-border bg-surface shadow-sm">
        <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-3.5">
          <IconActivity size={14} stroke={1.8} className="text-primary" />
          <h3 className="shrink-0 whitespace-nowrap text-[13px] font-medium text-foreground">
            {t('hub.runs.title', { count: runs.length })}
          </h3>
          <button
            type="button"
            className="ml-auto flex items-center gap-1 rounded-[8px] border border-border px-2 py-1 font-mono text-[11px] text-muted-fg transition hover:bg-muted"
            onClick={refresh}
          >
            <IconRefresh size={12} stroke={1.8} />
            {t('hub.refresh')}
          </button>
        </div>

        {hubQuery.isError ? (
          <p className="flex flex-1 items-center justify-center px-4 py-6 text-center text-[12px] text-danger">
            {t('hub.loadFailed', { error: errorText(hubQuery.error) })}
          </p>
        ) : runs.length === 0 ? (
          <p className="flex flex-1 items-center justify-center px-4 py-6 text-center text-[12px] text-subtle">
            {t('hub.runs.empty')}
          </p>
        ) : (
          <div className="flex flex-col gap-2 p-3">
            {runs.map(run => (
              <div key={run.session_id} className="flex flex-wrap items-center gap-2.5 rounded-[11px] border border-border bg-background px-3 py-2.5">
                <span className="relative flex size-2 shrink-0">
                  <span className="absolute inline-flex size-full animate-ping rounded-full bg-primary opacity-60" />
                  <span className="relative inline-flex size-2 rounded-full bg-primary" />
                </span>
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      className="min-w-0 truncate text-[13px] font-medium text-foreground transition hover:text-primary"
                      onClick={() => openSession(run.session_id)}
                      title={run.title}
                    >
                      {run.title || t('hub.untitledSession')}
                    </button>
                    <span className="rounded-full bg-primary/10 px-1.5 py-0.5 text-[10px] text-primary">
                      {run.activity || t('hub.running')}
                    </span>
                    {run.pending_steers > 0 ? (
                      <span className="rounded-full bg-warning-soft px-1.5 py-0.5 text-[10px] text-warning">
                        {t('hub.pendingSteers', { count: run.pending_steers })}
                      </span>
                    ) : null}
                  </div>
                  {run.question ? (
                    <p className="mt-0.5 truncate text-[11.5px] text-subtle">{run.question}</p>
                  ) : null}
                </div>
                <span className="shrink-0 font-mono text-[11px] text-muted-fg">
                  {t('hub.elapsed', { duration: durationText(elapsedOf(run, now)) })}
                </span>
                <button
                  type="button"
                  className="shrink-0 rounded-[8px] border border-border px-2.5 py-1 font-mono text-[11px] text-foreground transition hover:bg-muted"
                  onClick={() => openSession(run.session_id)}
                >
                  {t('hub.open')}
                </button>
                <button
                  type="button"
                  disabled={stopMutation.isPending}
                  className="flex shrink-0 items-center gap-1 rounded-[8px] border border-border px-2.5 py-1 font-mono text-[11px] text-danger transition hover:bg-muted disabled:opacity-40"
                  onClick={() => stopMutation.mutate(run.session_id)}
                >
                  <IconCircleStop size={12} stroke={1.8} />
                  {t('hub.stop')}
                </button>
              </div>
            ))}
          </div>
        )}
      </section>

      <section className="flex flex-col overflow-hidden rounded-[14px] border border-border bg-surface shadow-sm">
        <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-3.5">
          <IconShieldLock size={14} stroke={1.8} className="text-warning" />
          <h3 className="shrink-0 whitespace-nowrap text-[13px] font-medium text-foreground">
            {t('hub.approvals.title', { count: approvals.length })}
          </h3>
          <span className="ml-auto min-w-0 truncate text-[11px] text-subtle" title={t('hub.approvals.subtitle')}>
            {t('hub.approvals.subtitle')}
          </span>
        </div>

        {approvals.length === 0 ? (
          <p className="flex flex-1 items-center justify-center px-4 py-6 text-center text-[12px] text-subtle">
            {t('hub.approvals.empty')}
          </p>
        ) : (
          <div className="flex flex-col gap-2.5 p-3">
            {approvals.map(item => {
              const from = runTitles.get(item.session_id) || sessionTitles.get(item.session_id)
              return (
                <div key={item.id} className="flex flex-col gap-1.5">
                  <div className="flex flex-wrap items-center gap-2 text-[11px] text-subtle">
                    <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-fg">
                      {item.kind === 'tool'
                        ? item.tool || t('hub.kind.tool')
                        : item.host || t('hub.kind.browser')}
                    </span>
                    {from ? (
                      <span className="truncate text-muted-fg">{t('hub.approvals.from', { from })}</span>
                    ) : null}
                    <span>{t('hub.approvals.waited', { duration: durationText(item.waiting_seconds) })}</span>
                    {item.session_id ? (
                      <button
                        type="button"
                        className="ml-auto flex items-center gap-0.5 text-primary transition hover:underline"
                        onClick={() => openSession(item.session_id)}
                      >
                        {t('hub.approvals.goSession')}
                        <IconArrowUpRight size={11} stroke={1.8} />
                      </button>
                    ) : null}
                  </div>
                  <ApprovalCard
                    key={item.id}
                    state={toApprovalState(item, resolving === item.id)}
                    onResolve={(id, decision, _scope, extra) => {
                      setResolving(id)
                      resolveMutation.mutate({ id, decision, rule: extra?.rule })
                    }}
                  />
                </div>
              )
            })}
          </div>
        )}
      </section>

      <section className="flex flex-col overflow-hidden rounded-[14px] border border-border bg-surface shadow-sm">
        <div className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-3.5">
          <IconHistory size={14} stroke={1.8} className="text-primary" />
          <h3 className="shrink-0 whitespace-nowrap text-[13px] font-medium text-foreground">
            {t('hub.sessions.title', { count: sessions.length })}
          </h3>
          <button
            type="button"
            className="ml-auto rounded-[8px] border border-border px-2 py-1 font-mono text-[11px] text-muted-fg transition hover:bg-muted"
            onClick={() => navigate('/assistant')}
          >
            {t('hub.sessions.goAssistant')}
          </button>
        </div>

        {sessions.length === 0 ? (
          <p className="flex flex-1 items-center justify-center px-4 py-6 text-center text-[12px] text-subtle">
            {t('hub.sessions.empty')}
          </p>
        ) : (
          <div className="flex flex-col gap-1 p-2">
            {sessions.map(item => (
              <button
                key={item.id}
                type="button"
                className="flex w-full items-center gap-3 rounded-[10px] px-2.5 py-2 text-left transition hover:bg-muted"
                onClick={() => openSession(item.id)}
              >
                <span className="min-w-0 flex-1 truncate text-[12.5px] text-foreground">
                  {item.title}
                </span>
                <span className="shrink-0 font-mono text-[11px] text-subtle">
                  {t('hub.sessions.turns', { count: item.turns })}
                </span>
                <span className="shrink-0 font-mono text-[11px] text-subtle">
                  {agoText(item.updated_at)}
                </span>
              </button>
            ))}
          </div>
        )}
      </section>
      </div>
    </div>
  )
}
