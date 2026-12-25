/**
 * API 传输基础设施
 *
 * 统一错误类型、JSON 请求与生成客户端结果解包；所有域模块共用这一层，
 * 页面仍然只感知 ApiError / errorText。
 *
 * [EN] Shared transport helpers: ApiError, JSON request/unwrap and error text extraction.
 */
import { translate } from '@/lib/i18n'

export class ApiError extends Error {
  readonly status: number

  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

export function errorText(error: unknown): string {
  if (error instanceof Error) return error.message
  return String(error)
}

export function parseBody(text: string): unknown {
  if (!text) return null
  try {
    return JSON.parse(text)
  } catch {
    return text
  }
}

export function errorMessage(data: unknown, status: number): string {
  if (data && typeof data === 'object') {
    const record = data as Record<string, unknown>
    for (const key of ['message', 'error', 'hint']) {
      const value = record[key]
      if (typeof value === 'string' && value.trim()) return value.trim()
    }
    return `HTTP ${status}`
  }
  if (typeof data === 'string' && data.trim()) {
    return data.trim()
  }
  return `HTTP ${status}`
}

/** 可选令牌头：Cookie 已覆盖浏览器场景，这里兼容脚本写入 localStorage 的方式 */
export function authHeaders(): Record<string, string> {
  try {
    const token = localStorage.getItem('go-stress-token')
    return token ? { Authorization: `Bearer ${token}` } : {}
  } catch {
    return {}
  }
}

/** 未迁移到生成客户端的边缘接口（如助手流式接口）仍走这里 */
export async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      credentials: 'same-origin',
      ...init,
      headers: {
        'Content-Type': 'application/json',
        ...authHeaders(),
        ...(init.headers || {}),
      },
    })
  } catch (error) {
    throw new ApiError(error instanceof Error ? error.message : translate('api.error.network'), 0)
  }

  const data = parseBody(await res.text())
  if (!res.ok) {
    throw new ApiError(errorMessage(data, res.status), res.status)
  }
  return data as T
}

/**
 * 生成客户端的统一出口
 *
 * openapi-fetch 把 HTTP 错误放进 error 而不是抛出，这里转成 ApiError，
 * 页面已有的 try/catch 与 errorText 提示口径保持不变。
 *
 * [EN] Single exit for generated clients: HTTP errors become ApiError so existing try/catch keeps working.
 */
export async function unwrap<T>(
  result: Promise<{ data?: T; error?: unknown; response: Response }>,
): Promise<T> {
  const { data, error, response } = await result
  if (error !== undefined) {
    throw new ApiError(errorMessage(error, response.status), response.status)
  }
  if (data === undefined) {
    throw new ApiError(translate('api.error.emptyResponse'), response.status)
  }
  return data
}

/** 单体对象在响应里包了一层字段，取不到说明服务端违约，按 500 处理；whatKey 是对象名的文案 key */
export function required<T>(value: T | undefined, whatKey: string): T {
  if (value === undefined) throw new ApiError(translate('api.error.missing', { what: translate(whatKey) }), 500)
  return value
}

/** 生成客户端的 axios-like 适配器：统一 JSON 头、取消首屏错误转换与空响应校验 */
export interface FetchRequestConfig {
  method?: string
  url?: string
  params?: Record<string, unknown>
  headers?: object
  data?: unknown
}

function appendQuery(url: string, params: Record<string, unknown> | undefined): string {
  const pairs = Object.entries(params ?? {}).flatMap(([key, value]) => {
    if (value === undefined || value === null) return []
    const values = Array.isArray(value) ? value : [value]
    return values.map(item => `${encodeURIComponent(key)}=${encodeURIComponent(String(item))}`)
  })
  if (pairs.length === 0) return url
  return `${url}${url.includes('?') ? '&' : '?'}${pairs.join('&')}`
}

function serializeBody(data: unknown): string | undefined {
  if (data === undefined || data === null) return undefined
  if (typeof data === 'string') return data
  return JSON.stringify(data)
}

export const httpInstance = {
  async request<T = unknown>(config: FetchRequestConfig): Promise<{ data: T }> {
    let res: Response
    try {
      res = await fetch(appendQuery(config.url ?? '', config.params), {
        method: config.method,
        credentials: 'same-origin',
        headers: {
          'Content-Type': 'application/json',
          ...authHeaders(),
          ...(config.headers as Record<string, string> | undefined),
        },
        body: serializeBody(config.data),
      })
    } catch (error) {
      throw new ApiError(error instanceof Error ? error.message : translate('api.error.network'), 0)
    }
    const data = parseBody(await res.text())
    if (!res.ok) {
      throw new ApiError(errorMessage(data, res.status), res.status)
    }
    return { data: data as T }
  },
}

/** 字节转 base64：上传接口走 proto bytes 字段（JSON 里按 base64 传输） */
export function bytesToBase64(bytes: Uint8Array): string {
  let binary = ''
  const chunk = 0x8000
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk))
  }
  return btoa(binary)
}

/** 文本按 UTF-8 转 base64：粘贴的文本内容走 proto bytes 字段 */
export function textToBase64(text: string): string {
  return bytesToBase64(new TextEncoder().encode(text))
}

/** 文件转 base64：上传接口走 proto bytes 字段（JSON 里按 base64 传输） */
export async function fileToBase64(file: File): Promise<string> {
  return bytesToBase64(new Uint8Array(await file.arrayBuffer()))
}
