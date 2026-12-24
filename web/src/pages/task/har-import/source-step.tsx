import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'

/** 第一步：选文件或粘贴 HAR，解析后进入排序 */
export function SourceStep({
  harText,
  fileName,
  pending,
  onTextChange,
  onFile,
  onAnalyze,
}: {
  harText: string
  fileName: string
  pending: boolean
  onTextChange: (value: string) => void
  onFile: (file: File | undefined) => void
  onAnalyze: () => void
}) {
  const { t } = useI18n()
  return (
    <div className="flex flex-col gap-4 px-5 py-4">
      <div className="rounded-lg border border-dashed border-border px-4 py-6 text-center">
        <p className="text-sm font-semibold">{t('task.har.source.pickTitle')}</p>
        <p className="hint mt-1">{t('task.har.source.pickHint')}</p>
        <label className="btn btn-sm btn-primary mt-3 inline-flex cursor-pointer">
          {t('task.har.source.pickFile')}
          <input
            type="file"
            accept=".har,application/json"
            className="hidden"
            onChange={event => {
              onFile(event.target.files?.[0])
              event.target.value = ''
            }}
          />
        </label>
        {fileName ? <p className="mt-2 text-xs text-subtle">{t('task.har.source.selected', { name: fileName })}</p> : null}
      </div>

      <Field label={t('task.har.source.pasteLabel')} hint={t('task.har.source.pasteHint')}>
        <textarea
          className="textarea mono"
          rows={12}
          spellCheck={false}
          placeholder='{"log":{"entries":[...]}}'
          value={harText}
          onChange={event => onTextChange(event.target.value)}
        />
      </Field>

      <div className="flex justify-end">
        <button type="button" className="btn btn-primary" disabled={!harText.trim() || pending} onClick={onAnalyze}>
          {pending ? t('task.har.source.parsing') : t('task.har.source.analyze')}
        </button>
      </div>
    </div>
  )
}
