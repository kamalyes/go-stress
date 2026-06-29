/**
 * cURL 与流程请求节点互转
 *
 * 解析逻辑参考 Hoppscotch 的 cURL 导入器，按 go-stress 的 Flow IR 做了精简：
 * 支持常见 -X/-H/-d/--data-raw/--data-urlencode/--json/-F/-u/-b/-A/-e/-G/--url 写法，
 * 以及 Hoppscotch `<<var>>`、Postman `{{var}}` 模板变量统一转成 `{{.var}}`。
 *
 * [EN] cURL import/export helpers adapted from Hoppscotch's curl parser for the go-stress flow IR.
 */
import type { V1FlowRequestConfig } from '@/lib/api/business'
import { encodeBase64Utf8 } from '@/lib/base64'
import { translate } from '@/lib/i18n'

export interface ParsedCurl {
  method: string
  url: string
  headers: Record<string, string>
  body: string
  name: string
  warnings: string[]
}

const VALUE_FLAGS = new Set([
  '-X',
  '--request',
  '-H',
  '--header',
  '-d',
  '--data',
  '--data-raw',
  '--data-binary',
  '--data-ascii',
  '--data-urlencode',
  '--json',
  '-F',
  '--form',
  '-u',
  '--user',
  '-b',
  '--cookie',
  '-A',
  '--user-agent',
  '-e',
  '--referer',
  '--url',
  '--oauth2-bearer',
  '-m',
  '--max-time',
  '--connect-timeout',
  '-o',
  '--output',
  '-x',
  '--proxy',
  '--cacert',
  '--cert',
  '--key',
  '-w',
  '--write-out',
  '--resolve',
  '--interface',
])

function parseAnsiCString(text: string, start: number): { value: string; next: number } {
  let value = ''
  let i = start
  while (i < text.length) {
    const ch = text[i]
    if (ch === "'") return { value, next: i + 1 }
    if (ch === '\\' && i + 1 < text.length) {
      const next = text[i + 1]
      const escapes: Record<string, string> = {
        n: '\n',
        r: '\r',
        t: '\t',
        '\\': '\\',
        "'": "'",
        '"': '"',
      }
      if (next === 'x' && /^[0-9a-fA-F]{2}$/.test(text.slice(i + 2, i + 4))) {
        value += String.fromCharCode(parseInt(text.slice(i + 2, i + 4), 16))
        i += 4
        continue
      }
      value += escapes[next] ?? next
      i += 2
      continue
    }
    value += ch
    i += 1
  }
  return { value, next: i }
}

/** 按 shell 规则拆词，兼容单双引号、$'...'、反斜杠续行与 Windows ^ 续行 */
export function tokenizeCurl(input: string): string[] {
  const text = input.replace(/\\\r?\n/g, ' ').replace(/\^\r?\n/g, ' ').trim()
  const tokens: string[] = []
  let current = ''
  let quote: '"' | "'" | null = null
  let hasToken = false
  for (let i = 0; i < text.length; i += 1) {
    const ch = text[i]
    if (quote === "'") {
      if (ch === "'") quote = null
      else current += ch
      hasToken = true
      continue
    }
    if (quote === '"') {
      if (ch === '"') quote = null
      else if (ch === '\\' && i + 1 < text.length && ['"', '\\', '$', '`'].includes(text[i + 1])) {
        current += text[i + 1]
        i += 1
      } else current += ch
      hasToken = true
      continue
    }
    if (ch === '$' && text[i + 1] === "'") {
      const parsed = parseAnsiCString(text, i + 2)
      current += parsed.value
      i = parsed.next - 1
      hasToken = true
      continue
    }
    if (ch === "'" || ch === '"') {
      quote = ch
      hasToken = true
      continue
    }
    if (ch === '\\' && i + 1 < text.length) {
      current += text[i + 1]
      i += 1
      hasToken = true
      continue
    }
    if (/\s/.test(ch)) {
      if (hasToken) {
        tokens.push(current)
        current = ''
        hasToken = false
      }
      continue
    }
    current += ch
    hasToken = true
  }
  if (hasToken) tokens.push(current)
  return tokens
}

