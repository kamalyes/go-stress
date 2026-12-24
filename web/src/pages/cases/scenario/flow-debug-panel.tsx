/**
 * 单步试跑面板：对选中的 HTTP 节点发一次真实请求
 *
 * 展示请求方法/URL、状态码与耗时、断言逐条结果、提取器结果、回填变量与响应摘要；
 * 支持把回填变量写回流程变量，供下一个节点通过 {{.name}} 引用。
 *
 * [EN] Single-node debug panel reusing FlowDebugNode, with assertions/extractors/response summary.
 */
import { useMemo, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { toast } from 'sonner'
import { IconCopy, IconDownload, IconPlayerPlay, IconRefresh } from '@tabler/icons-react'
import { flowApi, errorText } from '@/lib/api'
import type {
  V1Flow,
  V1FlowDebugNodeResponse,
  V1FlowExtractorConfig,
  V1FlowNode,
  V1FlowVerifyConfig,
} from '@/lib/api/business'
import { JsonTree } from '@/components/json-tree'
import { copyText } from '@/lib/clipboard'
import { downloadTextFile } from '@/lib/download'
import { useI18n } from '@/lib/i18n'
import { formatXml, isXmlLike } from '@/lib/xml'
import { cookieHeaderFrom, parseSetCookies } from '@/pages/cases/hooks/debug-request'
import { RecordEditor } from './flow-fields'
import { variablesToRecord } from './flow-utils'

export function FlowDebugPanel({
  caseId,
  flow,
  node,
  onMergeVariables,
  onChangeNode,
}: {
  caseId: string
  flow: V1Flow
  node: V1FlowNode
  onMergeVariables: (record: Record<string, string>) => void
  onChangeNode?: (next: V1FlowNode) => void
}) {
  const { t } = useI18n()
  const [variables, setVariables] = useState<Record<string, string>>(() =>
    variablesToRecord(flow.variables),
  )
  const [response, setResponse] = useState<V1FlowDebugNodeResponse | null>(null)
  const [pickedPath, setPickedPath] = useState<string | null>(null)
  const [pickedValue, setPickedValue] = useState<unknown>(undefined)

  const debug = useMutation({
    mutationFn: () =>
      flowApi.debugNode({
        case_id: caseId,
        flow,
        node,
        variables,
        timeout_seconds: 15,
      }),
    onSuccess: data => {
      setResponse(data)
      setPickedPath(null)
      setPickedValue(undefined)
      if (data.result?.error) {
        toast.warning(t('cases.flowDebug.requestSentError'), { description: data.result.error })
      } else {
        toast.success(t('cases.flowDebug.runDone'), {
          description: t('cases.flowDebug.runDoneDesc', {
            status: data.result?.status ?? '—',
            elapsed: data.result?.elapsed_ms ?? 0,
          }),
        })
      }
    },
    onError: error => toast.error(t('cases.flowDebug.runFailed'), { description: errorText(error) }),
  })

  const result = response?.result
  const failureCount = result?.assertions?.filter(item => !item.ok).length ?? 0
  const jsonBody = useMemo(() => {
    const body = result?.body ?? ''
    if (!body.trim()) return null
    try {
      return { ok: true as const, value: JSON.parse(body) as unknown }
    } catch {
      return null
    }
  }, [result?.body])
  const parsedCookies = useMemo(() => parseSetCookies(result?.set_cookies), [result?.set_cookies])
  const [prettyXml, setPrettyXml] = useState(false)
  const xmlBody = useMemo(() => {
    const body = result?.body ?? ''
    if (jsonBody || !isXmlLike(body)) return null
    return formatXml(body)
  }, [jsonBody, result?.body])

  const nextExtractorName = (existing: V1FlowExtractorConfig[], raw: string) => {
    const base =
      raw
        .replace(/\[(\d+)\]/g, '_$1')
        .replace(/[^A-Za-z0-9_]/g, '_')
        .replace(/^_+/, '') || 'extracted'
    const safeBase = /^[A-Za-z_]/.test(base) ? base : `extracted_${base}`
    let name = safeBase
    let suffix = 2
    const used = new Set(existing.map(item => item.name))
    while (used.has(name)) {
      name = `${safeBase}_${suffix}`
      suffix += 1
    }
    return name
  }

  const addExtractorFromPath = () => {
    if (!onChangeNode || !pickedPath) return
    const http = node.http ?? {}
    const existing = http.extractors ?? []
    const tail = pickedPath.split('.').pop() ?? 'extracted'
    const name = nextExtractorName(existing, tail)
    const extractor: V1FlowExtractorConfig = {
      name,
      source: 'response',
      type: 'jsonpath',
      jsonpath: pickedPath,
    }
    onChangeNode({ ...node, http: { ...http, extractors: [...existing, extractor] } })
    toast.success(t('cases.flowDebug.extractorAdded'), { description: `${name} = ${pickedPath}` })
  }

  const addExtractorFromHeader = (header: string) => {
    if (!onChangeNode) return
    const http = node.http ?? {}
    const existing = http.extractors ?? []
    const duplicate = existing.some(
      item =>
        String(item.type).toLowerCase() === 'header' &&
        (item.header ?? '').toLowerCase() === header.toLowerCase(),
    )
    if (duplicate) {
      toast.info(t('cases.flowDebug.extractorExists'))
      return
    }
    const name = nextExtractorName(existing, header.toLowerCase())
    const extractor: V1FlowExtractorConfig = {
      name,
      source: 'response',
      type: 'header',
      header,
    }
    onChangeNode({ ...node, http: { ...http, extractors: [...existing, extractor] } })
    toast.success(t('cases.flowDebug.headerExtractorAdded'), { description: `${name} = header ${header}` })
  }

  const addVerifyFromStatus = () => {
    if (!onChangeNode || !result?.status) return
    const http = node.http ?? {}
    const existing = http.verify ?? []
    const status = Number(result.status)
    const duplicate = existing.some(
      item =>
        String(item.type).toUpperCase() === 'STATUS_CODE' &&
        item.operator === 'eq' &&
        Number(item.expect) === status,
    )
    if (duplicate) {
      toast.info(t('cases.flowDebug.statusAssertExists'))
      return
    }
    const rule: V1FlowVerifyConfig = {
      type: 'STATUS_CODE',
      operator: 'eq',
      expect: status,
      description: t('cases.flowDebug.statusAssertDesc', { status }),
    }
    onChangeNode({ ...node, http: { ...http, verify: [...existing, rule] } })
    toast.success(t('cases.flowDebug.statusAssertAdded'), { description: `status == ${status}` })
  }

  const addVerifyFromHeader = (header: string, value: string) => {
    if (!onChangeNode) return
    const http = node.http ?? {}
    const existing = http.verify ?? []
    const rule: V1FlowVerifyConfig = {
      type: 'HEADER',
      jsonpath: header,
      operator: 'eq',
      expect: value,
      description: t('cases.flowDebug.headerAssertDesc', { header }),
    }
    const duplicate = existing.some(
      item =>
        String(item.type).toUpperCase() === 'HEADER' &&
        (item.jsonpath ?? '').toLowerCase() === header.toLowerCase() &&
        String(item.expect ?? '') === value,
    )
    if (duplicate) {
      toast.info(t('cases.flowDebug.headerAssertExists'))
      return
    }
    onChangeNode({ ...node, http: { ...http, verify: [...existing, rule] } })
    toast.success(t('cases.flowDebug.headerAssertAdded'), { description: `${header} == ${value}` })
  }

  const applyResponseCookies = () => {
    if (!onChangeNode || parsedCookies.length === 0) return
    const header = cookieHeaderFrom(parsedCookies)
    const http = node.http ?? {}
    const nextHeaders = { ...(http.headers ?? {}) }
    for (const key of Object.keys(nextHeaders)) {
      if (key.toLowerCase() === 'cookie') delete nextHeaders[key]
    }
    nextHeaders.Cookie = header
    onChangeNode({ ...node, http: { ...http, headers: nextHeaders } })
    toast.success(t('cases.flowDebug.cookieWritten'), { description: header })
  }

  const addVerifyFromPath = () => {
    if (!onChangeNode || !pickedPath) return
    const http = node.http ?? {}
    const existing = http.verify ?? []
    const scalar = pickedValue === null || typeof pickedValue !== 'object'
    const rule: V1FlowVerifyConfig = scalar
      ? {
          type: 'JSONPATH',
          jsonpath: pickedPath,
          operator: 'eq',
          expect: pickedValue,
          description: t('cases.flowDebug.fieldDesc', { path: pickedPath }),
        }
      : {
          type: 'JSONPATH',
          jsonpath: pickedPath,
          operator: '',
          description: t('cases.flowDebug.fieldDescExists', { path: pickedPath }),
        }
    const duplicate = existing.some(
      item =>
        String(item.type).toUpperCase() === 'JSONPATH' &&
        item.jsonpath === rule.jsonpath &&
        (item.operator ?? '') === (rule.operator ?? '') &&
        JSON.stringify(item.expect) === JSON.stringify(rule.expect),
    )
    if (duplicate) {
      toast.info(t('cases.flowDebug.assertExists'))
      return
    }
    onChangeNode({ ...node, http: { ...http, verify: [...existing, rule] } })
    toast.success(t('cases.flowDebug.assertAdded'), {
      description: scalar
        ? `${pickedPath} == ${String(pickedValue)}`
        : t('cases.flowDebug.assertDescExists', { path: pickedPath }),
    })
  }

  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px] text-subtle">{t('cases.flowDebug.paramsTitle')}</span>
      </div>
      <RecordEditor
        value={variables}
        onChange={setVariables}
        keyPlaceholder={t('cases.flowDebug.varKeyPlaceholder')}
        valuePlaceholder={t('cases.flowDebug.varValuePlaceholder')}
        emptyHint={t('cases.flowDebug.noParams')}
      />

      <div className="flex flex-wrap items-center gap-1.5">
        <button
          type="button"
          className="btn btn-sm btn-primary"
          disabled={debug.isPending}
          onClick={() => debug.mutate()}
        >
          <IconPlayerPlay size={13} stroke={1.9} />
          {debug.isPending ? t('cases.flowDebug.running') : t('cases.flowDebug.runStep')}
        </button>
        {response ? (
          <button
            type="button"
            className="btn btn-xs"
            title={t('cases.flowDebug.resendTitle')}
            disabled={debug.isPending}
            onClick={() => debug.mutate()}
          >
            <IconRefresh size={12} stroke={1.8} /> {t('cases.flowDebug.runAgain')}
          </button>
        ) : null}
        {response?.variables && Object.keys(response.variables).length > 0 ? (
          <button
            type="button"
            className="btn btn-xs"
            title={t('cases.flowDebug.mergeTitle')}
            onClick={() => {
              const merged = response.variables ?? {}
              setVariables(current => ({ ...current, ...merged }))
              onMergeVariables(merged)
              toast.success(t('cases.flowDebug.merged'), {
                description: Object.keys(merged).join(t('cases.common.listSeparator')),
              })
            }}
          >
            {t('cases.flowDebug.mergeButton')}
          </button>
        ) : null}
      </div>

      {result ? (
        <div className="flex flex-col gap-2 rounded-[8px] border border-border bg-background p-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <span
              className={
                result.error
                  ? 'badge badge-bad'
                  : failureCount > 0
                    ? 'badge badge-warn'
                    : 'badge badge-good'
              }
            >
              <span className="dot" />
              {result.error
                ? t('cases.flowDebug.requestFailed')
                : failureCount > 0
                  ? t('cases.flowDebug.failedCount', { count: failureCount })
                  : t('cases.flowDebug.passed')}
            </span>
            {result.status ? (
              <>
                <span className="badge badge-muted">HTTP {result.status}</span>
                <button
                  type="button"
                  className="btn btn-xs"
                  title={t('cases.flowDebug.addStatusAssertTitle', { status: result.status })}
                  disabled={!onChangeNode}
                  onClick={addVerifyFromStatus}
                >
                  {t('cases.flowDebug.assertStatus', { status: result.status })}
                </button>
              </>
            ) : null}
            {typeof result.elapsed_ms === 'number' ? (
              <span className="badge badge-muted">{result.elapsed_ms} ms</span>
            ) : null}
            {result.body_bytes ? (
              <span className="text-[11px] text-subtle">{result.body_bytes} bytes</span>
            ) : null}
          </div>

          {result.error ? (
            <pre className="whitespace-pre-wrap break-all rounded-[6px] bg-danger-soft px-2 py-1.5 font-mono text-[11px] text-danger">
              {result.error}
            </pre>
          ) : null}
          {result.processor_error ? (
            <p className="text-[11px] text-danger">{t('cases.flowDebug.processorError', { error: result.processor_error })}</p>
          ) : null}
          {result.script_error ? (
            <p className="text-[11px] text-danger">{t('cases.flowDebug.scriptError', { error: result.script_error })}</p>
          ) : null}

          <div className="text-[11px] text-muted-fg">
            <span className="font-mono">{result.method || 'GET'}</span>{' '}
            <span className="break-all font-mono">{result.url || '—'}</span>
          </div>

          {result.assertions && result.assertions.length > 0 ? (
            <div className="flex flex-col gap-1">
              <span className="text-[11px] font-medium text-muted-fg">{t('cases.flowDebug.assertResults')}</span>
              {result.assertions.map((item, index) => (
                <div
                  key={index}
                  className="flex items-start gap-1.5 rounded-[6px] border border-border px-2 py-1 text-[11px]"
                >
                  <span className={item.ok ? 'text-success' : 'text-danger'}>{item.ok ? '✓' : '✗'}</span>
                  <div className="min-w-0 flex-1">
                    <div className="font-mono">
                      {item.type}
                      {item.jsonpath ? ` ${item.jsonpath}` : ''}
                      {item.operator ? ` ${item.operator}` : ''}
                      {item.expect !== undefined ? ` ${item.expect}` : ''}
                    </div>
                    {item.description ? <div className="text-subtle">{item.description}</div> : null}
                    {!item.ok ? (
                      <div className="text-danger">
                        {item.error || item.message || t('cases.flowDebug.actualValue', { value: item.actual ?? '—' })}
                      </div>
                    ) : item.actual ? (
                      <div className="text-subtle">{t('cases.flowDebug.actualValue', { value: item.actual })}</div>
                    ) : null}
                  </div>
                </div>
              ))}
            </div>
          ) : null}

          {result.extractors && result.extractors.length > 0 ? (
            <div className="flex flex-col gap-1">
              <span className="text-[11px] font-medium text-muted-fg">{t('cases.flowDebug.extractResults')}</span>
              {result.extractors.map((item, index) => (
                <div key={index} className="flex flex-wrap items-center gap-1.5 text-[11px]">
                  <span className="font-mono text-muted-fg">{item.name}</span>
                  <span className="text-subtle">=</span>
                  {item.error ? (
                    <span className="text-danger">{item.error}</span>
                  ) : (
                    <code className="break-all rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]">
                      {item.value || t('cases.flowDebug.emptyValue')}
                    </code>
                  )}
                  {item.type ? <span className="text-subtle">{item.type}</span> : null}
                </div>
              ))}
            </div>
          ) : null}

          {result.body ? (
            <div className="flex flex-col gap-1.5 text-[11px]">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="font-medium text-muted-fg">
                  {result.body_truncated ? t('cases.flowDebug.bodyTruncated') : t('cases.flowDebug.bodyTitle')}
                </span>
                {jsonBody ? (
                  <span className="text-subtle">{t('cases.flowDebug.pickHint')}</span>
                ) : null}
                {xmlBody ? (
                  <button
                    type="button"
                    className="btn btn-xs ml-auto"
                    title={t('cases.flowDebug.xmlToggleTitle')}
                    onClick={() => setPrettyXml(value => !value)}
                  >
                    {prettyXml ? t('cases.flowDebug.xmlRaw') : t('cases.flowDebug.xmlPretty')}
                  </button>
                ) : null}
                <button
                  type="button"
                  className={xmlBody ? 'btn btn-xs' : 'btn btn-xs ml-auto'}
                  title={t('cases.flowDebug.copyBodyTitle')}
                  onClick={() => void copyText(result.body ?? '', t('cases.flowDebug.copiedBody'))}
                >
                  <IconCopy size={11} stroke={1.8} /> {t('cases.flowDebug.copy')}
                </button>
                <button
                  type="button"
                  className="btn btn-xs"
                  title={t('cases.flowDebug.downloadTitle')}
                  onClick={() => {
                    const contentType =
                      Object.entries(result.headers ?? {}).find(
                        ([key]) => key.toLowerCase() === 'content-type',
                      )?.[1] ?? ''
                    const text = String(contentType)
                    const ext = /json/i.test(text)
                      ? 'json'
                      : /html/i.test(text)
                        ? 'html'
                        : /xml/i.test(text)
                          ? 'xml'
                          : 'txt'
                    downloadTextFile(
                      `response-${result.status || 'body'}.${ext}`,
                      result.body ?? '',
                      text || 'text/plain;charset=utf-8',
                    )
                  }}
                >
                  <IconDownload size={11} stroke={1.8} /> {t('cases.flowDebug.download')}
                </button>
              </div>
              {jsonBody ? (
                <>
                  <JsonTree
                    value={jsonBody.value}
                    onPick={(path, value) => {
                      setPickedPath(path)
                      setPickedValue(value)
                    }}
                    picked={pickedPath ?? undefined}
                    maxHeight="220px"
                  />
                  {pickedPath ? (
                    <div className="flex flex-col gap-1.5 rounded-[6px] border border-border bg-muted/40 px-2 py-1.5">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <code className="break-all font-mono text-[11px] text-primary">
                          {pickedPath}
                        </code>
                        <button
                          type="button"
                          className="btn btn-xs ml-auto"
                          title={t('cases.flowDebug.copyJsonPathTitle')}
                          onClick={() => void copyText(pickedPath, t('cases.flowDebug.copiedJsonPath'))}
                        >
                          <IconCopy size={11} stroke={1.8} /> {t('cases.flowDebug.copyPath')}
                        </button>
                      </div>
                      <div className="flex flex-wrap items-center gap-1.5">
                        <button
                          type="button"
                          className="btn btn-xs"
                          title={t('cases.flowDebug.addExtractorTitle')}
                          disabled={!onChangeNode}
                          onClick={addExtractorFromPath}
                        >
                          {t('cases.flowDebug.addAsExtractor')}
                        </button>
                        <button
                          type="button"
                          className="btn btn-xs"
                          title={t('cases.flowDebug.addAssertTitle')}
                          disabled={!onChangeNode}
                          onClick={addVerifyFromPath}
                        >
                          {t('cases.flowDebug.addAsAssert')}
                        </button>
                        <span
                          className="min-w-0 truncate text-[10px] text-subtle"
                          title={JSON.stringify(pickedValue) ?? ''}
                        >
                          {t('cases.flowDebug.valueLabel')}
                          {typeof pickedValue === 'string'
                            ? `"${pickedValue}"`
                            : JSON.stringify(pickedValue) ?? '—'}
                        </span>
                      </div>
                    </div>
                  ) : null}
                  <details>
                    <summary className="cursor-pointer text-muted-fg">{t('cases.flowDebug.rawBody')}</summary>
                    <pre className="mt-1 max-h-52 overflow-auto whitespace-pre-wrap break-all rounded-[6px] bg-muted px-2 py-1.5 font-mono text-[11px]">
                      {result.body}
                    </pre>
                  </details>
                </>
              ) : (
                <pre className="max-h-52 overflow-auto whitespace-pre-wrap break-all rounded-[6px] bg-muted px-2 py-1.5 font-mono text-[11px]">
                  {prettyXml && xmlBody ? xmlBody : result.body}
                </pre>
              )}
            </div>
          ) : null}

          {parsedCookies.length > 0 ? (
            <div className="flex flex-col gap-1.5 text-[11px]">
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="font-medium text-muted-fg">
                  {t('cases.flowDebug.responseCookies', { count: parsedCookies.length })}
                </span>
                <button
                  type="button"
                  className="btn btn-xs ml-auto"
                  title={t('cases.flowDebug.copyCookieTitle')}
                  onClick={() =>
                    void copyText(cookieHeaderFrom(parsedCookies), t('cases.flowDebug.copiedCookie'))
                  }
                >
                  <IconCopy size={11} stroke={1.8} /> {t('cases.flowDebug.copyCookie')}
                </button>
                {onChangeNode ? (
                  <button
                    type="button"
                    className="btn btn-xs btn-primary"
                    title={t('cases.flowDebug.applyCookieTitle')}
                    onClick={applyResponseCookies}
                  >
                    {t('cases.flowDebug.applyCookie')}
                  </button>
                ) : null}
              </div>
              <div className="overflow-hidden rounded-[6px] border border-border">
                <table className="gs-table">
                  <thead>
                    <tr>
                      <th style={{ width: '24%' }}>{t('cases.flowDebug.cookieName')}</th>
                      <th style={{ width: '34%' }}>{t('cases.flowDebug.cookieValue')}</th>
                      <th>{t('cases.flowDebug.cookieAttrs')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {parsedCookies.map(item => (
                      <tr key={item.name}>
                        <td className="font-mono text-[11px]">{item.name}</td>
                        <td className="break-all font-mono text-[11px] text-success">
                          {item.value}
                        </td>
                        <td className="cell-muted text-[11px]">{item.attributes || '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          ) : null}

          {result.headers && Object.keys(result.headers).length > 0 ? (
            <details className="text-[11px]">
              <summary className="cursor-pointer text-muted-fg">
                {t('cases.flowDebug.responseHeaders', { count: Object.keys(result.headers).length })}
              </summary>
              <div className="mt-1 flex max-h-56 flex-col gap-1 overflow-auto">
                {Object.entries(result.headers).map(([key, value]) => (
                  <div
                    key={key}
                    className="flex flex-wrap items-center gap-1.5 rounded-[6px] border border-border bg-muted/40 px-2 py-1"
                  >
                    <span className="shrink-0 font-mono text-muted-fg">{key}:</span>
                    <span className="min-w-0 flex-1 break-all font-mono">{String(value)}</span>
                    <button
                      type="button"
                      className="btn btn-xs shrink-0"
                      title={t('cases.flowDebug.headerExtractorTitle')}
                      disabled={!onChangeNode}
                      onClick={() => addExtractorFromHeader(key)}
                    >
                      {t('cases.flowDebug.extract')}
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs shrink-0"
                      title={t('cases.flowDebug.headerAssertTitle')}
                      disabled={!onChangeNode}
                      onClick={() => addVerifyFromHeader(key, String(value))}
                    >
                      {t('cases.flowDebug.assert')}
                    </button>
                  </div>
                ))}
              </div>
            </details>
          ) : null}

          {response?.variables && Object.keys(response.variables).length > 0 ? (
            <div className="flex flex-col gap-1">
              <span className="text-[11px] font-medium text-muted-fg">{t('cases.flowDebug.varsAfter')}</span>
              <div className="flex flex-wrap gap-1.5">
                {Object.entries(response.variables).map(([key, value]) => (
                  <code
                    key={key}
                    className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]"
                    title={value}
                  >
                    {key}={value}
                  </code>
                ))}
              </div>
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
