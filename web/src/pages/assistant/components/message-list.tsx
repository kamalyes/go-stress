import { IconBolt, IconClock, IconLoader2, IconPlayerPlay, IconSparkles } from '@tabler/icons-react'
import { toast } from 'sonner'
import type { ChatMessage, ToolRun } from '../types'
import { EXAMPLES } from '../examples'
import { RichText } from '../rich-text'
import { ReasoningPanel } from '../reasoning'
import { MessageTools } from './message-tools'
import { formatTokens, formatTurnDuration } from '../hooks/assistant-utils'

interface MessageListProps {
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
}

export function MessageList({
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
}: MessageListProps) {
  return (
    <>
          {booting ? (
            <div className="flex items-center gap-2 text-subtle">
              <IconLoader2 size={13} className="animate-spin" stroke={1.8} />
              正在载入会话…
            </div>
          ) : messages.length === 0 ? (
            <div className="flex flex-col gap-5">
              <div className="text-subtle">❯ go-stress ai</div>
              <div className="max-w-[640px] text-foreground">
                写用例 → 小流量试跑 → 读结果归因，一条对话里做完
                <span className="text-subtle">
                  {' '}
                  它会调用 stress_validate_config / stress_run / stress_report_analyze，工具调用过程会展开成卡片
                </span>
              </div>
              <div className="grid gap-2 sm:grid-cols-2">
                {EXAMPLES.map(example => (
                  <button
                    key={example.title}
                    type="button"
                    disabled={!configured}
                    onClick={() => void send(example.prompt)}
                    className="group rounded-[10px] border border-border bg-surface px-3 py-2.5 text-left transition hover:border-border-strong hover:bg-muted disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    <div className="flex items-center gap-1.5 text-[13px] text-foreground">
                      <IconPlayerPlay size={12} stroke={2} className="text-primary" />
                      {example.title}
                    </div>
                    <div className="mt-0.5 text-[11px] text-subtle">{example.hint}</div>
                  </button>
                ))}
              </div>
            </div>
          ) : (
            <div className="flex flex-col gap-4">
              {messages.map(message =>
                message.role === 'user' ? (
                  <div key={message.id} className="flex gap-2">
                    <span className="shrink-0 select-none text-primary">❯</span>
                    <div className="min-w-0 flex-1">
                      {message.text ? (
                        <p className="whitespace-pre-wrap break-words text-foreground">{message.text}</p>
                      ) : null}
                      {message.steering ? (
                        <span className="mt-1 inline-block rounded-full bg-primary/10 px-1.5 py-0.5 font-mono text-[10px] text-primary">
                          中途插话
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
                                alt={`附件 ${index + 1}`}
                                className="h-20 w-20 object-cover transition hover:opacity-80"
                              />
                            </a>
                          ))}
                        </div>
                      ) : null}
                    </div>
                  </div>
                ) : (
                  <div key={message.id} className="flex gap-2">
                    <span
                      className="mt-[3px] grid h-5 w-5 shrink-0 select-none place-items-center rounded-[6px] border border-border bg-surface font-mono text-[9px] font-semibold text-muted-fg"
                      title="go-stress AI"
                    >
                      GS
                    </span>
                    <div className="flex min-w-0 flex-1 flex-col gap-2">
                      {message.tools.length > 0 ? (
                        <MessageTools
                          tools={message.tools}
                          onUseConfig={useConfig}
                          onCancel={cancelTool}
                        />
                      ) : null}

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
                              任务耗时 {formatTurnDuration(message.elapsedMs)}
                            </span>
                          ) : null}
                          {message.steps || message.toolCalls ? (
                            <span>
                              {message.elapsedMs ? '· ' : ''}
                              {message.steps ?? 0} 步 · {message.toolCalls ?? 0} 次工具调用
                            </span>
                          ) : null}
                          {message.direct ? (
                            <span
                              className="ml-auto flex items-center gap-1"
                              title="这条回答由内置工具直接产出，没有调用模型"
                            >
                              <IconBolt size={11} stroke={1.8} />
                              内置回答 · 未消耗 token
                            </span>
                          ) : message.usage ? (
                            <span className="ml-auto flex items-center gap-1">
                              <IconSparkles size={11} stroke={1.8} />
                              消耗 {formatTokens(message.usage.total_tokens)}
                            </span>
                          ) : null}
                        </div>
                      ) : null}

                      {message.id === lastAssistantId && message.state === 'done' && !busy ? (
                        <div className="flex items-center gap-3 text-[11px] text-subtle">
                          <button
                            type="button"
                            className="transition hover:text-foreground"
                            onClick={() => {
                              void navigator.clipboard
                                ?.writeText(message.text)
                                .then(() => toast.success('已复制这条回答'))
                                .catch(() => toast.error('复制失败，浏览器拒绝了剪贴板权限'))
                            }}
                          >
                            复制
                          </button>
                          <button
                            type="button"
                            className="transition hover:text-foreground"
                            onClick={retryLast}
                          >
                            重试
                          </button>
                          <button
                            type="button"
                            className="transition hover:text-foreground"
                            onClick={editLast}
                          >
                            编辑提问重发
                          </button>
                        </div>
                      ) : null}
                    </div>
                  </div>
                ),
              )}
            </div>
          )}
    </>
  )
}
