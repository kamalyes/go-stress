/**
 * 积木检查器的可复用字段编辑器
 *
 * 请求头、变量、提取器、处理器、脚本钩子、断言与混沌配置在这里统一维护，
 * 让 HTTP 节点与独立动作节点复用同一套表单，避免两处字段口径漂移。
 *
 * [EN] Reusable inspector field editors shared by request nodes and standalone action nodes.
 */
import { Select } from '@/components/select'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { IconChevronDown, IconPlus, IconTrash } from '@tabler/icons-react'
import { Field } from '@/components/ui'
import { KVTable, type KVRow } from '@/components/kv-table'
import { VerifyRulesEditor } from '@/components/verify-rules'
import { TemplateInput, TemplateTextarea } from '@/components/template-input'
import type { VerifyRule } from '@/lib/api'
import type {
  V1FlowChaosConfig,
  V1FlowExtractorConfig,
  V1FlowProcessorConfig,
  V1FlowScriptConfig,
  V1FlowThinkTimeConfig,
  V1FlowTransformConfig,
  V1FlowVariable,
  V1FlowVerifyConfig,
} from '@/lib/api/business'
import { textToValue, valueToText } from './flow-utils'
import { decodeBase64Utf8, encodeBase64Utf8 } from '@/lib/base64'
import { translate, useI18n } from '@/lib/i18n'

export function EditorSection({
  title,
  hint,
  extra,
  collapsible,
  children,
}: {
  title: string
  hint?: string
  extra?: ReactNode
  /** 折叠起来的说明类区块：默认收起，点标题展开 */
  collapsible?: boolean
  children: ReactNode
}) {
  if (collapsible) {
    return (
      <details className="group border-b border-border px-3 py-3 last:border-b-0">
        <summary className="flex cursor-pointer list-none items-center justify-between gap-2 text-[12px] font-semibold text-foreground">
          {title}
          <IconChevronDown size={13} stroke={1.8} className="text-subtle transition-transform group-open:rotate-180" />
        </summary>
        <div className="mt-2.5 flex flex-col gap-2.5">
          {hint ? <p className="text-[11px] leading-relaxed text-subtle">{hint}</p> : null}
          {children}
        </div>
      </details>
    )
  }
  return (
    <section className="flex flex-col gap-2.5 border-b border-border px-3 py-3 last:border-b-0">
      <div className="flex items-center justify-between gap-2">
        <h4 className="text-[12px] font-semibold text-foreground">{title}</h4>
        {extra}
      </div>
      {hint ? <p className="text-[11px] leading-relaxed text-subtle">{hint}</p> : null}
      {children}
    </section>
  )
}

/* ---------- 键值（请求头 / metadata / 环境变量） ---------- */

function recordToRows(record: Record<string, string> | undefined): KVRow[] {
  return Object.entries(record ?? {}).map(([key, value]) => ({ key, value, description: '' }))
}

function rowsToRecord(rows: KVRow[]): Record<string, string> {
  const record: Record<string, string> = {}
  for (const row of rows) {
    const key = row.key.trim()
    if (key) record[key] = row.value
  }
  return record
}

export function RecordEditor({
  value,
  onChange,
  keyPlaceholder = translate('cases.fields.keyPlaceholder'),
  valuePlaceholder = translate('cases.fields.valuePlaceholder'),
  emptyHint = translate('cases.fields.emptyRecordHint'),
  templateValues = false,
  variables,
  bulkEdit = false,
  bulkSeparator = ':',
}: {
  value: Record<string, string> | undefined
  onChange: (next: Record<string, string>) => void
  keyPlaceholder?: string
  valuePlaceholder?: string
  emptyHint?: string
  /** 值列启用模板函数补全 */
  templateValues?: boolean
  variables?: string[]
  /** 是否提供「批量编辑」文本模式 */
  bulkEdit?: boolean
  /** 批量编辑每行的分隔符，Header 用冒号，Query 用等号 */
  bulkSeparator?: ':' | '='
}) {
  const { t } = useI18n()
  const [bulk, setBulk] = useState(false)
  const [bulkText, setBulkText] = useState('')
  const record = value ?? {}

  const openBulk = () => {
    setBulkText(
      Object.entries(record)
        .map(([key, val]) => `${key}${bulkSeparator} ${val ?? ''}`.trimEnd())
        .join('\n'),
    )
    setBulk(true)
  }

  const applyBulk = () => {
    const next: Record<string, string> = {}
    for (const rawLine of bulkText.split(/\r?\n/)) {
      const line = rawLine.trim()
      if (!line || line.startsWith('#')) continue
      const index = line.indexOf(bulkSeparator)
      if (index <= 0) continue
      const key = line.slice(0, index).trim()
      const val = line.slice(index + 1).trim()
      if (key) next[key] = val
    }
    onChange(next)
    setBulk(false)
  }

  if (!bulkEdit) {
    return (
      <KVTable
        rows={recordToRows(value)}
        onChange={rows => onChange(rowsToRecord(rows))}
        withDescription={false}
        keyPlaceholder={keyPlaceholder}
        valuePlaceholder={valuePlaceholder}
        emptyHint={emptyHint}
        templateValues={templateValues}
        variables={variables}
      />
    )
  }

  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center justify-end gap-1">
        {bulk ? (
          <>
            <button type="button" className="btn btn-xs btn-primary" onClick={applyBulk}>
              {t('cases.fields.applyBulk')}
            </button>
            <button type="button" className="btn btn-xs" onClick={() => setBulk(false)}>
              {t('cases.common.cancel')}
            </button>
          </>
        ) : (
          <button
            type="button"
            className="btn btn-xs"
            title={t('cases.fields.bulkEditTitle')}
            onClick={openBulk}
          >
            {t('cases.fields.bulkEdit')}
          </button>
        )}
      </div>
      {bulk ? (
        <>
          <textarea
            className="textarea mono min-h-[96px] text-[11px]"
            rows={5}
            spellCheck={false}
            placeholder={
              bulkSeparator === ':'
                ? 'Header-Name: value\nX-Trace-Id: {{.traceId}}'
                : 'key=value'
            }
            value={bulkText}
            onChange={event => setBulkText(event.target.value)}
          />
          <p className="text-[11px] text-subtle">
            {bulkSeparator === ':' ? t('cases.fields.bulkHintHeader') : t('cases.fields.bulkHintKv')}
          </p>
        </>
      ) : (
        <KVTable
          rows={recordToRows(value)}
          onChange={rows => onChange(rowsToRecord(rows))}
          withDescription={false}
          keyPlaceholder={keyPlaceholder}
          valuePlaceholder={valuePlaceholder}
          emptyHint={emptyHint}
          templateValues={templateValues}
          variables={variables}
        />
      )}
    </div>
  )
}

