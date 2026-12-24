/**
 * 文本用例导出弹窗：把当前流程的 HTTP 节点导出为 .http / .hurl / Bruno OpenCollection YAML
 *
 * 仅做纯前端文本转换，不改变流程 IR；按依赖拓扑顺序输出，支持复制与下载。
 *
 * [EN] Drawer that exports HTTP flow nodes as .http, .hurl or Bruno OpenCollection YAML.
 */
import { useMemo, useState } from 'react'
import clsx from 'clsx'
import { IconClipboardText, IconFileExport } from '@tabler/icons-react'
import { Drawer } from '@/components/drawer'
import { copyText } from '@/lib/clipboard'
import { downloadTextFile } from '@/lib/download'
import { useI18n } from '@/lib/i18n'
import type { V1Flow } from '@/lib/api/business'
import { NODE_TYPE } from './node-catalog'
import { TEXT_CASE_FORMATS, buildTextCaseExport, type TextCaseFormat } from './text-case-import'

function baseName(flow: V1Flow): string {
  const raw = String(flow.name || 'case').trim() || 'case'
  return raw.replace(/[\\/:*?"<>|]+/g, '-').replace(/\s+/g, '-')
}

export function TextCaseExportDialog({
  flow,
  onClose,
}: {
  flow: V1Flow
  onClose: () => void
}) {
  const { t } = useI18n()
  const [format, setFormat] = useState<TextCaseFormat>('http')
  const exportFormats = TEXT_CASE_FORMATS.filter(item => item.exportable !== false)
  const meta = exportFormats.find(item => item.value === format) ?? exportFormats[0]

  const content = useMemo(() => buildTextCaseExport(format, flow), [format, flow])
  const filename = useMemo(() => {
    const base = baseName(flow)
    if (format === 'bruno') return `${base}.opencollection.yml`
    if (format === 'insomnia') return `${base}.insomnia.json`
    return `${base}${meta.ext}`
  }, [flow, format, meta.ext])

  const httpCount = (flow.nodes ?? []).filter(node => node?.type === NODE_TYPE.HTTP_REQUEST).length

  return (
    <Drawer
      open
      width={720}
      title={t('cases.exportText.title')}
      subtitle={t('cases.exportText.subtitle')}
      onClose={onClose}
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="segmented w-fit">
            {exportFormats.map(item => (
              <button
                key={item.value}
                type="button"
                className={clsx(format === item.value && 'is-active')}
                onClick={() => setFormat(item.value)}
              >
                {item.label}
              </button>
            ))}
          </div>
          <span className="text-[11px] text-subtle">
            {httpCount > 0 ? t('cases.exportText.httpCount', { count: httpCount }) : t('cases.exportText.noHttp')}
          </span>
        </div>
        <p className="text-[11px] text-subtle">
          {format === 'http'
            ? t('cases.exportText.httpDesc')
            : format === 'hurl'
              ? t('cases.exportText.hurlDesc')
              : format === 'insomnia'
                ? t('cases.exportText.insomniaDesc')
                : format === 'har'
                  ? t('cases.exportText.harDesc')
                  : t('cases.exportText.brunoDesc')}
        </p>

        {content ? (
          <pre className="max-h-[420px] min-h-[200px] overflow-auto whitespace-pre-wrap break-all rounded-[10px] border border-border bg-muted/40 p-3 font-mono text-[11px] leading-relaxed text-foreground">
            {content}
          </pre>
        ) : (
          <p className="rounded-[8px] border border-dashed border-border p-4 text-xs text-subtle">
            {t('cases.exportText.noExportable')}
          </p>
        )}

        <div className="flex items-center justify-end gap-2 border-t border-border pt-3">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.close')}
          </button>
          <button
            type="button"
            className="btn btn-sm"
            disabled={!content}
            onClick={() => void copyText(content, t('cases.exportText.copied', { label: meta.label }))}
          >
            <IconClipboardText size={14} stroke={1.8} /> {t('cases.common.copy')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!content}
            onClick={() =>
              downloadTextFile(filename, content, meta.mime)
            }
          >
            <IconFileExport size={14} stroke={1.8} /> {t('cases.exportText.download', { filename })}
          </button>
        </div>
      </div>
    </Drawer>
  )
}
