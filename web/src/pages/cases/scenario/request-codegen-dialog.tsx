/**
 * 请求代码片段弹窗：复用 v3 调试页的代码生成器，把当前请求导出为多语言代码
 *
 * 支持 cURL / HTTPie / wget / Go / Python / JavaScript / Java / PHP，方便贴到文档、脚本或其它工具。
 *
 * [EN] Code snippet drawer reusing the v3 debug code generator for flow request nodes.
 */
import { useMemo, useState } from 'react'
import clsx from 'clsx'
import { IconClipboardText, IconDownload } from '@tabler/icons-react'
import { Drawer } from '@/components/drawer'
import { copyText } from '@/lib/clipboard'
import { downloadTextFile } from '@/lib/download'
import type { V1FlowRequestConfig } from '@/lib/api/business'
import { useI18n } from '@/lib/i18n'
import { CODE_LANGS, generateCode, type CodeLang } from '../hooks/debug-request'

const LANG_EXT: Record<CodeLang, string> = {
  curl: 'sh',
  httpie: 'sh',
  wget: 'sh',
  go: 'go',
  python: 'py',
  javascript: 'js',
  java: 'java',
  php: 'php',
}

function requestUrl(http: V1FlowRequestConfig): string {
  const url = (http.url ?? '').trim()
  if (url) return url
  const host = (http.host ?? '').trim()
  const path = (http.path ?? '').trim()
  if (host && path) return `${host.replace(/\/$/, '')}/${path.replace(/^\//, '')}`
  return host || path || ''
}

function baseName(name?: string): string {
  const raw = String(name || 'request').trim() || 'request'
  return raw.replace(/[\\/:*?"<>|\s]+/g, '-')
}

export function RequestCodegenDialog({
  http,
  nodeName,
  onClose,
}: {
  http: V1FlowRequestConfig
  nodeName?: string
  onClose: () => void
}) {
  const { t } = useI18n()
  const [lang, setLang] = useState<CodeLang>('curl')
  const content = useMemo(
    () =>
      generateCode(lang, {
        method: http.method || 'GET',
        url: requestUrl(http),
        headers: http.headers ?? {},
        body: http.body ?? '',
      }),
    [http, lang],
  )
  const filename = `${baseName(nodeName)}.${LANG_EXT[lang]}`

  return (
    <Drawer
      open
      width={720}
      title={t('cases.codegen.title')}
      subtitle={t('cases.codegen.subtitle')}
      onClose={onClose}
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="segmented w-fit flex-wrap">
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
          <span className="text-[11px] text-subtle">
            {(http.method || 'GET').toUpperCase()} {requestUrl(http) || '—'}
          </span>
        </div>

        <pre className="max-h-[440px] min-h-[220px] overflow-auto whitespace-pre-wrap break-all rounded-[10px] border border-border bg-muted/40 p-3 font-mono text-[11px] leading-relaxed text-foreground">
          {content}
        </pre>

        <div className="flex items-center justify-end gap-2 border-t border-border pt-3">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.close')}
          </button>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => void copyText(content, t('cases.codegen.copied'))}
          >
            <IconClipboardText size={14} stroke={1.8} /> {t('cases.common.copy')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            onClick={() => downloadTextFile(filename, content, 'text/plain;charset=utf-8')}
          >
            <IconDownload size={14} stroke={1.8} /> {t('cases.codegen.download', { filename })}
          </button>
        </div>
      </div>
    </Drawer>
  )
}
