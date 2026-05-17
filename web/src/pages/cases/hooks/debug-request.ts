export type BodyType = 'none' | 'json' | 'xml' | 'raw' | 'form-data' | 'x-www-form-urlencoded'
export type AuthType = 'none' | 'bearer' | 'basic' | 'apikey'
export type RequestTab =
  | 'basic'
  | 'headers'
  | 'body'
  | 'query'
  | 'rest'
  | 'pre'
  | 'post'
  | 'assert'
  | 'auth'
  | 'settings'
export type ResultTab = 'body' | 'headers' | 'request' | 'console' | 'extract' | 'assert'
export type Layout = 'vertical' | 'horizontal'

export const REQUEST_TABS: Array<{ value: RequestTab; label: string }> = [
  { value: 'basic', label: '基础信息' },
  { value: 'headers', label: '请求头' },
  { value: 'body', label: '请求体' },
  { value: 'query', label: 'Query' },
  { value: 'rest', label: 'REST' },
  { value: 'pre', label: '前置' },
  { value: 'post', label: '后置' },
  { value: 'assert', label: '断言' },
  { value: 'auth', label: '认证' },
  { value: 'settings', label: '设置' },
]

export const RESULT_TABS: Array<{ value: ResultTab; label: string }> = [
  { value: 'body', label: '响应体' },
  { value: 'headers', label: '响应头' },
  { value: 'request', label: '实际请求' },
  { value: 'console', label: '控制台' },
  { value: 'extract', label: '提取' },
  { value: 'assert', label: '断言' },
]

export const BODY_TYPES: Array<{ value: BodyType; label: string }> = [
  { value: 'none', label: 'none' },
  { value: 'json', label: 'JSON' },
  { value: 'xml', label: 'XML' },
  { value: 'raw', label: 'raw' },
  { value: 'form-data', label: 'form-data' },
  { value: 'x-www-form-urlencoded', label: 'urlencoded' },
]

export interface KVRow {
  key: string
  value: string
  /** 编码开关：关闭后原样拼接，对应 v3 里 Query 的「编码」列 */
  encode?: boolean
}

/** 表单行：form-data / urlencoded 表格用，比普通键值对多出类型与说明 */
export interface FormRow {
  key: string
  value: string
  type: string
  description: string
}

export const EMPTY_ROW: KVRow = { key: '', value: '', encode: true }
export const EMPTY_FORM_ROW: FormRow = { key: '', value: '', type: 'string', description: '' }

/** 从地址里找出 REST 占位符：同时兼容 {id} 与 {{id}} */
export function restPlaceholders(url: string): string[] {
  const names = new Set<string>()
  const pattern = /\{\{\s*([A-Za-z0-9_.]+)\s*\}\}|\{([A-Za-z0-9_]+)\}/g
  let match: RegExpExecArray | null
  while ((match = pattern.exec(url)) !== null) {
    const name = match[1] || match[2]
    if (name) names.add(name)
  }
  return [...names]
}

/** 把 REST 变量与 Query 参数拼进地址；非法地址原样返回，交给后端报错 */
export function buildURL(url: string, rest: Record<string, string>, query: KVRow[]): string {
  let next = url.trim()
  for (const [name, value] of Object.entries(rest)) {
    if (!value) continue
    next = next
      .replaceAll(`{{${name}}}`, value)
      .replaceAll(`{{ ${name} }}`, value)
      .replaceAll(`{${name}}`, value)
  }
  const params = new URLSearchParams()
  const raw: string[] = []
  for (const row of query) {
    const key = row.key.trim()
    if (!key) continue
    if (row.encode === false) {
      raw.push(`${key}=${row.value}`)
    } else {
      params.append(key, row.value)
    }
  }
  const segments = [params.toString(), ...raw].filter(Boolean)
  if (segments.length === 0) return next
  const queryString = segments.join('&')
  return next.includes('?') ? `${next}&${queryString}` : `${next}?${queryString}`
}

