/**
 * XML / HTML 美化输出（无 DOM 依赖，前端与单测通用）
 *
 * 参考 Postman / Hoppscotch 的 XML Beautify：按标签层级缩进，
 * 保留注释、CDATA、处理指令与 DOCTYPE，并把简单文本节点保持在同一行。
 *
 * [EN] Lightweight XML/HTML pretty printer without DOM dependency.
 */

const VOID_TAGS = new Set([
  'area',
  'base',
  'br',
  'col',
  'embed',
  'hr',
  'img',
  'input',
  'link',
  'meta',
  'param',
  'source',
  'track',
  'wbr',
])

export function isXmlLike(text: string): boolean {
  const trimmed = text.trim()
  if (!trimmed.startsWith('<') || !trimmed.endsWith('>')) return false
  return /^<[!?A-Za-z]/.test(trimmed)
}

export function formatXml(input: string, indentUnit = '  '): string {
  const trimmed = input.trim()
  if (!trimmed) return ''
  const tokens =
    trimmed.match(
      /<!--[\s\S]*?-->|<!\[CDATA\[[\s\S]*?\]\]>|<\?[\s\S]*?\?>|<!DOCTYPE[^>]*>|<\/?[^>]+>|[^<]+/g,
    ) ?? []
  const meaningful = tokens.map(token => token.trim()).filter(Boolean)
  const lines: string[] = []
  let depth = 0
  const pad = () => indentUnit.repeat(Math.max(0, depth))

  for (let i = 0; i < meaningful.length; i += 1) {
    const token = meaningful[i]
    if (token.startsWith('</')) {
      depth = Math.max(0, depth - 1)
      lines.push(pad() + token)
      continue
    }
    if (token.startsWith('<?') || token.startsWith('<!')) {
      lines.push(pad() + token)
      continue
    }
    if (token.startsWith('<')) {
      const selfClosing = /\/>$/.test(token)
      const tagName = /^<([A-Za-z][\w:.-]*)/.exec(token)?.[1] ?? ''
      const isVoid = VOID_TAGS.has(tagName.toLowerCase())
      if (!selfClosing && !isVoid) {
        const next = meaningful[i + 1]
        const afterNext = meaningful[i + 2]
        if (next && !next.startsWith('<') && afterNext === `</${tagName}>`) {
          lines.push(`${pad()}${token}${next}</${tagName}>`)
          i += 2
          continue
        }
      }
      lines.push(pad() + token)
      if (!selfClosing && !isVoid) depth += 1
      continue
    }
    lines.push(pad() + token)
  }

  return lines.join('\n')
}
