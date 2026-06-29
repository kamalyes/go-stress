/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 14:05:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 14:05:00
 * @FilePath: \go-stress\web\src\pages\datasource\connection-form.ts
 * @Description: 连接表单的引擎元数据与连接串解析 / 拼装
 *
 * 对齐 dbx 的做法：表单填结构化的主机端口，连接串由字段生成，
 * 也允许把现成的 URL 粘进来解析回字段
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
import type { DataSource, DataSourceType } from '@/lib/api'

/** 表单草稿：页面上编辑中的连接，保存前只在本地存在 */
export interface Draft {
  name: string
  type: DataSourceType
  driver: string
  dsn: string
  addr: string
  username: string
  password: string
  db: string
  brokers: string
}

export const EMPTY_DRAFT: Draft = {
  name: '',
  type: 'sql',
  driver: 'mysql',
  dsn: '',
  addr: '127.0.0.1:6379',
  username: '',
  password: '',
  db: '0',
  brokers: '127.0.0.1:9092',
}

export function toDraft(item: DataSource): Draft {
  return {
    name: item.name,
    type: item.type,
    driver: item.driver || 'mysql',
    dsn: item.dsn || '',
    addr: item.addr || '',
    username: item.username || '',
    password: item.password || '',
    db: String(item.db ?? 0),
    brokers: (item.brokers ?? []).join(','),
  }
}

/** 草稿转成接口负载：只发当前类型用得上的字段 */
export function toPayload(draft: Draft): DataSource {
  const base: DataSource = { name: draft.name.trim(), type: draft.type }
  if (draft.type === 'sql') {
    base.driver = draft.driver
    base.dsn = draft.dsn.trim()
    return base
  }
  if (draft.type === 'redis') {
    base.addr = draft.addr.trim()
    if (draft.password.trim()) base.password = draft.password.trim()
    if (draft.username.trim()) base.username = draft.username.trim()
    base.db = Number(draft.db || 0)
    return base
  }
  base.brokers = draft.brokers
    .split(/[,，\n]/)
    .map(item => item.trim())
    .filter(Boolean)
  return base
}

/** DSN 里的密码打码：页面上没必要把明文密码摊开给人看 */
export function maskDSN(dsn: string): string {
  return dsn.replace(/(:\/\/[^:/@]*:)([^@]+)(@)/, (_match, head: string, secret: string, tail: string) =>
    `${head}${secret.startsWith('${') ? secret : '***'}${tail}`,
  )
}

export type Engine = 'mysql' | 'postgres' | 'redis' | 'kafka'

export type EngineCategory = 'sql' | 'cache' | 'mq'

export const ENGINE_CATEGORIES: { key: EngineCategory | 'all'; labelKey: string }[] = [
  { key: 'all', labelKey: 'datasource.engine.cat.all' },
  { key: 'sql', labelKey: 'datasource.engine.cat.sql' },
  { key: 'cache', labelKey: 'datasource.engine.cat.cache' },
  { key: 'mq', labelKey: 'datasource.engine.cat.mq' },
]

export interface EngineMeta {
  key: Engine
  label: string
  category: EngineCategory
  /** 卡片上的一句话说明 */
  descKey: string
  defaultPort: string
  /** 连接串样例，填到输入框的 placeholder 里 */
  sample: string
  keywords: string
}

/** 控制台目前能真连的四个引擎；扩协议时往这里加一项即可 */
export const ENGINES: EngineMeta[] = [
  {
    key: 'mysql',
    label: 'MySQL',
    category: 'sql',
    descKey: 'datasource.engine.mysql.desc',
    defaultPort: '3306',
    sample: 'mysql://root:pass@127.0.0.1:3306/shop',
    keywords: 'mysql mariadb 关系型 sql',
  },
  {
    key: 'postgres',
    label: 'PostgreSQL',
    category: 'sql',
    descKey: 'datasource.engine.postgres.desc',
    defaultPort: '5432',
    sample: 'postgres://postgres:pass@127.0.0.1:5432/app?sslmode=disable',
    keywords: 'postgres postgresql pg 关系型 sql',
  },
  {
    key: 'redis',
    label: 'Redis',
    category: 'cache',
    descKey: 'datasource.engine.redis.desc',
    defaultPort: '6379',
    sample: 'redis://:pass@127.0.0.1:6379/0',
    keywords: 'redis 缓存 kv',
  },
  {
    key: 'kafka',
    label: 'Kafka',
    category: 'mq',
    descKey: 'datasource.engine.kafka.desc',
    defaultPort: '9092',
    sample: '127.0.0.1:9092,127.0.0.1:9093',
    keywords: 'kafka 消息 队列 topic',
  },
]

export function engineMeta(engine: Engine): EngineMeta {
  return ENGINES.find(item => item.key === engine) ?? ENGINES[0]
}

