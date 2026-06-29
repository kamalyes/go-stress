import { memo, useMemo, type CSSProperties, type ReactNode } from 'react'
import { IconCopy, IconExternalLink, IconHelpCircle } from '@tabler/icons-react'
import { copyText } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'

/**
 * 轻量 Markdown：支持标题、列表、表格、引用、分隔线、加粗/斜体/删除线、
 * 行内 code 与 ``` 代码块，全部转 React 节点，不引入 HTML 注入面。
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
          <TextBlocks key={index} text={block.text} tools={toolSet} onAsk={onAsk} />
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
    <div className="overflow-hidden rounded-[12px] border border-border bg-muted/70">
      <div className="flex items-center justify-between border-b border-border px-3 py-1.5">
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
            className="flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] text-subtle transition hover:bg-background hover:text-foreground"
          >
            <IconCopy size={11} stroke={1.8} />
            {t('components.common.copy')}
          </button>
        </div>
      </div>
      <pre className="max-h-80 overflow-auto whitespace-pre-wrap break-words px-3 py-2.5 font-mono text-[11.5px] leading-relaxed text-foreground">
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

type MdBlock =
  | { kind: 'heading'; level: number; text: string }
  | { kind: 'paragraph'; text: string }
  | { kind: 'list'; ordered: boolean; items: { text: string; depth: number }[] }
  | { kind: 'table'; header: string[]; rows: string[][] }
  | { kind: 'quote'; lines: string[] }
  | { kind: 'hr' }

const HEADING_RE = /^(#{1,6})\s+(.*)$/
const HR_RE = /^\s*(?:-{3,}|\*{3,}|_{3,})\s*$/
const LIST_RE = /^(\s*)([-*+]|\d+[.)])\s+(.*)$/
const TABLE_SEP_RE = /^\s*\|?\s*:?-{2,}:?\s*(?:\|\s*:?-{2,}:?\s*)+\|?\s*$/
const QUOTE_RE = /^\s*>\s?(.*)$/

function splitCells(line: string): string[] {
  let trimmed = line.trim()
  if (trimmed.startsWith('|')) trimmed = trimmed.slice(1)
  if (trimmed.endsWith('|')) trimmed = trimmed.slice(0, -1)
  return trimmed.split('|').map(cell => cell.trim())
}

function isTableRow(line: string): boolean {
  return line.includes('|') && line.trim().length > 0
}

function parseTextBlocks(raw: string): MdBlock[] {
  const lines = raw.replace(/\r\n?/g, '\n').split('\n')
  const blocks: MdBlock[] = []
  let index = 0

  const pushParagraph = (text: string) => {
    const trimmed = text.trim()
    if (trimmed) blocks.push({ kind: 'paragraph', text: trimmed })
  }

  while (index < lines.length) {
    const line = lines[index]

    if (!line.trim()) {
      index += 1
      continue
    }

    if (HR_RE.test(line)) {
      blocks.push({ kind: 'hr' })
      index += 1
      continue
    }

    const heading = HEADING_RE.exec(line)
    if (heading) {
      blocks.push({ kind: 'heading', level: heading[1].length, text: heading[2].trim() })
      index += 1
      continue
    }

    // GFM 表格：当前行有 | 且下一行是分隔行
    if (isTableRow(line) && index + 1 < lines.length && TABLE_SEP_RE.test(lines[index + 1])) {
      const header = splitCells(line)
      index += 2
      const rows: string[][] = []
      while (index < lines.length && isTableRow(lines[index])) {
        rows.push(splitCells(lines[index]))
        index += 1
      }
      blocks.push({ kind: 'table', header, rows })
      continue
    }

    if (QUOTE_RE.test(line)) {
      const quoteLines: string[] = []
      while (index < lines.length && QUOTE_RE.test(lines[index])) {
        quoteLines.push((QUOTE_RE.exec(lines[index]) as RegExpExecArray)[1])
        index += 1
      }
      blocks.push({ kind: 'quote', lines: quoteLines })
      continue
    }

    const listMatch = LIST_RE.exec(line)
    if (listMatch) {
      const ordered = /\d/.test(listMatch[2])
      const items: { text: string; depth: number }[] = []
      while (index < lines.length) {
        const current = LIST_RE.exec(lines[index])
        if (!current) break
        const depth = Math.floor(current[1].replace(/\t/g, '  ').length / 2)
        items.push({ text: current[3], depth })
        index += 1
      }
      blocks.push({ kind: 'list', ordered, items })
      continue
    }

    // 普通段落：连续非空且不是其他块起始行
    const paragraphLines: string[] = []
    while (index < lines.length) {
      const current = lines[index]
      if (!current.trim()) break
      if (
        paragraphLines.length > 0 &&
        (HEADING_RE.test(current) ||
          HR_RE.test(current) ||
          QUOTE_RE.test(current) ||
          LIST_RE.test(current) ||
          (isTableRow(current) &&
            index + 1 < lines.length &&
            TABLE_SEP_RE.test(lines[index + 1])))
      ) {
        break
      }
      paragraphLines.push(current)
      index += 1
    }
    pushParagraph(paragraphLines.join('\n'))
  }

  return blocks
}

const HEADING_CLASS: Record<number, string> = {
  1: 'mt-1 text-[18px] font-semibold tracking-[-0.01em] text-foreground',
  2: 'mt-1 text-[16px] font-semibold tracking-[-0.01em] text-foreground',
  3: 'mt-0.5 text-[14.5px] font-semibold text-foreground',
  4: 'text-[13.5px] font-semibold text-foreground',
  5: 'text-[13px] font-semibold text-foreground',
  6: 'text-[12.5px] font-semibold text-muted-fg',
}

function TextBlocks({
  text,
  tools,
  onAsk,
}: {
  text: string
  tools: Set<string>
  onAsk?: (question: string) => void
}) {
  const blocks = useMemo(() => parseTextBlocks(text), [text])

  return (
    <>
      {blocks.map((block, index) => {
        if (block.kind === 'heading') {
          const className = HEADING_CLASS[Math.min(block.level, 6)] ?? HEADING_CLASS[6]
          if (block.level === 1) {
            return (
              <h1 key={index} className={className}>
                {renderInline(block.text, tools, onAsk)}
              </h1>
            )
          }
          if (block.level === 2) {
            return (
              <h2 key={index} className={className}>
                {renderInline(block.text, tools, onAsk)}
              </h2>
            )
          }
          if (block.level === 3) {
            return (
              <h3 key={index} className={className}>
                {renderInline(block.text, tools, onAsk)}
              </h3>
            )
          }
          return (
            <h4 key={index} className={className}>
              {renderInline(block.text, tools, onAsk)}
            </h4>
          )
        }

        if (block.kind === 'hr') {
          return <hr key={index} className="my-1 border-border" />
        }

        if (block.kind === 'quote') {
          return (
            <blockquote
              key={index}
              className="border-l-2 border-border pl-2.5 text-[13px] leading-relaxed text-muted-fg"
            >
              {block.lines.map((line, lineIndex) => (
                <p key={lineIndex} className="whitespace-pre-wrap break-words">
                  {renderInline(line, tools, onAsk)}
                </p>
              ))}
            </blockquote>
          )
        }

        if (block.kind === 'list') {
          const items = block.items.map((item, itemIndex) => (
            <li
              key={itemIndex}
              style={{ marginLeft: item.depth > 0 ? item.depth * 16 : undefined } as CSSProperties}
              className="whitespace-pre-wrap break-words marker:text-subtle"
            >
              {renderInline(item.text, tools, onAsk)}
            </li>
          ))
          if (block.ordered) {
            return (
              <ol
                key={index}
                className="flex list-decimal flex-col gap-1 pl-5 text-[13.5px] leading-relaxed text-foreground"
              >
                {items}
              </ol>
            )
          }
          return (
            <ul
              key={index}
              className="flex list-disc flex-col gap-1 pl-5 text-[13.5px] leading-relaxed text-foreground"
            >
              {items}
            </ul>
          )
        }

        if (block.kind === 'table') {
          return (
            <div
              key={index}
              className="overflow-x-auto rounded-[10px] border border-border bg-background"
            >
              <table className="w-full min-w-[320px] border-collapse text-left text-[12.5px]">
                <thead>
                  <tr className="bg-muted/70 text-muted-fg">
                    {block.header.map((cell, cellIndex) => (
                      <th
                        key={cellIndex}
                        className="border-b border-border px-2.5 py-1.5 font-medium"
                      >
                        {renderInline(cell, tools, onAsk)}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {block.rows.map((row, rowIndex) => (
                    <tr key={rowIndex} className="border-b border-border last:border-b-0">
                      {block.header.map((_, cellIndex) => (
                        <td key={cellIndex} className="px-2.5 py-1.5 align-top text-foreground">
                          {renderInline(row[cellIndex] ?? '', tools, onAsk)}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )
        }

        return (
          <p key={index} className="whitespace-pre-wrap break-words text-[13.5px] leading-relaxed text-foreground">
            {renderInline(block.text, tools, onAsk)}
          </p>
        )
      })}
    </>
  )
}

// URL_RE 完整链接：模型偶尔会直接给 http(s) 地址
const URL_RE = /^https?:\/\/[^\s]+$/i

// HOST_PORT_RE 主机:端口：127.0.0.1:8899、localhost:8080、api.demo.com:9000/path
const HOST_PORT_RE =
  /^(?:https?:\/\/)?((?:[a-zA-Z0-9-]+\.)*[a-zA-Z0-9-]+|\d{1,3}(?:\.\d{1,3}){3}):(\d{2,5})(\/[^\s]*)?$/

// BARE_URL_RE 正文里的裸链接，避免只有反引号包起来才能点
const BARE_URL_PATTERN = /(https?:\/\/[^\s，；、）)】]+)/g

// EMPHASIS_RE 行内强调：粗体、删除线、斜体与 [文字](链接)
const EMPHASIS_RE =
  /(\*\*[^*\n]+\*\*|__[^_\n]+__|~~[^~\n]+~~|\[[^\]\n]+\]\(https?:\/\/[^)\s]+\)|\*[^*\n]+\*)/g

function renderInline(text: string, tools: Set<string>, onAsk?: (question: string) => void): ReactNode {
  const parts = text.split('`')
  return parts.map((part, index) =>
    index % 2 === 1 ? (
      <InlineCode key={index} value={part} tools={tools} onAsk={onAsk} />
    ) : (
      <span key={index}>{renderEmphasis(part, tools, onAsk)}</span>
    ),
  )
}

function renderEmphasis(text: string, tools: Set<string>, onAsk?: (question: string) => void): ReactNode {
  if (!text) return null
  const pattern = new RegExp(EMPHASIS_RE.source, 'g')
  const nodes: ReactNode[] = []
  let cursor = 0
  for (const match of text.matchAll(pattern)) {
    const start = match.index ?? 0
    if (start > cursor) nodes.push(<span key={`t-${start}`}>{linkifyText(text.slice(cursor, start))}</span>)
    const token = match[0]
    if (token.startsWith('**') || token.startsWith('__')) {
      nodes.push(
        <strong key={`b-${start}`} className="font-semibold text-foreground">
          {linkifyText(token.slice(2, -2))}
        </strong>,
      )
    } else if (token.startsWith('~~')) {
      nodes.push(
        <del key={`d-${start}`} className="text-subtle">
          {linkifyText(token.slice(2, -2))}
        </del>,
      )
    } else if (token.startsWith('*')) {
      nodes.push(
        <em key={`i-${start}`} className="italic">
          {linkifyText(token.slice(1, -1))}
        </em>,
      )
    } else {
      const link = /^\[([^\]]+)\]\((https?:\/\/[^)\s]+)\)$/.exec(token)
      if (link) {
        nodes.push(
          <a
            key={`l-${start}`}
            href={link[2]}
            target="_blank"
            rel="noreferrer noopener"
            className="text-primary underline decoration-dotted underline-offset-2 hover:opacity-80"
          >
            {link[1]}
          </a>,
        )
      } else {
        nodes.push(<span key={`x-${start}`}>{linkifyText(token)}</span>)
      }
    }
    cursor = start + token.length
  }
  if (cursor < text.length) nodes.push(<span key={`t-${cursor}`}>{linkifyText(text.slice(cursor))}</span>)
  return nodes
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