/* ---------- Query 参数（与 URL / Path 里的查询串双向同步） ---------- */

function decodeQueryPart(text: string): string {
  try {
    return decodeURIComponent(text.replace(/\+/g, ' '))
  } catch {
    return text
  }
}

function encodeQueryPart(text: string): string {
  // 模板片段原样保留，避免 {{randomInt 1 100}} 里的空格被编码
  return text
    .split(/(\{\{[^}]*\}\})/g)
    .map(part => (part.startsWith('{{') && part.endsWith('}}') ? part : encodeURIComponent(part)))
    .join('')
}

function parseQueryRows(value: string): KVRow[] {
  const hashIndex = value.indexOf('#')
  const base = hashIndex >= 0 ? value.slice(0, hashIndex) : value
  const queryIndex = base.indexOf('?')
  if (queryIndex < 0) return []
  const query = base.slice(queryIndex + 1)
  if (!query) return []
  return query
    .split('&')
    .filter(part => part !== '')
    .map(part => {
      const eq = part.indexOf('=')
      if (eq < 0) return { key: decodeQueryPart(part), value: '' }
      return {
        key: decodeQueryPart(part.slice(0, eq)),
        value: decodeQueryPart(part.slice(eq + 1)),
      }
    })
}

function serializeQueryRows(rows: KVRow[]): string {
  return rows
    .filter(row => row.key.trim() !== '')
    .map(row => {
      const key = encodeQueryPart(row.key.trim())
      const value = encodeQueryPart(row.value)
      return row.value === '' ? key : `${key}=${value}`
    })
    .join('&')
}

function replaceQuery(value: string, query: string): string {
  const hashIndex = value.indexOf('#')
  const hash = hashIndex >= 0 ? value.slice(hashIndex) : ''
  const base = hashIndex >= 0 ? value.slice(0, hashIndex) : value
  const queryIndex = base.indexOf('?')
  const path = queryIndex >= 0 ? base.slice(0, queryIndex) : base
  return `${path}${query ? `?${query}` : ''}${hash}`
}

export function QueryParamsEditor({
  value,
  onChange,
  variables,
}: {
  value: string
  onChange: (next: string) => void
  variables?: string[]
}) {
  const { t } = useI18n()
  const parsed = useMemo(() => parseQueryRows(value), [value])
  const [rows, setRows] = useState<KVRow[]>(parsed)
  const [bulk, setBulk] = useState(false)
  const [bulkText, setBulkText] = useState('')
  const lastSerializedRef = useRef(serializeQueryRows(parsed))

  useEffect(() => {
    const serialized = serializeQueryRows(parsed)
    if (serialized !== lastSerializedRef.current) {
      setRows(parsed)
      lastSerializedRef.current = serialized
    }
  }, [parsed])

  const update = (next: KVRow[]) => {
    setRows(next)
    const serialized = serializeQueryRows(next)
    lastSerializedRef.current = serialized
    onChange(replaceQuery(value, serialized))
  }

  const openBulk = () => {
    setBulkText(
      rows
        .filter(row => row.key.trim() !== '')
        .map(row => `${row.key}=${row.value}`)
        .join('\n'),
    )
    setBulk(true)
  }

  const applyBulk = () => {
    const next: KVRow[] = []
    for (const rawLine of bulkText.split(/\r?\n/)) {
      let line = rawLine.trim()
      if (!line || line.startsWith('#')) continue
      if (line.startsWith('?')) line = line.slice(1)
      const eq = line.indexOf('=')
      if (eq < 0) {
        next.push({ key: line, value: '' })
      } else {
        const key = line.slice(0, eq).trim()
        if (key) next.push({ key, value: line.slice(eq + 1).trim() })
      }
    }
    update(next)
    setBulk(false)
  }

  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center justify-end gap-1">
        {bulk ? (
          <>
            <button type="button" className="btn btn-xs btn-primary" onClick={applyBulk}>
              {t('cases.fields.applyBulk')}
            </button>
            <button type="button" className="btn btn-xs" onClick={() => setBulk(false)}>
              {t('cases.common.cancel')}
            </button>
          </>
        ) : (
          <button
            type="button"
            className="btn btn-xs"
            title={t('cases.fields.bulkEditQueryTitle')}
            onClick={openBulk}
          >
            {t('cases.fields.bulkEdit')}
          </button>
        )}
      </div>
      {bulk ? (
        <>
          <textarea
            className="textarea mono min-h-[96px] text-[11px]"
            rows={5}
            spellCheck={false}
            placeholder={t('cases.fields.queryBulkPlaceholder')}
            value={bulkText}
            onChange={event => setBulkText(event.target.value)}
          />
          <p className="text-[11px] text-subtle">
            {t('cases.fields.bulkHintKvTemplate')}
          </p>
        </>
      ) : (
        <KVTable
          rows={rows}
          onChange={update}
          withDescription={false}
          keyPlaceholder={t('cases.fields.queryKeyPlaceholder')}
          valuePlaceholder={t('cases.fields.queryValuePlaceholder')}
          emptyHint={t('cases.fields.emptyQuery')}
          templateValues
          variables={variables}
        />
      )}
    </div>
  )
}