export function engineOf(item: { type: DataSourceType; driver?: string; dsn?: string }): Engine {
  if (item.type === 'redis') return 'redis'
  if (item.type === 'kafka') return 'kafka'
  const driver = (item.driver || '').toLowerCase()
  if (driver === 'postgres' || driver === 'postgresql') return 'postgres'
  if (!driver) {
    return (item.dsn || '').toLowerCase().startsWith('postgres') ? 'postgres' : 'mysql'
  }
  return 'mysql'
}

export interface SQLFields {
  host: string
  port: string
  user: string
  password: string
  database: string
  /** URL 里的查询参数，如 sslmode=disable（不带问号） */
  params: string
}

export function emptySQLFields(engine: Engine): SQLFields {
  return {
    host: '127.0.0.1',
    port: engineMeta(engine).defaultPort,
    user: engine === 'mysql' ? 'root' : 'postgres',
    password: '',
    database: '',
    params: engine === 'postgres' ? 'sslmode=disable' : '',
  }
}

function safeDecode(value: string): string {
  try {
    return decodeURIComponent(value)
  } catch {
    return value
  }
}

/** 占位符${ENV}不能被转义，否则启动时就替换不出来了 */
function encodeSecret(value: string): string {
  if (!value) return ''
  if (/^\$\{[^}]+\}$/.test(value) || /^\$[A-Za-z_][A-Za-z0-9_]*$/.test(value)) return value
  return encodeURIComponent(value)
}

/** 解析 mysql:// / postgres:// 连接串；认不出结构返回 null，交给「直接编辑 DSN」 */
export function parseSQLDSN(dsn: string): SQLFields | null {
  const text = dsn.trim()
  if (!text) return null
  const match = text.match(
    /^[a-z0-9+]+:\/\/(?:([^:@/]*)(?::([^@/]*))?@)?(\[[^\]]+\]|[^:/?]+)(?::(\d+))?(?:\/([^?]*))?(?:\?(.*))?$/i,
  )
  if (!match) return null
  const [, user = '', password = '', host = '', port = '', database = '', params = ''] = match
  if (!host) return null
  return {
    host,
    port,
    user: safeDecode(user),
    password: safeDecode(password),
    database,
    params,
  }
}

export function buildSQLDSN(engine: Engine, fields: SQLFields): string {
  const host = fields.host.trim()
  if (!host) return ''
  const user = fields.user.trim()
  const auth = user ? `${user}${fields.password ? `:${encodeSecret(fields.password)}` : ''}@` : ''
  const port = fields.port.trim() ? `:${fields.port.trim()}` : ''
  const database = fields.database.trim() ? `/${fields.database.trim()}` : ''
  const params = fields.params.trim() ? `?${fields.params.trim()}` : ''
  return `${engine}://${auth}${host}${port}${database}${params}`
}

export interface RedisFields {
  host: string
  port: string
  user: string
  password: string
  db: string
}

export function emptyRedisFields(): RedisFields {
  return { host: '127.0.0.1', port: '6379', user: '', password: '', db: '0' }
}

/** addr 是 host:port 的写法，拆成两段给表单 */
export function splitAddr(addr: string): { host: string; port: string } {
  const text = addr.trim()
  if (!text) return { host: '', port: '' }
  const index = text.lastIndexOf(':')
  if (index <= 0) return { host: text, port: '' }
  return { host: text.slice(0, index), port: text.slice(index + 1) }
}

/** redis://user:pass@host:port/db 解析成表单字段 */
export function parseRedisURL(url: string): RedisFields | null {
  const text = url.trim()
  if (!text) return null
  if (!/^rediss?:\/\//i.test(text)) {
    const { host, port } = splitAddr(text)
    if (!host) return null
    return { host, port, user: '', password: '', db: '0' }
  }
  const match = text.match(
    /^rediss?:\/\/(?:([^:@/]*)(?::([^@/]*))?@)?(\[[^\]]+\]|[^:/]+)(?::(\d+))?(?:\/(\d+))?/i,
  )
  if (!match) return null
  const [, user = '', password = '', host = '', port = '6379', db = '0'] = match
  return {
    host,
    port,
    user: safeDecode(user),
    password: safeDecode(password),
    db,
  }
}

export function buildRedisURL(fields: RedisFields): string {
  const host = fields.host.trim()
  if (!host) return ''
  const auth = fields.user || fields.password
    ? `${fields.user}${fields.password ? `:${encodeSecret(fields.password)}` : ''}@`
    : ''
  const port = fields.port.trim() ? `:${fields.port.trim()}` : ''
  return `redis://${auth}${host}${port}/${fields.db.trim() || '0'}`
}

/** 把连接串里的密码换成圆点，给预览用 */
export function hideSecret(text: string): string {
  return text.replace(/(:\/\/[^:/@]*:)([^@]+)(@)/, (_match, head: string, secret: string, tail: string) =>
    secret.startsWith('${') ? `${head}${secret}${tail}` : `${head}••••${tail}`,
  )
}
