import { Select } from '@/components/select'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { IconAlertTriangle, IconBraces, IconChevronDown, IconChevronRight, IconClipboard, IconCopy, IconDownload, IconPlus, IconSearch, IconSend, IconTrash } from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import type { CaseDebugResult, CaseExtractorResult, CasePreviewExtractor, CasePreviewProcessor, Folder } from '@/lib/api'
import { JsonTree } from '@/components/json-tree'
import { Drawer } from '@/components/drawer'
import { useI18n } from '@/lib/i18n'
import {
  CODE_LANGS,
  EMPTY_FORM_ROW,
  EMPTY_ROW,
  basicHeader,
  cookieHeaderFrom,
  generateCode,
  parseSetCookies,
  prettyBody,
  statusClass,
  type CodeLang,
  type CodeRequest,
  type FormRow,
  type KVRow,
} from '../hooks/debug-request'

export function KVEditor({
  rows,
  onChange,
  keyPlaceholder,
  valuePlaceholder,
  showEncode = false,
}: {
  rows: KVRow[]
  onChange: (rows: KVRow[]) => void
  keyPlaceholder: string
  valuePlaceholder: string
  showEncode?: boolean
}) {
  const { t } = useI18n()
  const [batchOpen, setBatchOpen] = useState(false)
  const [batchText, setBatchText] = useState('')

  /** 批量添加：按「参数名:参数值」逐行解析，同名以最后一条为准 */
  const applyBatch = () => {
    const next = rows.filter(row => row.key.trim() || row.value)
    const index = new Map(next.map((row, i) => [row.key.trim(), i]))
    let added = 0
    for (const line of batchText.split('\n')) {
      const text = line.trim()
      if (!text) continue
      const at = text.indexOf(':')
      if (at <= 0) continue
      const key = text.slice(0, at).trim()
      const value = text.slice(at + 1).trim()
      const existing = index.get(key)
      if (existing === undefined) {
        index.set(key, next.length)
        next.push({ key, value, encode: true })
        added++
      } else {
        next[existing] = { ...next[existing], value }
      }
    }
    onChange(next.length > 0 ? next : [{ ...EMPTY_ROW }])
    setBatchText('')
    setBatchOpen(false)
    toast.success(added > 0 ? t('cases.kv.addedRows', { count: added }) : t('cases.kv.updatedBatch'))
  }

  return (
    <div className="flex max-w-3xl flex-col gap-1.5">
      {rows.map((row, index) => (
        <div key={index} className="flex items-center gap-2">
          <input
            className="input h-8 flex-1 font-mono text-xs"
            value={row.key}
            placeholder={keyPlaceholder}
            onChange={event =>
              onChange(rows.map((item, i) => (i === index ? { ...item, key: event.target.value } : item)))
            }
          />
          <input
            className="input h-8 flex-1 font-mono text-xs"
            value={row.value}
            placeholder={valuePlaceholder}
            onChange={event =>
              onChange(rows.map((item, i) => (i === index ? { ...item, value: event.target.value } : item)))
            }
          />
          {showEncode ? (
            <label className="flex shrink-0 items-center gap-1 text-[11px] text-subtle">
              <input
                type="checkbox"
                checked={row.encode !== false}
                onChange={event =>
                  onChange(rows.map((item, i) => (i === index ? { ...item, encode: event.target.checked } : item)))
                }
              />
              {t('cases.kv.encode')}
            </label>
          ) : null}
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title={t('cases.kv.deleteRow')}
            onClick={() => onChange(rows.filter((_, i) => i !== index))}
          >
            <IconTrash size={13} stroke={1.8} />
          </button>
        </div>
      ))}
      <div className="flex items-center gap-2">
        <button type="button" className="btn btn-xs" onClick={() => onChange([...rows, { ...EMPTY_ROW }])}>
          <IconPlus size={13} stroke={1.8} /> {t('cases.kv.addRow')}
        </button>
        <button type="button" className="btn btn-xs btn-ghost" onClick={() => setBatchOpen(open => !open)}>
          {t('cases.kv.batchAdd')}
        </button>
      </div>
      {batchOpen ? (
        <div className="flex flex-col gap-1.5 rounded-[8px] border border-border p-2">
          <textarea
            className="input min-h-[90px] w-full font-mono text-[11px]"
            value={batchText}
            onChange={event => setBatchText(event.target.value)}
            placeholder={t('cases.kv.batchPlaceholder')}
          />
          <div className="flex items-center gap-2">
            <button type="button" className="btn btn-xs btn-primary" onClick={applyBatch}>
              {t('cases.kv.apply')}
            </button>
            <button type="button" className="btn btn-xs btn-ghost" onClick={() => setBatchOpen(false)}>
              {t('cases.common.cancel')}
            </button>
            <span className="text-[11px] text-subtle">{t('cases.kv.batchHint')}</span>
          </div>
        </div>
      ) : null}
    </div>
  )
}

