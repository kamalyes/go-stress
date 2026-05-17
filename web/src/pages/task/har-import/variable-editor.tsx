import { Select } from '@/components/select'
import { Field } from '@/components/ui'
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
          配置变量：{draft.stepName}
          {!isConfigured && !primaryKey ? '（主变量）' : ''}
        </span>
        <span className="hint">{sourceText(draft)}</span>
      </div>

      <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
        <Field label="变量名" required hint="后续请求里用 {{.步骤名.变量名}} 引用">
          <input
            className="input mono"
            value={draft.name}
            spellCheck={false}
            onChange={event => onChange({ ...draft, name: event.target.value })}
          />
        </Field>
        <Field label="默认值" hint="提取失败时使用，留空则保留占位符原样">
          <input
            className="input mono"
            value={draft.defaultValue}
            spellCheck={false}
            onChange={event => onChange({ ...draft, defaultValue: event.target.value })}
          />
        </Field>
      </div>

      <div className="flex flex-col gap-2">
        <span className="text-sm font-semibold">注入位置</span>
        {draft.occurrences.length === 0 ? (
          <span className="hint">该值没有被后续步骤携带，只会生成提取器</span>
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
                引用提取器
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
          取消
        </button>
        <button type="button" className="btn btn-sm btn-primary" onClick={onSave}>
          保存变量
        </button>
      </div>
    </div>
  )
}
