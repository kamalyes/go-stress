/**
 * 请求体编辑弹窗：GraphQL（query + variables）与表单（x-www-form-urlencoded）可视化编辑
 *
 * 应用后写回节点的 body 并自动补全 Content-Type，对齐 Hoppscotch / Insomnia / Bruno 的请求体编辑器。
 *
 * [EN] Body helper drawer for GraphQL and form-urlencoded request bodies.
 */
import { useMemo, useState } from 'react'
import clsx from 'clsx'
import { Drawer } from '@/components/drawer'
import { KVTable, type KVRow } from '@/components/kv-table'
import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import type { V1FlowRequestConfig } from '@/lib/api/business'

function decodeFormPart(text: string): string {
  try {
    return decodeURIComponent(text.replace(/\+/g, ' '))
  } catch {
    return text
  }
}

function encodeFormPart(text: string): string {
  return text
    .split(/(\{\{[^}]*\}\})/g)
    .map(part => (part.startsWith('{{') && part.endsWith('}}') ? part : encodeURIComponent(part)))
    .join('')
}

function parseFormRows(body: string): KVRow[] {
  const trimmed = body.trim()
  if (!trimmed || trimmed.startsWith('{') || trimmed.startsWith('[') || trimmed.startsWith('<')) {
    return []
  }
  return trimmed
    .split('&')
    .filter(Boolean)
    .map(part => {
      const index = part.indexOf('=')
      if (index < 0) return { key: decodeFormPart(part), value: '' }
      return {
        key: decodeFormPart(part.slice(0, index)),
        value: decodeFormPart(part.slice(index + 1)),
      }
    })
}

function serializeFormRows(rows: KVRow[]): string {
  return rows
    .filter(row => row.key.trim() !== '')
    .map(row => `${encodeFormPart(row.key.trim())}=${encodeFormPart(row.value)}`)
    .join('&')
}

function setContentType(
  headers: Record<string, string> | undefined,
  value: string,
): Record<string, string> {
  const next = { ...(headers ?? {}) }
  const key = Object.keys(next).find(item => item.toLowerCase() === 'content-type') ?? 'Content-Type'
  next[key] = value
  return next
}

function parseGraphqlBody(http: V1FlowRequestConfig): { query: string; variables: string } {
  const body = http.body ?? ''
  const contentType =
    Object.entries(http.headers ?? {})
      .find(([key]) => key.toLowerCase() === 'content-type')?.[1]
      ?.toLowerCase() ?? ''
  if (body.trim()) {
    try {
      const parsed = JSON.parse(body) as unknown
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        const record = parsed as Record<string, unknown>
        if (typeof record.query === 'string') {
          const vars = record.variables
          return {
            query: record.query,
            variables:
              vars === undefined
                ? '{}'
                : typeof vars === 'string'
                  ? vars
                  : JSON.stringify(vars, null, 2),
          }
        }
      }
    } catch {
      if (contentType.includes('graphql')) return { query: body, variables: '{}' }
    }
  }
  return { query: '', variables: '{}' }
}

export function BodyToolsDialog({
  http,
  initialTab,
  onApply,
  onClose,
}: {
  http: V1FlowRequestConfig
  initialTab: 'graphql' | 'form'
  onApply: (part: Partial<V1FlowRequestConfig>) => void
  onClose: () => void
}) {
  const { t } = useI18n()
  const [tab, setTab] = useState<'graphql' | 'form'>(initialTab)
  const graphqlInit = useMemo(() => parseGraphqlBody(http), [http])
  const [query, setQuery] = useState(graphqlInit.query)
  const [variablesText, setVariablesText] = useState(graphqlInit.variables)
  const [formRows, setFormRows] = useState<KVRow[]>(() => parseFormRows(http.body ?? ''))
  const [error, setError] = useState('')

  const apply = () => {
    if (tab === 'graphql') {
      if (!query.trim()) {
        setError(t('cases.bodyTools.queryRequired'))
        return
      }
      let variables: unknown = {}
      const trimmed = variablesText.trim()
      if (trimmed) {
        try {
          variables = JSON.parse(trimmed) as unknown
        } catch (parseError) {
          setError(
            t('cases.bodyTools.variablesInvalidJson', {
              message: parseError instanceof Error ? parseError.message : String(parseError),
            }),
          )
          return
        }
        if (!variables || typeof variables !== 'object' || Array.isArray(variables)) {
          setError(t('cases.bodyTools.variablesMustBeObject'))
          return
        }
      }
      onApply({
        body: JSON.stringify({ query, variables }, null, 2),
        headers: setContentType(http.headers, 'application/json'),
      })
      onClose()
      return
    }
    onApply({
      body: serializeFormRows(formRows),
      headers: setContentType(http.headers, 'application/x-www-form-urlencoded'),
    })
    onClose()
  }

  return (
    <Drawer
      open
      width={720}
      title={t('cases.bodyTools.title')}
      subtitle={t('cases.bodyTools.subtitle')}
      onClose={onClose}
    >
      <div className="flex flex-col gap-3">
        <div className="segmented w-fit">
          <button
            type="button"
            className={clsx(tab === 'graphql' && 'is-active')}
            onClick={() => {
              setTab('graphql')
              setError('')
            }}
          >
            GraphQL
          </button>
          <button
            type="button"
            className={clsx(tab === 'form' && 'is-active')}
            onClick={() => {
              setTab('form')
              setError('')
            }}
          >
            {t('cases.bodyTools.formTab')}
          </button>
        </div>

        {tab === 'graphql' ? (
          <div className="flex flex-col gap-2.5">
            <p className="text-[11px] text-subtle">
              {t('cases.bodyTools.graphqlHint')}
            </p>
            <Field label="Query">
              <textarea
                className="input min-h-[180px] w-full resize-y font-mono text-[11px] leading-relaxed"
                value={query}
                spellCheck={false}
                placeholder={'query GetUser($id: ID!) {\n  user(id: $id) { id name }\n}'}
                onChange={event => setQuery(event.target.value)}
              />
            </Field>
            <Field label="Variables (JSON)">
              <textarea
                className="input min-h-[90px] w-full resize-y font-mono text-[11px] leading-relaxed"
                value={variablesText}
                spellCheck={false}
                placeholder={'{\n  "id": "1"\n}'}
                onChange={event => setVariablesText(event.target.value)}
              />
            </Field>
          </div>
        ) : (
          <div className="flex flex-col gap-2.5">
            <p className="text-[11px] text-subtle">
              {t('cases.bodyTools.formHint')}
            </p>
            <KVTable
              rows={formRows}
              onChange={setFormRows}
              withDescription={false}
              keyPlaceholder={t('cases.bodyTools.fieldKeyPlaceholder')}
              valuePlaceholder={t('cases.bodyTools.fieldValuePlaceholder')}
              emptyHint={t('cases.bodyTools.emptyHint')}
              templateValues
            />
          </div>
        )}

        {error ? (
          <p className="rounded-[8px] border border-danger/30 bg-danger-soft px-2.5 py-2 text-xs text-danger">
            {error}
          </p>
        ) : null}

        <div className="flex items-center justify-end gap-2 border-t border-border pt-3">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button type="button" className="btn btn-sm btn-primary" onClick={apply}>
            {t('cases.bodyTools.apply')}
          </button>
        </div>
      </div>
    </Drawer>
  )
}
