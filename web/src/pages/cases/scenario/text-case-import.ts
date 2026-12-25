/**
 * 文本用例互转：.http（REST Client / httpYac）、.hurl（Hurl）与 Bruno OpenCollection YAML
 *
 * 解析逻辑按 go-stress Flow IR 做了精简：请求头、请求体、断言与提取器直接映射到
 * V1FlowRequestConfig 的 verify / extractors；多请求之间按顺序或 @ref 生成依赖边。
 *
 * [EN] Text case import/export helpers for .http, .hurl and Bruno OpenCollection YAML.
 */
import yaml from 'js-yaml'
import type {
  V1Flow,
  V1FlowExtractorConfig,
  V1FlowNode,
  V1FlowRequestConfig,
  V1FlowVerifyConfig,
} from '@/lib/api/business'
import { ensureScheme, normalizeVars, suggestName } from './curl-import'
import { NODE_TYPE } from './node-catalog'
import { encodeBase64Utf8 } from '@/lib/base64'
import { translate } from '@/lib/i18n'

export type TextCaseFormat = 'http' | 'hurl' | 'bruno' | 'bru' | 'insomnia' | 'har'

export interface ParsedTextVariable {
  name: string
  value: string
}

export interface ParsedTextRequest {
  name: string
  method: string
  url: string
  headers: Record<string, string>
  body: string
  verify: V1FlowVerifyConfig[]
  extractors: V1FlowExtractorConfig[]
  /** 依赖的请求名（.http 的 @ref / @forceRef） */
  refs: string[]
  warnings: string[]
  /** .http 的 @name，用于被后续请求引用 */
  refName?: string
  /** Bruno OpenCollection 的 info.seq，解析后用于排序 */
  seq?: number
}

export interface ParsedTextImport {
  format: TextCaseFormat
  requests: ParsedTextRequest[]
  variables: ParsedTextVariable[]
  warnings: string[]
}

export const TEXT_CASE_FORMATS: Array<{
  value: TextCaseFormat
  label: string
  ext: string
  mime: string
  hint: string
  sample: string
  /** 是否支持从流程导出（.bru 一个文件对应一个请求，仅做导入） */
  exportable?: boolean
  /** 是否支持在文本用例导入弹窗中使用（HAR 走专用导入抽屉） */
  importable?: boolean
}> = [
  {
    value: 'http',
    label: '.http',
    ext: '.http',
    mime: 'text/plain;charset=utf-8',
    get hint() {
      return translate('cases.textCase.format.http.hint')
    },
    get sample() {
      const login = translate('cases.textCase.sample.login')
      const query = translate('cases.textCase.sample.query')
      return `@baseUrl = https://httpbin.org
@token = demo-token

### ${login}
# @name login
POST {{baseUrl}}/post
Content-Type: application/json
Authorization: Bearer {{token}}

{"name":"demo","active":true}

?? status == 200
?? jsonpath "$.json.name" == "demo"

### ${query}
# @ref login
GET {{baseUrl}}/get?id=42
?? status == 200`
    },
  },
  {
    value: 'hurl',
    label: '.hurl',
    ext: '.hurl',
    mime: 'text/plain;charset=utf-8',
    get hint() {
      return translate('cases.textCase.format.hurl.hint')
    },
    get sample() {
      const login = translate('cases.textCase.sample.login')
      const query = translate('cases.textCase.sample.query')
      return `# ${login}
POST https://httpbin.org/post
Content-Type: application/json

{"name":"demo","active":true}
HTTP 200
[Captures]
name: jsonpath "$.json.name"
[Asserts]
jsonpath "$.json.name" == "demo"
duration < 5000

# ${query}
GET https://httpbin.org/get?id=42
HTTP 200
[Asserts]
jsonpath "$.args.id" == "42"`
    },
  },
  {
    value: 'bruno',
    label: 'Bruno YAML',
    ext: '.yml',
    mime: 'text/yaml;charset=utf-8',
    get hint() {
      return translate('cases.textCase.format.bruno.hint')
    },
    get sample() {
      const login = translate('cases.textCase.sample.login')
      return `info:
  name: ${login}
  type: http
  seq: 1
http:
  method: POST
  url: https://httpbin.org/post
  headers:
    - name: Content-Type
      value: application/json
  body:
    type: json
    data: |-
      {"name":"demo","active":true}
runtime:
  assertions:
    - expression: res.status
      operator: eq
      value: "200"
    - expression: res.body.json.name
      operator: eq
      value: demo`
    },
  },
  {
    value: 'bru',
    label: 'Bruno .bru',
    ext: '.bru',
    mime: 'text/plain;charset=utf-8',
    get hint() {
      return translate('cases.textCase.format.bru.hint')
    },
    exportable: false,
    get sample() {
      const login = translate('cases.textCase.sample.login')
      return `meta {
  name: ${login}
  type: http
  seq: 1
}

vars:pre-request {
  baseUrl: https://httpbin.org
  token: demo-token
}

post {
  url: {{baseUrl}}/post
  body: json
  auth: bearer
}

headers {
  Content-Type: application/json
}

body:json {
  {
    "name": "demo"
  }
}

auth:bearer {
  token: {{token}}
}

assert {
  res.status: eq 200
  res.body.json.name: eq "demo"
}`
    },
  },
  {
    value: 'insomnia',
    label: 'Insomnia JSON',
    ext: '.json',
    mime: 'application/json;charset=utf-8',
    get hint() {
      return translate('cases.textCase.format.insomnia.hint')
    },
    get sample() {
      const login = translate('cases.textCase.sample.login')
      return `{
  "_type": "export",
  "__export_format": 4,
  "resources": [
    { "_id": "wrk_demo", "_type": "workspace", "name": "Demo" },
    { "_id": "env_demo", "_type": "environment", "parentId": "wrk_demo", "data": { "baseUrl": "https://httpbin.org", "token": "demo-token" } },
    {
      "_id": "req_1",
      "_type": "request",
      "parentId": "wrk_demo",
      "name": "${login}",
      "method": "POST",
      "url": "{{ baseUrl }}/post",
      "headers": [{ "name": "Content-Type", "value": "application/json" }],
      "body": { "mimeType": "application/json", "text": "{\\"name\\":\\"demo\\"}" },
      "metaSortKey": 1
    }
  ]
}`
    },
  },
  {
    value: 'har',
    label: 'HAR',
    ext: '.har',
    mime: 'application/json;charset=utf-8',
    get hint() {
      return translate('cases.textCase.format.har.hint')
    },
    importable: false,
    sample: '',
  },
]

/* ---------- 通用小工具 ---------- */

function normalizeUrl(url: string): string {
  return normalizeVars(ensureScheme(url.trim()))
}