/** 把 `<<var>>`、`{{var}}` 统一成 go-stress 的 `{{.var}}` 模板写法 */
export function normalizeVars(text: string): string {
  return text
    .replace(/<<\s*([A-Za-z_][\w.-]*)\s*>>/g, '{{.$1}}')
    .replace(/\{\{\s*([A-Za-z_][\w.-]*)\s*\}\}/g, (match, name: string) =>
      name.startsWith('.') ? match : `{{.${name}}}`,
    )
}

function base64(value: string): string {
  try {
    return encodeBase64Utf8(value)
  } catch {
    return value
  }
}

function appendQuery(url: string, query: string): string {
  if (!query) return url
  const hashIndex = url.indexOf('#')
  const hash = hashIndex >= 0 ? url.slice(hashIndex) : ''
  const base = hashIndex >= 0 ? url.slice(0, hashIndex) : url
  return `${base}${base.includes('?') ? '&' : '?'}${query}${hash}`
}

export function ensureScheme(url: string): string {
  const trimmed = url.trim()
  if (!trimmed || trimmed.startsWith('/') || /^[a-zA-Z][\w+.-]*:\/\//.test(trimmed)) return trimmed
  if (trimmed.startsWith('{{.')) return trimmed
  if (/^(localhost|127\.0\.0\.1|\[::1\])(:|\/|$)/.test(trimmed) || trimmed.includes('.')) {
    return `http://${trimmed}`
  }
  return trimmed
}

export function suggestName(method: string, url: string): string {
  const clean = url.replace(/\{\{[^}]+\}\}/g, 'var')
  try {
    const parsed = new URL(clean)
    const path = parsed.pathname === '/' ? '' : parsed.pathname
    return `${method} ${path || parsed.host}`.trim()
  } catch {
    return `${method} ${url.split('?')[0].slice(0, 48)}`.trim()
  }
}

