import { memo, useMemo, type ReactNode } from 'react'
import { IconCopy, IconExternalLink, IconHelpCircle } from '@tabler/icons-react'
import { copyText } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'

/**
 * 轻量 Markdown：只认 ``` 代码块与行内 code
 *
 * 会话里模型输出以「结论 + YAML 代码块」为主，引一个完整 Markdown 渲染器
 * 反而会把安全面（HTML 注入）和产物体积都放大
 *
 * 用 memo 包一层：流式输出时只有正在变的那条消息会重渲染，
 * 历史消息与代码块不再跟着每个 token 重算，避免整屏闪动
 */
export const RichText = memo(function RichText({
  text,
  onUseConfig,
  tools,
  onAsk,
}: {
  text: string
  onUseConfig: (yaml: string) => void
  /** tools 当前注册的工具名：行内 code 命中时变成「问用法」按钮 */
  tools?: string[]
  /** onAsk 点工具名时把问题发出去，省得用户自己组织语言 */
  onAsk?: (question: string) => void
}) {
  const blocks = useMemo(() => splitBlocks(text), [text])
  const toolSet = useMemo(() => new Set(tools ?? []), [tools])

  return (
    <div className="flex min-w-0 flex-col gap-2">
      {blocks.map((block, index) =>
        block.kind === 'code' ? (
          <CodeBlock
            key={index}
            language={block.language}
            code={block.code}
            onUseConfig={block.language === 'yaml' ? onUseConfig : undefined}
          />
        ) : (
          <p key={index} className="whitespace-pre-wrap break-words text-foreground">
            {renderInline(block.text, toolSet, onAsk)}
          </p>
        ),
      )}
    </div>
  )
})

function CodeBlock({
  language,
  code,
  onUseConfig,
}: {
  language: string
  code: string
  onUseConfig?: (yaml: string) => void
}) {
  const { t } = useI18n()
  return (
    <div className="overflow-hidden rounded-[8px] border border-border bg-muted">
      <div className="flex items-center justify-between border-b border-border px-2.5 py-1">
        <span className="text-[10.5px] uppercase tracking-wider text-subtle">{language}</span>
        <div className="flex items-center gap-1">
          {onUseConfig ? (
            <button
              type="button"
              onClick={() => onUseConfig(code)}
              className="rounded px-1.5 py-0.5 text-[11px] text-primary transition hover:bg-primary/10"
            >
              {t('assistant.richText.newPlan')}
            </button>
          ) : null}
          <button
            type="button"
            onClick={() => void copyText(code)}
            className="flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] text-subtle transition hover:bg-muted hover:text-foreground"
          >
            <IconCopy size={11} stroke={1.8} />
            {t('components.common.copy')}
          </button>
        </div>
      </div>
      <pre className="max-h-80 overflow-auto whitespace-pre-wrap break-words px-2.5 py-2 font-mono text-[11.5px] leading-relaxed text-foreground">
        {code}
      </pre>
    </div>
  )
}

type TextBlock = { kind: 'text'; text: string } | { kind: 'code'; language: string; code: string }