/* ---------- 认证助手（Bearer / Basic，自动维护 Authorization 头） ---------- */

type AuthType = 'none' | 'bearer' | 'basic' | 'custom'

function encodeBasicAuth(username: string, password: string): string {
  return encodeBase64Utf8(`${username}:${password}`)
}

function decodeBasicAuth(token: string): { username: string; password: string } {
  try {
    const decoded = decodeBase64Utf8(token.trim())
    const index = decoded.indexOf(':')
    if (index < 0) return { username: decoded, password: '' }
    return { username: decoded.slice(0, index), password: decoded.slice(index + 1) }
  } catch {
    return { username: '', password: '' }
  }
}

export function AuthEditor({
  headers,
  onChange,
  variables,
}: {
  headers: Record<string, string> | undefined
  onChange: (next: Record<string, string>) => void
  variables?: string[]
}) {
  const { t } = useI18n()
  const record = headers ?? {}
  const authEntry = Object.entries(record).find(([key]) => key.toLowerCase() === 'authorization')
  const authKey = authEntry?.[0] ?? 'Authorization'
  const rawValue = authEntry?.[1] ?? ''
  const bearerMatch = /^Bearer\s*(.*)$/i.exec(rawValue)
  const basicMatch = /^Basic\s*(.*)$/i.exec(rawValue)
  const type: AuthType = bearerMatch
    ? 'bearer'
    : basicMatch
      ? 'basic'
      : rawValue
        ? 'custom'
        : 'none'
  const bearerToken = bearerMatch?.[1] ?? ''
  const basic = basicMatch ? decodeBasicAuth(basicMatch[1] ?? '') : { username: '', password: '' }

  const setAuthHeader = (value: string | null) => {
    const next = { ...record }
    if (value === null) {
      for (const key of Object.keys(next)) {
        if (key.toLowerCase() === 'authorization') delete next[key]
      }
    } else {
      next[authKey] = value
    }
    onChange(next)
  }

  const switchType = (nextType: AuthType) => {
    if (nextType === 'none') {
      setAuthHeader(null)
      return
    }
    if (nextType === 'bearer') {
      setAuthHeader(`Bearer ${bearerToken}`)
      return
    }
    if (nextType === 'basic') {
      setAuthHeader(`Basic ${encodeBasicAuth(basic.username, basic.password)}`)
    }
  }

  return (
    <Field label={t('cases.fields.authLabel')} hint={t('cases.fields.authHint')}>
      <div className="flex flex-col gap-2">
        <Select
          className="input h-8"
          value={type}
          onChange={event => switchType(event.target.value as AuthType)}
        >
          <option value="none">{t('cases.fields.authNone')}</option>
          <option value="bearer">Bearer Token</option>
          <option value="basic">Basic Auth</option>
          {type === 'custom' ? <option value="custom">{t('cases.fields.authCustom')}</option> : null}
        </Select>
        {type === 'bearer' ? (
          <TemplateInput
            value={bearerToken}
            onChange={token => setAuthHeader(`Bearer ${token}`)}
            placeholder={t('cases.fields.tokenPlaceholder')}
            variables={variables}
            mono
          />
        ) : null}
        {type === 'basic' ? (
          <div className="grid grid-cols-2 gap-2">
            <input
              className="input h-8 font-mono text-[11px]"
              value={basic.username}
              placeholder={t('cases.fields.username')}
              onChange={event =>
                setAuthHeader(`Basic ${encodeBasicAuth(event.target.value, basic.password)}`)
              }
            />
            <input
              className="input h-8 font-mono text-[11px]"
              value={basic.password}
              placeholder={t('cases.fields.password')}
              onChange={event =>
                setAuthHeader(`Basic ${encodeBasicAuth(basic.username, event.target.value)}`)
              }
            />
          </div>
        ) : null}
        {type === 'custom' ? (
          <p className="text-[11px] text-subtle">
            {t('cases.fields.customAuthHint')}
          </p>
        ) : null}
      </div>
    </Field>
  )
}

/* ---------- 字符串列表 ---------- */

