import { IconBolt, IconChevronLeft, IconChevronRight, IconClock, IconLoader2, IconPlayerPlay, IconSparkles } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useI18n } from '@/lib/i18n'
import type { ChatMessage } from '../types'
import { EXAMPLES } from '../examples'
import { RichText } from '../rich-text'
import { ReasoningPanel } from '../reasoning'
import { HealCard, PhaseBar } from '../phase-bar'
import { MessageArtifacts, MessageTools } from './message-tools'
import { formatTokens, formatTurnDuration } from '../hooks/assistant-utils'

interface MessageListProps {
  embedded?: boolean
  booting: boolean
  configured: boolean
  messages: ChatMessage[]
  tools: string[]
  onSend: (text: string) => void | Promise<void>
  onUseConfig: (yaml: string) => void
  onCancelTool: (id: string) => void | Promise<void>
  onAskTool: (question: string) => void
  lastAssistantId: string | null
  busy: boolean
  onRetry: () => void
  onEdit: () => void
  /** 最后一轮问答的分支切换器：total 超过 1 时展示，旧分支保留可回看 */
  branch?: { total: number; active: number; onSwitch: (index: number) => void } | null
}

export function MessageList({
  embedded = false,
  booting,
  configured,
  messages,
  tools,
  onSend: send,
  onUseConfig: useConfig,
  onCancelTool: cancelTool,
  onAskTool: askTool,
  lastAssistantId,
  busy,
  onRetry: retryLast,
  onEdit: editLast,
  branch,
}: MessageListProps) {
  const { t } = useI18n()
  return (
    <>
          {booting ? (
            <div className="flex items-center gap-2 text-subtle">
              <IconLoader2 size={13} className="animate-spin" stroke={1.8} />
              {t('assistant.chat.loadingSession')}
            </div>
          ) : messages.length === 0 ? (
            <div className="assistant-hero">
              <div className="assistant-hero__mark" aria-hidden="true">
                <IconSparkles size={20} stroke={1.9} />
              </div>
              <h2 className="assistant-hero__title">{t('assistant.chat.heroTitle')}</h2>
              <p className="assistant-hero__hint">{t('assistant.chat.heroHint')}</p>
              <div className="assistant-hero__chips">
                <span className="assistant-chip">
                  <span className="assistant-chip__dot is-green" />
                  {t('assistant.chat.chipTools', { count: tools.length })}
                </span>
                <span className="assistant-chip">
                  <span className="assistant-chip__dot" />
                  {t('assistant.chat.tagline')}
                </span>
              </div>
              <div className="assistant-hero__grid">
                {EXAMPLES.map(example => (
                  <button
                    key={example.titleKey}
                    type="button"
                    disabled={!configured}
                    onClick={() => void send(t(example.promptKey))}
                    className="assistant-example"
                  >
                    <span className="assistant-example__main">
                      <IconPlayerPlay size={12} stroke={2} className="shrink-0 text-primary" />
                      {t(example.titleKey)}
                    </span>
                    <span className="assistant-example__hint">{t(example.hintKey)}</span>
                  </button>
                ))}
              </div>
            </div>
          ) : (
            <div className="flex flex-col gap-4">
              {messages.map(message =>
                message.role === 'user' ? (
                  <div key={message.id} className="flex justify-end">
                    <div className="min-w-0 max-w-[82%] rounded-[16px] border border-border bg-muted px-3.5 py-2">
                      {message.text ? (
                        <p className="whitespace-pre-wrap break-words text-foreground">{message.text}</p>
                      ) : null}
                      {message.steering ? (
                        <span className="mt-1 inline-block rounded-full bg-primary/10 px-1.5 py-0.5 font-mono text-[10px] text-primary">
                          {t('assistant.chat.steering')}
                        </span>
                      ) : null}
                      {message.images && message.images.length > 0 ? (
                        <div className="mt-1.5 flex flex-wrap gap-2">
                          {message.images.map((src, index) => (
                            <a
                              key={`${message.id}-img-${index}`}
                              href={src}
                              target="_blank"
                              rel="noreferrer"
                              className="block overflow-hidden rounded-[6px] border border-border"
                            >
                              <img
                                src={src}
                                alt={t('assistant.chat.attachmentAlt', { index: index + 1 })}
                                className="h-20 w-20 object-cover transition hover:opacity-80"
                              />
                            </a>
                          ))}
                        </div>
                      ) : null}
                    </div>
                  </div>
                ) : (
                  <div key={message.id} className="assistant-turn flex gap-2">
                    <span
                      className="mt-0.5 grid h-6 w-6 shrink-0 select-none place-items-center rounded-[8px] border border-border bg-surface text-[11px] font-bold leading-none tracking-[-0.1em] text-foreground"
                      title="go-stress AI"
                    >
                      ··
                    </span>
                    <div className="flex min-w-0 flex-1 flex-col gap-2">
                      {message.tools.length > 0 ? (
                        <MessageTools
                          tools={message.tools}
                          onUseConfig={useConfig}
                          onCancel={cancelTool}
                        />
                      ) : null}

                      <PhaseBar message={message} />

                      {message.heal ? <HealCard heal={message.heal} /> : null}

                      {message.goal ? <GoalCard goal={message.goal} /> : null}

                      {message.reasoning ? (
                        <ReasoningPanel
                          text={message.reasoning}
                          live={message.state === 'streaming' && !message.text}
                        />
                      ) : null}

                      {message.text ? (
                        <RichText text={message.text} onUseConfig={useConfig} tools={tools} onAsk={askTool} />
                      ) : null}

                      {message.state === 'streaming' ? (
                        <span className="inline-block h-3.5 w-[6px] animate-pulse bg-primary align-middle" />
                      ) : null}

                      <MessageArtifacts tools={message.tools} onUseConfig={useConfig} />

                      {message.error ? (
                        <div className="rounded-[8px] border border-danger/40 bg-danger/10 px-2.5 py-2 text-[12px] text-danger">
                          {message.error}
                        </div>
                      ) : null}

                      {message.state === 'done' &&
                      (message.elapsedMs || message.steps || message.toolCalls || message.usage) ? (
                        <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 border-t border-border/60 pt-1.5 text-[11px] text-subtle">
                          {message.elapsedMs ? (
                            <span className="flex items-center gap-1">
                              <IconClock size={11} stroke={1.8} />
                              {t('assistant.chat.elapsed', {
                                duration: formatTurnDuration(message.elapsedMs),
                              })}
                            </span>
                          ) : null}
                          {message.steps || message.toolCalls ? (
                            <span>
                              {message.elapsedMs ? '· ' : ''}
                              {t('assistant.chat.stepsAndCalls', {
                                steps: message.steps ?? 0,
                                calls: message.toolCalls ?? 0,
                              })}
                            </span>
                          ) : null}
                          {message.direct ? (
                            <span
                              className="ml-auto flex items-center gap-1"
                              title={t('assistant.chat.directTitle')}
                            >
                              <IconBolt size={11} stroke={1.8} />
                              {t('assistant.chat.directLabel')}
                            </span>
                          ) : message.usage ? (
                            <span className="ml-auto flex items-center gap-1">
                              <IconSparkles size={11} stroke={1.8} />
                              {t('assistant.chat.tokensUsed', {
                                tokens: formatTokens(message.usage.total_tokens),
                              })}
                            </span>
                          ) : null}
                        </div>
                      ) : null}

                      {(() => {
                        const isLast = message.id === lastAssistantId
                        const finished = message.state === 'done' || message.state === 'error'
                        const text = (message.text ?? '').trim()
                        if (embedded || busy || !finished) return null
                        if (!text && !isLast) return null
                        // 最后一条常驻操作条；更早的消息悬停或聚焦时可复制，避免一屏全是按钮
                        return (
                          <div className={`assistant-msg-actions${isLast ? ' is-active' : ''}`}>
                            {isLast && branch && branch.total > 1 ? (
                              <div className="assistant-branch-nav">
                                <button
                                  type="button"
                                  disabled={branch.active <= 0}
                                  title={t('assistant.chat.branch.prev')}
                                  aria-label={t('assistant.chat.branch.prev')}
                                  onClick={() => branch.onSwitch(branch.active - 1)}
                                >
                                  <IconChevronLeft size={13} stroke={2} />
                                </button>
                                <span className="assistant-branch-nav__count">
                                  {branch.active + 1} / {branch.total}
                                </span>
                                <button
                                  type="button"
                                  disabled={branch.active >= branch.total - 1}
                                  title={t('assistant.chat.branch.next')}
                                  aria-label={t('assistant.chat.branch.next')}
                                  onClick={() => branch.onSwitch(branch.active + 1)}
                                >
                                  <IconChevronRight size={13} stroke={2} />
                                </button>
                              </div>
                            ) : null}
                            {text ? (
                              <button
                                type="button"
                                onClick={() => {
                                  void navigator.clipboard
                                    ?.writeText(message.text)
                                    .then(() => toast.success(t('assistant.chat.toast.copied')))
                                    .catch(() => toast.error(t('assistant.chat.toast.copyFailed')))
                                }}
                              >
                                {t('components.common.copy')}
                              </button>
                            ) : null}
                            {isLast ? (
                              <>
                                <button type="button" onClick={retryLast}>
                                  {t('components.common.retry')}
                                </button>
                                <button type="button" onClick={editLast}>
                                  {t('assistant.chat.action.editResend')}
                                </button>
                              </>
                            ) : null}
                          </div>
                        )
                      })()}
                    </div>
                  </div>
                ),
              )}
            </div>
          )}
    </>
  )
}

