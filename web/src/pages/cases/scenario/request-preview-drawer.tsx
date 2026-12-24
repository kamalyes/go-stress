/**
 * 请求变量解析预览抽屉
 *
 * 展示按当前流程变量与默认环境解析后的 URL、请求头、请求体，
 * 并提示未解析变量，避免运行时才发现 {{.var}} 写错或漏配。
 *
 * [EN] Drawer previewing resolved request templates and unresolved variables.
 */
import { useMemo } from 'react'
import { IconAlertTriangle, IconCopy } from '@tabler/icons-react'
import { Drawer } from '@/components/drawer'
import { copyText } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'
import type { V1Flow, V1FlowRequestConfig } from '@/lib/api/business'
import { buildCurlCommand } from './curl-import'
import { resolveRequestPreview } from './request-preview'

export function RequestPreviewDrawer({
  flow,
  http,
  nodeName,
  onClose,
}: {
  flow: V1Flow
  http: V1FlowRequestConfig
  nodeName?: string
  onClose: () => void
}) {
  const { t } = useI18n()
  const preview = useMemo(() => resolveRequestPreview(flow, http), [flow, http])
  const headerEntries = Object.entries(preview.headers)
  const resolvedCurl = useMemo(
    () =>
      buildCurlCommand({
        ...http,
        url: preview.url,
        host: '',
        path: '',
        headers: preview.headers,
        body: preview.body,
      }),
    [http, preview],
  )

  return (
    <Drawer
      open
      width={760}
      title={t('cases.preview.title')}
      subtitle={t('cases.preview.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.close')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            onClick={() => void copyText(resolvedCurl, t('cases.preview.copied'))}
          >
            <IconCopy size={14} stroke={1.8} /> {t('cases.preview.copyCurl')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        {nodeName ? (
          <div className="text-[11px] text-subtle">
            {t('cases.preview.node')}<span className="font-medium text-foreground">{nodeName}</span>
          </div>
        ) : null}

        {preview.unresolved.length > 0 ? (
          <div className="flex items-start gap-2 rounded-[8px] border border-warning/40 bg-warning-soft px-3 py-2 text-xs text-warning">
            <IconAlertTriangle size={15} stroke={1.8} className="mt-0.5 shrink-0" />
            <div className="min-w-0">
              <p className="font-medium">{t('cases.preview.unresolvedCount', { count: preview.unresolved.length })}</p>
              <p className="mt-1 break-all font-mono text-[11px]">
                {preview.unresolved.map(name => `{{.${name}}}`).join(t('cases.common.listSeparator'))}
              </p>
              <p className="mt-1 text-[11px] opacity-80">
                {t('cases.preview.unresolvedHint')}
              </p>
            </div>
          </div>
        ) : (
          <div className="rounded-[8px] border border-border bg-muted/40 px-3 py-2 text-xs text-subtle">
            {t('cases.preview.allResolved')}
          </div>
        )}

        <div className="flex flex-col gap-1.5">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[11px] font-medium text-muted-fg">{t('cases.preview.requestUrl')}</span>
            <button
              type="button"
              className="btn btn-xs"
              onClick={() => void copyText(preview.url, t('cases.preview.copiedUrl'))}
            >
              <IconCopy size={11} stroke={1.8} /> {t('cases.common.copy')}
            </button>
          </div>
          <div className="rounded-[8px] border border-border bg-background px-2.5 py-2 font-mono text-[11px] break-all">
            <span className="mr-2 font-semibold text-primary">{preview.method}</span>
            {preview.url || <span className="text-subtle">{t('cases.preview.emptyUrl')}</span>}
          </div>
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] font-medium text-muted-fg">
            {t('cases.preview.headersCount', { count: headerEntries.length })}
          </span>
          {headerEntries.length > 0 ? (
            <div className="flex flex-col gap-1 rounded-[8px] border border-border bg-background p-2">
              {headerEntries.map(([key, value]) => (
                <div key={key} className="flex flex-wrap gap-1.5 font-mono text-[11px]">
                  <span className="shrink-0 text-muted-fg">{key}:</span>
                  <span className="min-w-0 flex-1 break-all">{value}</span>
                </div>
              ))}
            </div>
          ) : (
            <p className="text-[11px] text-subtle">{t('cases.preview.noHeaders')}</p>
          )}
        </div>

        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] font-medium text-muted-fg">{t('cases.preview.body')}</span>
          {preview.body ? (
            <pre className="max-h-[240px] overflow-auto whitespace-pre-wrap break-all rounded-[8px] border border-border bg-background p-2.5 font-mono text-[11px]">
              {preview.body}
            </pre>
          ) : (
            <p className="text-[11px] text-subtle">{t('cases.preview.noBody')}</p>
          )}
        </div>

        {preview.used.length > 0 ? (
          <details className="text-[11px]">
            <summary className="cursor-pointer text-muted-fg">
              {t('cases.preview.usedVars', { count: preview.used.length })}
            </summary>
            <div className="mt-1.5 flex flex-col gap-1 rounded-[8px] border border-border bg-background p-2">
              {preview.used.map(item => (
                <div key={item.name} className="flex flex-wrap gap-1.5 font-mono">
                  <span className="shrink-0 text-primary">{item.name}</span>
                  <span className="text-subtle">=</span>
                  <span className="min-w-0 flex-1 break-all text-muted-fg">
                    {item.value || t('cases.preview.emptyValue')}
                  </span>
                </div>
              ))}
            </div>
          </details>
        ) : null}
      </div>
    </Drawer>
  )
}