function splitBlocks(text: string): TextBlock[] {
  const blocks: TextBlock[] = []
  const pattern = /```([a-zA-Z0-9_+-]*)\n([\s\S]*?)```/g
  let cursor = 0
  let match: RegExpExecArray | null

  while ((match = pattern.exec(text)) !== null) {
    if (match.index > cursor) {
      blocks.push({ kind: 'text', text: text.slice(cursor, match.index) })
    }
    blocks.push({ kind: 'code', language: match[1] || 'text', code: match[2].replace(/\n$/, '') })
    cursor = match.index + match[0].length
  }

  const rest = text.slice(cursor)
  // 流式输出时结尾的 ``` 往往还没闭合：先按代码块渲染，
  // 否则会先当普通段落、闭合后再整块换成代码块，视觉上闪一下
  const openFence = /^```([a-zA-Z0-9_+-]*)\n([\s\S]*)$/.exec(rest)
  if (openFence) {
    blocks.push({ kind: 'code', language: openFence[1] || 'text', code: openFence[2] })
  } else if (rest) {
    blocks.push({ kind: 'text', text: rest })
  }
  return blocks
}

// URL_RE 完整链接：模型偶尔会直接给 http(s) 地址
const URL_RE = /^https?:\/\/[^\s]+$/i

// HOST_PORT_RE 主机:端口：127.0.0.1:8899、localhost:8080、api.demo.com:9000/path
const HOST_PORT_RE =
  /^(?:https?:\/\/)?((?:[a-zA-Z0-9-]+\.)*[a-zA-Z0-9-]+|\d{1,3}(?:\.\d{1,3}){3}):(\d{2,5})(\/[^\s]*)?$/

// BARE_URL_RE 正文里的裸链接，避免只有反引号包起来才能点
const BARE_URL_PATTERN = /(https?:\/\/[^\s，；、）)】]+)/g

function renderInline(text: string, tools: Set<string>, onAsk?: (question: string) => void): ReactNode {
  const parts = text.split('`')
  return parts.map((part, index) =>
    index % 2 === 1 ? (
      <InlineCode key={index} value={part} tools={tools} onAsk={onAsk} />
    ) : (
      <span key={index}>{linkifyText(part)}</span>
    ),
  )
}

// InlineCode 行内 code 的增强：地址可点开、工具名可追问用法，其余保持原样
function InlineCode({
  value,
  tools,
  onAsk,
}: {
  value: string
  tools: Set<string>
  onAsk?: (question: string) => void
}) {
  const { t } = useI18n()
  const trimmed = value.trim()

  if (URL_RE.test(trimmed)) {
    return <ExternalChip href={trimmed} label={trimmed} />
  }

  const hostPort = HOST_PORT_RE.exec(trimmed)
  if (hostPort) {
    const href = /^https?:\/\//i.test(trimmed) ? trimmed : `http://${trimmed}`
    return <ExternalChip href={href} label={trimmed} />
  }

  if (tools.has(trimmed) && onAsk) {
    return (
      <button
        type="button"
        onClick={() => onAsk(t('assistant.richText.askTool', { tool: trimmed }))}
        title={t('assistant.richText.askToolTitle')}
        className="mx-0.5 inline-flex items-center gap-0.5 rounded bg-primary/10 px-1 py-0.5 font-mono text-[12px] text-primary underline decoration-dotted underline-offset-2 transition hover:bg-primary/20"
      >
        {value}
        <IconHelpCircle size={10} stroke={2} />
      </button>
    )
  }

  return <code className="rounded bg-muted px-1 py-0.5 font-mono text-[12px] text-primary">{value}</code>
}

// ExternalChip 可点击的地址：新窗口打开，带外链小图标
function ExternalChip({ href, label }: { href: string; label: string }) {
  const { t } = useI18n()
  return (
    <a
      href={href}
      target="_blank"
      rel="noreferrer noopener"
      title={t('assistant.richText.openInBrowser', { href })}
      className="mx-0.5 inline-flex max-w-full items-center gap-0.5 rounded bg-primary/10 px-1 py-0.5 font-mono text-[12px] text-primary underline decoration-dotted underline-offset-2 transition hover:bg-primary/20"
    >
      <span className="truncate">{label}</span>
      <IconExternalLink size={10} stroke={1.8} className="shrink-0" />
    </a>
  )
}

// linkifyText 把正文里的裸链接变成可点链接
function linkifyText(text: string): ReactNode {
  if (!text) return null
  const nodes: ReactNode[] = []
  let cursor = 0
  // 每次新建正则：避免共享 lastIndex 在并发渲染时互相干扰
  const pattern = new RegExp(BARE_URL_PATTERN.source, 'g')
  for (const match of text.matchAll(pattern)) {
    const start = match.index ?? 0
    if (start > cursor) nodes.push(text.slice(cursor, start))
    nodes.push(
      <a
        key={`${start}-${match[0]}`}
        href={match[0]}
        target="_blank"
        rel="noreferrer noopener"
        className="text-primary underline decoration-dotted underline-offset-2 hover:opacity-80"
      >
        {match[0]}
      </a>,
    )
    cursor = start + match[0].length
  }
  if (cursor < text.length) nodes.push(text.slice(cursor))
  return nodes
}