export function StringListEditor({
  items,
  onChange,
  placeholder = translate('cases.fields.listPlaceholder'),
  addLabel = translate('cases.fields.listAdd'),
}: {
  items: string[] | undefined
  onChange: (next: string[]) => void
  placeholder?: string
  addLabel?: string
}) {
  const { t } = useI18n()
  const list = items ?? []
  const patch = (index: number, value: string) => {
    onChange(list.map((item, i) => (i === index ? value : item)))
  }
  return (
    <div className="flex flex-col gap-1.5">
      {list.map((item, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <input
            className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
            value={item}
            placeholder={placeholder}
            onChange={event => patch(index, event.target.value)}
          />
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title={t('cases.fields.remove')}
            onClick={() => onChange(list.filter((_, i) => i !== index))}
          >
            <IconTrash size={12} stroke={1.8} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => onChange([...list, ''])}
      >
        <IconPlus size={12} stroke={1.8} /> {addLabel}
      </button>
    </div>
  )
}

/* ---------- 任意 JSON 值（变量值 / 转换函数参数） ---------- */

function JsonValueInput({
  value,
  onChange,
  placeholder = translate('cases.fields.jsonValuePlaceholder'),
}: {
  value: unknown
  onChange: (next: unknown) => void
  placeholder?: string
}) {
  const [text, setText] = useState(valueToText(value))
  useEffect(() => {
    const parsed = textToValue(text)
    if (JSON.stringify(parsed) !== JSON.stringify(value)) {
      setText(valueToText(value))
    }
    // 只跟随外部值变化，输入过程中不重置光标
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value])
  return (
    <input
      className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
      value={text}
      placeholder={placeholder}
      onChange={event => {
        setText(event.target.value)
        onChange(textToValue(event.target.value))
      }}
    />
  )
}

/* ---------- 流程变量 / SET_VARIABLE ---------- */

export function VariablesEditor({
  variables,
  onChange,
  addLabel = translate('cases.fields.varsAdd'),
  template = false,
  templateVariables,
}: {
  variables: V1FlowVariable[] | undefined
  onChange: (next: V1FlowVariable[]) => void
  addLabel?: string
  /** 值输入启用模板函数补全（环境变量等字符串变量使用） */
  template?: boolean
  templateVariables?: string[]
}) {
  const { t } = useI18n()
  const list = variables ?? []
  const patch = (index: number, part: Partial<V1FlowVariable>) => {
    onChange(list.map((item, i) => (i === index ? { ...item, ...part } : item)))
  }
  return (
    <div className="flex flex-col gap-1.5">
      {list.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
          {t('cases.fields.varsEmpty')}
        </p>
      ) : null}
      {list.map((item, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <input
            className="input h-7 w-[38%] shrink-0 font-mono text-[11px]"
            value={item.name ?? ''}
            placeholder={t('cases.fields.varName')}
            onChange={event => patch(index, { name: event.target.value })}
          />
          {template ? (
            <TemplateInput
              className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
              value={valueToText(item.value)}
              onChange={value => patch(index, { value })}
              variables={templateVariables}
              placeholder={t('cases.fields.varTemplatePlaceholder')}
              mono
            />
          ) : (
            <JsonValueInput value={item.value} onChange={value => patch(index, { value })} />
          )}
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title={t('cases.fields.removeVar')}
            onClick={() => onChange(list.filter((_, i) => i !== index))}
          >
            <IconTrash size={12} stroke={1.8} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => onChange([...list, { name: '', value: '' }])}
      >
        <IconPlus size={12} stroke={1.8} /> {addLabel}
      </button>
    </div>
  )
}

/* ---------- 思考时间 ---------- */

export function ThinkTimeEditor({
  value,
  onChange,
  variables,
}: {
  value: V1FlowThinkTimeConfig | undefined
  onChange: (next: V1FlowThinkTimeConfig | undefined) => void
  variables: string[]
}) {
  const { t } = useI18n()
  const current = value ?? {}
  const patch = (part: Partial<V1FlowThinkTimeConfig>) => {
    onChange({ ...current, ...part })
  }
  return (
    <div className="flex flex-col gap-2">
      <div className="grid grid-cols-2 gap-2">
        <Field label={t('cases.fields.thinkType')}>
          <Select
            className="input h-8"
            value={current.type || 'constant'}
            onChange={event => patch({ type: event.target.value })}
          >
            <option value="constant">{t('cases.fields.thinkConstant')}</option>
            <option value="uniform">{t('cases.fields.thinkUniform')}</option>
            <option value="gaussian">{t('cases.fields.thinkGaussian')}</option>
          </Select>
        </Field>
        <Field label={t('cases.fields.thinkDelay')}>
          <TemplateInput
            value={current.delay ?? ''}
            onChange={next => patch({ delay: next })}
            placeholder={t('cases.fields.thinkDelayPlaceholder')}
            variables={variables}
            mono
          />
        </Field>
      </div>
      {current.type === 'uniform' ? (
        <Field label={t('cases.fields.thinkRange')}>
          <TemplateInput
            value={current.range ?? ''}
            onChange={next => patch({ range: next })}
            placeholder={t('cases.fields.thinkRangePlaceholder')}
            variables={variables}
            mono
          />
        </Field>
      ) : null}
      {current.type === 'gaussian' ? (
        <Field label={t('cases.fields.thinkDeviation')}>
          <TemplateInput
            value={current.deviation ?? ''}
            onChange={next => patch({ deviation: next })}
            placeholder={t('cases.fields.thinkDeviationPlaceholder')}
            variables={variables}
            mono
          />
        </Field>
      ) : null}
      {value ? (
        <button type="button" className="btn btn-xs w-fit btn-ghost" onClick={() => onChange(undefined)}>
          {t('cases.fields.thinkClear')}
        </button>
      ) : null}
    </div>
  )
}

/* ---------- 断言规则 ---------- */

export function VerifyEditor({
  rules,
  onChange,
}: {
  rules: V1FlowVerifyConfig[] | undefined
  onChange: (next: V1FlowVerifyConfig[]) => void
}) {
  return (
    <VerifyRulesEditor
      rules={(rules ?? []) as unknown as VerifyRule[]}
      onChange={next => onChange(next as unknown as V1FlowVerifyConfig[])}
    />
  )
}

/* ---------- 提取器 ---------- */

const EXTRACTOR_TYPES = ['jsonpath', 'regex', 'boundary', 'css', 'header', 'expression']

function TransformsEditor({
  transforms,
  onChange,
}: {
  transforms: V1FlowTransformConfig[] | undefined
  onChange: (next: V1FlowTransformConfig[]) => void
}) {
  const { t } = useI18n()
  const list = transforms ?? []
  const patch = (index: number, part: Partial<V1FlowTransformConfig>) => {
    onChange(list.map((item, i) => (i === index ? { ...item, ...part } : item)))
  }
  return (
    <div className="flex flex-col gap-1.5 rounded-[8px] border border-dashed border-border p-2">
      <span className="text-[11px] text-subtle">{t('cases.fields.transformsHint')}</span>
      {list.map((item, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <input
            className="input h-7 w-24 shrink-0 font-mono text-[11px]"
            value={item.function ?? ''}
            placeholder={t('cases.fields.funcName')}
            onChange={event => patch(index, { function: event.target.value })}
          />
          <input
            className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
            value={item.template ?? ''}
            placeholder={t('cases.fields.funcTemplate')}
            onChange={event => patch(index, { template: event.target.value })}
          />
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title={t('cases.fields.removeTransform')}
            onClick={() => onChange(list.filter((_, i) => i !== index))}
          >
            <IconTrash size={12} stroke={1.8} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => onChange([...list, { function: '', template: '' }])}
      >
        <IconPlus size={12} stroke={1.8} /> {t('cases.fields.addTransform')}
      </button>
    </div>
  )
}

export function ExtractorFields({
  value,
  onChange,
  variables,
}: {
  value: V1FlowExtractorConfig
  onChange: (next: V1FlowExtractorConfig) => void
  variables: string[]
}) {
  const { t } = useI18n()
  const patch = (part: Partial<V1FlowExtractorConfig>) => onChange({ ...value, ...part })
  const type = (value.type || 'jsonpath').toLowerCase()
  return (
    <div className="flex flex-col gap-2">
      <div className="grid grid-cols-2 gap-2">
        <Field label={t('cases.fields.extractorVarName')} required>
          <TemplateInput
            value={value.name ?? ''}
            onChange={next => patch({ name: next })}
            placeholder={t('cases.fields.extractorVarPlaceholder')}
            variables={variables}
            mono
          />
        </Field>
        <Field label={t('cases.fields.extractorSource')}>
          <Select
            className="input h-8"
            value={value.source || 'response'}
            onChange={event => patch({ source: event.target.value })}
          >
            <option value="response">{t('cases.fields.extractorSourceResponse')}</option>
            <option value="request">{t('cases.fields.extractorSourceRequest')}</option>
          </Select>
        </Field>
        <Field label={t('cases.fields.extractorType')}>
          <Select className="input h-8" value={type} onChange={event => patch({ type: event.target.value.toUpperCase() })}>
            {EXTRACTOR_TYPES.map(item => (
              <option key={item} value={item}>
                {item.toUpperCase()}
              </option>
            ))}
          </Select>
        </Field>
        {type === 'jsonpath' ? (
          <Field label="JSONPath">
            <input
              className="input h-8 font-mono text-[11px]"
              value={value.jsonpath ?? ''}
              placeholder="$.data.token"
              onChange={event => patch({ jsonpath: event.target.value })}
            />
          </Field>
        ) : null}
      </div>
      {type === 'regex' ? (
        <Field label={t('cases.fields.regexExpr')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.regex ?? ''}
            placeholder={'"token":"(.*?)"'}
            onChange={event => patch({ regex: event.target.value })}
          />
        </Field>
      ) : null}
      {type === 'boundary' ? (
        <div className="grid grid-cols-2 gap-2">
          <Field label={t('cases.fields.leftBoundary')}>
            <input
              className="input h-8 font-mono text-[11px]"
              value={value.left_boundary ?? ''}
              placeholder={t('cases.fields.leftBoundaryPlaceholder')}
              onChange={event => patch({ left_boundary: event.target.value })}
            />
          </Field>
          <Field label={t('cases.fields.rightBoundary')}>
            <input
              className="input h-8 font-mono text-[11px]"
              value={value.right_boundary ?? ''}
              placeholder={t('cases.fields.rightBoundaryPlaceholder')}
              onChange={event => patch({ right_boundary: event.target.value })}
            />
          </Field>
        </div>
      ) : null}
      {type === 'css' ? (
        <div className="grid grid-cols-2 gap-2">
          <Field label={t('cases.fields.cssSelector')} hint={t('cases.fields.cssSelectorHint')}>
            <input
              className="input h-8 font-mono text-[11px]"
              value={value.selector ?? ''}
              placeholder="input[name=csrf_token]"
              onChange={event => patch({ selector: event.target.value })}
            />
          </Field>
          <Field label={t('cases.fields.cssAttribute')}>
            <input
              className="input h-8 font-mono text-[11px]"
              value={value.attribute ?? ''}
              placeholder={t('cases.fields.cssAttributePlaceholder')}
              onChange={event => patch({ attribute: event.target.value })}
            />
          </Field>
        </div>
      ) : null}
      {type === 'header' ? (
        <Field label={t('cases.fields.headerName')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.header ?? ''}
            placeholder="X-Token"
            onChange={event => patch({ header: event.target.value })}
          />
        </Field>
      ) : null}
      {type === 'expression' ? (
        <Field label={t('cases.fields.expressionTemplate')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.expression ?? ''}
            placeholder="{{.response.body.id}}"
            onChange={event => patch({ expression: event.target.value })}
          />
        </Field>
      ) : null}
      <div className="grid grid-cols-2 gap-2">
        {type === 'regex' || type === 'boundary' || type === 'css' ? (
          <Field label={t('cases.fields.matchNumber')}>
            <input
              className="input h-8"
              type="number"
              min={0}
              value={value.match_number ?? 0}
              onChange={event => patch({ match_number: Number(event.target.value) || 0 })}
            />
          </Field>
        ) : null}
        <Field label={t('cases.fields.defaultValue')}>
          <TemplateInput
            value={value.default ?? ''}
            onChange={next => patch({ default: next })}
            placeholder={t('cases.fields.defaultValuePlaceholder')}
            variables={variables}
            mono
          />
        </Field>
      </div>
      <TransformsEditor
        transforms={value.transforms}
        onChange={transforms => patch({ transforms })}
      />
    </div>
  )
}

export function ExtractorsEditor({
  extractors,
  onChange,
  variables,
}: {
  extractors: V1FlowExtractorConfig[] | undefined
  onChange: (next: V1FlowExtractorConfig[]) => void
  variables: string[]
}) {
  const { t } = useI18n()
  const list = extractors ?? []
  const patch = (index: number, next: V1FlowExtractorConfig) => {
    onChange(list.map((item, i) => (i === index ? next : item)))
  }
  return (
    <div className="flex flex-col gap-2">
      {list.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
          {t('cases.fields.extractorsEmpty')}
        </p>
      ) : null}
      {list.map((item, index) => (
        <div key={index} className="rounded-[8px] border border-border bg-background p-2.5">
          <div className="mb-2 flex items-center justify-between">
            <span className="text-[11px] font-medium text-muted-fg">{t('cases.fields.extractorN', { index: index + 1 })}</span>
            <button
              type="button"
              className="btn btn-xs btn-ghost"
              title={t('cases.fields.removeExtractor')}
              onClick={() => onChange(list.filter((_, i) => i !== index))}
            >
              <IconTrash size={12} stroke={1.8} />
            </button>
          </div>
          <ExtractorFields value={item} onChange={next => patch(index, next)} variables={variables} />
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() =>
          onChange([
            ...list,
            { name: '', source: 'response', type: 'jsonpath', jsonpath: '$.data' },
          ])
        }
      >
        <IconPlus size={12} stroke={1.8} /> {t('cases.fields.addExtractor')}
      </button>
    </div>
  )
}

/* ---------- 前后置处理器（SQL / Redis / Kafka） ---------- */

export function ProcessorsEditor({
  processors,
  onChange,
  variables,
}: {
  processors: V1FlowProcessorConfig[] | undefined
  onChange: (next: V1FlowProcessorConfig[]) => void
  variables: string[]
}) {
  const { t } = useI18n()
  const list = processors ?? []
  const patch = (index: number, part: Partial<V1FlowProcessorConfig>) => {
    onChange(list.map((item, i) => (i === index ? { ...item, ...part } : item)))
  }
  return (
    <div className="flex flex-col gap-2">
      {list.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
          {t('cases.fields.processorsEmpty')}
        </p>
      ) : null}
      {list.map((item, index) => {
        const type = (item.type || 'sql').toLowerCase()
        return (
          <div key={index} className="flex flex-col gap-2 rounded-[8px] border border-border bg-background p-2.5">
            <div className="flex items-center justify-between">
              <span className="text-[11px] font-medium text-muted-fg">{t('cases.fields.processorN', { index: index + 1 })}</span>
              <button
                type="button"
                className="btn btn-xs btn-ghost"
                title={t('cases.fields.removeProcessor')}
                onClick={() => onChange(list.filter((_, i) => i !== index))}
              >
                <IconTrash size={12} stroke={1.8} />
              </button>
            </div>
            <div className="grid grid-cols-2 gap-2">
              <Field label={t('cases.fields.name')}>
                <TemplateInput
                  value={item.name ?? ''}
                  onChange={next => patch(index, { name: next })}
                  placeholder={t('cases.fields.processorNamePlaceholder')}
                  variables={variables}
                />
              </Field>
              <Field label={t('cases.fields.type')}>
                <Select
                  className="input h-8"
                  value={type}
                  onChange={event => patch(index, { type: event.target.value })}
                >
                  <option value="sql">sql</option>
                  <option value="redis">redis</option>
                  <option value="kafka">kafka</option>
                </Select>
              </Field>
              <Field label={t('cases.fields.connectionName')}>
                <TemplateInput
                  value={item.connection ?? ''}
                  onChange={next => patch(index, { connection: next })}
                  placeholder={t('cases.fields.connectionPlaceholder')}
                  variables={variables}
                  mono
                />
              </Field>
              <Field label={t('cases.fields.outputVar')}>
                <TemplateInput
                  value={item.output ?? ''}
                  onChange={next => patch(index, { output: next })}
                  placeholder={t('cases.fields.outputPlaceholder')}
                  variables={variables}
                  mono
                />
              </Field>
            </div>
            {type === 'sql' ? (
              <>
                <Field label={t('cases.fields.sqlQuery')}>
                  <TemplateTextarea
                    value={item.query ?? ''}
                    onChange={next => patch(index, { query: next })}
                    placeholder="SELECT id FROM orders LIMIT 1"
                    variables={variables}
                    rows={3}
                    mono
                  />
                </Field>
                <Field label={t('cases.fields.maxRows')}>
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={item.max_rows ?? 0}
                    onChange={event => patch(index, { max_rows: Number(event.target.value) || 0 })}
                  />
                </Field>
              </>
            ) : null}
            {type === 'redis' ? (
              <>
                <Field label={t('cases.fields.redisCommand')}>
                  <TemplateInput
                    value={item.command ?? ''}
                    onChange={next => patch(index, { command: next })}
                    placeholder="GET / SET / HGET"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label={t('cases.fields.redisArgs')}>
                  <StringListEditor
                    items={item.args}
                    onChange={args => patch(index, { args })}
                    placeholder={t('cases.fields.redisArgPlaceholder')}
                    addLabel={t('cases.fields.addArg')}
                  />
                </Field>
              </>
            ) : null}
            {type === 'kafka' ? (
              <div className="grid grid-cols-2 gap-2">
                <Field label={t('cases.fields.mode')}>
                  <Select
                    className="input h-8"
                    value={item.mode || 'produce'}
                    onChange={event => patch(index, { mode: event.target.value })}
                  >
                    <option value="produce">{t('cases.fields.modeProduce')}</option>
                    <option value="consume">{t('cases.fields.modeConsume')}</option>
                  </Select>
                </Field>
                <Field label="Topic">
                  <TemplateInput
                    value={item.topic ?? ''}
                    onChange={next => patch(index, { topic: next })}
                    placeholder={t('cases.fields.topicPlaceholder')}
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label={t('cases.fields.messageKey')}>
                  <TemplateInput
                    value={item.key ?? ''}
                    onChange={next => patch(index, { key: next })}
                    placeholder="key"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label={t('cases.fields.messageBody')}>
                  <TemplateInput
                    value={item.value ?? ''}
                    onChange={next => patch(index, { value: next })}
                    placeholder={t('cases.fields.messageBody')}
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label={t('cases.fields.readCount')}>
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={item.read_count ?? 0}
                    onChange={event => patch(index, { read_count: Number(event.target.value) || 0 })}
                  />
                </Field>
              </div>
            ) : null}
            <div className="grid grid-cols-2 gap-2">
              <Field label={t('cases.fields.timeout')}>
                <input
                  className="input h-8 font-mono text-[11px]"
                  value={item.timeout ?? ''}
                  placeholder={t('cases.fields.timeoutPlaceholder')}
                  onChange={event => patch(index, { timeout: event.target.value })}
                />
              </Field>
              <Field label={t('cases.fields.onError')}>
                <Select
                  className="input h-8"
                  value={item.on_error || ''}
                  onChange={event => patch(index, { on_error: event.target.value })}
                >
                  <option value="">{t('cases.fields.onErrorDefault')}</option>
                  <option value="fail">{t('cases.fields.onErrorFail')}</option>
                  <option value="ignore">{t('cases.fields.onErrorIgnore')}</option>
                </Select>
              </Field>
            </div>
            <label className="flex items-center gap-2 text-[11px] text-muted-fg">
              <input
                type="checkbox"
                className="size-3.5 accent-[var(--primary)]"
                checked={item.enabled !== false}
                onChange={event => patch(index, { enabled: event.target.checked })}
              />
              {t('cases.fields.processorEnabled')}
            </label>
          </div>
        )
      })}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => onChange([...list, { type: 'sql', enabled: true }])}
      >
        <IconPlus size={12} stroke={1.8} /> {t('cases.fields.addProcessor')}
      </button>
    </div>
  )
}

/* ---------- 脚本钩子 ---------- */

/** 脚本快捷模板（参考 Hoppscotch 的 pre-request snippet 思路，按 go-stress JS API 改写） */
const REQUEST_SCRIPT_SNIPPETS: Array<{ labelKey: string; titleKey: string; code: string }> = [
  {
    labelKey: 'cases.fields.snippet.randomVar.label',
    titleKey: 'cases.fields.snippet.randomVar.title',
    code: 'vars.traceId = randomString(16)',
  },
  {
    labelKey: 'cases.fields.snippet.timestamp.label',
    titleKey: 'cases.fields.snippet.timestamp.title',
    code: 'vars.ts = timestamp()',
  },
  {
    labelKey: 'cases.fields.snippet.uuid.label',
    titleKey: 'cases.fields.snippet.uuid.title',
    code: 'vars.requestId = uuid()',
  },
  {
    labelKey: 'cases.fields.snippet.header.label',
    titleKey: 'cases.fields.snippet.header.title',
    code: 'req.headers["X-Trace-Id"] = vars.traceId || randomString(16)',
  },
  {
    labelKey: 'cases.fields.snippet.hmac.label',
    titleKey: 'cases.fields.snippet.hmac.title',
    code: 'vars.sign = hmacSHA256(vars.secret || "", req.method + req.url + (req.body || ""))',
  },
  {
    labelKey: 'cases.fields.snippet.prefetchToken.label',
    titleKey: 'cases.fields.snippet.prefetchToken.title',
    code: `var r = http("POST", vars.authUrl || "http://127.0.0.1:8080/login", {"Content-Type": "application/json"}, JSON.stringify({username: vars.username, password: vars.password}));
if (r.error) throw new Error(r.error);
vars.token = jsonPath(r.body, "$.token") || ""`,
  },
]

const RESPONSE_SCRIPT_SNIPPETS: Array<{ labelKey: string; titleKey: string; code: string }> = [
  {
    labelKey: 'cases.fields.snippet.status.label',
    titleKey: 'cases.fields.snippet.status.title',
    code: 'if (resp.status >= 400) throw new Error("HTTP " + resp.status + ": " + resp.body)',
  },
  {
    labelKey: 'cases.fields.snippet.extract.label',
    titleKey: 'cases.fields.snippet.extract.title',
    code: 'vars.token = jsonPath(resp.body, "$.token") || ""',
  },
  {
    labelKey: 'cases.fields.snippet.readHeader.label',
    titleKey: 'cases.fields.snippet.readHeader.title',
    code: 'vars.serverTime = resp.headers["Date"] || ""',
  },
  {
    labelKey: 'cases.fields.snippet.duration.label',
    titleKey: 'cases.fields.snippet.duration.title',
    code: 'log("duration_ms=" + resp.duration_ms)',
  },
  {
    labelKey: 'cases.fields.snippet.saveStatus.label',
    titleKey: 'cases.fields.snippet.saveStatus.title',
    code: 'vars.lastStatus = String(resp.status)',
  },
]

function appendScriptSnippet(current: string, snippet: string): string {
  const trimmed = current.trimEnd()
  return trimmed ? `${trimmed}\n${snippet}` : snippet
}

function ScriptSnippetRow({
  snippets,
  onPick,
}: {
  snippets: Array<{ labelKey: string; titleKey: string; code: string }>
  onPick: (code: string) => void
}) {
  const { t } = useI18n()
  return (
    <div className="flex flex-wrap items-center gap-1">
      <span className="text-[11px] text-subtle">{t('cases.fields.quickSnippets')}</span>
      {snippets.map(snippet => (
        <button
          key={snippet.labelKey}
          type="button"
          className="btn btn-xs"
          title={`${t(snippet.titleKey)}\n${snippet.code}`}
          onClick={() => onPick(snippet.code)}
        >
          {t(snippet.labelKey)}
        </button>
      ))}
    </div>
  )
}

export function ScriptFields({
  value,
  onChange,
  variables,
}: {
  value: V1FlowScriptConfig
  onChange: (next: V1FlowScriptConfig) => void
  variables: string[]
}) {
  const { t } = useI18n()
  const patch = (part: Partial<V1FlowScriptConfig>) => onChange({ ...value, ...part })
  const exec = value.exec ?? { command: [], env: {} }
  return (
    <div className="flex flex-col gap-2">
      <div className="grid grid-cols-2 gap-2">
        <Field label={t('cases.fields.scriptEngine')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.engine ?? ''}
            placeholder="go / lua / js"
            onChange={event => patch({ engine: event.target.value })}
          />
        </Field>
        <Field label={t('cases.fields.timeout')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.timeout ?? ''}
            placeholder={t('cases.fields.timeoutPlaceholder')}
            onChange={event => patch({ timeout: event.target.value })}
          />
        </Field>
      </div>
      <ScriptSnippetRow
        snippets={REQUEST_SCRIPT_SNIPPETS}
        onPick={code =>
          patch({
            request: appendScriptSnippet(value.request ?? '', code),
            ...(value.engine ? {} : { engine: 'js' }),
          })
        }
      />
      <Field label={t('cases.fields.requestHookScript')} hint={t('cases.fields.requestHookHint')}>
        <TemplateTextarea
          value={value.request ?? ''}
          onChange={next => patch({ request: next })}
          placeholder={t('cases.fields.scriptContentPlaceholder')}
          variables={variables}
          rows={3}
          mono
        />
      </Field>
      <ScriptSnippetRow
        snippets={RESPONSE_SCRIPT_SNIPPETS}
        onPick={code =>
          patch({
            response: appendScriptSnippet(value.response ?? '', code),
            ...(value.engine ? {} : { engine: 'js' }),
          })
        }
      />
      <Field label={t('cases.fields.responseHookScript')} hint={t('cases.fields.responseHookHint')}>
        <TemplateTextarea
          value={value.response ?? ''}
          onChange={next => patch({ response: next })}
          placeholder={t('cases.fields.scriptContentPlaceholder')}
          variables={variables}
          rows={3}
          mono
        />
      </Field>
      <div className="grid grid-cols-2 gap-2">
        <Field label={t('cases.fields.requestScriptFile')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.file ?? ''}
            placeholder={t('cases.fields.relativePath')}
            onChange={event => patch({ file: event.target.value })}
          />
        </Field>
        <Field label={t('cases.fields.responseScriptFile')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.response_file ?? ''}
            placeholder={t('cases.fields.relativePath')}
            onChange={event => patch({ response_file: event.target.value })}
          />
        </Field>
        <Field label={t('cases.fields.tickInterval')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.tick ?? ''}
            placeholder={t('cases.fields.tickPlaceholder')}
            onChange={event => patch({ tick: event.target.value })}
          />
        </Field>
        <Field label={t('cases.fields.tickFile')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.on_tick_file ?? ''}
            placeholder={t('cases.fields.relativePath')}
            onChange={event => patch({ on_tick_file: event.target.value })}
          />
        </Field>
      </div>
      <Field label={t('cases.fields.tickContent')}>
        <TemplateTextarea
          value={value.on_tick ?? ''}
          onChange={next => patch({ on_tick: next })}
          placeholder={t('cases.fields.tickContentPlaceholder')}
          variables={variables}
          rows={2}
          mono
        />
      </Field>
      <Field label={t('cases.fields.execCommand')} hint={t('cases.fields.execCommandHint')}>
        <div className="flex flex-col gap-1.5">
          {exec.command?.map((line, index) => (
            <div key={index} className="flex items-center gap-1.5">
              <input
                className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
                value={line}
                onChange={event =>
                  patch({
                    exec: {
                      ...exec,
                      command: (exec.command ?? []).map((item, i) => (i === index ? event.target.value : item)),
                    },
                  })
                }
              />
              <button
                type="button"
                className="btn btn-xs btn-ghost"
                onClick={() =>
                  patch({
                    exec: { ...exec, command: (exec.command ?? []).filter((_, i) => i !== index) },
                  })
                }
              >
                <IconTrash size={12} stroke={1.8} />
              </button>
            </div>
          ))}
          <button
            type="button"
            className="btn btn-xs w-fit"
            onClick={() =>
              patch({ exec: { ...exec, command: [...(exec.command ?? []), ''] } })
            }
          >
            <IconPlus size={12} stroke={1.8} /> {t('cases.fields.addCommandArg')}
          </button>
        </div>
      </Field>
      <Field label={t('cases.fields.execEnv')}>
        <RecordEditor
          value={exec.env}
          onChange={env => patch({ exec: { ...exec, env } })}
          keyPlaceholder={t('cases.fields.varName')}
          valuePlaceholder={t('cases.fields.valuePlaceholder')}
          emptyHint={t('cases.fields.emptyEnv')}
        />
      </Field>
    </div>
  )
}

/* ---------- 混沌注入 ---------- */

export function ChaosFields({
  value,
  onChange,
}: {
  value: V1FlowChaosConfig
  onChange: (next: V1FlowChaosConfig) => void
}) {
  const { t } = useI18n()
  const patch = (part: Partial<V1FlowChaosConfig>) => onChange({ ...value, ...part })
  return (
    <div className="flex flex-col gap-2">
      <label className="flex items-center gap-2 text-xs text-muted-fg">
        <input
          type="checkbox"
          className="size-3.5 accent-[var(--primary)]"
          checked={value.enabled ?? false}
          onChange={event => patch({ enabled: event.target.checked })}
        />
        {t('cases.fields.chaosEnabled')}
      </label>
      <div className="grid grid-cols-2 gap-2">
        <Field label={t('cases.fields.chaosLatency')} hint={t('cases.fields.chaosLatencyHint')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.latency ?? ''}
            placeholder="0s"
            onChange={event => patch({ latency: event.target.value })}
          />
        </Field>
        <Field label={t('cases.fields.chaosJitter')}>
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.jitter ?? ''}
            placeholder="0s"
            onChange={event => patch({ jitter: event.target.value })}
          />
        </Field>
        <Field label={t('cases.fields.chaosErrorRate')}>
          <input
            className="input h-8"
            type="number"
            min={0}
            max={1}
            step={0.05}
            value={value.error_rate ?? 0}
            onChange={event => patch({ error_rate: Number(event.target.value) || 0 })}
          />
        </Field>
        <Field label={t('cases.fields.chaosDropRate')}>
          <input
            className="input h-8"
            type="number"
            min={0}
            max={1}
            step={0.05}
            value={value.drop_rate ?? 0}
            onChange={event => patch({ drop_rate: Number(event.target.value) || 0 })}
          />
        </Field>
      </div>
      <Field label={t('cases.fields.chaosErrorMessage')}>
        <input
          className="input h-8"
          value={value.error_message ?? ''}
          placeholder={t('cases.fields.chaosErrorPlaceholder')}
          onChange={event => patch({ error_message: event.target.value })}
        />
      </Field>
    </div>
  )
}
