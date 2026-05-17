/**
 * SQL 格式化：只做保守的排版（子句换行 + 关键字大写），不重写语义
 *
 * 参考 dbx 的「格式化」按钮，但不引第三方 formatter：
 * 这里按引号切段，只处理引号外的文本，避免把字符串里的内容改坏
 */

const KEYWORDS = new Set([
  'select', 'from', 'where', 'and', 'or', 'not', 'in', 'is', 'null', 'as', 'on',
  'join', 'left', 'right', 'inner', 'outer', 'full', 'cross', 'group', 'by',
  'order', 'having', 'limit', 'offset', 'union', 'all', 'distinct', 'insert',
  'into', 'values', 'update', 'set', 'delete', 'create', 'table', 'alter', 'drop',
  'index', 'view', 'with', 'case', 'when', 'then', 'else', 'end', 'exists',
  'between', 'like', 'ilike', 'asc', 'desc', 'returning', 'conflict', 'do',
  'nothing', 'replace', 'truncate', 'explain', 'analyze', 'count', 'sum', 'avg',
  'min', 'max', 'coalesce', 'cast', 'over', 'partition', 'window', 'using',
])

/** 这些子句另起一行，读起来才像一份 SQL 而不是一整段 */
const BREAK_BEFORE = [
  'FROM', 'WHERE', 'GROUP BY', 'ORDER BY', 'HAVING', 'LIMIT', 'OFFSET',
  'LEFT JOIN', 'RIGHT JOIN', 'INNER JOIN', 'FULL JOIN', 'CROSS JOIN',
  'JOIN', 'UNION ALL', 'UNION', 'VALUES', 'SET', 'RETURNING', 'ON CONFLICT',
]

interface Segment {
  text: string
  quoted: boolean
}

/** 按单引号/双引号/反引号切段：引号内的内容原样保留 */
function splitQuoted(raw: string): Segment[] {
  const segments: Segment[] = []
  let buffer = ''
  let quote = ''
  for (const char of raw) {
    if (quote) {
      buffer += char
      if (char === quote) {
        segments.push({ text: buffer, quoted: true })
        buffer = ''
        quote = ''
      }
      continue
    }
    if (char === "'" || char === '"' || char === '`') {
      if (buffer) {
        segments.push({ text: buffer, quoted: false })
        buffer = ''
      }
      buffer = char
      quote = char
      continue
    }
    buffer += char
  }
  if (buffer) segments.push({ text: buffer, quoted: Boolean(quote) })
  return segments
}

/** formatSQL 返回排版后的语句；空的输入原样返回 */
export function formatSQL(raw: string): string {
  if (!raw.trim()) return raw
  let out = ''
  for (const segment of splitQuoted(raw)) {
    if (segment.quoted) {
      out += segment.text
      continue
    }
    let text = segment.text.replace(/\s+/g, ' ')
    for (const clause of BREAK_BEFORE) {
      text = text.replace(new RegExp(`\\s+(${clause.replace(/ /g, '\\s+')})\\b`, 'gi'), '\n$1')
    }
    text = text.replace(/\b[a-zA-Z_]+\b/g, word =>
      KEYWORDS.has(word.toLowerCase()) ? word.toUpperCase() : word,
    )
    out += text
  }
  return out
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n{2,}/g, '\n')
    .replace(/\n\s+/g, '\n  ')
    .trim()
}
