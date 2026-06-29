/**
 * cURL / HTTPie 导入弹窗：粘贴命令，自动识别格式并预览解析结果后生成请求节点
 *
 * [EN] Dialog that parses a pasted cURL or HTTPie command and previews the resulting request node.
 */
import { useMemo, useState } from 'react'
import clsx from 'clsx'
import { IconAlertTriangle, IconClipboardText, IconTerminal2 } from '@tabler/icons-react'
import { Drawer } from '@/components/drawer'
import { useI18n } from '@/lib/i18n'
import {
  detectRequestCommand,
  parseRequestCommand,
  type ParsedCurl,
} from './curl-import'

const SAMPLE = `curl 'https://httpbin.org/anything?id=42' \\
  -X POST \\
  -H 'Authorization: Bearer {{token}}' \\
  -H 'Content-Type: application/json' \\
  --data-raw '{"name":"demo","active":true}'`

const SAMPLE_HTTPIE = `http POST https://httpbin.org/anything \\
  Authorization:'Bearer {{token}}' \\
  name=demo \\
  active:=true \\
  page==1`

export function CurlImportDialog({
  onClose,
  onImport,
}: {
  onClose: () => void
  onImport: (parsed: ParsedCurl) => void
}) {
  const { t } = useI18n()
  const [text, setText] = useState('')
  const [submitted, setSubmitted] = useState(false)

  const parsed = useMemo(() => {
    if (!text.trim()) return null
    try {
      return { ok: true as const, value: parseRequestCommand(text) }
    } catch (error) {
      return { ok: false as const, error: error instanceof Error ? error.message : t('cases.curl.parseFailed') }
    }
  }, [text, t])
  const detected = detectRequestCommand(text)

  const result = parsed?.ok ? parsed.value : null
  const error = submitted && parsed && !parsed.ok ? parsed.error : parsed && !parsed.ok ? parsed.error : ''

  const submit = () => {
    setSubmitted(true)
    if (!result) return
    onImport(result)
  }

  return (
    <Drawer open width={680} title={t('cases.curl.title')} subtitle={t('cases.curl.subtitle')} onClose={onClose}>
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs text-subtle">
            {t('cases.curl.supportHint')}
          </span>
          <div className="flex items-center gap-1">
            <button type="button" className="btn btn-xs" onClick={() => setText(SAMPLE)}>
              <IconClipboardText size={12} stroke={1.8} /> {t('cases.curl.curlSample')}
            </button>
            <button type="button" className="btn btn-xs" onClick={() => setText(SAMPLE_HTTPIE)}>
              <IconClipboardText size={12} stroke={1.8} /> {t('cases.curl.httpieSample')}
            </button>
          </div>
        </div>
        <textarea
          className="input min-h-[150px] w-full resize-y font-mono text-[11px] leading-relaxed"
          value={text}
          placeholder="curl 'https://api.example.com/users' -H 'Authorization: Bearer {{.token}}'"
          spellCheck={false}
          onChange={event => {
            setText(event.target.value)
            setSubmitted(false)
          }}
        />

        {error ? (
          <p className="flex items-center gap-1.5 rounded-[8px] border border-danger/30 bg-danger-soft px-2.5 py-2 text-xs text-danger">
            <IconAlertTriangle size={14} stroke={1.8} /> {error}
          </p>
        ) : null}

        {result ? (
          <div className="flex flex-col gap-2 rounded-[10px] border border-border bg-card p-3">
            <div className="flex flex-wrap items-center gap-2">
              <span className="rounded bg-primary/10 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-primary">
                {result.method}
              </span>
              {detected ? (
                <span className="badge badge-muted">
                  {detected === 'httpie' ? 'HTTPie' : 'cURL'}
                </span>
              ) : null}
              <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-foreground" title={result.url}>
                {result.url}
              </span>
              <span className="text-[11px] text-subtle">{t('cases.curl.nodeName', { name: result.name })}</span>
            </div>
            {Object.keys(result.headers).length > 0 ? (
              <div className="flex flex-col gap-1">
                <span className="text-[11px] font-medium text-muted-fg">{t('cases.curl.headersCount', { count: Object.keys(result.headers).length })}</span>
                <div className="max-h-[120px] overflow-auto rounded border border-border bg-muted/40 p-2 font-mono text-[10px] leading-relaxed text-muted-fg">
                  {Object.entries(result.headers).map(([key, value]) => (
                    <div key={key} className="truncate">
                      <span className="text-foreground">{key}:</span> {value}
                    </div>
                  ))}
                </div>
              </div>
            ) : null}
            {result.body ? (
              <div className="flex flex-col gap-1">
                <span className="text-[11px] font-medium text-muted-fg">{t('cases.curl.body')}</span>
                <pre className="max-h-[140px] overflow-auto whitespace-pre-wrap break-all rounded border border-border bg-muted/40 p-2 font-mono text-[10px] text-muted-fg">
                  {result.body}
                </pre>
              </div>
            ) : null}
            {result.warnings.length > 0 ? (
              <div className="flex flex-col gap-1">
                {result.warnings.map((warning, index) => (
                  <p key={index} className="flex items-start gap-1.5 text-[11px] text-warning">
                    <IconAlertTriangle size={12} stroke={1.8} className="mt-0.5 shrink-0" />
                    {warning}
                  </p>
                ))}
              </div>
            ) : null}
          </div>
        ) : null}

        <div className="flex items-center justify-end gap-2 border-t border-border pt-3">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className={clsx('btn btn-sm btn-primary')}
            disabled={!result}
            title={!result ? t('cases.curl.pasteFirst') : t('cases.curl.generateHint')}
            onClick={submit}
          >
            <IconTerminal2 size={14} stroke={1.8} /> {t('cases.curl.generate')}
          </button>
        </div>
      </div>
    </Drawer>
  )
}