/** 目标闸门卡片：展示压测验收项达成情况 */
function GoalCard({ goal }: { goal: NonNullable<ChatMessage['goal']> }) {
  const { t } = useI18n()
  const tone =
    goal.status === 'met'
      ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
      : goal.status === 'unmet'
        ? 'border-danger/40 bg-danger/10 text-danger'
        : 'border-border bg-surface text-muted-fg'
  const label =
    goal.status === 'met'
      ? t('assistant.goal.met')
      : goal.status === 'unmet'
        ? t('assistant.goal.unmet')
        : t('assistant.goal.undetermined')
  return (
    <div className={`rounded-[8px] border px-2.5 py-2 text-[11.5px] ${tone}`}>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-semibold">{label}</span>
        {goal.summary ? <span className="opacity-80">{goal.summary}</span> : null}
        {goal.run_id ? <span className="ml-auto font-mono opacity-70">{goal.run_id}</span> : null}
      </div>
      {goal.criteria && goal.criteria.length > 0 ? (
        <div className="mt-1.5 flex flex-col gap-1">
          {goal.criteria.map((item, index) => (
            <div key={`${item.metric}-${item.condition}-${index}`} className="flex items-center gap-2">
              <span>{item.passed ? '✓' : '✗'}</span>
              <span className="font-mono">
                {item.metric} {item.condition}
              </span>
              <span className="ml-auto font-mono opacity-70">
                {t('assistant.goal.actual', { value: Number(item.actual).toFixed(3) })}
              </span>
            </div>
          ))}
        </div>
      ) : null}
    </div>
  )
}