/** 表单编辑器：form-data / urlencoded 的参数表，列与 v3 对齐 */
export function FormTable({ rows, onChange }: { rows: FormRow[]; onChange: (rows: FormRow[]) => void }) {
  const { t } = useI18n()
  const patch = (index: number, field: keyof FormRow, value: string) => {
    onChange(rows.map((row, i) => (i === index ? { ...row, [field]: value } : row)))
  }
  return (
    <div className="flex flex-col gap-1.5">
      <div className="overflow-hidden rounded-[8px] border border-border">
        <table className="gs-table">
          <thead>
            <tr>
              <th>{t('cases.form.colName')}</th>
              <th>{t('cases.form.colType')}</th>
              <th>{t('cases.form.colValue')}</th>
              <th>{t('cases.form.colDesc')}</th>
              <th style={{ width: 40 }} />
            </tr>
          </thead>
          <tbody>
            {rows.map((row, index) => (
              <tr key={index}>
                <td>
                  <input
                    className="input h-7 w-full font-mono text-[11px]"
                    value={row.key}
                    onChange={event => patch(index, 'key', event.target.value)}
                  />
                </td>
                <td>
                  <Select
                    className="input h-7 text-[11px]"
                    value={row.type}
                    onChange={event => patch(index, 'type', event.target.value)}
                  >
                    {['string', 'integer', 'number', 'array', 'json'].map(item => (
                      <option key={item} value={item}>
                        {item}
                      </option>
                    ))}
                  </Select>
                </td>
                <td>
                  <input
                    className="input h-7 w-full font-mono text-[11px]"
                    value={row.value}
                    onChange={event => patch(index, 'value', event.target.value)}
                  />
                </td>
                <td>
                  <input
                    className="input h-7 w-full text-[11px]"
                    value={row.description}
                    onChange={event => patch(index, 'description', event.target.value)}
                  />
                </td>
                <td>
                  <button
                    type="button"
                    className="btn btn-xs btn-ghost"
                    title={t('cases.kv.deleteRow')}
                    onClick={() => onChange(rows.filter((_, i) => i !== index))}
                  >
                    <IconTrash size={12} stroke={1.8} />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <button type="button" className="btn btn-xs w-fit" onClick={() => onChange([...rows, { ...EMPTY_FORM_ROW }])}>
        <IconPlus size={13} stroke={1.8} /> {t('cases.kv.addRow')}
      </button>
    </div>
  )
}

/** JSON 请求体的树形展开：对齐 v3 请求体里的「展开 json 子节点」 */
export function JsonTreeBody({ value }: { value: string }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  if (!value.trim()) return null
  let parsed: unknown
  try {
    parsed = JSON.parse(value)
  } catch {
    return <p className="text-[11px] text-warning">{t('cases.jsonTree.invalid')}</p>
  }
  return (
    <div className="rounded-[8px] border border-border">
      <button
        type="button"
        className="flex w-full items-center gap-1 px-2 py-1 text-[11px] text-muted-fg"
        onClick={() => setOpen(current => !current)}
      >
        {open ? <IconChevronDown size={12} stroke={1.8} /> : <IconChevronRight size={12} stroke={1.8} />}
        <IconBraces size={12} stroke={1.8} /> {t('cases.jsonTree.children')}
      </button>
      {open ? (
        <div className="max-h-56 overflow-auto border-t border-border px-2 py-1.5 font-mono text-[11px]">
          <JsonNode value={parsed} name="" depth={0} />
        </div>
      ) : null}
    </div>
  )
}

/** 递归渲染 JSON 节点：只读展示，避免和左侧编辑器抢焦点 */
export function JsonNode({ value, name, depth }: { value: unknown; name: string; depth: number }) {
  const pad = { paddingLeft: `${depth * 12}px` }
  if (value === null || typeof value !== 'object') {
    return (
      <div style={pad} className="whitespace-pre-wrap break-all">
        <span className="text-muted-fg">{name ? `${name}: ` : ''}</span>
        <span>{JSON.stringify(value)}</span>
      </div>
    )
  }
  const entries = Array.isArray(value)
    ? value.map((item, index) => [String(index), item] as const)
    : Object.entries(value as Record<string, unknown>)
  return (
    <div>
      <div style={pad} className="text-muted-fg">
        {name ? `${name}: ` : ''}
        {Array.isArray(value) ? `[${entries.length}]` : `{${entries.length}}`}
      </div>
      {entries.map(([key, item]) => (
        <JsonNode key={key} value={item} name={key} depth={depth + 1} />
      ))}
    </div>
  )
}

/** YAML 标量格式化：生成可直接粘进用例的断言 / 提取器片段 */
function yamlScalar(value: unknown): string {
  if (value === null || value === undefined) return 'null'
  if (typeof value === 'string') return JSON.stringify(value)
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  return JSON.stringify(value)
}

function extractorVarName(path: string): string {
  const last = path.split(/[.[\]]/).filter(Boolean).pop() ?? 'value'
  const cleaned = last.replace(/[^A-Za-z0-9_]/g, '_')
  return /^\d/.test(cleaned) ? `v_${cleaned}` : cleaned || 'value'
}

function assertionSnippet(path: string, value: unknown): string {
  return [
    '- type: jsonpath',
    `  jsonpath: ${path}`,
    '  operator: eq',
    `  expect: ${yamlScalar(value)}`,
  ].join('\n')
}

function extractorSnippet(path: string): string {
  return ['- name: ' + extractorVarName(path), '  type: jsonpath', `  jsonpath: ${path}`].join('\n')
}

/** 响应体搜索高亮：大小写不敏感，保留原始换行 */
function highlightText(text: string, keyword: string): ReactNode {
  if (!keyword) return text
  const lower = text.toLowerCase()
  const needle = keyword.toLowerCase()
  const nodes: ReactNode[] = []
  let cursor = 0
  let index = lower.indexOf(needle)
  let key = 0
  while (index >= 0) {
    if (index > cursor) nodes.push(text.slice(cursor, index))
    nodes.push(
      <mark key={key++} className="rounded px-0.5 text-inherit" style={{ background: 'var(--warning-soft)' }}>
        {text.slice(index, index + keyword.length)}
      </mark>,
    )
    cursor = index + keyword.length
    index = lower.indexOf(needle, cursor)
  }
  if (cursor < text.length) nodes.push(text.slice(cursor))
  return nodes
}

function countMatches(text: string, keyword: string): number {
  if (!keyword) return 0
  const lower = text.toLowerCase()
  const needle = keyword.toLowerCase()
  let count = 0
  let index = lower.indexOf(needle)
  while (index >= 0) {
    count++
    index = lower.indexOf(needle, index + needle.length)
  }
  return count
}

/** 响应体展示：原文 / JSON 树 / HTML 预览，支持搜索、复制、下载与从节点生成断言 / 提取器片段 */
export function ResponseBodyView({ body, contentType }: { body?: string; contentType?: string }) {
  const { t } = useI18n()
  const [mode, setMode] = useState<'raw' | 'tree' | 'preview'>('raw')
  const [picked, setPicked] = useState('')
  const [pickedValue, setPickedValue] = useState<unknown>(undefined)
  const [keyword, setKeyword] = useState('')
  const text = body ?? ''

  // 只有合法 JSON 才提供树视图：非 JSON 响应切过去只会看到解析失败的提示
  const isJSON = useMemo(() => {
    if (!text.trim()) return false
    try {
      JSON.parse(text)
      return true
    } catch {
      return false
    }
  }, [text])

  const isHTML = useMemo(
    () => Boolean(contentType?.toLowerCase().includes('text/html')) || /^<!doctype html|<html[\s>]/i.test(text.trim()),
    [contentType, text],
  )

  const pretty = useMemo(() => prettyBody(text), [text])
  const matches = useMemo(() => countMatches(pretty, keyword.trim()), [pretty, keyword])

  const copyPath = async (path: string, value: unknown) => {
    setPicked(path)
    setPickedValue(value)
    try {
      await navigator.clipboard.writeText(path)
      toast.success(t('cases.response.copiedPath', { path }), { description: t('cases.response.copiedPathDesc') })
    } catch {
      toast.error(t('cases.response.copyFailed'), { description: t('cases.response.copyFailedPathDesc', { path }) })
    }
  }

  const copySnippet = async (label: string, content: string) => {
    try {
      await navigator.clipboard.writeText(content)
      toast.success(t('cases.response.copied', { label }), { description: t('cases.response.copiedSnippetDesc') })
    } catch {
      toast.error(t('cases.response.copyFailed'))
    }
  }

  const copyBody = async () => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(t('cases.response.copiedBody'))
    } catch {
      toast.error(t('cases.response.copyFailed'))
    }
  }

  const downloadBody = () => {
    const blob = new Blob([text], { type: contentType || 'text/plain;charset=utf-8' })
    const href = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = href
    anchor.download = isJSON ? 'response.json' : isHTML ? 'response.html' : 'response.txt'
    anchor.click()
    URL.revokeObjectURL(href)
  }

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <div className="segmented w-fit">
          <button type="button" className={clsx(mode === 'raw' && 'is-active')} onClick={() => setMode('raw')}>
            {t('cases.response.raw')}
          </button>
          {isJSON ? (
            <button type="button" className={clsx(mode === 'tree' && 'is-active')} onClick={() => setMode('tree')}>
              {t('cases.response.jsonTree')}
            </button>
          ) : null}
          {isHTML ? (
            <button type="button" className={clsx(mode === 'preview' && 'is-active')} onClick={() => setMode('preview')}>
              {t('cases.response.htmlPreview')}
            </button>
          ) : null}
        </div>
        {mode === 'raw' ? (
          <div className="flex min-w-[160px] flex-1 items-center gap-1.5">
            <div className="relative flex-1">
              <IconSearch size={12} stroke={1.8} className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-subtle" />
              <input
                className="input h-7 w-full pl-7 text-[11px]"
                value={keyword}
                onChange={event => setKeyword(event.target.value)}
                placeholder={t('cases.response.searchPlaceholder')}
              />
            </div>
            {keyword.trim() ? (
              <span className="shrink-0 text-[11px] text-subtle">{matches > 0 ? t('cases.response.matches', { count: matches }) : t('cases.response.noMatch')}</span>
            ) : null}
          </div>
        ) : mode === 'tree' ? (
          <span className="text-[11px] text-subtle">{t('cases.response.treeHint')}</span>
        ) : (
          <span className="text-[11px] text-subtle">{t('cases.response.previewHint')}</span>
        )}
        <div className="ml-auto flex items-center gap-1">
          <button type="button" className="btn btn-xs btn-ghost" title={t('cases.response.copyBodyTitle')} onClick={() => void copyBody()}>
            <IconCopy size={12} stroke={1.8} /> {t('cases.response.copy')}
          </button>
          <button type="button" className="btn btn-xs btn-ghost" title={t('cases.response.downloadBodyTitle')} onClick={downloadBody}>
            <IconDownload size={12} stroke={1.8} /> {t('cases.response.download')}
          </button>
        </div>
      </div>

      {isJSON && picked && mode === 'tree' ? (
        <div className="flex flex-wrap items-center gap-2 rounded-[8px] border border-border bg-muted/40 px-2.5 py-1.5">
          <span className="font-mono text-[11px] text-muted-fg">{picked}</span>
          <button
            type="button"
            className="btn btn-xs"
            title={t('cases.response.assertionSnippetTitle')}
            onClick={() => void copySnippet(t('cases.response.assertionSnippetLabel'), assertionSnippet(picked, pickedValue))}
          >
            {t('cases.response.copyAssertionYaml')}
          </button>
          <button
            type="button"
            className="btn btn-xs"
            title={t('cases.response.extractorSnippetTitle')}
            onClick={() => void copySnippet(t('cases.response.extractorSnippetLabel'), extractorSnippet(picked))}
          >
            {t('cases.response.copyExtractorYaml')}
          </button>
        </div>
      ) : null}

      {isJSON && mode === 'tree' ? (
        <JsonTree
          text={text}
          picked={picked}
          onPick={(path, value) => void copyPath(path, value)}
          maxHeight="46vh"
        />
      ) : isHTML && mode === 'preview' ? (
        <iframe
          title={t('cases.response.previewIframeTitle')}
          sandbox=""
          srcDoc={text}
          className="h-[46vh] w-full rounded-[8px] border border-border bg-white"
        />
      ) : (
        <pre className="whitespace-pre-wrap break-all rounded-[8px] border border-border bg-background p-2.5 font-mono text-[11px]">
          {mode === 'raw' && keyword.trim() ? highlightText(pretty, keyword.trim()) : pretty}
        </pre>
      )}
    </div>
  )
}