/** 表单行拼成请求体文本：urlencoded 拼接后可直接发送 */
export function composeFormBody(rows: FormRow[]): string {
  return rows
    .filter(row => row.key.trim())
    .map(row => `${encodeURIComponent(row.key.trim())}=${encodeURIComponent(row.value)}`)
    .join('&')
}

/**
 * 解析 cURL 命令：对齐 v3 的「导入请求」
 *
 * 只覆盖浏览器/抓包工具复制出来的常见形态：方法、地址、-H 请求头、-d/--data 请求体、
 * -u 基础认证与 Cookie；解析不了的部分忽略，用户仍可手动补
 */
export function parseCurl(text: string): { method: string; url: string; headers: KVRow[]; body: string } | null {
  const tokens = splitCurlTokens(text.replace(/\\\r?\n/g, ' '))
  if (tokens.length === 0) return null
  if (tokens[0].toLowerCase() === 'curl') tokens.shift()

  let method = ''
  let url = ''
  const headers: KVRow[] = []
  const bodies: string[] = []

  const take = (index: number): string => tokens[index + 1] ?? ''
  for (let i = 0; i < tokens.length; i++) {
    const token = tokens[i]
    switch (token) {
      case '-X':
      case '--request':
        method = take(i).toUpperCase()
        i++
        break
      case '-H':
      case '--header': {
        const raw = take(i)
        const at = raw.indexOf(':')
        if (at > 0) {
          headers.push({ key: raw.slice(0, at).trim(), value: raw.slice(at + 1).trim(), encode: true })
        }
        i++
        break
      }
      case '-d':
      case '--data':
      case '--data-raw':
      case '--data-binary':
      case '--data-ascii':
      case '--data-urlencode':
        bodies.push(take(i))
        i++
        break
      case '-u':
      case '--user': {
        const pair = take(i)
        const at = pair.indexOf(':')
        if (at >= 0) {
          headers.push({
            key: 'Authorization',
            value: basicHeader(pair.slice(0, at), pair.slice(at + 1)),
            encode: true,
          })
        }
        i++
        break
      }
      case '-b':
      case '--cookie':
        headers.push({ key: 'Cookie', value: take(i), encode: true })
        i++
        break
      case '--url':
        url = take(i)
        i++
        break
      default:
        if (!token.startsWith('-') && !url) url = token
        break
    }
  }

  if (!url) return null
  return { method: method || (bodies.length > 0 ? 'POST' : 'GET'), url, headers, body: bodies.join('&') }
}

/** 按 shell 规则切开参数：保留引号内的空格，去掉外层引号 */
export function splitCurlTokens(text: string): string[] {
  const out: string[] = []
  let current = ''
  let quote = ''
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (quote) {
      if (ch === quote) {
        quote = ''
        continue
      }
      if (ch === '\\' && quote === '"' && i + 1 < text.length) {
        current += text[++i]
        continue
      }
      current += ch
      continue
    }
    if (ch === "'" || ch === '"') {
      quote = ch
      continue
    }
    if (/\s/.test(ch)) {
      if (current) {
        out.push(current)
        current = ''
      }
      continue
    }
    current += ch
  }
  if (current) out.push(current)
  return out
}
export function statusClass(status: number): string {
  if (status >= 200 && status < 300) return 'badge badge-good'
  if (status >= 300 && status < 400) return 'badge badge-info'
  if (status === 0) return 'badge badge-muted'
  return 'badge badge-bad'
}

/** JSON 响应格式化后再展示，非 JSON 原样返回 */
export function prettyBody(body?: string): string {
  if (!body) return '(空响应体)'
  try {
    return JSON.stringify(JSON.parse(body), null, 2)
  } catch {
    return body
  }
}

/** Basic 认证头：用户名带中文时 btoa 会抛错，先按 UTF-8 转义再编码 */
export function basicHeader(user: string, pass: string): string {
  const raw = `${user}:${pass}`
  try {
    return `Basic ${btoa(raw)}`
  } catch {
    return `Basic ${btoa(unescape(encodeURIComponent(raw)))}`
  }
}

