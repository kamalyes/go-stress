import { encodeBase64Utf8 } from '@/lib/base64'
import { translate } from '@/lib/i18n'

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
export type ResultTab = 'body' | 'headers' | 'cookies' | 'request' | 'console' | 'extract' | 'assert'
export type Layout = 'vertical' | 'horizontal'

export const REQUEST_TABS: Array<{ value: RequestTab; labelKey: string }> = [
  { value: 'basic', labelKey: 'cases.debug.tab.basic' },
  { value: 'headers', labelKey: 'cases.debug.tab.headers' },
  { value: 'body', labelKey: 'cases.debug.tab.body' },
  { value: 'query', labelKey: 'cases.debug.tab.query' },
  { value: 'rest', labelKey: 'cases.debug.tab.rest' },
  { value: 'pre', labelKey: 'cases.debug.tab.pre' },
  { value: 'post', labelKey: 'cases.debug.tab.post' },
  { value: 'assert', labelKey: 'cases.debug.tab.assert' },
  { value: 'auth', labelKey: 'cases.debug.tab.auth' },
  { value: 'settings', labelKey: 'cases.debug.tab.settings' },
]

export const RESULT_TABS: Array<{ value: ResultTab; labelKey: string }> = [
  { value: 'body', labelKey: 'cases.debug.resultTab.body' },
  { value: 'headers', labelKey: 'cases.debug.resultTab.headers' },
  { value: 'cookies', labelKey: 'cases.debug.resultTab.cookies' },
  { value: 'request', labelKey: 'cases.debug.resultTab.request' },
  { value: 'console', labelKey: 'cases.debug.resultTab.console' },
  { value: 'extract', labelKey: 'cases.debug.resultTab.extract' },
  { value: 'assert', labelKey: 'cases.debug.resultTab.assert' },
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

/** 编码但保留 {{变量}} 占位符：变量交给服务端渲染，不能先被转义成 %7B%7B */
function encodePreservingVars(value: string): string {
  return value
    .split(/(\{\{[^{}]*\}\})/g)
    .map(part => (/^\{\{[^{}]*\}\}$/.test(part) ? part : encodeURIComponent(part)))
    .join('')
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
  const pairs: string[] = []
  for (const row of query) {
    const key = row.key.trim()
    if (!key) continue
    if (row.encode === false) {
      pairs.push(`${key}=${row.value}`)
    } else {
      pairs.push(`${encodePreservingVars(key)}=${encodePreservingVars(row.value)}`)
    }
  }
  if (pairs.length === 0) return next
  const queryString = pairs.join('&')
  const hashAt = next.indexOf('#')
  const hash = hashAt >= 0 ? next.slice(hashAt) : ''
  const base = hashAt >= 0 ? next.slice(0, hashAt) : next
  return base.includes('?') ? `${base}&${queryString}${hash}` : `${base}?${queryString}${hash}`
}

/** 把地址拆成基础地址与 Query 表格行：Postman / Apifox 的习惯，粘贴带参地址自动落到 Query 页签 */
export function splitUrlQuery(raw: string): { base: string; rows: KVRow[] } {
  const text = raw.trim()
  const hashAt = text.indexOf('#')
  const withoutHash = hashAt >= 0 ? text.slice(0, hashAt) : text
  const hash = hashAt >= 0 ? text.slice(hashAt) : ''
  const queryAt = withoutHash.indexOf('?')
  if (queryAt < 0) return { base: raw, rows: [] }
  const base = withoutHash.slice(0, queryAt) + hash
  const rows: KVRow[] = []
  for (const part of withoutHash.slice(queryAt + 1).split('&')) {
    if (!part) continue
    const eq = part.indexOf('=')
    const rawKey = eq >= 0 ? part.slice(0, eq) : part
    const rawValue = eq >= 0 ? part.slice(eq + 1) : ''
    let key = rawKey
    let value = rawValue
    try {
      key = decodeURIComponent(rawKey.replace(/\+/g, ' '))
    } catch {
      /* 保留原样 */
    }
    try {
      value = decodeURIComponent(rawValue.replace(/\+/g, ' '))
    } catch {
      /* 保留原样 */
    }
    rows.push({ key, value, encode: true })
  }
  return { base, rows }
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
  if (!body) return translate('cases.debug.emptyBody')
  try {
    return JSON.stringify(JSON.parse(body), null, 2)
  } catch {
    return body
  }
}

/** Basic 认证头：用户名带中文时按 UTF-8 字节编码 */
export function basicHeader(user: string, pass: string): string {
  return `Basic ${encodeBase64Utf8(`${user}:${pass}`)}`
}

/** 响应 Cookie：解析 Set-Cookie 原始头 */
export interface ParsedCookie {
  name: string
  value: string
  attributes: string
}

export function parseSetCookies(list?: string[] | null): ParsedCookie[] {
  const out: ParsedCookie[] = []
  for (const raw of list ?? []) {
    const parts = raw
      .split(';')
      .map(item => item.trim())
      .filter(Boolean)
    if (parts.length === 0) continue
    const eq = parts[0].indexOf('=')
    if (eq <= 0) continue
    out.push({
      name: parts[0].slice(0, eq).trim(),
      value: parts[0].slice(eq + 1),
      attributes: parts.slice(1).join('; '),
    })
  }
  return out
}

export function cookieHeaderFrom(cookies: ParsedCookie[]): string {
  return cookies.map(item => `${item.name}=${item.value}`).join('; ')
}

/** 生成代码片段：对齐 Postman / Apifox / Hoppscotch 的「生成代码」 */
export type CodeLang = 'curl' | 'httpie' | 'wget' | 'go' | 'python' | 'javascript' | 'java' | 'php'

export const CODE_LANGS: Array<{ value: CodeLang; label: string }> = [
  { value: 'curl', label: 'cURL' },
  { value: 'httpie', label: 'HTTPie' },
  { value: 'wget', label: 'wget' },
  { value: 'go', label: 'Go' },
  { value: 'python', label: 'Python' },
  { value: 'javascript', label: 'JavaScript' },
  { value: 'java', label: 'Java' },
  { value: 'php', label: 'PHP' },
]

export interface CodeRequest {
  method: string
  url: string
  headers: Record<string, string>
  body?: string
}

function shellQuote(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`
}

function headerLines(headers: Record<string, string>): Array<[string, string]> {
  return Object.entries(headers).filter(([key]) => key.trim() !== '')
}

export function generateCode(lang: CodeLang, req: CodeRequest): string {
  const method = (req.method || 'GET').toUpperCase()
  const url = req.url || ''
  const headers = headerLines(req.headers)
  const body = req.body ?? ''
  switch (lang) {
    case 'curl': {
      const lines = [`curl -X ${method} ${shellQuote(url)}`]
      for (const [key, value] of headers) {
        lines.push(`  -H ${shellQuote(`${key}: ${value}`)}`)
      }
      if (body) lines.push(`  --data-raw ${shellQuote(body)}`)
      return lines.join(' \\\n')
    }
    case 'httpie': {
      const lines = [`http ${method} ${shellQuote(url)}`]
      for (const [key, value] of headers) {
        lines.push(`  ${shellQuote(`${key}:${value}`)}`)
      }
      if (body) lines.push(`  --raw ${shellQuote(body)}`)
      return lines.join(' \\\n')
    }
    case 'wget': {
      const lines = ['wget -qO-']
      if (method !== 'GET' || body) lines.push(`  --method=${method}`)
      for (const [key, value] of headers) {
        lines.push(`  --header=${shellQuote(`${key}: ${value}`)}`)
      }
      if (body) lines.push(`  --body-data=${shellQuote(body)}`)
      lines.push(`  ${shellQuote(url)}`)
      return lines.join(' \\\n')
    }
    case 'go': {
      const imports = ['"fmt"', '"io"', '"net/http"']
      if (body) imports.push('"strings"')
      const bodyExpr = body ? `strings.NewReader(${JSON.stringify(body)})` : 'nil'
      const headerSets = headers.map(([key, value]) => `\treq.Header.Set(${JSON.stringify(key)}, ${JSON.stringify(value)})`)
      return [
        'package main',
        '',
        'import (',
        ...imports.map(item => `\t${item}`),
        ')',
        '',
        'func main() {',
        `\treq, err := http.NewRequest(${JSON.stringify(method)}, ${JSON.stringify(url)}, ${bodyExpr})`,
        '\tif err != nil {',
        '\t\tpanic(err)',
        '\t}',
        ...headerSets,
        '\tresp, err := http.DefaultClient.Do(req)',
        '\tif err != nil {',
        '\t\tpanic(err)',
        '\t}',
        '\tdefer resp.Body.Close()',
        '\tdata, _ := io.ReadAll(resp.Body)',
        '\tfmt.Println(resp.Status)',
        '\tfmt.Println(string(data))',
        '}',
      ].join('\n')
    }
    case 'python': {
      const lines = ['import requests', '', `url = ${JSON.stringify(url)}`, 'headers = {']
      for (const [key, value] of headers) {
        lines.push(`    ${JSON.stringify(key)}: ${JSON.stringify(value)},`)
      }
      lines.push('}')
      if (body) lines.push(`payload = ${JSON.stringify(body)}`, '', `response = requests.request(${JSON.stringify(method)}, url, headers=headers, data=payload)`)
      else lines.push('', `response = requests.request(${JSON.stringify(method)}, url, headers=headers)`)
      lines.push('print(response.status_code)', 'print(response.text)')
      return lines.join('\n')
    }
    case 'javascript': {
      const lines = [`const response = await fetch(${JSON.stringify(url)}, {`, `  method: ${JSON.stringify(method)},`, '  headers: {']
      for (const [key, value] of headers) {
        lines.push(`    ${JSON.stringify(key)}: ${JSON.stringify(value)},`)
      }
      lines.push('  },')
      if (body) lines.push(`  body: ${JSON.stringify(body)},`)
      lines.push('})', 'console.log(response.status, await response.text())')
      return lines.join('\n')
    }
    case 'java': {
      const lines = [
        'OkHttpClient client = new OkHttpClient();',
        'MediaType mediaType = MediaType.parse("application/json");',
      ]
      if (body) {
        lines.push(`RequestBody body = RequestBody.create(${JSON.stringify(body)}, mediaType);`)
        lines.push('Request request = new Request.Builder()')
        lines.push(`    .url(${JSON.stringify(url)})`)
        lines.push(`    .method(${JSON.stringify(method)}, body)`)
      } else {
        lines.push('Request request = new Request.Builder()')
        lines.push(`    .url(${JSON.stringify(url)})`)
        lines.push(`    .method(${JSON.stringify(method)}, null)`)
      }
      for (const [key, value] of headers) {
        lines.push(`    .addHeader(${JSON.stringify(key)}, ${JSON.stringify(value)})`)
      }
      lines.push('    .build();', 'Response response = client.newCall(request).execute();', 'System.out.println(response.code());', 'System.out.println(response.body().string());')
      return lines.join('\n')
    }
    case 'php': {
      const lines = [
        '<?php',
        '$ch = curl_init();',
        `curl_setopt($ch, CURLOPT_URL, ${shellQuote(url)});`,
        'curl_setopt($ch, CURLOPT_RETURNTRANSFER, true);',
        `curl_setopt($ch, CURLOPT_CUSTOMREQUEST, ${shellQuote(method)});`,
      ]
      if (headers.length > 0) {
        lines.push('curl_setopt($ch, CURLOPT_HTTPHEADER, [')
        for (const [key, value] of headers) {
          lines.push(`    ${shellQuote(`${key}: ${value}`)},`)
        }
        lines.push(']);')
      }
      if (body) lines.push(`curl_setopt($ch, CURLOPT_POSTFIELDS, ${shellQuote(body)});`)
      lines.push('$response = curl_exec($ch);', 'echo curl_getinfo($ch, CURLINFO_HTTP_CODE), "\\n", $response;', 'curl_close($ch);')
      return lines.join('\n')
    }
  }
}