/** 响应 Cookie：解析 Set-Cookie，可一键写入请求头供下一次调试携带 */
export function CookieList({
  cookies,
  onUseCookie,
}: {
  cookies?: string[] | null
  onUseCookie?: (header: string) => void
}) {
  const { t } = useI18n()
  const parsed = useMemo(() => parseSetCookies(cookies), [cookies])
  if (parsed.length === 0) {
    return <Hint text={t('cases.cookie.none')} />
  }
  const header = cookieHeaderFrom(parsed)
  const copyHeader = async () => {
    try {
      await navigator.clipboard.writeText(header)
      toast.success(t('cases.cookie.copiedHeader'))
    } catch {
      toast.error(t('cases.response.copyFailed'))
    }
  }
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-[11px] text-subtle">{t('cases.cookie.count', { count: parsed.length })}</span>
        <button type="button" className="btn btn-xs" onClick={() => void copyHeader()}>
          <IconCopy size={12} stroke={1.8} /> {t('cases.cookie.copyHeader')}
        </button>
        {onUseCookie ? (
          <button type="button" className="btn btn-xs btn-primary" onClick={() => onUseCookie(header)}>
            {t('cases.cookie.applyHeader')}
          </button>
        ) : null}
      </div>
      <div className="overflow-hidden rounded-[8px] border border-border">
        <table className="gs-table">
          <thead>
            <tr>
              <th style={{ width: '22%' }}>{t('cases.cookie.colName')}</th>
              <th style={{ width: '32%' }}>{t('cases.cookie.colValue')}</th>
              <th>{t('cases.cookie.colAttrs')}</th>
            </tr>
          </thead>
          <tbody>
            {parsed.map(item => (
              <tr key={item.name}>
                <td className="font-mono text-[11px]">{item.name}</td>
                <td className="break-all font-mono text-[11px] text-success">{item.value}</td>
                <td className="cell-muted text-[11px]">{item.attributes || '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

/** 代码片段抽屉：对齐 Postman / Apifox 的「生成代码」，支持多语言切换、复制与下载 */
export function CodeSnippetDrawer({
  open,
  request,
  onClose,
}: {
  open: boolean
  request: CodeRequest | null
  onClose: () => void
}) {
  const { t } = useI18n()
  const [lang, setLang] = useState<CodeLang>('curl')
  const code = useMemo(() => (request ? generateCode(lang, request) : ''), [lang, request])
  const label = CODE_LANGS.find(item => item.value === lang)?.label ?? lang

  const copyCode = async () => {
    try {
      await navigator.clipboard.writeText(code)
      toast.success(t('cases.snippet.copied', { lang: label }))
    } catch {
      toast.error(t('cases.response.copyFailed'))
    }
  }

  const downloadCode = () => {
    const ext: Record<CodeLang, string> = {
      curl: 'sh',
      httpie: 'sh',
      wget: 'sh',
      go: 'go',
      python: 'py',
      javascript: 'js',
      java: 'java',
      php: 'php',
    }
    const blob = new Blob([code], { type: 'text/plain;charset=utf-8' })
    const href = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = href
    anchor.download = `request.${ext[lang]}`
    anchor.click()
    URL.revokeObjectURL(href)
  }

  return (
    <Drawer
      open={open}
      width={720}
      title={t('cases.snippet.title')}
      subtitle={t('cases.snippet.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.close')}
          </button>
          <button type="button" className="btn btn-sm" onClick={downloadCode}>
            <IconDownload size={13} stroke={1.8} /> {t('cases.snippet.download')}
          </button>
          <button type="button" className="btn btn-sm btn-primary" onClick={() => void copyCode()}>
            <IconCopy size={13} stroke={1.8} /> {t('cases.snippet.copyCode')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <div className="segmented w-fit">
          {CODE_LANGS.map(item => (
            <button
              key={item.value}
              type="button"
              className={clsx(lang === item.value && 'is-active')}
              onClick={() => setLang(item.value)}
            >
              {item.label}
            </button>
          ))}
        </div>
        <pre className="max-h-[58vh] overflow-auto rounded-[8px] border border-border bg-background p-3 font-mono text-[11px] leading-relaxed">
          {code || t('cases.snippet.empty')}
        </pre>
      </div>
    </Drawer>
  )
}

/** 后置提取回显：配置了什么、本次调试算出来的值是多少 */
export function ExtractorList({
  extractors,
  results,
}: {
  extractors: CasePreviewExtractor[]
  results: CaseExtractorResult[]
}) {
  const { t } = useI18n()
  // 调试结果按变量名索引：配置项与结果一一对齐展示
  const byName = useMemo(() => {
    const map = new Map<string, CaseExtractorResult>()
    for (const item of results) {
      if (item.name) map.set(item.name, item)
    }
    return map
  }, [results])

  if (extractors.length === 0) {
    return (
      <Hint text={t('cases.extract.none')} />
    )
  }
  return (
    <div className="flex flex-col gap-2">
      <p className="text-[11px] text-subtle">
        {t('cases.extract.hint')}
      </p>
      <div className="overflow-x-auto">
        <table className="gs-table">
          <thead>
            <tr>
              <th style={{ width: '20%' }}>{t('cases.extract.colName')}</th>
              <th style={{ width: '13%' }}>{t('cases.extract.colType')}</th>
              <th style={{ width: '11%' }}>{t('cases.extract.colSource')}</th>
              <th>{t('cases.extract.colExpr')}</th>
              <th style={{ width: '24%' }}>{t('cases.extract.colValue')}</th>
            </tr>
          </thead>
          <tbody>
            {extractors.map(item => {
              const hit = byName.get(item.name)
              return (
                <tr key={item.name}>
                  <td className="font-mono text-[11px]">{item.name}</td>
                  <td>
                    <span className="badge badge-muted">{item.type || 'JSONPATH'}</span>
                  </td>
                  <td className="cell-muted">{item.source || 'response'}</td>
                  <td className="cell-muted">
                    <span className="block max-w-[320px] truncate font-mono text-[11px]">
                      {item.jsonpath || item.regex || item.header || '—'}
                    </span>
                  </td>
                  <td>
                    {hit?.error ? (
                      <span className="text-[11px] text-danger">{hit.error}</span>
                    ) : hit?.value !== undefined && hit.value !== '' ? (
                      <span className="block max-w-[280px] truncate font-mono text-[11px] text-success">
                        {hit.value}
                      </span>
                    ) : (
                      <span className="text-[11px] text-subtle">{t('cases.extract.runFirst')}</span>
                    )}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </div>
  )
}

/** 前置 / 后置处理器面板：开关 + 会执行什么 + 本次执行结果 */
export function ProcessorPanel({
  phase,
  processors,
  runProcessors,
  onToggle,
  result,
  runScripts,
  onToggleScripts,
  scriptEngine,
  scriptSource,
}: {
  phase: 'pre' | 'post'
  processors: CasePreviewProcessor[]
  runProcessors: boolean
  onToggle: (value: boolean) => void
  result: CaseDebugResult | null
  /** 脚本钩子：同一个开关管前后置，阶段不同展示的源码不同 */
  runScripts: boolean
  onToggleScripts: (value: boolean) => void
  scriptEngine?: string
  scriptSource?: string
}) {
  const { t } = useI18n()
  const label = phase === 'pre' ? t('cases.processor.preLabel') : t('cases.processor.postLabel')
  const description =
    phase === 'pre'
      ? t('cases.processor.preDesc')
      : t('cases.processor.postDesc')

  // 变量表只列真正有值的项：大用例的静态变量全列出来反而淹没有效信息
  const variables = useMemo(() => Object.entries(result?.variables ?? {}), [result])

  return (
    <div className="flex max-w-3xl flex-col gap-3">
      <p className="text-xs text-muted-fg">{description}</p>

      <label className="flex items-start gap-2 rounded-[8px] border border-border px-3 py-2">
        <input
          type="checkbox"
          className="mt-0.5 size-3.5 accent-[var(--primary)]"
          checked={runProcessors}
          onChange={event => onToggle(event.target.checked)}
        />
        <span className="flex flex-col gap-0.5">
          <span className="text-xs font-medium">{t('cases.processor.runLabel', { label })}</span>
          <span className="text-[11px] text-subtle">
            {t('cases.processor.runHint')}
          </span>
        </span>
      </label>

      {processors.length === 0 ? (
        <Hint
          text={t('cases.processor.noneHint', {
            label,
            key: phase === 'pre' ? 'pre_processors' : 'post_processors',
          })}
        />
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th style={{ width: '22%' }}>{t('cases.processor.colName')}</th>
                <th style={{ width: '10%' }}>{t('cases.processor.colType')}</th>
                <th>{t('cases.processor.colStatement')}</th>
                <th style={{ width: '16%' }}>{t('cases.processor.colOutput')}</th>
                <th style={{ width: '10%' }}>{t('cases.processor.colOnError')}</th>
              </tr>
            </thead>
            <tbody>
              {processors.map((item, index) => (
                <tr key={`${item.name ?? item.type}-${index}`}>
                  <td>{item.name || t('cases.processor.defaultName', { label, index: index + 1 })}</td>
                  <td>
                    <span className="badge badge-muted">{item.type || '—'}</span>
                  </td>
                  <td className="cell-muted">
                    <span className="block max-w-[360px] truncate font-mono text-[11px]" title={item.statement}>
                      {item.statement || '—'}
                    </span>
                  </td>
                  <td className="cell-muted">{item.output || '—'}</td>
                  <td className="cell-muted">{item.on_error === 'stop' ? 'stop' : 'continue'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {result?.processor_error ? (
        <p className="rounded-[8px] border border-border px-3 py-2 text-xs text-danger">
          {t('cases.processor.failed', { error: result.processor_error })}
        </p>
      ) : null}

      {result?.processors_run ? (
        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] text-muted-fg">
            {t('cases.processor.varsAvailable', { count: variables.length })}
          </span>
          {variables.length === 0 ? (
            <span className="text-[11px] text-subtle">{t('cases.processor.noVars')}</span>
          ) : (
            <div className="overflow-hidden rounded-[8px] border border-border">
              <table className="gs-table">
                <thead>
                  <tr>
                    <th style={{ width: '32%' }}>{t('cases.processor.varName')}</th>
                    <th>{t('cases.processor.varValue')}</th>
                  </tr>
                </thead>
                <tbody>
                  {variables.map(([key, value]) => (
                    <tr key={key}>
                      <td className="font-mono text-[11px]">{key}</td>
                      <td>
                        <span className="block max-w-[420px] truncate font-mono text-[11px] text-success">
                          {value}
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      ) : null}

      {/* 脚本钩子：go-stress 支持 lua / js / go / exec 四类引擎，调试时按需真实执行 */}
      <div className="flex flex-col gap-2 rounded-[8px] border border-border p-3">
        <div className="flex items-center gap-2">
          <span className="text-xs font-medium">{t('cases.processor.scriptLabel', { label })}</span>
          <span className="badge badge-muted">
            {scriptEngine ? t('cases.processor.engine', { engine: scriptEngine }) : t('cases.processor.notConfigured')}
          </span>
          {result?.scripts_run ? (
            <span className="text-[11px] text-success">
              {result.script_engine
                ? t('cases.processor.scriptExecutedEngine', { engine: result.script_engine })
                : t('cases.processor.scriptExecuted', { engine: '' })}
            </span>
          ) : null}
        </div>

        {scriptSource ? (
          <pre className="max-h-[220px] overflow-auto rounded-[6px] bg-muted p-2 font-mono text-[11px] leading-relaxed">
            {scriptSource}
          </pre>
        ) : (
          <p className="text-[11px] text-subtle">
            {t('cases.processor.noScript', { label })}
          </p>
        )}

        <label className="flex items-start gap-2">
          <input
            type="checkbox"
            className="mt-0.5 size-3.5 accent-[var(--primary)]"
            checked={runScripts}
            onChange={event => onToggleScripts(event.target.checked)}
          />
          <span className="flex flex-col gap-0.5">
            <span className="text-xs font-medium">{t('cases.processor.runScriptLabel')}</span>
            <span className="text-[11px] text-subtle">
              {t('cases.processor.runScriptHint')}
            </span>
          </span>
        </label>

        {result?.script_error ? (
          <p className="rounded-[8px] border border-border px-3 py-2 text-xs text-danger">
            {t('cases.processor.scriptFailed', { error: result.script_error })}
          </p>
        ) : null}
      </div>
    </div>
  )
}

export function HeaderTable({
  headers,
  empty,
}: {
  headers?: Record<string, string> | null
  empty?: string
}) {
  const { t } = useI18n()
  const entries = Object.entries(headers ?? {})
  if (entries.length === 0) return <p className="text-xs text-subtle">{empty ?? t('cases.headers.noResponseHeaders')}</p>
  return (
    <div className="overflow-hidden rounded-[8px] border border-border">
      <table className="gs-table">
        <tbody>
          {entries.map(([key, value]) => (
            <tr key={key}>
              <td className="w-48 font-mono text-[11px] text-subtle">{key}</td>
              <td className="break-all font-mono text-[11px]">{value}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function FieldLabel({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex flex-col gap-1 text-xs text-muted-fg">
      <span>{label}</span>
      {children}
    </label>
  )
}

export function Hint({ text }: { text: string }) {
  return <p className="rounded-[8px] border border-dashed border-border p-3 text-xs text-subtle">{text}</p>
}

/** 状态码配色：2xx 通过、3xx 提示、其余按失败看待 */
export function SaveCaseDialog({
  open,
  defaultName,
  folders,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  defaultName: string
  folders: Folder[]
  pending: boolean
  onClose: () => void
  onSubmit: (options: { name: string; folderId: string; concurrency: number; requests: number }) => void
}) {
  const { t } = useI18n()
  const [name, setName] = useState(defaultName)
  const [folderId, setFolderId] = useState('')
  const [concurrency, setConcurrency] = useState('10')
  const [requests, setRequests] = useState('100')

  // 每次打开都用当前接口名回填：上一次改过的名字不该带到另一个接口
  useEffect(() => {
    if (!open) return
    setName(defaultName)
    setFolderId('')
    setConcurrency('10')
    setRequests('100')
  }, [open, defaultName])

  const concurrencyValue = Number(concurrency)
  const requestsValue = Number(requests)

  return (
    <Drawer
      open={open}
      width={560}
      title={t('cases.saveCase.title')}
      subtitle={t('cases.saveCase.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || !name.trim()}
            onClick={() =>
              onSubmit({
                name: name.trim(),
                folderId,
                concurrency: Number.isFinite(concurrencyValue) && concurrencyValue > 0 ? concurrencyValue : 10,
                requests: Number.isFinite(requestsValue) && requestsValue > 0 ? requestsValue : 100,
              })
            }
          >
            {pending ? t('cases.saveCase.saving') : t('cases.saveCase.save')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-xs text-muted-fg">
          {t('cases.saveCase.hint')}
        </p>
        <FieldLabel label={t('cases.saveCase.name')}>
          <input className="input" value={name} onChange={event => setName(event.target.value)} />
        </FieldLabel>
        <FieldLabel label={t('cases.saveCase.folder')}>
          <Select className="input" value={folderId} onChange={event => setFolderId(event.target.value)}>
            <option value="">{t('cases.saveCase.ungrouped')}</option>
            {folders.map(folder => (
              <option key={folder.id} value={folder.id}>
                {folder.path}
              </option>
            ))}
          </Select>
        </FieldLabel>
        <div className="grid gap-2 sm:grid-cols-2">
          <FieldLabel label={t('cases.saveCase.concurrency')}>
            <input
              className="input"
              value={concurrency}
              inputMode="numeric"
              onChange={event => setConcurrency(event.target.value)}
            />
          </FieldLabel>
          <FieldLabel label={t('cases.saveCase.requestsPerConcurrency')}>
            <input
              className="input"
              value={requests}
              inputMode="numeric"
              onChange={event => setRequests(event.target.value)}
            />
          </FieldLabel>
        </div>
      </div>
    </Drawer>
  )
}
