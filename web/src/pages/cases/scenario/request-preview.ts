/**
 * 请求变量解析预览
 *
 * 按当前流程变量与默认环境变量解析请求 URL / 请求头 / 请求体里的 {{.var}}，
 * 同时收集未解析变量，帮助写用例时提前发现拼写错误或漏配变量。
 *
 * [EN] Resolve request templates against flow and default environment variables.
 */
import type { V1Flow, V1FlowRequestConfig } from '@/lib/api/business'

export interface RequestPreview {
  method: string
  url: string
  headers: Record<string, string>
  body: string
  used: Array<{ name: string; value: string }>
  unresolved: string[]
}

const TEMPLATE_RE = /\{\{\s*\.?([A-Za-z_][A-Za-z0-9_.-]*)\s*\}\}/g

function stringifyValue(value: unknown): string {
  if (typeof value === 'string') return value
  if (value === null || value === undefined) return ''
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}

function joinUrl(host: string, path: string): string {
  if (!host) return path
  if (!path) return host
  return `${host.replace(/\/+$/, '')}/${path.replace(/^\/+/, '')}`
}

/** 合并默认环境变量与流程变量，并递归展开变量之间的相互引用 */
export function collectResolvedValues(flow: V1Flow): Record<string, string> {
  const values: Record<string, string> = {}
  const settings = flow.settings ?? {}
  const envName = settings.environment ?? ''
  const env = envName ? settings.environments?.[envName] : undefined
  for (const [key, value] of Object.entries(env?.variables ?? {})) {
    if (key) values[key] = stringifyValue(value)
  }
  for (const variable of flow.variables ?? []) {
    if (variable?.name) values[variable.name] = stringifyValue(variable.value)
  }
  // 变量值可能引用其它变量（如 baseUrl={{.host}}/api），最多展开 5 轮避免循环引用
  for (let pass = 0; pass < 5; pass += 1) {
    let changed = false
    for (const key of Object.keys(values)) {
      const next = values[key].replace(TEMPLATE_RE, (match, name: string) => {
        if (name in values && values[name] !== match) {
          changed = true
          return values[name]
        }
        return match
      })
      values[key] = next
    }
    if (!changed) break
  }
  return values
}

function resolveText(
  text: string,
  values: Record<string, string>,
  used: Set<string>,
  unresolved: Set<string>,
): string {
  return text.replace(TEMPLATE_RE, (match, name: string) => {
    if (name in values) {
      used.add(name)
      return values[name]
    }
    unresolved.add(name)
    return match
  })
}

export function resolveRequestPreview(flow: V1Flow, http: V1FlowRequestConfig): RequestPreview {
  const settings = flow.settings ?? {}
  const envName = settings.environment ?? ''
  const env = envName ? settings.environments?.[envName] : undefined
  const values = collectResolvedValues(flow)
  const used = new Set<string>()
  const unresolved = new Set<string>()

  let rawUrl = (http.url ?? '').trim()
  if (!rawUrl) {
    const host =
      (http.host ?? '').trim() ||
      (env?.host ?? '').trim() ||
      (settings.host ?? '').trim() ||
      (settings.url ?? '').trim()
    rawUrl = joinUrl(host, (http.path ?? '').trim())
  }

  const rawHeaders: Record<string, string> = {
    ...(settings.headers ?? {}),
    ...(env?.headers ?? {}),
    ...(http.headers ?? {}),
  }
  const headers: Record<string, string> = {}
  for (const [key, value] of Object.entries(rawHeaders)) {
    headers[key] = resolveText(String(value ?? ''), values, used, unresolved)
  }

  const rawBody = (http.body ?? '').trim() ? (http.body ?? '') : (settings.body ?? '')
  const body = resolveText(rawBody, values, used, unresolved)

  return {
    method: (http.method || 'GET').toUpperCase(),
    url: resolveText(rawUrl, values, used, unresolved),
    headers,
    body,
    used: [...used].map(name => ({ name, value: values[name] })),
    unresolved: [...unresolved],
  }
}
