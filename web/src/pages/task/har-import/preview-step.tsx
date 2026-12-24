import { copyText } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'

/** 第四步：预览生成的 YAML，可复制或直接带去新建任务 */
export function PreviewStep({
  yamlText,
  onBack,
  onCreate,
}: {
  yamlText: string
  onBack: () => void
  onCreate: () => void
}) {
  const { t } = useI18n()
  return (
    <div className="flex flex-col gap-4 px-5 py-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-semibold">{t('task.har.preview.title')}</span>
        <div className="flex gap-2">
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => void copyText(yamlText, t('task.har.preview.copied'))}
          >
            {t('task.har.preview.copyYaml')}
          </button>
          <button type="button" className="btn btn-sm" onClick={onBack}>
            {t('task.har.preview.back')}
          </button>
          <button type="button" className="btn btn-sm btn-primary" onClick={onCreate}>
            {t('task.har.preview.create')}
          </button>
        </div>
      </div>
      <pre
        className="mono max-h-[520px] overflow-auto rounded-lg border border-border bg-muted px-4 py-3 text-xs"
        style={{ whiteSpace: 'pre' }}
      >
        {yamlText}
      </pre>
    </div>
  )
}