function unquote(text: string): string {
  const value = text.trim()
  if (value.length >= 2) {
    const first = value[0]
    const last = value[value.length - 1]
    if (first === '"' && last === '"') {
      try {
        return JSON.parse(value) as string
      } catch {
        return value.slice(1, -1).replace(/\\"/g, '"').replace(/\\\\/g, '\\')
      }
    }
    if (first === "'" && last === "'") {
      return value.slice(1, -1).replace(/\\'/g, "'").replace(/\\\\/g, '\\')
    }
  }
  return value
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

function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

function hasHeader(headers: Record<string, string>, name: string): boolean {
  return Object.keys(headers).some(key => key.toLowerCase() === name.toLowerCase())
}

function findHeader(
  headers: Record<string, string>,
  name: string,
): { name: string; value: string } | null {
  const target = name.toLowerCase()
  for (const [key, value] of Object.entries(headers)) {
    if (key.toLowerCase() === target) return { name: key, value }
  }
  return null
}

function parseHeaderLine(line: string): { name: string; value: string } | null {
  const match = /^([A-Za-z0-9!#$%&'*+.^_`|~-]+)\s*:\s?(.*)$/.exec(line.trim())
  if (!match) return null
  return { name: match[1], value: match[2].trim() }
}

function parseKeyValue(line: string): { key: string; value: string } | null {
  const trimmed = line.trim()
  if (!trimmed || trimmed.startsWith('#')) return null
  const index = trimmed.indexOf(':')
  if (index <= 0) return null
  return { key: trimmed.slice(0, index).trim(), value: trimmed.slice(index + 1).trim() }
}

/** 去掉块内公共缩进（.bru 的 body 块整体缩进两格） */
function dedentLines(lines: string[]): string {
  const copy = [...lines]
  while (copy.length > 0 && !copy[0].trim()) copy.shift()
  while (copy.length > 0 && !copy[copy.length - 1].trim()) copy.pop()
  let minIndent = Number.POSITIVE_INFINITY
  for (const line of copy) {
    if (!line.trim()) continue
    const indent = /^[ \t]*/.exec(line)?.[0].length ?? 0
    if (indent < minIndent) minIndent = indent
  }
  if (!Number.isFinite(minIndent) || minIndent === 0) return copy.join('\n')
  return copy.map(line => (line.trim() ? line.slice(minIndent) : '')).join('\n')
}

function trimBody(lines: string[]): string {
  const copy = [...lines]
  while (copy.length > 0 && copy[copy.length - 1].trim() === '') copy.pop()
  while (copy.length > 0 && copy[0].trim() === '') copy.shift()
  return copy.join('\n')
}

/* ---------- 断言 / 谓词解析（.http 与 .hurl 共用） ---------- */

function predicateOperator(raw: string): string | undefined {
  const value = raw.trim().toLowerCase()
  switch (value) {
    case '==':
    case '=':
    case 'eq':
      return 'eq'
    case '!=':
    case 'ne':
    case 'neq':
      return 'ne'
    case '>':
    case 'gt':
      return 'gt'
    case '>=':
    case 'gte':
      return 'gte'
    case '<':
    case 'lt':
      return 'lt'
    case '<=':
    case 'lte':
      return 'lte'
    case 'contains':
      return 'contains'
    case 'startswith':
    case 'starts_with':
      return 'has_prefix'
    case 'endswith':
    case 'ends_with':
      return 'has_suffix'
    case 'matches':
    case 'regex':
      return 'regex'
    default:
      return undefined
  }
}

function parsePredicateValue(raw: string): unknown {
  const value = raw.trim()
  if (!value) return ''
  if (value.startsWith('/')) {
    const last = value.lastIndexOf('/')
    if (last > 0) {
      const pattern = value.slice(1, last)
      const flags = value.slice(last + 1)
      return flags.includes('i') ? `(?i)${pattern}` : pattern
    }
  }
  if (value.startsWith('"') || value.startsWith("'")) return unquote(value)
  if (value === 'true') return true
  if (value === 'false') return false
  if (value === 'null') return null
  if (/^-?\d+(?:\.\d+)?$/.test(value)) return Number(value)
  if ((value.startsWith('{') && value.endsWith('}')) || (value.startsWith('[') && value.endsWith(']'))) {
    try {
      return JSON.parse(value) as unknown
    } catch {
      return value
    }
  }
  return value
}

interface PredicateParse {
  rule?: V1FlowVerifyConfig
  warning?: string
}

function withDescription(rule: V1FlowVerifyConfig, raw: string): PredicateParse {
  return { rule: { ...rule, description: rule.description || raw.trim() } }
}

/** 解析 jsonpath / header 后面的比较谓词：== / exists / matches / contains 等 */
function parseQueryPredicate(rest: string): { rule?: V1FlowVerifyConfig; warning?: string } {
  const trimmed = rest.trim()
  if (!trimmed) return { warning: translate('cases.textCase.warn.assertMissingCondition') }
  if (/^count\b/i.test(trimmed)) {
    return { warning: translate('cases.textCase.warn.countUnsupported', { value: trimmed }) }
  }
  const symbol = /^(not\s+)?(==|!=|>=|<=|>|<)\s*(.*)$/i.exec(trimmed)
  const word = symbol ? null : /^(not\s+)?([A-Za-z][A-Za-z0-9]*)(?:\s+(.*))?$/.exec(trimmed)
  const negate = Boolean(symbol?.[1] ?? word?.[1])
  const opRaw = (symbol?.[2] ?? word?.[2] ?? '').trim()
  const valueRaw = (symbol?.[3] ?? word?.[3] ?? '').trim()
  const lower = opRaw.toLowerCase()
  if (lower === 'exists') {
    if (negate) return { warning: translate('cases.textCase.warn.notExists', { value: trimmed }) }
    return { rule: { type: '', operator: '', description: trimmed } }
  }
  if (lower === 'isnull') {
    if (negate) return { warning: translate('cases.textCase.warn.notIsNull', { value: trimmed }) }
    return { rule: { type: '', operator: 'eq', expect: null, description: trimmed } }
  }
  if (lower.startsWith('is')) {
    return { warning: translate('cases.textCase.warn.typeCheck', { value: trimmed }) }
  }
  let operator = predicateOperator(opRaw)
  if (!operator) return { warning: translate('cases.textCase.warn.unsupportedOperator', { op: opRaw, value: trimmed }) }
  if (negate) {
    if (operator === 'contains') operator = 'not_contains'
    else return { warning: translate('cases.textCase.warn.negation', { value: trimmed }) }
  }
  if (!valueRaw && operator !== 'eq') {
    return { warning: translate('cases.textCase.warn.assertMissingValue', { value: trimmed }) }
  }
  return {
    rule: { type: '', operator, expect: parsePredicateValue(valueRaw), description: trimmed },
  }
}

/** 解析单行断言：status == 200 / jsonpath "$.x" == 1 / body contains "ok" 等 */
function parsePredicateAssert(rawInput: string): PredicateParse {
  const raw = rawInput.trim()
  if (!raw) return {}
  if (raw.startsWith('#')) return {}

  const statusMatch = /^status\s*(==|!=|>=|<=|>|<)\s*(\d{3})\s*$/i.exec(raw)
  if (statusMatch) {
    const operator = predicateOperator(statusMatch[1])
    if (!operator) return { warning: translate('cases.textCase.warn.statusOperator', { value: raw }) }
    return withDescription({ type: 'STATUS_CODE', operator, expect: Number(statusMatch[2]) }, raw)
  }

  const durationMatch = /^(?:duration|responseTime|time)\s*(==|!=|>=|<=|>|<)\s*(\d+(?:\.\d+)?)\s*$/i.exec(raw)
  if (durationMatch) {
    const operator = predicateOperator(durationMatch[1])
    if (!operator) return { warning: translate('cases.textCase.warn.durationOperator', { value: raw }) }
    return withDescription({ type: 'RESPONSE_TIME', operator, expect: Number(durationMatch[2]) }, raw)
  }

  const bytesMatch = /^(?:bytes|size)\s*(==|!=|>=|<=|>|<)\s*(\d+)\s*$/i.exec(raw)
  if (bytesMatch) {
    const operator = predicateOperator(bytesMatch[1])
    if (!operator) return { warning: translate('cases.textCase.warn.sizeOperator', { value: raw }) }
    return withDescription({ type: 'RESPONSE_SIZE', operator, expect: Number(bytesMatch[2]) }, raw)
  }

  const headerMatch = /^header\s+("[^"]*"|'[^']*'|\S+)\s+(.+)$/i.exec(raw)
  if (headerMatch) {
    const name = unquote(headerMatch[1])
    const parsed = parseQueryPredicate(headerMatch[2])
    if (parsed.warning) return parsed
    if (!parsed.rule) return {}
    const exists = !parsed.rule.operator && parsed.rule.expect === undefined
    return withDescription(
      {
        ...parsed.rule,
        type: 'HEADER',
        jsonpath: name,
        ...(exists ? { operator: 'not_empty', expect: '' } : {}),
      },
      raw,
    )
  }

  const jsonpathMatch = /^jsonpath\s+("[^"]*"|'[^']*'|\S+)\s+(.+)$/i.exec(raw)
  if (jsonpathMatch) {
    const path = unquote(jsonpathMatch[1])
    const parsed = parseQueryPredicate(jsonpathMatch[2])
    if (parsed.warning) return parsed
    if (!parsed.rule) return {}
    return withDescription({ ...parsed.rule, type: 'JSONPATH', jsonpath: path }, raw)
  }

  const bodyMatch = /^body\s+(.+)$/i.exec(raw)
  if (bodyMatch) {
    const rest = bodyMatch[1].trim()
    const parsed = parseQueryPredicate(rest)
    if (parsed.warning) return parsed
    if (!parsed.rule) return {}
    const operator = parsed.rule.operator
    const expect = String(parsed.rule.expect ?? '')
    if (operator === 'contains') return withDescription({ type: 'CONTAINS', expect }, raw)
    if (operator === 'regex') return withDescription({ type: 'REGEX', expect }, raw)
    if (operator === 'has_prefix') return withDescription({ type: 'PREFIX', expect }, raw)
    if (operator === 'has_suffix') return withDescription({ type: 'SUFFIX', expect }, raw)
    return { warning: translate('cases.textCase.warn.bodyUnsupported', { rest }) }
  }

  const regexMatch = /^regex\s+("[^"]*"|'[^']*'|\/(?:[^/\\]|\\.)*\/[a-z]*)\s*(.*)$/i.exec(raw)
  if (regexMatch) {
    let pattern = unquote(regexMatch[1])
    if (pattern.startsWith('/')) {
      const last = pattern.lastIndexOf('/')
      if (last > 0) pattern = pattern.slice(1, last)
    }
    if (!pattern) return { warning: translate('cases.textCase.warn.regexUnparsable', { value: raw }) }
    const rest = regexMatch[2].trim()
    if (rest) {
      return {
        ...withDescription({ type: 'REGEX', expect: pattern }, raw),
        warning: translate('cases.textCase.warn.regexQueryHint', { value: raw }),
      }
    }
    return withDescription({ type: 'REGEX', expect: pattern }, raw)
  }

  if (/^(version|url|cookie|xpath|sha256|md5|redirects|ip|variable|certificate)\b/i.test(raw)) {
    return { warning: translate('cases.textCase.warn.assertUnsupported', { value: raw }) }
  }
  return { warning: translate('cases.textCase.warn.assertUnrecognized', { value: raw }) }
}

/* ---------- .http（REST Client / httpYac） ---------- */

const HTTP_METHOD_RE = /^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|TRACE|CONNECT)\s+(.+)$/i

interface HttpMutableRequest {
  title: string
  refName: string
  method: string
  url: string
  headers: Record<string, string>
  bodyLines: string[]
  verify: V1FlowVerifyConfig[]
  refs: string[]
  warnings: string[]
}

function parseHttpRequestLine(line: string): { method: string; url: string } | null {
  const match = HTTP_METHOD_RE.exec(line.trim())
  if (!match) return null
  const url = match[2].replace(/\s+HTTP\/[\d.]+\s*$/i, '').trim()
  if (!url) return null
  return { method: match[1].toUpperCase(), url }
}

function parseHttpDirective(
  line: string,
): { kind: 'name'; value: string } | { kind: 'ref'; values: string[] } | { kind: 'warn'; message: string } | null {
  const match = /^#\s*@(\w+)\s*(.*)$/.exec(line.trim())
  if (!match) return null
  const key = match[1].toLowerCase()
  const value = match[2].trim()
  if (key === 'name') return { kind: 'name', value: unquote(value) }
  if (key === 'ref' || key === 'forceref') {
    return { kind: 'ref', values: value.split(/\s+/).map(item => unquote(item)).filter(Boolean) }
  }
  if (['no-cookie-jar', 'no-redirect', 'timeout', 'note', 'prompt'].includes(key)) return null
  return { kind: 'warn', message: translate('cases.textCase.warn.httpUnsupportedDirective', { name: match[1] }) }
}

export function parseHttpFile(input: string): ParsedTextImport {
  const text = input.replace(/\r\n?/g, '\n')
  const lines = text.split('\n')
  const requests: ParsedTextRequest[] = []
  const variables: ParsedTextVariable[] = []
  const warnings: string[] = []

  let current: HttpMutableRequest | null = null
  let state: 'idle' | 'headers' | 'body' = 'idle'
  let blockTitle = ''
  let pendingName = ''
  let pendingRefs: string[] = []
  let pendingWarnings: string[] = []

  const resetPending = () => {
    pendingName = ''
    pendingRefs = []
    pendingWarnings = []
  }

  const finalize = () => {
    if (!current) return
    const body = trimBody(current.bodyLines)
    const name = current.title || current.refName || suggestName(current.method, current.url)
    requests.push({
      name,
      method: current.method,
      url: current.url,
      headers: current.headers,
      body,
      verify: current.verify,
      extractors: [],
      refs: current.refs,
      warnings: current.warnings,
      refName: current.refName || undefined,
    })
    current = null
    state = 'idle'
  }

  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i]
    const trimmed = line.trim()

    if (/^###/.test(trimmed)) {
      finalize()
      blockTitle = trimmed.replace(/^#+\s*/, '').trim()
      resetPending()
      continue
    }

    if (trimmed.startsWith('#')) {
      const directive = parseHttpDirective(trimmed)
      if (directive) {
        if (directive.kind === 'name') pendingName = directive.value
        else if (directive.kind === 'ref') pendingRefs = [...pendingRefs, ...directive.values]
        else pendingWarnings.push(directive.message)
      } else if (state === 'body' && current) {
        current.bodyLines.push(line)
      }
      continue
    }

    if (!current) {
      if (!trimmed) continue
      const varMatch = /^@([A-Za-z_][\w.-]*)\s*:?=\s*(.*)$/.exec(trimmed)
      if (varMatch) {
        variables.push({ name: varMatch[1], value: normalizeVars(varMatch[2].trim()) })
        continue
      }
      const requestLine = parseHttpRequestLine(trimmed)
      if (requestLine) {
        current = {
          title: blockTitle,
          refName: pendingName,
          method: requestLine.method,
          url: normalizeUrl(requestLine.url),
          headers: {},
          bodyLines: [],
          verify: [],
          refs: [...pendingRefs],
          warnings: [...pendingWarnings],
        }
        resetPending()
        state = 'headers'
        continue
      }
      warnings.push(
        translate('cases.textCase.warn.httpLineUnrecognized', { line: i + 1, value: trimmed.slice(0, 60) }),
      )
      continue
    }

    if (trimmed.startsWith('??')) {
      const parsed = parsePredicateAssert(trimmed.replace(/^\?\?\s*/, ''))
      if (parsed.rule) current.verify.push(parsed.rule)
      if (parsed.warning) current.warnings.push(parsed.warning)
      continue
    }

    if (state === 'headers') {
      if (!trimmed) {
        state = 'body'
        continue
      }
      const header = parseHeaderLine(line)
      if (header) {
        current.headers[header.name] = normalizeVars(header.value)
        continue
      }
      state = 'body'
    }

    current.bodyLines.push(line)
  }
  finalize()

  if (requests.length === 0 && warnings.length === 0) {
    warnings.push(translate('cases.textCase.warn.httpNoRequest'))
  }
  return { format: 'http', requests, variables, warnings }
}

/* ---------- .hurl（Hurl） ---------- */

const HURL_METHOD_RE = /^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|TRACE|CONNECT|QUERY)\s+(.+)$/
const HURL_SECTION_RE = /^\[([A-Za-z][A-Za-z0-9]*)\]\s*$/
const HURL_RESPONSE_RE = /^HTTP(?:\/[\d.]+)?\s+(\d{3}|\*)\s*$/

function ensureCaptureGroup(pattern: string): string {
  return pattern.includes('(') ? pattern : `(${pattern})`
}

function parseHurlCapture(line: string): { extractor?: V1FlowExtractorConfig; warning?: string } {
  const trimmed = line.trim()
  if (!trimmed || trimmed.startsWith('#')) return {}
  const colon = trimmed.indexOf(':')
  if (colon <= 0) return { warning: translate('cases.textCase.warn.hurlCaptureUnparsable', { value: trimmed }) }
  const name = trimmed.slice(0, colon).trim()
  const query = trimmed.slice(colon + 1).trim()
  if (!name || !query) {
    return { warning: translate('cases.textCase.warn.hurlCaptureUnparsable', { value: trimmed }) }
  }

  const jsonpathMatch = /^jsonpath\s+("[^"]*"|'[^']*'|\S+)(?:\s+.*)?$/.exec(query)
  if (jsonpathMatch) {
    return {
      extractor: {
        name,
        source: 'response',
        type: 'jsonpath',
        jsonpath: unquote(jsonpathMatch[1]),
      },
    }
  }
  const headerMatch = /^header\s+("[^"]*"|'[^']*'|\S+)(?:\s+.*)?$/.exec(query)
  if (headerMatch) {
    return {
      extractor: { name, source: 'response', type: 'header', header: unquote(headerMatch[1]) },
    }
  }
  const regexMatch = /^regex\s+("[^"]*"|'[^']*'|\/(?:[^/\\]|\\.)*\/[a-z]*)(?:\s+.*)?$/.exec(query)
  if (regexMatch) {
    let pattern = unquote(regexMatch[1])
    if (pattern.startsWith('/')) {
      const last = pattern.lastIndexOf('/')
      if (last > 0) pattern = pattern.slice(1, last)
    }
    return {
      extractor: {
        name,
        source: 'response',
        type: 'regex',
        regex: ensureCaptureGroup(pattern),
        match_number: 0,
      },
    }
  }
  if (/^body(?:\s|$)/.test(query)) {
    return {
      extractor: { name, source: 'response', type: 'regex', regex: '(?s)(.*)', match_number: 0 },
    }
  }
  const cookieMatch = /^cookie\s+("[^"]*"|'[^']*'|\S+)/.exec(query)
  if (cookieMatch) {
    return {
      extractor: { name, source: 'response', type: 'header', header: 'Set-Cookie' },
    }
  }
  return { warning: translate('cases.textCase.warn.hurlCaptureUnsupported', { value: trimmed }) }
}

export function parseHurlFile(input: string): ParsedTextImport {
  const text = input.replace(/\r\n?/g, '\n')
  const lines = text.split('\n')
  const requests: ParsedTextRequest[] = []
  const variables: ParsedTextVariable[] = []
  const warnings: string[] = []

  const nextNonBlank = (from: number): number => {
    let j = from
    while (j < lines.length && !lines[j].trim()) j += 1
    return j
  }

  /** 跳过空行与注释，找到下一条真正的内容行 */
  const nextMeaningful = (from: number): number => {
    let j = from
    while (j < lines.length) {
      const trimmed = lines[j].trim()
      if (!trimmed || trimmed.startsWith('#')) {
        j += 1
        continue
      }
      break
    }
    return j
  }

  let i = 0
  while (i < lines.length) {
    let title = ''
    while (i < lines.length) {
      const trimmed = lines[i].trim()
      if (!trimmed) {
        i += 1
        continue
      }
      if (trimmed.startsWith('#')) {
        const comment = trimmed.replace(/^#+\s?/, '').trim()
        if (comment) title = comment
        i += 1
        continue
      }
      break
    }
    if (i >= lines.length) break

    const requestLine = lines[i].trim()
    const reqMatch = HURL_METHOD_RE.exec(requestLine)
    if (!reqMatch) {
      warnings.push(
        translate('cases.textCase.warn.hurlNotRequest', { line: i + 1, value: requestLine.slice(0, 60) }),
      )
      i += 1
      continue
    }

    const request: ParsedTextRequest = {
      name: '',
      method: reqMatch[1].toUpperCase(),
      url: normalizeUrl(reqMatch[2].trim()),
      headers: {},
      body: '',
      verify: [],
      extractors: [],
      refs: [],
      warnings: [],
    }
    const refName = ''
    i += 1

    const bodyLines: string[] = []
    const queryParams: Array<[string, string]> = []
    const formParams: Array<[string, string]> = []
    const cookies: Array<[string, string]> = []
    let basicAuth: [string, string] | null = null
    let responseStatus: number | null = null
    let responseStatusSeen = false
    let phase: 'req-headers' | 'req-body' | 'resp-headers' | 'resp-body' = 'req-headers'
    let entryDone = false

    const applySection = (name: string, sectionLines: string[]) => {
      const lower = name.toLowerCase()
      if (lower === 'captures') {
        for (const line of sectionLines) {
          const parsed = parseHurlCapture(line)
          if (parsed.extractor) request.extractors.push(parsed.extractor)
          if (parsed.warning) request.warnings.push(parsed.warning)
        }
        return
      }
      if (lower === 'asserts') {
        for (const line of sectionLines) {
          const parsed = parsePredicateAssert(line)
          if (parsed.rule) request.verify.push(parsed.rule)
          if (parsed.warning) request.warnings.push(parsed.warning)
        }
        return
      }
      if (lower === 'query' || lower === 'querystringparams') {
        for (const line of sectionLines) {
          const kv = parseKeyValue(line)
          if (kv) queryParams.push([kv.key, normalizeVars(kv.value)])
        }
        return
      }
      if (lower === 'form' || lower === 'formparams') {
        for (const line of sectionLines) {
          const kv = parseKeyValue(line)
          if (kv) formParams.push([kv.key, normalizeVars(kv.value)])
        }
        return
      }
      if (lower === 'cookies') {
        for (const line of sectionLines) {
          const kv = parseKeyValue(line)
          if (kv) cookies.push([kv.key, normalizeVars(kv.value)])
        }
        return
      }
      if (lower === 'basicauth') {
        const pairs: Array<[string, string]> = []
        for (const line of sectionLines) {
          const kv = parseKeyValue(line)
          if (kv) pairs.push([kv.key, kv.value])
        }
        // Hurl 的 [BasicAuth] 只有一行 `用户名: 密码`
        if (pairs.length >= 1) {
          basicAuth = [normalizeVars(pairs[0][0]), normalizeVars(pairs[0][1])]
        }
        return
      }
      if (lower === 'options') {
        for (const line of sectionLines) {
          const kv = parseKeyValue(line)
          if (!kv) continue
          if (kv.key === 'user' && kv.value.includes(':')) {
            const parts = kv.value.split(':')
            basicAuth = [normalizeVars(parts[0] ?? ''), normalizeVars(parts.slice(1).join(':'))]
          } else if (kv.key === 'variable' && kv.value.includes('=')) {
            const index = kv.value.indexOf('=')
            variables.push({
              name: kv.value.slice(0, index).trim(),
              value: normalizeVars(kv.value.slice(index + 1).trim()),
            })
          }
        }
        return
      }
      if (lower === 'multipart' || lower === 'multipartformdata') {
        request.warnings.push(translate('cases.textCase.warn.hurlMultipart'))
        return
      }
      request.warnings.push(translate('cases.textCase.warn.hurlUnknownSection', { name }))
    }

    while (i < lines.length && !entryDone) {
      const raw = lines[i]
      const trimmed = raw.trim()

      if (HURL_SECTION_RE.test(trimmed)) {
        const sectionName = HURL_SECTION_RE.exec(trimmed)?.[1] ?? ''
        i += 1
        const sectionLines: string[] = []
        while (i < lines.length) {
          const t = lines[i].trim()
          if (!t) break
          if (HURL_SECTION_RE.test(t)) break
          if (HURL_RESPONSE_RE.test(t)) break
          if (HURL_METHOD_RE.test(t)) break
          sectionLines.push(lines[i])
          i += 1
        }
        applySection(sectionName, sectionLines)
        continue
      }

      if (!trimmed) {
        const firstNonBlank = nextNonBlank(i)
        const j = nextMeaningful(i)
        if (j >= lines.length) {
          i = lines.length
          entryDone = true
          break
        }
        const nextTrim = lines[j].trim()
        const nextIsResponse = HURL_RESPONSE_RE.test(nextTrim)
        const nextIsSection = HURL_SECTION_RE.test(nextTrim)
        const nextIsRequest = HURL_METHOD_RE.test(nextTrim)
        if (nextIsRequest) {
          // 空行 +（可选注释）+ 请求行：下一条 entry 开始
          i = firstNonBlank
          entryDone = true
          break
        }
        if (nextIsResponse) {
          phase = 'resp-headers'
          i = j
          continue
        }
        if (nextIsSection) {
          i = j
          continue
        }
        if (phase === 'req-headers') {
          phase = 'req-body'
          i = j
          continue
        }
        if (phase === 'req-body') {
          bodyLines.push('')
          i += 1
          continue
        }
        if (phase === 'resp-headers') phase = 'resp-body'
        i = firstNonBlank
        continue
      }

      if (trimmed.startsWith('#')) {
        // Hurl 注释允许出现在 entry 任意位置
        i += 1
        continue
      }

      const respMatch = HURL_RESPONSE_RE.exec(trimmed)
      if (respMatch && !responseStatusSeen) {
        responseStatusSeen = true
        if (respMatch[1] !== '*') responseStatus = Number(respMatch[1])
        phase = 'resp-headers'
        i += 1
        continue
      }

      if (phase === 'req-headers') {
        const header = parseHeaderLine(raw)
        if (header) {
          request.headers[header.name] = normalizeVars(header.value)
          i += 1
          continue
        }
        phase = 'req-body'
        continue
      }

      if (phase === 'req-body') {
        bodyLines.push(raw)
        i += 1
        continue
      }

      if (phase === 'resp-headers') {
        const header = parseHeaderLine(raw)
        if (header) {
          request.verify.push({
            type: 'HEADER',
            jsonpath: header.name,
            operator: 'eq',
            expect: header.value,
            description: translate('cases.textCase.warn.hurlHeaderExpect', {
              name: header.name,
              value: header.value,
            }),
          })
          i += 1
          continue
        }
        phase = 'resp-body'
        continue
      }

      // 响应体只用于对照，不导入为请求内容
      i += 1
    }

    request.body = trimBody(bodyLines)
    if (queryParams.length > 0) {
      const query = queryParams
        .map(([key, value]) => `${encodeURIComponent(key)}=${encodeURIComponent(value)}`)
        .join('&')
      request.url = appendQuery(request.url, query)
    }
    if (formParams.length > 0 && !request.body) {
      request.body = formParams
        .map(([key, value]) => `${encodeURIComponent(key)}=${encodeURIComponent(value)}`)
        .join('&')
      if (!hasHeader(request.headers, 'content-type')) {
        request.headers['Content-Type'] = 'application/x-www-form-urlencoded'
      }
    }
    if (cookies.length > 0) {
      const existing = findHeader(request.headers, 'cookie')
      const cookieText = cookies.map(([key, value]) => `${key}=${value}`).join('; ')
      request.headers[existing ? existing.name : 'Cookie'] = existing?.value
        ? `${existing.value}; ${cookieText}`
        : cookieText
    }
    if (basicAuth) {
      if (!hasHeader(request.headers, 'authorization')) {
        request.headers.Authorization = `Basic ${base64(`${basicAuth[0]}:${basicAuth[1]}`)}`
      }
    }
    if (responseStatus !== null) {
      const hasStatus = request.verify.some(rule => String(rule.type).toUpperCase() === 'STATUS_CODE')
      if (!hasStatus) {
        request.verify.unshift({
          type: 'STATUS_CODE',
          operator: 'eq',
          expect: responseStatus,
          description: translate('cases.textCase.warn.hurlStatusExpect', { status: responseStatus }),
        })
      }
    }
    request.name = title || refName || suggestName(request.method, request.url)
    requests.push(request)
  }

  return { format: 'hurl', requests, variables, warnings }
}

/* ---------- Bruno OpenCollection YAML ---------- */

function brunoOperator(raw: string): string | undefined {
  switch (raw.trim().toLowerCase()) {
    case 'eq':
    case '==':
    case '=':
      return 'eq'
    case 'neq':
    case 'ne':
    case '!=':
      return 'ne'
    case 'gt':
    case '>':
      return 'gt'
    case 'gte':
    case '>=':
      return 'gte'
    case 'lt':
    case '<':
      return 'lt'
    case 'lte':
    case '<=':
      return 'lte'
    case 'contains':
      return 'contains'
    case 'notcontains':
    case 'not_contains':
      return 'not_contains'
    case 'startswith':
    case 'starts_with':
      return 'has_prefix'
    case 'endswith':
    case 'ends_with':
      return 'has_suffix'
    case 'matches':
    case 'regex':
      return 'regex'
    case 'isdefined':
      return 'exists'
    default:
      return undefined
  }
}

function brunoBodyPathToJsonPath(rawPath: string): string {
  const path = rawPath.trim()
  if (!path || path === '$') return '$'
  if (path.startsWith('$')) return path
  if (/^[A-Za-z_$][\w$-]*(?:\.?[A-Za-z_$][\w$-]*|\[\d+\])*$/.test(path)) {
    return `$.${path}`
  }
  return `$['${path.replace(/'/g, "\\'")}']`
}

function parseBrunoExpect(raw: unknown, operator: string): unknown {
  if (typeof raw !== 'string') return raw
  const value = raw.trim()
  if (operator === 'gt' || operator === 'gte' || operator === 'lt' || operator === 'lte') {
    const num = Number(value)
    if (Number.isFinite(num)) return num
  }
  if (value === 'true') return true
  if (value === 'false') return false
  if (value === 'null') return null
  if ((value.startsWith('{') && value.endsWith('}')) || (value.startsWith('[') && value.endsWith(']'))) {
    try {
      return JSON.parse(value) as unknown
    } catch {
      return value
    }
  }
  return value
}

function parseBrunoAssertion(assertion: Record<string, unknown>): PredicateParse {
  const expression = String(assertion.expression ?? '').trim()
  const operatorRaw = String(assertion.operator ?? '').trim()
  const valueRaw = assertion.value
  if (!expression) return { warning: translate('cases.textCase.warn.brunoMissingExpr') }
  const operator = brunoOperator(operatorRaw)
  if (!operator) {
    return { warning: translate('cases.textCase.warn.brunoOperator', { op: operatorRaw, expr: expression }) }
  }
  const description = `${expression} ${operatorRaw}${valueRaw !== undefined ? ` ${String(valueRaw)}` : ''}`
  const exists = operator === 'exists'
  const value = exists ? undefined : parseBrunoExpect(valueRaw, operator)

  if (/^res\.status$/i.test(expression)) {
    if (exists) return { warning: translate('cases.textCase.warn.brunoStatusMissing', { desc: description }) }
    const expect = typeof value === 'number' ? value : Number(value)
    if (!Number.isFinite(expect)) {
      return { warning: translate('cases.textCase.warn.brunoStatusNotNumber', { desc: description }) }
    }
    return { rule: { type: 'STATUS_CODE', operator, expect, description } }
  }

  const bodyMatch = /^res\.body(?:\.(.+)|\[(.+)\])?$/i.exec(expression)
  if (bodyMatch) {
    const pathRaw = (bodyMatch[1] ?? bodyMatch[2] ?? '').replace(/^['"]|['"]$/g, '')
    const jsonpath = brunoBodyPathToJsonPath(pathRaw)
    if (exists) {
      return { rule: { type: 'JSONPATH', jsonpath, operator: '', description } }
    }
    return { rule: { type: 'JSONPATH', jsonpath, operator, expect: value, description } }
  }

  const headerMatch = /^res\.headers(?:\.([\w-]+)|\[['"]([^'"]+)['"]\])$/i.exec(expression)
  if (headerMatch) {
    const name = headerMatch[1] ?? headerMatch[2]
    if (exists) {
      return {
        rule: { type: 'HEADER', jsonpath: name, operator: 'not_empty', expect: '', description },
      }
    }
    return {
      rule: { type: 'HEADER', jsonpath: name, operator, expect: value ?? '', description },
    }
  }

  if (/^res\.(responseTime|time|duration)$/i.test(expression)) {
    if (exists) return { warning: translate('cases.textCase.warn.brunoTimeMissing', { desc: description }) }
    const expect = typeof value === 'number' ? value : Number(value)
    if (!Number.isFinite(expect)) {
      return { warning: translate('cases.textCase.warn.brunoTimeNotNumber', { desc: description }) }
    }
    return { rule: { type: 'RESPONSE_TIME', operator, expect, description } }
  }

  if (/^res\.(size|bytes|bodySize)$/i.test(expression)) {
    if (exists) return { warning: translate('cases.textCase.warn.brunoSizeMissing', { desc: description }) }
    const expect = typeof value === 'number' ? value : Number(value)
    if (!Number.isFinite(expect)) {
      return { warning: translate('cases.textCase.warn.brunoSizeNotNumber', { desc: description }) }
    }
    return { rule: { type: 'RESPONSE_SIZE', operator, expect, description } }
  }

  return { warning: translate('cases.textCase.warn.brunoExpression', { expr: expression }) }
}

export function parseOpenCollectionYaml(input: string): ParsedTextImport {
  const requests: ParsedTextRequest[] = []
  const variables: ParsedTextVariable[] = []
  const warnings: string[] = []
  let docs: unknown[] = []
  try {
    docs = yaml.loadAll(input) as unknown[]
  } catch (error) {
    throw new Error(
      translate('cases.textCase.warn.yamlParseFailed', {
        error: error instanceof Error ? error.message : translate('cases.textCase.warn.unknownError'),
      }),
    )
  }

  const pushDoc = (doc: unknown, index: number) => {
    if (!doc) return
    if (Array.isArray(doc)) {
      doc.forEach((item, itemIndex) => pushDoc(item, itemIndex + 1))
      return
    }
    if (typeof doc !== 'object') return
    const record = doc as Record<string, unknown>
    const info = (record.info ?? {}) as Record<string, unknown>
    const runtime = (record.runtime ?? {}) as Record<string, unknown>
    const http = record.http as Record<string, unknown> | undefined
    const type = typeof info.type === 'string' ? info.type.toLowerCase() : ''
    const docName = String(info.name ?? `#${index}`)
    if (type && type !== 'http') {
      warnings.push(translate('cases.textCase.warn.brunoTypeUnsupported', { name: docName, type }))
      return
    }
    if (!http || typeof http !== 'object') {
      warnings.push(translate('cases.textCase.warn.brunoMissingHttp', { index }))
      return
    }
    const method = String(http.method ?? 'GET').toUpperCase()
    const rawUrl = String(http.url ?? '').trim()
    if (!rawUrl) {
      warnings.push(translate('cases.textCase.warn.brunoMissingUrl', { name: docName }))
      return
    }
    let url = normalizeUrl(rawUrl)
    const headers: Record<string, string> = {}

    const rawHeaders = http.headers
    if (Array.isArray(rawHeaders)) {
      for (const item of rawHeaders) {
        if (!item || typeof item !== 'object') continue
        const header = item as Record<string, unknown>
        if (header.disabled === true) continue
        const name = String(header.name ?? '').trim()
        if (name) headers[name] = normalizeVars(String(header.value ?? ''))
      }
    } else if (rawHeaders && typeof rawHeaders === 'object') {
      for (const [name, value] of Object.entries(rawHeaders as Record<string, unknown>)) {
        if (name.trim()) headers[name] = normalizeVars(String(value ?? ''))
      }
    }

    const rawParams = http.params
    if (Array.isArray(rawParams)) {
      const query: string[] = []
      for (const item of rawParams) {
        if (!item || typeof item !== 'object') continue
        const param = item as Record<string, unknown>
        if (param.disabled === true) continue
        const name = String(param.name ?? '')
        if (!name) continue
        const value = normalizeVars(String(param.value ?? ''))
        const kind = String(param.type ?? 'query').toLowerCase()
        if (kind === 'query') {
          query.push(`${encodeURIComponent(name)}=${encodeURIComponent(value)}`)
        } else if (kind === 'path') {
          url = url.replace(
            new RegExp(`:${escapeRegExp(name)}(?=/|$|\\?)`),
            encodeURIComponent(value),
          )
        }
      }
      if (query.length > 0) url = appendQuery(url, query.join('&'))
    }

    let body = ''
    const rawBody = http.body
    if (typeof rawBody === 'string') {
      body = normalizeVars(rawBody)
    } else if (rawBody && typeof rawBody === 'object') {
      const bodyRecord = rawBody as Record<string, unknown>
      const data = bodyRecord.data
      if (typeof data === 'string') {
        body = normalizeVars(data)
      } else if (Array.isArray(data)) {
        body = data
          .filter(item => item && typeof item === 'object')
          .map(item => {
            const entry = item as Record<string, unknown>
            return `${encodeURIComponent(String(entry.name ?? ''))}=${encodeURIComponent(String(entry.value ?? ''))}`
          })
          .filter(Boolean)
          .join('&')
      } else if (data && typeof data === 'object') {
        body = JSON.stringify(data, null, 2)
      }
      if (!body && String(bodyRecord.type ?? '').toLowerCase() === 'graphql') {
        body = typeof bodyRecord.query === 'string' ? normalizeVars(bodyRecord.query) : ''
      }
    }

    const auth = http.auth
    if (auth && typeof auth === 'object') {
      const authRecord = auth as Record<string, unknown>
      const authType = String(authRecord.type ?? '').toLowerCase()
      if (authType === 'bearer' && authRecord.token) {
        if (!hasHeader(headers, 'authorization')) {
          headers.Authorization = `Bearer ${normalizeVars(String(authRecord.token))}`
        }
      } else if (authType === 'basic' && (authRecord.username || authRecord.password)) {
        if (!hasHeader(headers, 'authorization')) {
          headers.Authorization = `Basic ${base64(
            `${String(authRecord.username ?? '')}:${String(authRecord.password ?? '')}`,
          )}`
        }
      } else if (authType === 'apikey' && authRecord.key) {
        const key = String(authRecord.key)
        const value = normalizeVars(String(authRecord.value ?? ''))
        if (String(authRecord.placement ?? 'header').toLowerCase() === 'query') {
          url = appendQuery(url, `${encodeURIComponent(key)}=${encodeURIComponent(value)}`)
        } else if (!hasHeader(headers, key)) {
          headers[key] = value
        }
      }
    }

    const verify: V1FlowVerifyConfig[] = []
    const runtimeAssertions = runtime.assertions
    if (Array.isArray(runtimeAssertions)) {
      for (const item of runtimeAssertions) {
        if (!item || typeof item !== 'object') continue
        const parsed = parseBrunoAssertion(item as Record<string, unknown>)
        if (parsed.rule) verify.push(parsed.rule)
        if (parsed.warning) warnings.push(parsed.warning)
      }
    }

    requests.push({
      name: String(info.name ?? '').trim() || suggestName(method, url),
      method,
      url,
      headers,
      body,
      verify,
      extractors: [],
      refs: [],
      warnings: [],
      seq: typeof info.seq === 'number' ? info.seq : undefined,
    })
  }

  docs.forEach((doc, index) => pushDoc(doc, index + 1))
  if (requests.some(request => typeof request.seq === 'number')) {
    requests.sort((a, b) => (a.seq ?? Number.MAX_SAFE_INTEGER) - (b.seq ?? Number.MAX_SAFE_INTEGER))
  }
  requests.forEach(request => {
    delete request.seq
  })
  return { format: 'bruno', requests, variables, warnings }
}

/* ---------- Bruno .bru ---------- */

const BRU_METHOD_BLOCKS = new Set([
  'get',
  'post',
  'put',
  'patch',
  'delete',
  'head',
  'options',
  'trace',
  'connect',
])

const BRU_TEXT_BLOCKS = new Set([
  'body',
  'body:json',
  'body:text',
  'body:xml',
  'body:graphql',
  'body:graphql:vars',
  'script:pre-request',
  'script:post-response',
  'tests',
  'body:test',
  'docs',
])

interface BruBlock {
  name: string
  lines: string[]
}

/** 按 `name { ... }` / `name [ ... ]` 切分 .bru 块，文本块允许内部出现同字符行 */
function readBruBlocks(input: string): BruBlock[] {
  const lines = input.replace(/\r\n?/g, '\n').split('\n')
  const blocks: BruBlock[] = []
  let i = 0
  while (i < lines.length) {
    const header = lines[i].trim()
    const dictMatch = /^([A-Za-z][A-Za-z0-9:_-]*)\s*\{\s*$/.exec(header)
    const arrayMatch = /^([A-Za-z][A-Za-z0-9:_-]*)\s*\[\s*$/.exec(header)
    if (!dictMatch && !arrayMatch) {
      i += 1
      continue
    }
    const isArray = Boolean(arrayMatch)
    const name = (dictMatch?.[1] ?? arrayMatch?.[1] ?? '').toLowerCase()
    const closeChar = isArray ? ']' : '}'
    const isText = !isArray && BRU_TEXT_BLOCKS.has(name)
    i += 1
    const blockLines: string[] = []
    while (i < lines.length) {
      const raw = lines[i]
      if (raw.trim() === closeChar) {
        if (!isText) {
          i += 1
          break
        }
        let j = i + 1
        while (j < lines.length && !lines[j].trim()) j += 1
        const nextTrim = j < lines.length ? lines[j].trim() : ''
        const nextIsBoundary =
          j >= lines.length || /^[A-Za-z][A-Za-z0-9:_-]*\s*[\[{]\s*$/.test(nextTrim)
        if (nextIsBoundary) {
          i += 1
          break
        }
      }
      blockLines.push(raw)
      i += 1
    }
    blocks.push({ name, lines: blockLines })
  }
  return blocks
}

function parseBruDict(lines: string[]): Array<[string, string]> {
  const pairs: Array<[string, string]> = []
  for (const raw of lines) {
    const trimmed = raw.trim()
    if (!trimmed || trimmed.startsWith('@') || trimmed.startsWith('#')) continue
    const index = trimmed.indexOf(':')
    if (index <= 0) continue
    const key = trimmed.slice(0, index).trim()
    const value = trimmed.slice(index + 1).trim()
    if (!key || key.startsWith('~')) continue
    pairs.push([key, value])
  }
  return pairs
}

function parseBruAssertLine(line: string): PredicateParse {
  const trimmed = line.trim()
  if (!trimmed || trimmed.startsWith('@') || trimmed.startsWith('#')) return {}
  const index = trimmed.indexOf(':')
  if (index <= 0) return { warning: translate('cases.textCase.warn.bruAssertUnparsable', { value: trimmed }) }
  const expression = trimmed.slice(0, index).trim()
  const predicate = trimmed.slice(index + 1).trim()
  if (!predicate) return { warning: translate('cases.textCase.warn.bruAssertUnparsable', { value: trimmed }) }
  const operatorMatch =
    /^(eq|neq|ne|gt|gte|lt|lte|contains|notContains|not_contains|startsWith|starts_with|endsWith|ends_with|matches|regex|isDefined)\b\s*(.*)$/i.exec(
      predicate,
    )
  if (!operatorMatch) {
    // 省略操作符时按 eq 处理，例如 `res.status: 200`
    return parseBrunoAssertion({
      expression,
      operator: 'eq',
      value: parsePredicateValue(predicate),
    })
  }
  const operatorRaw = operatorMatch[1]
  const valueRaw = operatorMatch[2].trim()
  if (operatorRaw.toLowerCase() === 'isdefined') {
    return parseBrunoAssertion({ expression, operator: 'isDefined' })
  }
  return parseBrunoAssertion({
    expression,
    operator: operatorRaw,
    value: parsePredicateValue(valueRaw),
  })
}

export function parseBruFile(input: string): ParsedTextImport {
  const blocks = readBruBlocks(input)
  if (blocks.length === 0) {
    throw new Error(translate('cases.textCase.warn.bruNoBlocks'))
  }
  const variables: ParsedTextVariable[] = []
  const warnings: string[] = []
  const requestWarnings: string[] = []
  let name = ''
  let method = ''
  let url = ''
  let body = ''
  let graphqlQuery = ''
  let graphqlVars = ''
  let bearerToken = ''
  let basicAuth: [string, string] | null = null
  let apiKey: { key: string; value: string; placement: string } | null = null
  const headers: Record<string, string> = {}
  const queryParams: Array<[string, string]> = []
  const pathParams: Array<[string, string]> = []
  const verify: V1FlowVerifyConfig[] = []

  for (const block of blocks) {
    const blockName = block.name
    if (blockName === 'meta') {
      for (const [key, value] of parseBruDict(block.lines)) {
        if (key === 'name') name = unquote(value)
        else if (key === 'type' && value && value.toLowerCase() !== 'http') {
          requestWarnings.push(translate('cases.textCase.warn.bruTypeUnsupported', { type: value }))
        }
      }
      continue
    }
    if (BRU_METHOD_BLOCKS.has(blockName)) {
      method = blockName.toUpperCase()
      for (const [key, value] of parseBruDict(block.lines)) {
        if (key === 'url') url = normalizeUrl(value)
      }
      continue
    }
    if (blockName === 'headers') {
      for (const [key, value] of parseBruDict(block.lines)) {
        headers[key] = normalizeVars(value)
      }
      continue
    }
    if (blockName === 'params:query') {
      for (const [key, value] of parseBruDict(block.lines)) {
        queryParams.push([key, normalizeVars(value)])
      }
      continue
    }
    if (blockName === 'params:path') {
      for (const [key, value] of parseBruDict(block.lines)) {
        pathParams.push([key, normalizeVars(value)])
      }
      continue
    }
    if (
      blockName === 'body' ||
      blockName === 'body:json' ||
      blockName === 'body:text' ||
      blockName === 'body:xml'
    ) {
      body = normalizeVars(dedentLines(block.lines))
      continue
    }
    if (blockName === 'body:form-urlencoded') {
      body = parseBruDict(block.lines)
        .map(([key, value]) => `${encodeURIComponent(key)}=${encodeURIComponent(normalizeVars(value))}`)
        .join('&')
      if (!hasHeader(headers, 'content-type')) {
        headers['Content-Type'] = 'application/x-www-form-urlencoded'
      }
      continue
    }
    if (blockName === 'body:multipart-form') {
      requestWarnings.push(translate('cases.textCase.warn.bruMultipart'))
      continue
    }
    if (blockName === 'body:graphql') {
      graphqlQuery = dedentLines(block.lines)
      continue
    }
    if (blockName === 'body:graphql:vars') {
      graphqlVars = dedentLines(block.lines)
      continue
    }
    if (blockName === 'auth:bearer') {
      for (const [key, value] of parseBruDict(block.lines)) {
        if (key === 'token') bearerToken = normalizeVars(value)
      }
      continue
    }
    if (blockName === 'auth:basic') {
      let username = ''
      let password = ''
      for (const [key, value] of parseBruDict(block.lines)) {
        if (key === 'username') username = normalizeVars(value)
        if (key === 'password') password = normalizeVars(value)
      }
      basicAuth = [username, password]
      continue
    }
    if (blockName === 'auth:apikey') {
      let key = ''
      let value = ''
      let placement = 'header'
      for (const [k, v] of parseBruDict(block.lines)) {
        if (k === 'key') key = v
        else if (k === 'value') value = normalizeVars(v)
        else if (k === 'placement' || k === 'in') placement = v.toLowerCase()
      }
      if (key) apiKey = { key, value, placement }
      continue
    }
    if (blockName === 'assert') {
      for (const line of block.lines) {
        const parsed = parseBruAssertLine(line)
        if (parsed.rule) verify.push(parsed.rule)
        if (parsed.warning) requestWarnings.push(parsed.warning)
      }
      continue
    }
    if (blockName === 'vars:pre-request') {
      for (const [key, value] of parseBruDict(block.lines)) {
        variables.push({ name: key, value: normalizeVars(value) })
      }
      continue
    }
    if (blockName === 'vars:post-response' || blockName === 'vars:secret') {
      const names =
        blockName === 'vars:secret'
          ? block.lines
              .map(line => line.trim().replace(/^~/, '').replace(/,$/, ''))
              .filter(Boolean)
          : parseBruDict(block.lines).map(([key]) => key)
      requestWarnings.push(
        translate('cases.textCase.warn.bruVarsNotImported', {
          block: blockName,
          names: names.join(', ') || translate('cases.textCase.warn.emptyValue'),
        }),
      )
      continue
    }
    if (
      blockName === 'script:pre-request' ||
      blockName === 'script:post-response' ||
      blockName === 'tests' ||
      blockName === 'body:test'
    ) {
      requestWarnings.push(translate('cases.textCase.warn.bruScriptNotConverted', { block: blockName }))
      continue
    }
    if (blockName === 'docs') continue
  }

  if (!method || !url) {
    throw new Error(translate('cases.textCase.warn.bruNoMethodUrl'))
  }
  if (queryParams.length > 0) {
    url = appendQuery(
      url,
      queryParams
        .map(([key, value]) => `${encodeURIComponent(key)}=${encodeURIComponent(value)}`)
        .join('&'),
    )
  }
  for (const [key, value] of pathParams) {
    url = url.replace(new RegExp(`:${escapeRegExp(key)}(?=/|$|\\?)`), encodeURIComponent(value))
  }
  if (graphqlQuery) {
    let variablesJson: unknown
    if (graphqlVars) {
      try {
        variablesJson = JSON.parse(graphqlVars) as unknown
      } catch {
        requestWarnings.push(translate('cases.textCase.warn.bruGraphqlVars'))
      }
    }
    body = JSON.stringify(
      { query: normalizeVars(graphqlQuery), ...(variablesJson !== undefined ? { variables: variablesJson } : {}) },
      null,
      2,
    )
  }
  if (bearerToken && !hasHeader(headers, 'authorization')) {
    headers.Authorization = `Bearer ${bearerToken}`
  }
  if (basicAuth && !hasHeader(headers, 'authorization')) {
    headers.Authorization = `Basic ${base64(`${basicAuth[0]}:${basicAuth[1]}`)}`
  }
  if (apiKey) {
    if (apiKey.placement === 'query') {
      url = appendQuery(
        url,
        `${encodeURIComponent(apiKey.key)}=${encodeURIComponent(apiKey.value)}`,
      )
    } else if (!hasHeader(headers, apiKey.key)) {
      headers[apiKey.key] = apiKey.value
    }
  }

  return {
    format: 'bru',
    requests: [
      {
        name: name || suggestName(method, url),
        method,
        url,
        headers,
        body,
        verify,
        extractors: [],
        refs: [],
        warnings: requestWarnings,
      },
    ],
    variables,
    warnings,
  }
}

/* ---------- Insomnia 导出 JSON ---------- */

interface InsomniaResource {
  _id?: string
  _type?: string
  name?: string
  method?: string
  url?: string
  headers?: Array<{ name?: string; value?: string; disabled?: boolean }>
  parameters?: Array<{ name?: string; value?: string; disabled?: boolean }>
  body?: {
    mimeType?: string
    text?: string
    params?: Array<{ name?: string; value?: string; disabled?: boolean }>
  }
  authentication?: Record<string, unknown>
  metaSortKey?: number
  data?: Record<string, unknown>
  requestId?: string
  code?: string
}

export function parseInsomniaExport(input: string): ParsedTextImport {
  let parsed: unknown
  try {
    parsed = JSON.parse(input)
  } catch (error) {
    throw new Error(
      translate('cases.textCase.warn.jsonParseFailed', {
        error: error instanceof Error ? error.message : translate('cases.textCase.warn.unknownError'),
      }),
    )
  }
  if (!parsed || typeof parsed !== 'object') {
    throw new Error(translate('cases.textCase.warn.notInsomniaExport'))
  }
  const root = parsed as Record<string, unknown>
  const resources = Array.isArray(root.resources) ? (root.resources as InsomniaResource[]) : []
  if (resources.length === 0) {
    throw new Error(translate('cases.textCase.warn.insomniaNoResources'))
  }
  const variables: ParsedTextVariable[] = []
  const warnings: string[] = []
  const requests: ParsedTextRequest[] = []

  for (const env of resources) {
    if (env._type !== 'environment' || !env.data || typeof env.data !== 'object') continue
    for (const [name, value] of Object.entries(env.data)) {
      if (!name.trim() || value === null || value === undefined) continue
      const text = typeof value === 'string' ? value : JSON.stringify(value)
      const normalized = normalizeVars(text)
      const existingIndex = variables.findIndex(item => item.name === name)
      if (existingIndex >= 0) variables[existingIndex].value = normalized
      else variables.push({ name, value: normalized })
    }
  }

  const testsByRequest = new Map<string, Array<{ name?: string; code?: string }>>()
  for (const item of resources) {
    if (item._type !== 'unit_test' || !item.requestId) continue
    const list = testsByRequest.get(item.requestId) ?? []
    list.push({ name: item.name, code: item.code })
    testsByRequest.set(item.requestId, list)
  }

  const rawRequests = resources
    .map((item, index) => ({ item, index }))
    .filter(({ item }) => item._type === 'request')
    .sort((a, b) => {
      const aKey = typeof a.item.metaSortKey === 'number' ? a.item.metaSortKey : a.index
      const bKey = typeof b.item.metaSortKey === 'number' ? b.item.metaSortKey : b.index
      return aKey - bKey
    })

  for (const { item } of rawRequests) {
    const method = String(item.method ?? 'GET').toUpperCase()
    const rawUrl = String(item.url ?? '').trim()
    if (!rawUrl) {
      warnings.push(
        translate('cases.textCase.warn.insomniaMissingUrl', {
          name: item.name ?? item._id ?? translate('cases.textCase.warn.unnamed'),
        }),
      )
      continue
    }
    let url = normalizeUrl(rawUrl)
    const headers: Record<string, string> = {}
    for (const header of item.headers ?? []) {
      if (!header || header.disabled === true) continue
      const name = String(header.name ?? '').trim()
      if (name) headers[name] = normalizeVars(String(header.value ?? ''))
    }
    const query: string[] = []
    for (const param of item.parameters ?? []) {
      if (!param || param.disabled === true) continue
      const name = String(param.name ?? '')
      if (!name) continue
      query.push(
        `${encodeURIComponent(name)}=${encodeURIComponent(normalizeVars(String(param.value ?? '')))}`,
      )
    }
    if (query.length > 0) url = appendQuery(url, query.join('&'))

    let body = ''
    const rawBody = item.body ?? {}
    const mimeType = String(rawBody.mimeType ?? '').toLowerCase()
    if (typeof rawBody.text === 'string' && rawBody.text) {
      body = normalizeVars(rawBody.text)
    } else if (Array.isArray(rawBody.params)) {
      body = rawBody.params
        .filter(param => param && param.disabled !== true && param.name)
        .map(
          param =>
            `${encodeURIComponent(String(param.name ?? ''))}=${encodeURIComponent(normalizeVars(String(param.value ?? '')))}`,
        )
        .join('&')
      if (mimeType.includes('x-www-form-urlencoded') && !hasHeader(headers, 'content-type')) {
        headers['Content-Type'] = 'application/x-www-form-urlencoded'
      }
    }
    if (mimeType.includes('multipart/form-data')) {
      warnings.push(
        translate('cases.textCase.warn.insomniaMultipart', {
          name: item.name ?? translate('cases.textCase.warn.unnamed'),
        }),
      )
    }

    const auth = item.authentication ?? {}
    const authType = String(auth.type ?? '').toLowerCase()
    if (authType === 'bearer' && auth.token) {
      if (!hasHeader(headers, 'authorization')) {
        headers.Authorization = `Bearer ${normalizeVars(String(auth.token))}`
      }
    } else if (authType === 'basic' && (auth.username || auth.password)) {
      if (!hasHeader(headers, 'authorization')) {
        headers.Authorization = `Basic ${base64(
          `${String(auth.username ?? '')}:${String(auth.password ?? '')}`,
        )}`
      }
    } else if (authType === 'apikey' && auth.key) {
      const key = String(auth.key)
      const value = normalizeVars(String(auth.value ?? ''))
      const placement = String(auth.addTo ?? auth.in ?? auth.placement ?? 'header').toLowerCase()
      if (placement === 'query') {
        url = appendQuery(url, `${encodeURIComponent(key)}=${encodeURIComponent(value)}`)
      } else if (!hasHeader(headers, key)) {
        headers[key] = value
      }
    } else if (authType && authType !== 'none') {
      warnings.push(
        translate('cases.textCase.warn.insomniaAuth', {
          name: item.name ?? translate('cases.textCase.warn.unnamed'),
          type: authType,
        }),
      )
    }

    const requestWarnings: string[] = []
    const templateText = [rawUrl, rawBody.text ?? '', ...Object.values(headers)].join('\n')
    if (/\{%[\s\S]*?%\}/.test(templateText)) {
      requestWarnings.push(translate('cases.textCase.warn.insomniaTemplateTag'))
    }

    const verify: V1FlowVerifyConfig[] = []
    for (const test of testsByRequest.get(item._id ?? '') ?? []) {
      const code = test.code ?? ''
      const statusMatch = /expect\(\s*\w+\.status\s*\)\.to\.(?:equal|eql)\(\s*(\d{3})\s*\)/i.exec(code)
      if (statusMatch) {
        const expect = Number(statusMatch[1])
        if (
          !verify.some(
            rule => String(rule.type).toUpperCase() === 'STATUS_CODE' && rule.expect === expect,
          )
        ) {
          verify.push({
            type: 'STATUS_CODE',
            operator: 'eq',
            expect,
            description: test.name
              ? translate('cases.textCase.warn.insomniaTestName', { name: test.name })
              : translate('cases.textCase.warn.insomniaTestStatusName', { status: expect }),
          })
        }
      } else if (/expect\(\s*\w+\.status\s*\)/.test(code)) {
        requestWarnings.push(
          translate('cases.textCase.warn.insomniaTestStatus', {
            name: test.name ?? translate('cases.textCase.warn.unnamed'),
          }),
        )
      }
    }

    requests.push({
      name: String(item.name ?? '').trim() || suggestName(method, url),
      method,
      url,
      headers,
      body,
      verify,
      extractors: [],
      refs: [],
      warnings: requestWarnings,
    })
  }

  if (requests.length === 0) {
    warnings.push(translate('cases.textCase.warn.insomniaNoRequest'))
  }
  return { format: 'insomnia', requests, variables, warnings }
}

/* ---------- 入口：自动识别 + 按格式解析 ---------- */

export function detectTextCaseFormat(input: string): TextCaseFormat {
  const text = input.trim()
  if (!text) return 'http'
  if (
    text.startsWith('{') &&
    /"__export_format"|"_type"\s*:\s*"export"|"resources"\s*:/.test(text)
  ) {
    return 'insomnia'
  }
  if (/(^|\n)\s*meta\s*\{/m.test(text)) return 'bru'
  if (/(^|\n)\s*info\s*:/m.test(text) && /(^|\n)\s*http\s*:/m.test(text)) return 'bruno'
  if (/(^|\n)\s*opencollection\s*:/m.test(text)) return 'bruno'
  if (/(^|\n)HTTP(?:\/[\d.]+)?\s+(\d{3}|\*)\s*$/m.test(text)) return 'hurl'
  if (/(^|\n)\s*\[(Asserts|Captures|Query|Form|BasicAuth|Cookies|Options)\]\s*$/m.test(text)) {
    return 'hurl'
  }
  if (
    /(^|\n)\s*###/m.test(text) ||
    /(^|\n)\s*#\s*@(name|ref|forceRef)\b/m.test(text) ||
    /(^|\n)\s*\?\?\s+/m.test(text) ||
    /(^|\n)\s*@[A-Za-z_][\w.-]*\s*:?=\s*/m.test(text)
  ) {
    return 'http'
  }
  return 'http'
}

export function parseTextCaseImport(format: TextCaseFormat, text: string): ParsedTextImport {
  if (!text.trim()) throw new Error(translate('cases.textCase.warn.pasteFirst'))
  const result =
    format === 'hurl'
      ? parseHurlFile(text)
      : format === 'bruno'
        ? parseOpenCollectionYaml(text)
        : format === 'bru'
          ? parseBruFile(text)
          : format === 'insomnia'
            ? parseInsomniaExport(text)
            : parseHttpFile(text)
  if (result.requests.length === 0) {
    throw new Error(result.warnings[0] ?? translate('cases.textCase.warn.noHttpRequest'))
  }
  return result
}

/* ---------- 导出：Flow → .http / .hurl / OpenCollection YAML ---------- */

function exportTemplateVars(text: string): string {
  return text.replace(/\{\{\s*\.([A-Za-z_][\w.-]*)\s*\}\}/g, '{{$1}}')
}

function httpUrl(http: V1FlowRequestConfig): string {
  const url = (http.url ?? '').trim()
  if (url) return url
  const host = (http.host ?? '').trim()
  const path = (http.path ?? '').trim()
  if (host && path) return `${host.replace(/\/$/, '')}/${path.replace(/^\//, '')}`
  return host || path || ''
}

function orderedHttpNodes(flow: V1Flow): V1FlowNode[] {
  const nodes = (flow.nodes ?? []).filter(
    (node): node is V1FlowNode => Boolean(node && node.id && node.type === NODE_TYPE.HTTP_REQUEST),
  )
  const byId = new Map(nodes.map(node => [node.id as string, node]))
  const order: V1FlowNode[] = []
  const visited = new Set<string>()
  const visit = (node: V1FlowNode, stack: Set<string>) => {
    const id = node.id as string
    if (visited.has(id) || stack.has(id)) return
    stack.add(id)
    const deps = new Set<string>(node.depends_on ?? [])
    for (const edge of flow.edges ?? []) {
      if (edge?.to === id && edge.from) deps.add(edge.from)
    }
    for (const dep of deps) {
      const parent = byId.get(dep)
      if (parent) visit(parent, stack)
    }
    stack.delete(id)
    if (!visited.has(id)) {
      visited.add(id)
      order.push(node)
    }
  }
  for (const node of nodes) visit(node, new Set())
  return order
}

function safeRefName(node: V1FlowNode): string {
  for (const raw of [String(node.name ?? ''), String(node.id ?? '')]) {
    const cleaned = raw.replace(/[^\w-]+/g, '_').replace(/^_+|_+$/g, '')
    if (cleaned) return cleaned
  }
  return 'request'
}

function httpSymbolOperator(operator: string | undefined): string {
  switch ((operator ?? 'eq').toLowerCase()) {
    case 'ne':
      return '!='
    case 'gt':
      return '>'
    case 'gte':
      return '>='
    case 'lt':
      return '<'
    case 'lte':
      return '<='
    case 'contains':
      return 'contains'
    case 'not_contains':
      return 'not contains'
    case 'has_prefix':
      return 'startsWith'
    case 'has_suffix':
      return 'endsWith'
    case 'regex':
      return 'matches'
    default:
      return '=='
  }
}

function formatScalarValue(value: unknown): string {
  if (typeof value === 'string') return JSON.stringify(value)
  if (value === null || value === undefined) return 'null'
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}

function regexLiteral(pattern: string): string {
  if (!pattern || pattern.includes('\n')) return JSON.stringify(pattern)
  return `/${pattern.replace(/\//g, '\\/')}/`
}

function serializeHttpAssert(rule: V1FlowVerifyConfig): string[] {
  const type = String(rule.type ?? '').toUpperCase()
  const operator = httpSymbolOperator(rule.operator)
  const expect = rule.expect
  switch (type) {
    case 'STATUS_CODE':
      return [`?? status ${operator} ${Number(expect)}`]
    case 'RESPONSE_TIME':
      return [`?? duration ${operator} ${Number(expect)}`]
    case 'RESPONSE_SIZE':
      return [`?? bytes ${operator} ${Number(expect)}`]
    case 'JSONPATH': {
      const path = rule.jsonpath || '$'
      if (expect === undefined && !rule.operator) return [`?? jsonpath ${JSON.stringify(path)} exists`]
      return [`?? jsonpath ${JSON.stringify(path)} ${operator} ${formatScalarValue(expect)}`]
    }
    case 'HEADER': {
      const name = rule.jsonpath || ''
      if (!name) return []
      if (rule.operator === 'not_empty') return [`?? header ${name} exists`]
      return [`?? header ${name} ${operator} ${formatScalarValue(expect)}`]
    }
    case 'CONTAINS':
      return [`?? body contains ${JSON.stringify(String(expect ?? ''))}`]
    case 'REGEX':
      return [`?? body matches ${regexLiteral(String(expect ?? ''))}`]
    case 'PREFIX':
      return [`?? body startsWith ${JSON.stringify(String(expect ?? ''))}`]
    case 'SUFFIX':
      return [`?? body endsWith ${JSON.stringify(String(expect ?? ''))}`]
    default:
      return [
        `# ${translate('cases.textCase.export.unexportedAssert', {
          type,
          desc: rule.description ? ` (${rule.description})` : '',
        })}`,
      ]
  }
}

/** 把流程里的 HTTP 节点导出为 .http（REST Client / httpYac）文本 */
export function buildHttpFile(flow: V1Flow): string {
  const nodes = orderedHttpNodes(flow)
  if (nodes.length === 0) return ''
  return nodes
    .map(node => {
      const http = node.http ?? {}
      const method = (http.method || 'GET').toUpperCase()
      const lines: string[] = []
      lines.push(`### ${node.name || node.id || 'request'}`)
      lines.push(`# @name ${safeRefName(node)}`)
      lines.push(`${method} ${exportTemplateVars(httpUrl(http))}`)
      for (const [key, value] of Object.entries(http.headers ?? {})) {
        if (!key.trim()) continue
        lines.push(`${key}: ${exportTemplateVars(String(value ?? ''))}`)
      }
      const body = exportTemplateVars(http.body ?? '')
      if (body) {
        lines.push('')
        lines.push(body)
      }
      const asserts = (http.verify ?? []).flatMap(serializeHttpAssert)
      if (asserts.length > 0) {
        lines.push('')
        lines.push(...asserts)
      }
      return lines.join('\n')
    })
    .join('\n\n')
}

function hurlOperator(operator: string | undefined): string {
  switch ((operator ?? 'eq').toLowerCase()) {
    case 'ne':
      return '!='
    case 'gt':
      return '>'
    case 'gte':
      return '>='
    case 'lt':
      return '<'
    case 'lte':
      return '<='
    case 'contains':
      return 'contains'
    case 'not_contains':
      return 'not contains'
    case 'has_prefix':
      return 'startsWith'
    case 'has_suffix':
      return 'endsWith'
    case 'regex':
      return 'matches'
    default:
      return '=='
  }
}

function serializeHurlCapture(extractor: V1FlowExtractorConfig): string[] {
  const name = extractor.name || 'extracted'
  const type = String(extractor.type ?? 'jsonpath').toLowerCase()
  if (type === 'jsonpath') return [`${name}: jsonpath ${JSON.stringify(extractor.jsonpath || '$')}`]
  if (type === 'header') return [`${name}: header ${JSON.stringify(extractor.header || '')}`]
  if (type === 'regex') {
    if (extractor.regex === '(?s)(.*)') return [`${name}: body`]
    return [`${name}: regex ${JSON.stringify(extractor.regex || '')}`]
  }
  if (type === 'boundary') {
    const left = escapeRegExp(extractor.left_boundary ?? '')
    const right = escapeRegExp(extractor.right_boundary ?? '')
    return [`${name}: regex ${JSON.stringify(`${left}(.*?)${right}`)}`]
  }
  return [`# ${translate('cases.textCase.export.unexportedExtractor', { name, type })}`]
}

function serializeHurlAssert(rule: V1FlowVerifyConfig): string[] {
  const type = String(rule.type ?? '').toUpperCase()
  const expect = rule.expect
  const operator = hurlOperator(rule.operator)
  switch (type) {
    case 'STATUS_CODE':
      return [`status ${operator} ${Number(expect)}`]
    case 'RESPONSE_TIME':
      return [`duration ${operator} ${Number(expect)}`]
    case 'RESPONSE_SIZE':
      return [`bytes ${operator} ${Number(expect)}`]
    case 'JSONPATH': {
      const path = rule.jsonpath || '$'
      if (expect === undefined && !rule.operator) return [`jsonpath ${JSON.stringify(path)} exists`]
      if (rule.operator === 'regex') {
        return [`jsonpath ${JSON.stringify(path)} matches ${regexLiteral(String(expect ?? ''))}`]
      }
      return [`jsonpath ${JSON.stringify(path)} ${operator} ${formatScalarValue(expect)}`]
    }
    case 'HEADER': {
      const name = rule.jsonpath || ''
      if (!name) return []
      if (rule.operator === 'not_empty') return [`header ${JSON.stringify(name)} exists`]
      if (rule.operator === 'regex') {
        return [`header ${JSON.stringify(name)} matches ${regexLiteral(String(expect ?? ''))}`]
      }
      return [`header ${JSON.stringify(name)} ${operator} ${formatScalarValue(expect)}`]
    }
    case 'CONTAINS':
      return [`body contains ${JSON.stringify(String(expect ?? ''))}`]
    case 'REGEX':
      return [`body matches ${regexLiteral(String(expect ?? ''))}`]
    case 'PREFIX':
      return [`body startsWith ${JSON.stringify(String(expect ?? ''))}`]
    case 'SUFFIX':
      return [`body endsWith ${JSON.stringify(String(expect ?? ''))}`]
    case 'JSON_VALID':
      return ['jsonpath "$" exists']
    case 'NOT_EMPTY':
      return ['bytes > 0']
    default:
      return [
        `# ${translate('cases.textCase.export.unexportedAssert', {
          type,
          desc: rule.description ? ` (${rule.description})` : '',
        })}`,
      ]
  }
}

/** 把流程里的 HTTP 节点导出为 .hurl 文本（按依赖顺序串行） */
export function buildHurl(flow: V1Flow): string {
  const nodes = orderedHttpNodes(flow)
  if (nodes.length === 0) return ''
  return nodes
    .map(node => {
      const http = node.http ?? {}
      const method = (http.method || 'GET').toUpperCase()
      const lines: string[] = []
      lines.push(`# ${node.name || node.id || 'request'}`)
      lines.push(`${method} ${exportTemplateVars(httpUrl(http))}`)
      for (const [key, value] of Object.entries(http.headers ?? {})) {
        if (!key.trim()) continue
        lines.push(`${key}: ${exportTemplateVars(String(value ?? ''))}`)
      }
      const body = exportTemplateVars(http.body ?? '')
      if (body) {
        lines.push('')
        lines.push(body)
      }
      const statusRule = (http.verify ?? []).find(
        rule =>
          String(rule.type).toUpperCase() === 'STATUS_CODE' &&
          ['eq', '=', ''].includes(String(rule.operator ?? '').toLowerCase()) &&
          typeof rule.expect === 'number',
      )
      lines.push(statusRule ? `HTTP ${statusRule.expect as number}` : 'HTTP *')
      const captures = (http.extractors ?? []).flatMap(serializeHurlCapture)
      if (captures.length > 0) {
        lines.push('[Captures]')
        lines.push(...captures)
      }
      const asserts = (http.verify ?? []).flatMap(rule =>
        rule === statusRule ? [] : serializeHurlAssert(rule),
      )
      if (asserts.length > 0) {
        lines.push('[Asserts]')
        lines.push(...asserts)
      }
      return lines.join('\n')
    })
    .join('\n\n')
}

function brunoOutOperator(operator: string | undefined): string {
  switch ((operator ?? 'eq').toLowerCase()) {
    case 'ne':
      return 'neq'
    case 'gt':
      return 'gt'
    case 'gte':
      return 'gte'
    case 'lt':
      return 'lt'
    case 'lte':
      return 'lte'
    case 'contains':
      return 'contains'
    case 'not_contains':
      return 'notContains'
    case 'has_prefix':
      return 'startsWith'
    case 'has_suffix':
      return 'endsWith'
    case 'regex':
      return 'matches'
    default:
      return 'eq'
  }
}

function jsonpathToBrunoExpression(path: string): string {
  const value = (path || '$').trim()
  if (value === '$') return 'res.body'
  if (value.startsWith('$.')) return `res.body.${value.slice(2)}`
  if (value.startsWith('$[')) return `res.body${value.slice(1)}`
  if (value.startsWith('$')) return `res.body${value.slice(1)}`
  return `res.body.${value}`
}

function serializeBrunoAssert(rule: V1FlowVerifyConfig): Array<Record<string, string>> {
  const type = String(rule.type ?? '').toUpperCase()
  const expect = rule.expect
  const operator = brunoOutOperator(rule.operator)
  const value = expect === undefined ? undefined : String(expect)
  switch (type) {
    case 'STATUS_CODE':
      if (value === undefined) return []
      return [{ expression: 'res.status', operator, value }]
    case 'JSONPATH': {
      const expression = jsonpathToBrunoExpression(rule.jsonpath || '$')
      if (expect === undefined && !rule.operator) {
        return [{ expression, operator: 'isDefined' }]
      }
      return [{ expression, operator, value: value ?? '' }]
    }
    case 'HEADER': {
      const name = rule.jsonpath || ''
      if (!name) return []
      const expression = `res.headers["${name}"]`
      if (rule.operator === 'not_empty') return [{ expression, operator: 'isDefined' }]
      return [{ expression, operator, value: value ?? '' }]
    }
    case 'RESPONSE_TIME':
      if (value === undefined) return []
      return [{ expression: 'res.responseTime', operator, value }]
    case 'RESPONSE_SIZE':
      if (value === undefined) return []
      return [{ expression: 'res.size', operator, value }]
    case 'CONTAINS':
      return [{ expression: 'res.body', operator: 'contains', value: String(expect ?? '') }]
    case 'REGEX':
      return [{ expression: 'res.body', operator: 'matches', value: String(expect ?? '') }]
    case 'PREFIX':
      return [{ expression: 'res.body', operator: 'startsWith', value: String(expect ?? '') }]
    case 'SUFFIX':
      return [{ expression: 'res.body', operator: 'endsWith', value: String(expect ?? '') }]
    default:
      return []
  }
}

function buildBrunoBody(body: string, headers: Record<string, string>): Record<string, unknown> {
  const contentType =
    Object.entries(headers)
      .find(([key]) => key.toLowerCase() === 'content-type')?.[1]
      ?.toLowerCase() ?? ''
  if (contentType.includes('application/x-www-form-urlencoded')) {
    const params = new URLSearchParams(body)
    const data: Array<{ name: string; value: string }> = []
    params.forEach((value, name) => data.push({ name, value }))
    if (data.length > 0) return { type: 'form-urlencoded', data }
  }
  const trimmed = body.trim()
  if (contentType.includes('json') || trimmed.startsWith('{') || trimmed.startsWith('[')) {
    return { type: 'json', data: body }
  }
  if (contentType.includes('xml') || trimmed.startsWith('<')) {
    return { type: 'xml', data: body }
  }
  return { type: 'text', data: body }
}

/** 把流程里的 HTTP 节点导出为 Bruno OpenCollection 请求 YAML（多请求用 --- 分隔） */
export function buildOpenCollectionYaml(flow: V1Flow): string {
  const nodes = orderedHttpNodes(flow)
  if (nodes.length === 0) return ''
  const docs = nodes.map((node, index) => {
    const http = node.http ?? {}
    const method = (http.method || 'GET').toUpperCase()
    const headers: Record<string, string> = {}
    for (const [key, value] of Object.entries(http.headers ?? {})) {
      if (key.trim()) headers[key] = exportTemplateVars(String(value ?? ''))
    }
    const body = exportTemplateVars(http.body ?? '')
    const doc: Record<string, unknown> = {
      info: {
        name: node.name || node.id || 'request',
        type: 'http',
        seq: index + 1,
      },
      http: {
        method,
        url: exportTemplateVars(httpUrl(http)),
        ...(Object.keys(headers).length > 0
          ? {
              headers: Object.entries(headers).map(([name, value]) => ({ name, value })),
            }
          : {}),
        ...(body ? { body: buildBrunoBody(body, headers) } : {}),
      },
    }
    const assertions = (http.verify ?? []).flatMap(serializeBrunoAssert)
    if (assertions.length > 0) doc.runtime = { assertions }
    return yaml.dump(doc, { lineWidth: -1, noRefs: true, quotingType: '"' })
  })
  return docs.join('---\n')
}

function guessMimeType(headers: Record<string, string>, body: string): string {
  const contentType = Object.entries(headers)
    .find(([key]) => key.toLowerCase() === 'content-type')?.[1]
    ?.trim()
  if (contentType) return contentType.split(';')[0].trim() || contentType
  const trimmed = body.trim()
  if (trimmed.startsWith('{') || trimmed.startsWith('[')) return 'application/json'
  if (trimmed.startsWith('<')) return 'application/xml'
  return 'text/plain'
}

/** 把流程里的 HTTP 节点导出为 Insomnia v4 导出 JSON */
export function buildInsomniaExport(flow: V1Flow): string {
  const nodes = orderedHttpNodes(flow)
  if (nodes.length === 0) return ''
  const now = Date.now()
  const workspaceId = 'wrk_go_stress'
  const resources: Array<Record<string, unknown>> = [
    {
      _id: workspaceId,
      _type: 'workspace',
      parentId: null,
      name: flow.name || 'go-stress',
      description: '',
      modified: now,
      created: now,
      scope: null,
    },
  ]
  nodes.forEach((node, index) => {
    const http = node.http ?? {}
    const headers = Object.entries(http.headers ?? {})
      .filter(([key]) => key.trim())
      .map(([name, value]) => ({ name, value: exportTemplateVars(String(value ?? '')) }))
    const headerRecord: Record<string, string> = {}
    for (const header of headers) headerRecord[header.name] = header.value
    const bodyText = exportTemplateVars(http.body ?? '')
    const body = bodyText
      ? { mimeType: guessMimeType(headerRecord, bodyText), text: bodyText }
      : {}
    resources.push({
      _id: `req_${node.id || index + 1}`,
      _type: 'request',
      parentId: workspaceId,
      name: node.name || node.id || 'request',
      description: '',
      url: exportTemplateVars(httpUrl(http)),
      method: (http.method || 'GET').toUpperCase(),
      body,
      parameters: [],
      headers,
      authentication: {},
      metaSortKey: index + 1,
      isPrivate: false,
      settingStoreCookies: true,
      settingSendCookies: true,
      settingDisableRenderRequestBody: false,
      settingEncodeUrl: true,
      settingRebuildPath: true,
      settingFollowRedirects: 'global',
    })
  })
  const variableData: Record<string, string> = {}
  for (const variable of flow.variables ?? []) {
    if (variable?.name) variableData[variable.name] = exportTemplateVars(String(variable.value ?? ''))
  }
  resources.push({
    _id: 'env_go_stress',
    _type: 'environment',
    parentId: workspaceId,
    name: 'Base environment',
    data: variableData,
    dataPropertyOrder: null,
    color: null,
    isPrivate: false,
    metaSortKey: now,
  })
  return JSON.stringify(
    {
      _type: 'export',
      __export_format: 4,
      __export_date: new Date().toISOString(),
      __export_source: 'go-stress',
      resources,
    },
    null,
    2,
  )
}

function parseUrlQuery(url: string): Array<{ name: string; value: string }> {
  const queryIndex = url.indexOf('?')
  if (queryIndex < 0) return []
  const hashIndex = url.indexOf('#')
  const raw = url.slice(
    queryIndex + 1,
    hashIndex > queryIndex ? hashIndex : undefined,
  )
  if (!raw) return []
  const decode = (value: string) => {
    const replaced = value.replace(/\+/g, ' ')
    try {
      return decodeURIComponent(replaced)
    } catch {
      return replaced
    }
  }
  return raw
    .split('&')
    .filter(Boolean)
    .map(part => {
      const eq = part.indexOf('=')
      return eq < 0
        ? { name: decode(part), value: '' }
        : { name: decode(part.slice(0, eq)), value: decode(part.slice(eq + 1)) }
    })
}

/** 把流程里的 HTTP 节点导出为 HAR 1.2（HTTP Archive）JSON */
export function buildHarExport(flow: V1Flow): string {
  const nodes = orderedHttpNodes(flow)
  if (nodes.length === 0) return ''
  const startedDateTime = new Date().toISOString()
  const entries = nodes.map(node => {
    const http = node.http ?? {}
    const method = (http.method || 'GET').toUpperCase()
    const url = exportTemplateVars(httpUrl(http))
    const headers = Object.entries(http.headers ?? {})
      .filter(([key]) => key.trim())
      .map(([name, value]) => ({ name, value: exportTemplateVars(String(value ?? '')) }))
    const body = exportTemplateVars(http.body ?? '')
    const headerRecord: Record<string, string> = {}
    for (const header of headers) headerRecord[header.name] = header.value
    const mimeType = guessMimeType(headerRecord, body)
    const request: Record<string, unknown> = {
      method,
      url,
      httpVersion: 'HTTP/1.1',
      cookies: [],
      headers,
      queryString: parseUrlQuery(url),
      headersSize: -1,
      bodySize: body ? new TextEncoder().encode(body).length : 0,
    }
    if (body) request.postData = { mimeType, text: body }
    const commentParts = [node.name || node.id || 'request']
    if ((http.verify ?? []).length > 0) {
      commentParts.push(translate('cases.textCase.export.harAssertCount', { count: http.verify?.length ?? 0 }))
    }
    if ((http.extractors ?? []).length > 0) {
      commentParts.push(
        translate('cases.textCase.export.harExtractorCount', { count: http.extractors?.length ?? 0 }),
      )
    }
    return {
      startedDateTime,
      time: 0,
      request,
      response: {
        status: 0,
        statusText: '',
        httpVersion: 'HTTP/1.1',
        cookies: [],
        headers: [],
        content: { size: 0, mimeType: 'application/octet-stream', text: '' },
        redirectURL: '',
        headersSize: -1,
        bodySize: -1,
      },
      cache: {},
      timings: { send: 0, wait: 0, receive: 0 },
      comment: commentParts.join(' · '),
    }
  })
  return JSON.stringify(
    {
      log: {
        version: '1.2',
        creator: { name: 'go-stress', version: '1.0' },
        pages: [],
        entries,
      },
    },
    null,
    2,
  )
}

export function buildTextCaseExport(format: TextCaseFormat, flow: V1Flow): string {
  if (format === 'hurl') return buildHurl(flow)
  if (format === 'bruno') return buildOpenCollectionYaml(flow)
  if (format === 'insomnia') return buildInsomniaExport(flow)
  if (format === 'har') return buildHarExport(flow)
  if (format === 'bru') return ''
  return buildHttpFile(flow)
}
