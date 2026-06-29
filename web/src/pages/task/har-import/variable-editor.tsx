import { Select } from '@/components/select'
import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import { buildRefOptions, locationText, sourceText } from './helpers'
import type { OccurrenceDraft, VariableDraft } from './types'

/** 单个变量的编辑器：变量名、默认值、注入位置与引用来源 */
export function VariableEditor({
  draft,
  configured,
  primaryKey,
  isConfigured,
  onChange,
  onCancel,
  onSave,
}: {
  draft: VariableDraft
  configured: VariableDraft[]
  primaryKey: string
  isConfigured: boolean
  onChange: (draft: VariableDraft) => void
  onCancel: () => void
  onSave: () => void
}) {
  const { t } = useI18n()
  const updateOccurrence = (index: number, patch: Partial<OccurrenceDraft>) => {
    onChange({
      ...draft,
      occurrences: draft.occurrences.map((item, itemIndex) =>
        itemIndex === index ? { ...item, ...patch } : item,
      ),
    })
  }

  return (
    <div className="panel-section flex flex-col gap-4 rounded-lg border border-border px-4 py-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-semibold">
          {t('task.har.editor.title', { step: draft.stepName })}
          {!isConfigured && !primaryKey ? t('task.har.editor.primarySuffix') : ''}
        </span>
        <span className="hint">{sourceText(draft)}</span>
      </div>

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        <Field
          label={t('task.har.editor.nameLabel')}
          required
          hint={t('task.har.editor.nameHint', { example: t('task.har.editor.nameExample') })}
        >
          <input
            className="input mono"
            value={draft.name}
            spellCheck={false}
            onChange={event => onChange({ ...draft, name: event.target.value })}
          />
        </Field>
        <Field label={t('task.har.editor.defaultLabel')} hint={t('task.har.editor.defaultHint')}>
          <input
            className="input mono"
            value={draft.defaultValue}
            spellCheck={false}
            onChange={event => onChange({ ...draft, defaultValue: event.target.value })}
          />
        </Field>
      </div>

      <div className="flex flex-col gap-2">
        <span className="text-sm font-semibold">{t('task.har.editor.injectTitle')}</span>
        {draft.occurrences.length === 0 ? (
          <span className="hint">{t('task.har.editor.noOccurrences')}</span>
        ) : null}
        {draft.occurrences.map((occurrence, index) => (
          <div
            key={`${occurrence.step_index}-${occurrence.location}-${occurrence.field ?? ''}`}
            className="flex flex-col gap-2 rounded-lg border border-border px-3 py-2"
          >
            <label className="flex flex-wrap items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={occurrence.enabled}
                onChange={event => updateOccurrence(index, { enabled: event.target.checked })}
              />
              <span>{locationText(occurrence)}</span>
              <span className="mono text-xs text-subtle">{occurrence.preview}</span>
            </label>

            {occurrence.enabled ? (
              <label className="flex flex-wrap items-center gap-2 text-xs text-subtle">
                {t('task.har.editor.refExtractor')}
                <Select
                  className="select"
                  value={occurrence.refKey}
                  onChange={event => updateOccurrence(index, { refKey: event.target.value })}
                >
                  {buildRefOptions(configured, draft, occurrence).map(option => (
                    <option key={option.key} value={option.key}>
                      {option.label}
                    </option>
                  ))}
                </Select>
              </label>
            ) : null}
          </div>
        ))}
      </div>

      <div className="flex justify-end gap-2">
        <button type="button" className="btn btn-sm" onClick={onCancel}>
          {t('task.action.cancel')}
        </button>
        <button type="button" className="btn btn-sm btn-primary" onClick={onSave}>
          {t('task.har.editor.save')}
        </button>
      </div>
    </div>
  )
}