export function parseCurlCommand(input: string): ParsedCurl {
  const raw = input.trim()
  if (!raw) throw new Error(translate('cases.curl.errEmpty'))

  const allTokens = tokenizeCurl(raw)
  const curlIndex = allTokens.findIndex(token => token.toLowerCase() === 'curl')
  const tokens = curlIndex >= 0 ? allTokens.slice(curlIndex + 1) : allTokens
  if (tokens.length === 0) throw new Error(translate('cases.curl.errNoArgs'))

  let method = ''
  let url = ''
  let jsonFlag = false
  let getFlag = false
  let headFlag = false
  const headers: Record<string, string> = {}
  const dataArgs: string[] = []
  const formFields: string[] = []
  const warnings: string[] = []

  const setHeader = (key: string, value: string) => {
    const name = key.trim()
    if (name) headers[name] = normalizeVars(value.trim())
  }

  const handleFlag = (flag: string, value: string | undefined) => {
    switch (flag) {
      case '-X':
      case '--request':
        if (value) method = value.toUpperCase()
        break
      case '-H':
      case '--header':
        if (value) {
          const index = value.indexOf(':')
          if (index > 0) setHeader(value.slice(0, index), value.slice(index + 1))
          else if (value.includes(';')) {
            // curl 也允许 -H 'Key;' 发送空值头
            setHeader(value.replace(/;$/, ''), '')
          }
        }
        break
      case '-d':
      case '--data':
      case '--data-raw':
      case '--data-binary':
      case '--data-ascii':
        if (value !== undefined) dataArgs.push(value)
        break
      case '--data-urlencode':
        if (value !== undefined) dataArgs.push(value)
        break
      case '--json':
        if (value !== undefined) {
          jsonFlag = true
          dataArgs.push(value)
        }
        break
      case '-F':
      case '--form':
        if (value !== undefined) formFields.push(value)
        break
      case '-u':
      case '--user':
        if (value) setHeader('Authorization', `Basic ${base64(value)}`)
        break
      case '-b':
      case '--cookie':
        if (value) {
          if (value.includes('=')) setHeader('Cookie', value)
          else warnings.push(translate('cases.curl.warnCookieFile', { value }))
        }
        break
      case '-A':
      case '--user-agent':
        if (value) setHeader('User-Agent', value)
        break
      case '-e':
      case '--referer':
        if (value) setHeader('Referer', value)
        break
      case '--url':
        if (value) url = value
        break
      case '--oauth2-bearer':
        if (value) setHeader('Authorization', `Bearer ${value}`)
        break
      case '-G':
      case '--get':
        getFlag = true
        break
      case '-I':
      case '--head':
        headFlag = true
        break
      default:
        break
    }
  }

  for (let i = 0; i < tokens.length; i += 1) {
    const token = tokens[i]
    if (['|', '&&', ';', '>', '>>'].includes(token)) break
    if (token === '--') {
      const next = tokens[i + 1]
      if (next) url = next
      break
    }
    if (!token.startsWith('-')) {
      if (!url) url = token
      continue
    }
    let flag = token
    let value: string | undefined
    if (token.startsWith('--')) {
      const eq = token.indexOf('=')
      if (eq > 0) {
        flag = token.slice(0, eq)
        value = token.slice(eq + 1)
      }
    } else if (token.length > 2 && VALUE_FLAGS.has(token.slice(0, 2))) {
      flag = token.slice(0, 2)
      value = token.slice(2)
    } else if (token.length > 2 && !VALUE_FLAGS.has(token) && !token.startsWith('--')) {
      // 合并短参数，如 -sSL / -kL
      for (const ch of token.slice(1)) handleFlag(`-${ch}`, undefined)
      continue
    }
    if (VALUE_FLAGS.has(flag) && value === undefined) {
      value = tokens[i + 1]
      if (value === undefined) {
        warnings.push(translate('cases.curl.warnFlagMissingValue', { flag }))
        continue
      }
      i += 1
    }
    handleFlag(flag, value)
  }

  if (!url) throw new Error(translate('cases.curl.errNoUrl'))
  url = normalizeVars(ensureScheme(url))

  let body = ''
  if (getFlag && dataArgs.length > 0) {
    url = appendQuery(url, dataArgs.join('&'))
  } else if (formFields.length > 0) {
    body = formFields.join('\n')
    if (!Object.keys(headers).some(key => key.toLowerCase() === 'content-type')) {
      headers['Content-Type'] = 'multipart/form-data'
    }
    warnings.push(translate('cases.curl.warnMultipartText'))
  } else if (dataArgs.length > 0) {
    body = dataArgs.join('&')
    const hasContentType = Object.keys(headers).some(key => key.toLowerCase() === 'content-type')
    if (!hasContentType) {
      if (jsonFlag || /^[\[{]/.test(body.trim())) headers['Content-Type'] = 'application/json'
      else headers['Content-Type'] = 'application/x-www-form-urlencoded'
    }
    if (jsonFlag) {
      if (!Object.keys(headers).some(key => key.toLowerCase() === 'accept')) {
        headers.Accept = 'application/json'
      }
    }
  }

  if (!method) {
    if (headFlag) method = 'HEAD'
    else if (!getFlag && (dataArgs.length > 0 || formFields.length > 0)) method = 'POST'
    else method = 'GET'
  }

  return {
    method,
    url,
    headers,
    body,
    name: suggestName(method, url),
    warnings,
  }
}

function shellQuote(value: string): string {
  if (value === '') return "''"
  if (/^[A-Za-z0-9_./:@%+=,-]+$/.test(value)) return value
  return `'${value.replace(/'/g, `'\\''`)}'`
}

/* ---------- HTTPie / xh 命令导入 ---------- */

const HTTPIE_COMMANDS = new Set(['http', 'https', 'xh', 'xhs'])
const HTTPIE_METHODS = new Set(['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'])
const HTTPIE_BOOL_FLAGS = new Set([
  '-v',
  '--verbose',
  '-h',
  '--headers',
  '-b',
  '--body',
  '-j',
  '--json',
  '-f',
  '--form',
  '--multipart',
  '--ignore-stdin',
  '--offline',
  '--check-status',
  '--follow',
  '-F',
  '--download',
  '-d',
  '--all',
  '--compress',
  '--sorted',
  '--unsorted',
  '--stream',
  '--debug',
])
const HTTPIE_VALUE_FLAGS = new Set([
  '-a',
  '--auth',
  '-A',
  '--auth-type',
  '--session',
  '--session-read-only',
  '-o',
  '--output',
  '--proxy',
  '--timeout',
  '--verify',
  '--cert',
  '--cert-key',
  '--max-redirects',
  '--print',
  '-p',
  '--style',
  '-s',
  '--pretty',
  '--boundary',
  '--raw',
  '--format-options',
  '--response-charset',
  '--response-mime',
  '--history-print',
  '-P',
  '--max-headers',
  '--max-body',
])

function encodeHttpiePart(value: string): string {
  return value
    .split(/(\{\{[^}]*\}\})/g)
    .map(part => (part.startsWith('{{') && part.endsWith('}}') ? part : encodeURIComponent(part)))
    .join('')
}

type HttpieItemKind = 'raw' | 'query' | 'data' | 'header'

function findHttpieSeparator(item: string): { kind: HttpieItemKind; index: number } | null {
  const candidates: Array<{ kind: HttpieItemKind; op: string; index: number }> = []
  const rawIndex = item.indexOf(':=')
  if (rawIndex > 0) candidates.push({ kind: 'raw', op: ':=', index: rawIndex })
  const queryIndex = item.indexOf('==')
  if (queryIndex > 0) candidates.push({ kind: 'query', op: '==', index: queryIndex })
  const dataIndex = item.indexOf('=')
  if (dataIndex > 0) candidates.push({ kind: 'data', op: '=', index: dataIndex })
  const headerIndex = item.indexOf(':')
  if (headerIndex > 0) candidates.push({ kind: 'header', op: ':', index: headerIndex })
  if (candidates.length === 0) return null
  candidates.sort((a, b) => a.index - b.index || b.op.length - a.op.length)
  return { kind: candidates[0].kind, index: candidates[0].index }
}

/**
 * 解析 HTTPie / xh 命令：http [METHOD] URL [key==value] [key:=json] [key=value] [Header:Value]
 *
 * 参考 HTTPie CLI 语法并映射到 go-stress 的请求节点；文件上传等暂不支持项给出 warnings。
 */
export function parseHttpieCommand(input: string): ParsedCurl {
  const raw = input.trim()
  if (!raw) throw new Error(translate('cases.curl.errHttpieEmpty'))
  const allTokens = tokenizeCurl(raw)
  const commandIndex = allTokens.findIndex(token => HTTPIE_COMMANDS.has(token.toLowerCase()))
  if (commandIndex < 0) throw new Error(translate('cases.curl.errNoHttpieCommand'))
  const command = allTokens[commandIndex].toLowerCase()
  const defaultScheme = command === 'https' || command === 'xhs' ? 'https' : 'http'
  const tokens = allTokens.slice(commandIndex + 1)

  let method = ''
  let url = ''
  let auth = ''
  let authType = 'basic'
  let rawBody: string | undefined
  let formMode = false
  let flagEnded = false
  const headers: Record<string, string> = {}
  const warnings: string[] = []
  const queryParts: string[] = []
  const dataItems: Array<{ key: string; value: unknown }> = []

  const parseItem = (item: string) => {
    const separator = findHttpieSeparator(item)
    if (!separator) {
      if (item.includes('@')) {
        warnings.push(translate('cases.curl.warnHttpieFileField', { item }))
        return
      }
      warnings.push(translate('cases.curl.warnHttpieUnknown', { item }))
      return
    }
    const key = item.slice(0, separator.index).trim()
    const value = item.slice(separator.index + (separator.kind === 'raw' || separator.kind === 'query' ? 2 : 1))
    if (!key) return
    if (separator.kind === 'header') {
      headers[key] = normalizeVars(value.trim())
      return
    }
    if (separator.kind === 'query') {
      queryParts.push(`${encodeHttpiePart(normalizeVars(key))}=${encodeHttpiePart(normalizeVars(value))}`)
      return
    }
    if (separator.kind === 'raw') {
      if (value.startsWith('@')) {
        warnings.push(translate('cases.curl.warnHttpieFileField', { item }))
        return
      }
      let parsedValue: unknown = normalizeVars(value)
      try {
        parsedValue = JSON.parse(value) as unknown
      } catch {
        // 非法 JSON 按字符串保留，避免直接丢弃用户输入
      }
      if (formMode) warnings.push(translate('cases.curl.warnHttpieRawInForm', { item }))
      dataItems.push({ key: normalizeVars(key), value: parsedValue })
      return
    }
    if (value.startsWith('@')) {
      warnings.push(translate('cases.curl.warnHttpieFileField', { item }))
      return
    }
    dataItems.push({ key: normalizeVars(key), value: normalizeVars(value) })
  }

  for (let i = 0; i < tokens.length; i += 1) {
    const token = tokens[i]
    if (['|', '&&', ';', '>', '>>'].includes(token)) break
    if (!flagEnded && token === '--') {
      flagEnded = true
      continue
    }
    if (!flagEnded && token.startsWith('-') && token !== '-') {
      let flag = token
      let value: string | undefined
      if (token.startsWith('--')) {
        const eq = token.indexOf('=')
        if (eq > 0) {
          flag = token.slice(0, eq)
          value = token.slice(eq + 1)
        }
      } else if (token.length > 2 && HTTPIE_VALUE_FLAGS.has(token.slice(0, 2))) {
        flag = token.slice(0, 2)
        value = token.slice(2)
      }
      if (HTTPIE_BOOL_FLAGS.has(flag)) {
        if (flag === '-f' || flag === '--form') formMode = true
        if (flag === '--multipart') {
          formMode = true
          warnings.push(translate('cases.curl.warnHttpieMultipart'))
        }
        continue
      }
      if (HTTPIE_VALUE_FLAGS.has(flag)) {
        if (value === undefined) {
          value = tokens[i + 1]
          if (value === undefined) {
            warnings.push(translate('cases.curl.warnFlagMissingValue', { flag }))
            continue
          }
          i += 1
        }
        if (flag === '-a' || flag === '--auth') auth = value
        else if (flag === '-A' || flag === '--auth-type') authType = value.toLowerCase()
        else if (flag === '--raw') rawBody = value
        else if (flag === '--verify') warnings.push(translate('cases.curl.warnHttpieVerify', { flag, value }))
        else if (flag === '-o' || flag === '--output') warnings.push(translate('cases.curl.warnHttpieOutput', { value }))
        continue
      }
      // 合并布尔短参数，如 -vj / -bh
      if (!token.startsWith('--') && token.length > 2) {
        const chars = token.slice(1).split('')
        if (chars.every(ch => HTTPIE_BOOL_FLAGS.has(`-${ch}`))) {
          for (const ch of chars) {
            if (ch === 'f') formMode = true
            if (ch === 'd') continue
          }
          continue
        }
      }
      warnings.push(translate('cases.curl.warnHttpieIgnoreToken', { token }))
      continue
    }
    if (!url) {
      if (!method && HTTPIE_METHODS.has(token.toUpperCase())) {
        method = token.toUpperCase()
        continue
      }
      url = token
      continue
    }
    parseItem(token)
  }

  if (!url) throw new Error(translate('cases.curl.noUrl'))
  let finalUrl = url.trim()
  if (!finalUrl.startsWith('{{') && !finalUrl.startsWith('/')) {
    if (finalUrl.startsWith(':')) finalUrl = `http://localhost${finalUrl}`
    else if (!/^[a-zA-Z][\w+.-]*:\/\//.test(finalUrl)) finalUrl = `${defaultScheme}://${finalUrl}`
  }
  finalUrl = normalizeVars(finalUrl)
  if (queryParts.length > 0) finalUrl = appendQuery(finalUrl, queryParts.join('&'))

  if (auth) {
    const normalizedAuth = normalizeVars(auth)
    if (authType === 'bearer' || authType === 'bearer-token') {
      headers.Authorization = `Bearer ${normalizedAuth}`
    } else {
      headers.Authorization = `Basic ${base64(normalizedAuth)}`
    }
  }

  let body = ''
  const hasHeader = (name: string) =>
    Object.keys(headers).some(key => key.toLowerCase() === name.toLowerCase())
  if (formMode) {
    body = dataItems
      .map(item => {
        const value = typeof item.value === 'string' ? item.value : JSON.stringify(item.value)
        return `${encodeHttpiePart(item.key)}=${encodeHttpiePart(value)}`
      })
      .join('&')
    if (body && !hasHeader('content-type')) headers['Content-Type'] = 'application/x-www-form-urlencoded'
  } else if (dataItems.length > 0) {
    const payload: Record<string, unknown> = {}
    for (const item of dataItems) payload[item.key] = item.value
    body = JSON.stringify(payload)
    if (!hasHeader('content-type')) headers['Content-Type'] = 'application/json'
    if (!hasHeader('accept')) headers.Accept = 'application/json'
  } else if (rawBody !== undefined) {
    body = normalizeVars(rawBody)
    if (!hasHeader('content-type')) {
      headers['Content-Type'] = /^[\[{]/.test(body.trim()) ? 'application/json' : 'text/plain'
    }
  }

  if (!method) method = dataItems.length > 0 || rawBody !== undefined ? 'POST' : 'GET'

  return {
    method,
    url: finalUrl,
    headers,
    body,
    name: suggestName(method, finalUrl),
    warnings,
  }
}

export type RequestCommandFormat = 'curl' | 'httpie'

export function detectRequestCommand(input: string): RequestCommandFormat | null {
  const tokens = tokenizeCurl(input)
  if (tokens.length === 0) return null
  const lower = tokens.map(token => token.toLowerCase())
  if (lower.includes('curl')) return 'curl'
  if (lower.some(token => HTTPIE_COMMANDS.has(token))) return 'httpie'
  return null
}

/** 自动识别 cURL / HTTPie 命令并解析为统一请求结构 */
export function parseRequestCommand(input: string): ParsedCurl {
  return detectRequestCommand(input) === 'httpie' ? parseHttpieCommand(input) : parseCurlCommand(input)
}

/** 把流程里的 HTTP 请求节点导出成 cURL 命令，方便贴到终端或其它工具 */
export function buildCurlCommand(http: V1FlowRequestConfig): string {
  let url = (http.url ?? '').trim()
  if (!url) {
    const host = (http.host ?? '').trim()
    const path = (http.path ?? '').trim()
    url = host && path ? `${host.replace(/\/$/, '')}/${path.replace(/^\//, '')}` : host || path || ''
  }
  const method = (http.method || 'GET').toUpperCase()
  const parts = [`curl -X ${method} ${shellQuote(url || '/')}`]
  for (const [key, value] of Object.entries(http.headers ?? {})) {
    if (!key.trim()) continue
    parts.push(`-H ${shellQuote(`${key}: ${value}`)}`)
  }
  if (http.body) {
    parts.push(`--data-raw ${shellQuote(http.body)}`)
  }
  return parts.join(' \\\n  ')
}
